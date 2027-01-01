package main

import (
	"bufio"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"log"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Bridge connects Claude's hook requests with Telegram.
type Bridge struct {
	bot     func() (Telegram, TelegramSettings) // the current settings
	session func(id string) (Session, bool)     // only chats on the board
	muted   func() bool                         // no new messages; the buttons of old ones still work

	checkEvery time.Duration // how often to look if the user answered on the Mac

	mu       sync.Mutex
	pending  map[string]*pendingRequest
	replies  map[int]fullReply    // done message -> the reply behind its button
	seen     map[string]time.Time // session ID -> last hook request
	polling  bool
	offset   int
	pollFail string
}

type pendingRequest struct {
	talk    *conversation
	message int
	decided chan []byte
}

// fullReply is Claude's last reply. A tap on the done message shows it in that message.
type fullReply struct {
	done string // the text of the done message
	text string
	sent time.Time
}

// keepReplies is how long the button of a done message works.
const keepReplies = 24 * time.Hour

func NewBridge(bot func() (Telegram, TelegramSettings), session func(string) (Session, bool), muted func() bool) *Bridge {
	return &Bridge{bot: bot, session: session, muted: muted, checkEvery: refreshEvery, pending: map[string]*pendingRequest{}, replies: map[int]fullReply{}, seen: map[string]time.Time{}}
}

func (b *Bridge) Listen(socket string) error { return listen(socket, b.handle) }

// listen makes a socket that only this user can open, and handles each connection.
func listen(socket string, handle func(net.Conn)) error {
	if err := os.MkdirAll(filepath.Dir(socket), 0o700); err != nil {
		return err
	}
	_ = os.Remove(socket) // left over from the last run
	l, err := net.Listen("unix", socket)
	if err != nil {
		return err
	}
	if err := os.Chmod(socket, 0o600); err != nil {
		return err
	}
	go func() {
		for {
			conn, err := l.Accept()
			if err != nil {
				log.Print(filepath.Base(socket), ": ", err)
				return
			}
			go handle(conn)
		}
	}()
	return nil
}

// SawRequest reports if a hook request for this chat arrived after the time.
func (b *Bridge) SawRequest(id string, after time.Time) bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.seen[id].After(after)
}

// LastError is the reason why answers from Telegram do not arrive, or "".
func (b *Bridge) LastError() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.pollFail
}

func (b *Bridge) handle(conn net.Conn) {
	defer conn.Close()
	r := bufio.NewReader(conn)
	line, err := r.ReadBytes('\n')
	if err != nil {
		return
	}
	var req hookRequest
	if json.Unmarshal(line, &req) != nil {
		return
	}
	bot, set := b.bot()
	session, ok := b.session(req.SessionID)
	if !ok || b.muted() || !set.Enabled || !set.Waiting || !set.Answer || bot.token == "" || !privateChatID.MatchString(set.ChatID) {
		return
	}
	b.mu.Lock()
	b.seen[req.SessionID] = time.Now()
	b.mu.Unlock()

	// The hook process ends when the user answers in VS Code. In Paseo it can continue,
	// so we also look at the status of the chat.
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go func() {
		_, _ = r.ReadByte()
		cancel()
	}()
	go func() {
		b.untilAnswered(ctx, req)
		cancel()
	}()

	select {
	case <-time.After(time.Duration(set.DelaySecs) * time.Second):
	case <-ctx.Done():
		return
	}
	if b.muted() { // during the delay
		return
	}

	p := &pendingRequest{talk: newConversation(randomID(), session.Title, req), decided: make(chan []byte, 1)}
	text, buttons := p.talk.view()
	// Not with ctx: a send that stops halfway can leave a message with dead buttons.
	if p.message, err = bot.send(context.Background(), set.ChatID, text, buttons); err != nil {
		b.fail(err)
		return
	}
	b.add(p)
	defer b.remove(p)

	result := ""
	select {
	case out := <-p.decided:
		if _, err := conn.Write(out); err != nil {
			result = "⚠️ Claude did not get this answer. Answer on your Mac."
			break
		}
		b.mu.Lock()
		result = p.talk.result
		b.mu.Unlock()
	case <-ctx.Done():
		result = "☑️ Answered on your Mac"
	}
	text = p.talk.heading() + telegramHTML(result, 1000)
	if err := bot.edit(context.Background(), set.ChatID, p.message, text, nil); err != nil {
		log.Print(err)
	}
}

// checksToWait is how often we look for the start of the wait. After that, the user
// already answered. The status can change a moment after the request.
const checksToWait = 3

// untilAnswered returns when the chat does not wait for the user any more.
func (b *Bridge) untilAnswered(ctx context.Context, req hookRequest) {
	waited := false
	for checks := 0; ; {
		select {
		case <-ctx.Done():
			return
		case <-time.After(b.checkEvery):
		}
		s, ok := b.session(req.SessionID)
		if !ok {
			continue // the status file can be missing for a moment
		}
		if s.Status == "waiting" {
			waited = true
			continue
		}
		checks++
		// For a request of an agent, we do not know if the chat gets the status "waiting".
		if waited || (checks >= checksToWait && req.AgentType == "") {
			return
		}
	}
}

func (b *Bridge) add(p *pendingRequest) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.pending[p.talk.id] = p
	b.startPoll()
}

// startPoll needs the lock.
func (b *Bridge) startPoll() {
	if !b.polling {
		b.polling = true
		go b.poll()
	}
}

// SendDone sends the short done message, with a button for the full reply.
func (b *Bridge) SendDone(text, reply string) {
	bot, set := b.bot()
	if bot.token == "" || !privateChatID.MatchString(set.ChatID) {
		return
	}
	var buttons []button
	if reply != "" {
		buttons = []button{{"📄 Show full message", "full"}}
	}
	id, err := bot.send(context.Background(), set.ChatID, text, buttons)
	if err != nil {
		b.fail(err)
		return
	}
	if reply == "" {
		return
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	b.replies[id] = fullReply{text, reply, time.Now()}
	b.startPoll()
}

// showFull puts the full reply into the done message. A reply that is too long for one
// message gets buttons for its pages: "full:1" is the second page.
func (b *Bridge) showFull(bot Telegram, set TelegramSettings, id int, r fullReply, data string) {
	pages := splitMarkdown(r.text, 3500)
	_, number, _ := strings.Cut(data, ":")
	page, _ := strconv.Atoi(number) // 0 for "full"
	page = min(max(page, 0), len(pages)-1)
	var buttons []button
	if page > 0 {
		buttons = append(buttons, button{fmt.Sprintf("⬅️ Page %d of %d", page, len(pages)), fmt.Sprintf("full:%d", page-1)})
	}
	if page < len(pages)-1 {
		buttons = append(buttons, button{fmt.Sprintf("➡️ Page %d of %d", page+2, len(pages)), fmt.Sprintf("full:%d", page+1)})
	}
	err := bot.edit(context.Background(), set.ChatID, id, r.done+"\n\n"+markdownHTML(pages[page], 4096), buttons)
	// A second tap on the same button changes nothing, and Telegram calls that an error.
	if err != nil && !strings.Contains(err.Error(), "message is not modified") {
		b.fail(err) // the reply stays, so the user can tap again
		return
	}
	if len(pages) == 1 {
		b.mu.Lock()
		delete(b.replies, id)
		b.mu.Unlock()
	}
}

func (b *Bridge) forgetReplies() {
	b.mu.Lock()
	defer b.mu.Unlock()
	clear(b.replies)
}

func (b *Bridge) remove(p *pendingRequest) {
	b.mu.Lock()
	defer b.mu.Unlock()
	delete(b.pending, p.talk.id)
}

func (b *Bridge) fail(err error) {
	log.Print(err)
	b.mu.Lock()
	defer b.mu.Unlock()
	b.pollFail = err.Error()
}

// poll reads taps and replies while a request waits or a done message has a button,
// and stops after that.
func (b *Bridge) poll() {
	for {
		bot, set := b.bot()
		b.mu.Lock()
		for id, r := range b.replies {
			if !set.Enabled || bot.token == "" || time.Since(r.sent) > keepReplies {
				delete(b.replies, id)
			}
		}
		if len(b.pending) == 0 && len(b.replies) == 0 {
			b.polling = false
			b.mu.Unlock()
			return
		}
		offset := b.offset
		b.mu.Unlock()

		var updates []tgUpdate
		err := bot.call(context.Background(), "getUpdates", map[string]any{
			"offset": offset, "timeout": 20, "allowed_updates": []string{"message", "callback_query"},
		}, &updates)
		if err != nil {
			b.fail(err)
			time.Sleep(5 * time.Second)
			continue
		}
		b.mu.Lock()
		b.pollFail = ""
		b.mu.Unlock()
		for _, u := range updates {
			b.mu.Lock()
			b.offset = u.ID + 1
			b.mu.Unlock()
			b.update(bot, set, u)
		}
	}
}

func (b *Bridge) update(bot Telegram, set TelegramSettings, u tgUpdate) {
	m := u.Message
	if u.Callback != nil {
		m = u.Callback.Message
	}
	if m == nil || strconv.FormatInt(m.Chat.ID, 10) != set.ChatID {
		return // another person wrote to the bot
	}

	id := m.ID
	if u.Callback == nil {
		if m.ReplyTo == nil {
			return
		}
		id = m.ReplyTo.ID
	}

	b.mu.Lock()
	var p *pendingRequest
	for _, x := range b.pending {
		if x.message == id {
			p = x
		}
	}
	var out []byte
	var text string
	var buttons []button
	changed := false
	full, isDone := b.replies[id]
	isDone = isDone && u.Callback != nil
	if p != nil {
		before, old := p.talk.view()
		if u.Callback != nil {
			out = p.talk.tap(u.Callback.Data)
		} else {
			out = p.talk.reply(m.Text)
		}
		text, buttons = p.talk.view()
		changed = text != before || !slices.Equal(buttons, old)
	}
	b.mu.Unlock()

	if u.Callback != nil {
		note := map[string]any{"callback_query_id": u.Callback.ID}
		switch {
		case isDone:
		case strings.HasPrefix(u.Callback.Data, "full"):
			note["text"] = "Sarban does not have this message now. Open the chat on your Mac."
		case p == nil:
			note["text"] = "This request is already closed."
		}
		if err := bot.call(context.Background(), "answerCallbackQuery", note, nil); err != nil {
			log.Print(err)
		}
	}
	switch {
	case isDone:
		b.showFull(bot, set, id, full, u.Callback.Data)
	case p == nil:
	case out != nil:
		select {
		case p.decided <- out:
		default: // a second tap after the decision
		}
	case changed: // the next question, or a changed mark
		if err := bot.edit(context.Background(), set.ChatID, p.message, text, buttons); err != nil {
			log.Print(err)
		}
	}
}

func randomID() string {
	id := make([]byte, 8)
	_, _ = rand.Read(id) // never fails
	return hex.EncodeToString(id)
}

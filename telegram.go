package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"io"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"
)

const telegramAPI = "https://api.telegram.org"

// Telegram is a small client for the Bot API.
type Telegram struct {
	api   string
	token string
}

type button struct {
	Text string `json:"text"`
	Data string `json:"callback_data"`
}

type tgMessage struct {
	ID   int    `json:"message_id"`
	Text string `json:"text"`
	Chat struct {
		ID   int64  `json:"id"`
		Type string `json:"type"`
	} `json:"chat"`
	ReplyTo *struct {
		ID int `json:"message_id"`
	} `json:"reply_to_message"`
}

type tgUpdate struct {
	ID       int        `json:"update_id"`
	Message  *tgMessage `json:"message"`
	Callback *struct {
		ID      string     `json:"id"`
		Data    string     `json:"data"`
		Message *tgMessage `json:"message"`
	} `json:"callback_query"`
}

func (t Telegram) call(ctx context.Context, method string, params, result any) error {
	body, err := json.Marshal(params)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, 40*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, t.api+"/bot"+t.token+"/"+method, bytes.NewReader(body))
	if err != nil {
		return errors.New("telegram: bad request")
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		// The error text of net/http contains the URL, and the URL contains the token.
		return errors.New("telegram: " + strings.ReplaceAll(err.Error(), t.token, "<token>"))
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(resp.Body)
	if err != nil {
		return err
	}
	var r struct {
		OK          bool            `json:"ok"`
		Description string          `json:"description"`
		Result      json.RawMessage `json:"result"`
	}
	if err := json.Unmarshal(data, &r); err != nil {
		return fmt.Errorf("telegram: %s", resp.Status)
	}
	if !r.OK {
		return errors.New("telegram: " + r.Description)
	}
	if result == nil {
		return nil
	}
	return json.Unmarshal(r.Result, result)
}

// keyboard puts each button on its own row, because the labels can be long.
func keyboard(buttons []button) map[string]any {
	rows := [][]button{}
	for _, b := range buttons {
		rows = append(rows, []button{b})
	}
	return map[string]any{"inline_keyboard": rows}
}

func (t Telegram) send(ctx context.Context, chat, text string, buttons []button) (int, error) {
	params := map[string]any{
		"chat_id": chat, "text": text, "parse_mode": "HTML",
		"link_preview_options": map[string]bool{"is_disabled": true},
	}
	if len(buttons) > 0 {
		params["reply_markup"] = keyboard(buttons)
	}
	var m tgMessage
	err := t.call(ctx, "sendMessage", params, &m)
	return m.ID, err
}

func (t Telegram) edit(ctx context.Context, chat string, id int, text string, buttons []button) error {
	return t.call(ctx, "editMessageText", map[string]any{
		"chat_id": chat, "message_id": id, "text": text, "parse_mode": "HTML",
		"link_preview_options": map[string]bool{"is_disabled": true}, "reply_markup": keyboard(buttons),
	}, nil)
}

// findChat returns the private chat that last wrote to the bot. It waits for a new message
// if there is none: Telegram does not keep messages from the time when nobody asked for them.
func (t Telegram) findChat(ctx context.Context, wait time.Duration) (string, error) {
	for end := time.Now().Add(wait); ; time.Sleep(time.Second) {
		var updates []tgUpdate
		// Telegram remembers "allowed_updates" from the last call, also from another tool.
		if err := t.call(ctx, "getUpdates", map[string]any{
			"timeout": max(0, int(time.Until(end).Seconds())), "allowed_updates": []string{"message", "callback_query"},
		}, &updates); err != nil {
			return "", err
		}
		for i := len(updates) - 1; i >= 0; i-- {
			if m := updates[i].Message; m != nil && m.Chat.Type == "private" {
				return strconv.FormatInt(m.Chat.ID, 10), nil
			}
		}
		if time.Now().After(end) {
			return "", errors.New("no message found; click “Find my ID”, then send “hello” to your bot in the next 30 seconds")
		}
	}
}

// Only private chats: in a group, any member could tap "Allow".
var privateChatID = regexp.MustCompile(`^[1-9]\d*$`)

// telegramHTML escapes text and keeps it short enough for one message.
func telegramHTML(s string, limit int) string {
	return html.EscapeString(truncate(strings.TrimSpace(s), limit))
}

var (
	codeFence  = regexp.MustCompile("^\\s*(`{3,})\\s*([\\w+#-]*)[^`]*$")
	inlineCode = regexp.MustCompile("`([^`]+)`")
	boldText   = regexp.MustCompile(`\*\*(\S(?:.*?\S)?)\*\*`)
)

// markdownHTML is telegramHTML for text from Claude: code blocks, inline code and bold
// text get the Telegram format. It always closes its tags, because Telegram refuses a
// message with an open tag.
func markdownHTML(s string, limit int) string {
	var out []string
	var code []string // lines of the open code block
	fence, open := "", ""
	closeBlock := func() {
		out = append(out, open+html.EscapeString(strings.Join(code, "\n"))+"</code></pre>")
		fence, code = "", nil
	}
	for _, line := range strings.Split(truncate(strings.TrimSpace(s), limit), "\n") {
		m := codeFence.FindStringSubmatch(line)
		switch {
		case fence == "" && m != nil:
			fence, open = m[1], "<pre><code>"
			if m[2] != "" {
				open = `<pre><code class="language-` + m[2] + `">`
			}
		case fence == "":
			out = append(out, inlineHTML(line))
		case m != nil && m[2] == "" && len(m[1]) >= len(fence):
			closeBlock()
		default:
			code = append(code, line)
		}
	}
	if fence != "" { // the limit cut the block
		closeBlock()
	}
	return strings.Join(out, "\n")
}

// splitMarkdown cuts text at line ends into parts of about limit characters. A code block
// that continues in the next part gets its first line again.
func splitMarkdown(s string, limit int) []string {
	var parts, lines []string
	size, fence := 0, "" // fence is the first line of the open code block
	add := func(line string) {
		m := codeFence.FindStringSubmatch(line)
		closes := fence != "" && m != nil && m[2] == "" && len(m[1]) >= len(codeFence.FindStringSubmatch(fence)[1])
		n := len([]rune(line)) + 1
		if size+n > limit && len(lines) > 0 && !closes {
			parts = append(parts, strings.Join(lines, "\n"))
			lines, size = nil, 0
			if fence != "" {
				lines, size = []string{fence}, len(fence)+1
			}
		}
		lines, size = append(lines, line), size+n
		if closes {
			fence = ""
		} else if fence == "" && m != nil {
			fence = line
		}
	}
	for _, line := range strings.Split(strings.TrimSpace(s), "\n") {
		r := []rune(line)
		for ; len(r) > limit; r = r[limit:] {
			add(string(r[:limit]))
		}
		add(string(r))
	}
	return append(parts, strings.Join(lines, "\n"))
}

func inlineHTML(line string) string {
	// The code parts wait outside the text, so "**" in code does not become bold.
	const mark = "\x00"
	var parts []string
	line = inlineCode.ReplaceAllStringFunc(strings.ReplaceAll(line, mark, ""), func(c string) string {
		parts = append(parts, "<code>"+html.EscapeString(strings.Trim(c, "`"))+"</code>")
		return mark
	})
	line = boldText.ReplaceAllString(html.EscapeString(line), "<b>$1</b>")
	for _, p := range parts {
		line = strings.Replace(line, mark, p, 1)
	}
	return line
}

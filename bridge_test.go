package main

import (
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// fakeTelegram is a Bot API server for tests.
type fakeTelegram struct {
	calls   chan map[string]any // sendMessage and editMessageText
	updates chan string
	next    int
}

func startFakeTelegram(t *testing.T) (*fakeTelegram, string) {
	f := &fakeTelegram{calls: make(chan map[string]any, 20), updates: make(chan string, 20)}
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var params map[string]any
		_ = json.NewDecoder(r.Body).Decode(&params)
		result := "true"
		switch filepath.Base(r.URL.Path) {
		case "sendMessage", "editMessageText":
			params["method"] = filepath.Base(r.URL.Path)
			f.calls <- params
			result = `{"message_id":5}`
		case "getUpdates":
			select {
			case u := <-f.updates:
				result = "[" + u + "]"
			case <-time.After(50 * time.Millisecond):
				result = "[]"
			}
		}
		fmt.Fprintf(w, `{"ok":true,"result":%s}`, result)
	}))
	t.Cleanup(s.Close)
	return f, s.URL
}

func (f *fakeTelegram) message(t *testing.T) (text string, buttons map[string]string) {
	t.Helper()
	select {
	case p := <-f.calls:
		buttons = map[string]string{}
		if m, ok := p["reply_markup"].(map[string]any); ok {
			for _, row := range m["inline_keyboard"].([]any) {
				b := row.([]any)[0].(map[string]any)
				buttons[b["text"].(string)] = b["callback_data"].(string)
			}
		}
		return p["text"].(string), buttons
	case <-time.After(3 * time.Second):
		t.Fatal("no Telegram message")
		return "", nil
	}
}

func (f *fakeTelegram) silent(t *testing.T, wait time.Duration) {
	t.Helper()
	select {
	case p := <-f.calls:
		t.Fatalf("the request is still open, but got %v", p)
	case <-time.After(wait):
	}
}

func (f *fakeTelegram) tap(chat int, data string) {
	f.next++
	f.updates <- fmt.Sprintf(`{"update_id":%d,"callback_query":{"id":"c","data":%q,"message":{"message_id":5,"chat":{"id":%d}}}}`, f.next, data, chat)
}

func (f *fakeTelegram) reply(text string) {
	f.next++
	f.updates <- fmt.Sprintf(`{"update_id":%d,"message":{"message_id":9,"text":%q,"chat":{"id":42},"reply_to_message":{"message_id":5}}}`, f.next, text)
}

func startBridge(t *testing.T) (*fakeTelegram, string) {
	return startBridgeWith(t, func() string { return "waiting" }, 0, notMuted)
}

func notMuted() bool { return false }

func startBridgeWithStatus(t *testing.T, status func() string) (*fakeTelegram, string) {
	return startBridgeWith(t, status, 0, notMuted)
}

func startBridgeWith(t *testing.T, status func() string, delaySecs int, muted func() bool) (*fakeTelegram, string) {
	f, url := startFakeTelegram(t)
	set := TelegramSettings{Enabled: true, Waiting: true, Answer: true, ChatID: "42", DelaySecs: delaySecs}
	b := NewBridge(func() (Telegram, TelegramSettings) { return Telegram{url, "1:x"}, set },
		func(id string) (Session, bool) {
			return Session{ID: id, Title: "Fix <it>", Status: status()}, id == "s"
		}, muted)
	b.checkEvery = 50 * time.Millisecond
	dir, err := os.MkdirTemp("/tmp", "deck") // socket paths must be short
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	socket := filepath.Join(dir, "hook.sock")
	if err := b.Listen(socket); err != nil {
		t.Fatal(err)
	}
	return f, socket
}

func ask(t *testing.T, socket, request string) (net.Conn, func() string) {
	t.Helper()
	conn, err := net.Dial("unix", socket)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { conn.Close() })
	fmt.Fprintln(conn, request)
	return conn, func() string {
		_ = conn.SetReadDeadline(time.Now().Add(3 * time.Second))
		out, err := io.ReadAll(conn)
		if err != nil {
			t.Fatal(err)
		}
		return string(out)
	}
}

const permission = `{"session_id":"s","tool_name":"Bash","tool_input":{"command":"rm a && b"},"permission_suggestions":[{"type":"addRules","rules":[{"toolName":"Bash","ruleContent":"rm a"}],"behavior":"allow","destination":"localSettings"},{"type":"addRules","rules":[{"toolName":"X"}],"behavior":"deny","destination":"session"}]}`

func TestPermission(t *testing.T) {
	const allowed = `{"hookSpecificOutput":{"decision":{"behavior":"allow"},"hookEventName":"PermissionRequest"}}`
	const always = `{"hookSpecificOutput":{"decision":{"behavior":"allow","updatedPermissions":[{"type":"addRules","rules":[{"toolName":"Bash","ruleContent":"rm a"}],"behavior":"allow","destination":"localSettings"}]},"hookEventName":"PermissionRequest"}}`
	for label, want := range map[string]string{"✅ Allow once": allowed, "✅ Allow always: rm a": always, "✖️ Deny": `"behavior":"deny"`} {
		f, socket := startBridge(t)
		_, output := ask(t, socket, permission)
		text, buttons := f.message(t)
		if !strings.Contains(text, "Fix &lt;it&gt;") || !strings.Contains(text, "rm a &amp;&amp; b") || len(buttons) != 3 {
			t.Errorf("message: %s %v", text, buttons)
		}
		f.tap(666, buttons["✅ Allow once"]) // another chat
		f.tap(42, "old:0:allow")            // an old button
		f.tap(42, buttons[label])
		if got := output(); !strings.Contains(got, want) {
			t.Errorf("%s: got %s", label, got)
		}
		if text, buttons := f.message(t); len(buttons) != 0 || !strings.Contains(text, strings.Fields(label)[0]) {
			t.Errorf("final message: %s %v", text, buttons)
		}
	}
}

func TestPermissionReply(t *testing.T) {
	f, socket := startBridge(t)
	_, output := ask(t, socket, permission)
	f.message(t)
	f.reply("use trash")
	if got := output(); !strings.Contains(got, `"behavior":"deny"`) || !strings.Contains(got, "use trash") {
		t.Error(got)
	}
}

func TestQuestions(t *testing.T) {
	f, socket := startBridge(t)
	_, output := ask(t, socket, compact(`{"session_id":"s","tool_name":"AskUserQuestion","tool_input":{"questions":[
		{"question":"Drink?","header":"D","options":[{"label":"Tea","description":"hot"},{"label":"Coffee"}]},
		{"question":"Extras?","multiSelect":true,"options":[{"label":"Milk"},{"label":"Sugar"},{"label":"Ice"}]},
		{"question":"Name?","options":[{"label":"A"},{"label":"B"}]}]}}`))
	_, b := f.message(t)
	f.tap(42, b["Coffee"])
	_, b = f.message(t)
	f.tap(42, b["⬜️ Ice"])
	_, b = f.message(t)
	f.tap(42, b["⬜️ Milk"])
	_, b = f.message(t)
	f.tap(42, b["➡️ Send my choice"])
	f.message(t)
	f.reply("Zoe")
	got := output()
	if !strings.Contains(got, `"answers":{"Drink?":"Coffee","Extras?":"Milk, Ice","Name?":"Zoe"}`) || !strings.Contains(got, `"questions":[`) {
		t.Error(got)
	}
}

func compact(s string) string { return strings.Join(strings.Fields(s), "") }

func TestAnsweredInVSCode(t *testing.T) {
	f, socket := startBridge(t)
	conn, _ := ask(t, socket, permission)
	f.message(t)
	conn.Close()
	if text, buttons := f.message(t); !strings.Contains(text, "Answered on your Mac") || len(buttons) != 0 {
		t.Errorf("%s %v", text, buttons)
	}
}

// In Paseo, the hook process continues to wait after the user answers there.
func TestAnsweredInPaseo(t *testing.T) {
	var status atomic.Value
	status.Store("busy") // the hook can start before the status changes
	f, socket := startBridgeWithStatus(t, func() string { return status.Load().(string) })
	_, output := ask(t, socket, permission)
	f.message(t)
	status.Store("waiting")
	f.silent(t, 300*time.Millisecond)
	status.Store("busy")
	if text, buttons := f.message(t); !strings.Contains(text, "Answered on your Mac") || len(buttons) != 0 {
		t.Errorf("%s %v", text, buttons)
	}
	if got := output(); got != "" {
		t.Errorf("the hook must give no decision, got %s", got)
	}
}

// The user can answer before the app sees that the chat waits.
func TestAnsweredAtOnce(t *testing.T) {
	busy := func() string { return "busy" }
	f, socket := startBridgeWithStatus(t, busy)
	_, output := ask(t, socket, permission)
	f.message(t)
	if text, buttons := f.message(t); !strings.Contains(text, "Answered on your Mac") || len(buttons) != 0 {
		t.Errorf("%s %v", text, buttons)
	}
	if got := output(); got != "" {
		t.Errorf("the hook must give no decision, got %s", got)
	}

	// We do not know if the chat waits when one of its agents asks.
	f, socket = startBridgeWithStatus(t, busy)
	ask(t, socket, strings.Replace(permission, `{`, `{"agent_type":"Explore",`, 1))
	f.message(t)
	f.silent(t, 500*time.Millisecond)
}

func TestFullReply(t *testing.T) {
	f, url := startFakeTelegram(t)
	set := TelegramSettings{Enabled: true, Done: true, ChatID: "42"}
	b := NewBridge(func() (Telegram, TelegramSettings) { return Telegram{url, "1:x"}, set }, nil, notMuted)

	b.SendDone("short", "")
	if text, buttons := f.message(t); text != "short" || len(buttons) != 0 {
		t.Errorf("without a reply: %q %v", text, buttons)
	}

	// next checks that the done message itself changes, and returns its buttons.
	next := func(want string) map[string]string {
		t.Helper()
		select {
		case p := <-f.calls:
			if p["method"] != "editMessageText" || p["message_id"] != 5.0 || p["text"] != want {
				t.Errorf("want an edit of message 5, got %v %v with %d characters", p["method"], p["message_id"], len(p["text"].(string)))
			}
			f.calls <- p
		case <-time.After(3 * time.Second):
			t.Fatal("no Telegram message")
		}
		_, buttons := f.message(t)
		return buttons
	}
	silent := func() {
		t.Helper()
		select {
		case p := <-f.calls:
			t.Errorf("one message too many: %v", p)
		case <-time.After(300 * time.Millisecond):
		}
	}

	first, second := strings.Repeat("a", 3000), strings.Repeat("b", 3000)
	b.SendDone("short", first+"\n"+second)
	f.message(t)
	f.tap(42, "full")
	buttons := next("short\n\n" + first)
	f.tap(42, buttons["➡️ Page 2 of 2"])
	buttons = next("short\n\n" + second)
	f.tap(42, buttons["⬅️ Page 1 of 2"])
	if buttons = next("short\n\n" + first); len(buttons) != 1 {
		t.Errorf("first page: %v", buttons)
	}
	silent()

	b.SendDone("short", "the **reply**")
	if text, buttons := f.message(t); text != "short" || len(buttons) != 1 {
		t.Errorf("done message: %q %v", text, buttons)
	}
	f.tap(666, "full") // another chat
	f.tap(42, "full")
	f.tap(42, "full") // a second tap
	if buttons := next("short\n\nthe <b>reply</b>"); len(buttons) != 0 {
		t.Errorf("one page needs no buttons: %v", buttons)
	}
	silent()
}

func TestOtherSessionsGetNoDecision(t *testing.T) {
	_, socket := startBridge(t)
	_, output := ask(t, socket, strings.Replace(permission, `"s"`, `"terminal"`, 1))
	if got := output(); got != "" {
		t.Error(got)
	}
}

// Muted: no message, and the hook ends without a decision, so the dialog on the Mac stays.
func TestBridgeMuted(t *testing.T) {
	waiting := func() string { return "waiting" }
	f, socket := startBridgeWith(t, waiting, 0, func() bool { return true })
	_, answer := ask(t, socket, permission)
	if out := answer(); out != "" {
		t.Errorf("got %s", out)
	}
	f.silent(t, 100*time.Millisecond)

	var muted atomic.Bool
	f, socket = startBridgeWith(t, waiting, 1, muted.Load)
	_, answer = ask(t, socket, permission)
	time.Sleep(200 * time.Millisecond)
	muted.Store(true) // during the delay
	if out := answer(); out != "" {
		t.Errorf("muted during the delay: got %s", out)
	}
	f.silent(t, 100*time.Millisecond)
}

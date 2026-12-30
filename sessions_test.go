package main

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func write(t *testing.T, path, text string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

func userLine(cwd, entrypoint string) string {
	return fmt.Sprintf(`{"type":"user","cwd":%q,"entrypoint":%q,"timestamp":"2026-12-30T10:00:00.000Z"}`+"\n", cwd, entrypoint)
}

func byID(t *testing.T, s *Store) map[string]Session {
	t.Helper()
	list, err := s.List()
	if err != nil {
		t.Fatal(err)
	}
	m := map[string]Session{}
	for _, x := range list {
		m[x.ID] = x
	}
	return m
}

func TestList(t *testing.T) {
	dir, folder := t.TempDir(), t.TempDir()
	me := os.Getpid()
	live := func(file string, pid int, id, entrypoint, extra string) {
		write(t, filepath.Join(dir, "sessions", file+".json"), fmt.Sprintf(
			`{"pid":%d,"sessionId":%q,"cwd":%q,"entrypoint":%q%s}`, pid, id, folder, entrypoint, extra))
	}
	chat := func(id, text string) string {
		path := filepath.Join(dir, "projects", "p", id+".jsonl")
		write(t, path, text)
		return path
	}

	live("1", me, "waiting", vscodeEntrypoint, `,"status":"waiting","waitingFor":"input needed","name":"My name","nameSource":"user"`)
	chat("waiting", userLine(folder, vscodeEntrypoint)+`{"type":"ai-title","aiTitle":"AI"}`+"\n")
	live("2", me, "derived", vscodeEntrypoint, `,"status":"busy","name":"folder-e2","nameSource":"derived"`)
	chat("derived", userLine(folder, vscodeEntrypoint)+`{"type":"ai-title","aiTitle":"AI"}`+"\n")
	live("3", me, "terminal", "cli", `,"status":"idle"`)
	chat("terminal", userLine(folder, vscodeEntrypoint))
	live("4", me, "empty", vscodeEntrypoint, `,"status":"idle"`)
	live("5", 0, "dead", vscodeEntrypoint, `,"status":"busy"`)
	chat("dead", userLine(folder, vscodeEntrypoint)+`{"type":"ai-title","aiTitle":"AI"}`+"\n"+`{"type":"custom-title","customTitle":"Custom"}`+"\n")
	chat("no-title", userLine(folder, vscodeEntrypoint))
	chat("closed-cli", userLine(folder, "cli"))
	chat("no-folder", userLine(filepath.Join(folder, "missing"), vscodeEntrypoint))
	old := chat("old", userLine(folder, vscodeEntrypoint))
	past := time.Now().Add(-8 * 24 * time.Hour)
	if err := os.Chtimes(old, past, past); err != nil {
		t.Fatal(err)
	}

	got := byID(t, NewStore(dir, filepath.Join(dir, "no-paseo")))
	want := map[string][3]string{ // status, title, detail
		"waiting": {"waiting", "My name", "input needed"},
		"derived": {"busy", "AI", ""},
		"dead":    {"closed", "Custom", ""},
	}
	if len(got) != len(want) {
		t.Errorf("got %d sessions, want %d: %v", len(got), len(want), got)
	}
	for id, w := range want {
		g := got[id]
		if [3]string{g.Status, g.Title, g.Detail} != w || g.Folder != folder {
			t.Errorf("%s: got %+v, want %v", id, g, w)
		}
	}
}

func TestListReadsNewLines(t *testing.T) {
	dir, folder := t.TempDir(), t.TempDir()
	path := filepath.Join(dir, "projects", "p", "a.jsonl")
	store := NewStore(dir, filepath.Join(dir, "no-paseo"))
	first := userLine(folder, vscodeEntrypoint) + `{"type":"ai-title","aiTitle":"One"}` + "\n"
	line := `{"type":"ai-title","aiTitle":"Two"}` + "\n"

	for _, step := range []struct{ text, want string }{
		{first, "One"},
		{first + line[:20], "One"}, // half a line: not complete yet
		{first + line, "Two"},
		{`{"type":"ai-title","aiTitle":"3"}` + "\n" + userLine(folder, vscodeEntrypoint), "3"}, // the file got shorter: read it again
	} {
		write(t, path, step.text)
		if got := byID(t, store)["a"].Title; got != step.want {
			t.Errorf("title = %q, want %q", got, step.want)
		}
	}
}

func TestBackgroundAgentKeepsChatBusy(t *testing.T) {
	dir, folder := t.TempDir(), t.TempDir()
	write(t, filepath.Join(dir, "sessions", "1.json"), fmt.Sprintf(
		`{"pid":%d,"sessionId":"a","cwd":%q,"entrypoint":%q,"status":"idle"}`, os.Getpid(), folder, vscodeEntrypoint))
	path := filepath.Join(dir, "projects", "p", "a.jsonl")
	text := userLine(folder, vscodeEntrypoint) +
		`{"type":"user","toolUseResult":{"status":"async_launched","agentId":"x1","description":"Read docs"},"message":{"content":[]}}` + "\n"
	write(t, path, text)
	write(t, filepath.Join(dir, "projects", "p", "a", "subagents", "agent-x1.jsonl"), "")
	store := NewStore(dir, filepath.Join(dir, "no-paseo"))
	if got := byID(t, store)["a"]; got.Status != "busy" {
		t.Errorf("with a running agent: %+v", got)
	}
	write(t, path, text+`{"type":"queue-operation","operation":"enqueue","content":"<task-notification>\n<task-id>x1</task-id>"}`+"\n")
	if got := byID(t, store)["a"]; got.Status != "idle" {
		t.Errorf("after the agent finished: %+v", got)
	}
}

func TestDetails(t *testing.T) {
	dir, folder := t.TempDir(), t.TempDir()
	write(t, filepath.Join(dir, "sessions", "1.json"), fmt.Sprintf(
		`{"pid":%d,"sessionId":"a","cwd":%q,"entrypoint":%q,"status":"waiting"}`, os.Getpid(), folder, vscodeEntrypoint))
	human := `{"type":"user","origin":{"kind":"human"},"cwd":"` + folder + `","message":{"content":%q}}` + "\n"
	write(t, filepath.Join(dir, "projects", "p", "a.jsonl"),
		fmt.Sprintf(human, "First")+
			`{"type":"assistant","gitBranch":"main","message":{"model":"claude-x","content":[{"type":"text","text":"Hello"},{"type":"tool_use","id":"t1","name":"Bash","input":{}},{"type":"tool_use","id":"t2","name":"AskUserQuestion","input":{"questions":[]}}],"usage":{"input_tokens":1,"cache_read_input_tokens":20,"cache_creation_input_tokens":300}}}`+"\n"+
			`{"type":"user","message":{"content":[{"type":"tool_result","tool_use_id":"t1","content":"ok"}]}}`+"\n"+
			`{"type":"pr-link","prNumber":7,"prUrl":"https://x/7","prRepository":"o/r"}`+"\n"+
			fmt.Sprintf(human, "Second"))
	d, err := NewStore(dir, filepath.Join(dir, "no-paseo")).Details("a")
	if err != nil {
		t.Fatal(err)
	}
	if d.FirstPrompt != "First" || d.LastPrompt != "Second" || d.LastReply != "Hello" || d.Prompts != 2 || d.ToolCalls != 2 ||
		d.Model != "claude-x" || d.Branch != "main" || d.ContextTokens != 321 || len(d.PullRequests) != 1 {
		t.Errorf("%+v", d)
	}
	if len(d.Pending) != 1 || d.Pending[0].Name != "AskUserQuestion" {
		t.Errorf("pending: %+v", d.Pending)
	}
}

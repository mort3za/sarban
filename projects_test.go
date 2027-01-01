package main

import (
	"bytes"
	"fmt"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func TestPaseoChats(t *testing.T) {
	dir, folder := t.TempDir(), t.TempDir()
	paseo := filepath.Join(dir, "paseo")
	write(t, filepath.Join(paseo, "server-id"), "srv_1\n")
	sql := `CREATE TABLE agents (id, workspace_id, internal, background, archived_at, record_json);
CREATE TABLE workspaces (workspace_id, record_json);
CREATE TABLE agent_provider_sessions (agent_id, provider, session_id, is_current);
INSERT INTO workspaces VALUES ('w', '{"title":"My space"}');`
	add := func(id string, archived string, labels string) {
		sql += fmt.Sprintf(`INSERT INTO agents VALUES ('agent-%s','w',0,0,%s,'{"labels":%s}'); INSERT INTO agent_provider_sessions VALUES ('agent-%s','claude','%s',1);`, id, archived, labels, id, id)
	}
	add("live", "NULL", "{}")
	add("helper", "NULL", `{"paseo.parent-agent-id":"x"}`)
	add("closed", "NULL", "{}")
	add("archived", "'2026-01-01'", "{}")
	if out, err := exec.Command("/usr/bin/sqlite3", filepath.Join(paseo, "paseo.db"), sql).CombinedOutput(); err != nil {
		t.Fatal(err, string(out))
	}
	for i, id := range []string{"live", "helper", "terminal"} {
		write(t, filepath.Join(dir, "sessions", fmt.Sprint(i, ".json")), fmt.Sprintf(
			`{"pid":%d,"sessionId":%q,"cwd":%q,"entrypoint":"sdk-cli","status":"busy"}`, os.Getpid(), id, folder))
	}
	for _, id := range []string{"live", "helper", "terminal", "closed", "archived", "script"} {
		write(t, filepath.Join(dir, "projects", "p", id+".jsonl"), userLine(folder, "sdk-cli")+`{"type":"ai-title","aiTitle":"T"}`+"\n")
	}
	store := NewStore(dir, paseo)
	got := byID(t, store)
	if len(got) != 3 || got["live"].Status != "busy" || got["live"].Source != "paseo" || got["live"].Helper || !got["helper"].Helper || got["closed"].Status != "closed" {
		t.Errorf("%+v", got)
	}
	if d, err := store.Details("live"); err != nil || d.Workspace != "My space" {
		t.Error(d.Workspace, err)
	}
	if link, err := store.PaseoURL("live"); err != nil || link != "paseo://h/srv_1/agent/agent-live" {
		t.Error(link, err)
	}
}

func TestProjectDir(t *testing.T) {
	dir := t.TempDir()
	write(t, filepath.Join(dir, "main", ".git", "HEAD"), "")
	write(t, filepath.Join(dir, "tree", ".git"), "gitdir: "+dir+"/main/.git/worktrees/tree\n")
	write(t, filepath.Join(dir, "module", ".git"), "gitdir: ../main/.git/modules/module\n")
	for folder, want := range map[string]string{"main": "main", "tree": "main", "module": "module", "none": "none"} {
		if got := projectDir(filepath.Join(dir, folder)); got != filepath.Join(dir, want) {
			t.Errorf("%s: %s", folder, got)
		}
	}
}

func TestProjectsHaveDifferentSounds(t *testing.T) {
	path := filepath.Join(t.TempDir(), "projects.json")
	sessions := []Session{}
	for i := range 38 {
		sessions = append(sessions, Session{ProjectDir: fmt.Sprint("/", i), Project: fmt.Sprint(i)})
	}
	p := loadProjects(path, soundNames())
	first := p.List(sessions[:3])
	if err := p.SetSound("/1", "Glass"); err != nil {
		t.Fatal(err)
	}
	if err := p.NewImage("/1"); err != nil {
		t.Fatal(err)
	}
	busy := loadProjects(filepath.Join(t.TempDir(), "x.json"), soundNames()).List([]Session{{ProjectDir: "/a"}, {ProjectDir: "/b"}, {ProjectDir: "/b"}})
	if busy[0].Sound == "Ping" || busy[1].Sound != "Ping" {
		t.Errorf("the project with the most chats must get Ping: %+v", busy)
	}
	seen := map[string]string{}
	for _, x := range loadProjects(path, soundNames()).List(sessions) { // after a restart
		if seen[x.Sound] != "" {
			t.Errorf("%s and %s have the sound %s", x.Dir, seen[x.Sound], x.Sound)
		}
		seen[x.Sound] = x.Dir
		if x.Dir == "/1" && (x.Sound != "Glass" || x.Image != 1) || x.Dir == "/0" && x.Sound != first[0].Sound {
			t.Errorf("changed after restart: %+v", x)
		}
	}
	if p.SetSound("/1", "../x") == nil || p.NewImage("/unknown") == nil {
		t.Error("bad input accepted")
	}
}

func TestAddedProject(t *testing.T) {
	path := filepath.Join(t.TempDir(), "projects.json")
	chats := []Session{{ProjectDir: "/chat", Project: "chat"}}
	p := loadProjects(path, soundNames())
	p.List(chats)
	for _, dir := range []string{"/x/new", "/chat"} {
		if err := p.Add(dir); err != nil {
			t.Fatal(err)
		}
	}
	list := loadProjects(path, soundNames()).List(chats) // after a restart
	if len(list) != 2 || list[1].Dir != "/x/new" || list[1].Name != "new" || !list[1].Added || list[1].Sound == "" || list[1].Sound == list[0].Sound {
		t.Errorf("added: %+v", list)
	}
	for _, dir := range []string{"/x/new", "/chat"} {
		if err := p.Remove(dir); err != nil {
			t.Fatal(err)
		}
	}
	if list := loadProjects(path, soundNames()).List(chats); len(list) != 1 || list[0].Dir != "/chat" || list[0].Added {
		t.Errorf("removed: %+v", list)
	}
}

func TestOneSoundForAllProjects(t *testing.T) {
	dir := t.TempDir()
	settings, err := loadSettings(filepath.Join(dir, "settings.json"))
	if err != nil {
		t.Fatal(err)
	}
	a := &App{settings: settings, projects: loadProjects(filepath.Join(dir, "projects.json"), soundNames())}
	a.projects.List([]Session{{ProjectDir: "/a"}, {ProjectDir: "/b"}})
	own := a.soundOf("/b")
	for sound, want := range map[string]string{"": own, "Glass": "Glass", "removed by macOS": own} {
		set := settings.Get()
		set.Sound = sound
		if err := settings.Set(set); err != nil {
			t.Fatal(err)
		}
		if got := a.soundOf("/b"); got != want {
			t.Errorf("%q: got %s, want %s", sound, got, want)
		}
	}
}

func TestTunes(t *testing.T) {
	dir := t.TempDir()
	files := map[string]string{}
	for _, name := range soundNames() {
		path, err := soundFile(dir, name)
		if err != nil {
			t.Fatal(err)
		}
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if files[string(data)] != "" {
			t.Errorf("%s is the same as %s", name, files[string(data)])
		}
		files[string(data)] = name
		if filepath.Ext(path) == ".wav" && (!bytes.HasPrefix(data, []byte("RIFF")) || len(data) < sampleRate) {
			t.Errorf("%s: bad file, %d bytes", name, len(data))
		}
	}
	if len(files) < 38 {
		t.Errorf("only %d sounds", len(files))
	}
	for _, in := range instruments {
		for _, m := range melodies {
			samples := tune(in, m)
			if last := math.Abs(samples[len(samples)-1]); last > 0.02 {
				t.Errorf("%s %s ends with a click: %f", in.name, m.name, last)
			}
		}
	}
}

func TestNewestChat(t *testing.T) {
	sessions := []Session{ // newest first
		{ID: "1", ProjectDir: "/a"}, {ID: "2", ProjectDir: "/b"}, {ID: "3", ProjectDir: "/a"},
	}
	for dir, want := range map[string]string{"/a": "1", "/b": "2", "/c": ""} {
		if got, ok := newestChat(sessions, dir); got.ID != want || ok != (want != "") {
			t.Errorf("%s: %q %v", dir, got.ID, ok)
		}
	}
}

func TestProtectedFolders(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	for folder, want := range map[string]bool{"Documents/a": true, "Desktop": true, "Documents2/a": false, "www/Documents": false} {
		if got := isProtected(filepath.Join(home, folder)); got != want {
			t.Errorf("%s: %v", folder, got)
		}
	}
}

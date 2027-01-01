package main

import (
	"bytes"
	"encoding/json"
	"net"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/tidwall/gjson"
)

func TestChangeSettings(t *testing.T) {
	projects := []string{"/a", "/b"}
	got, err := changeSettings(defaultSettings(), []string{
		"theme=dark", "columns=waiting,busy,busy", "projects=/b", "soundVolume=40", "soundDone=false",
		"sound=Bell rise", "telegram.enabled=true", "telegram.delaySecs=60", "telegram.chatId=42",
	}, projects)
	if err != nil {
		t.Fatal(err)
	}
	want := defaultSettings()
	want.Theme, want.Columns, want.Projects, want.SoundVolume = "dark", []string{"waiting", "busy"}, []string{"/b"}, 40
	want.SoundDone, want.Sound, want.Telegram.Enabled, want.Telegram.DelaySecs = false, "Bell rise", true, 60
	want.Telegram.ChatID = "42"
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v\nwant %+v", got, want)
	}

	got, err = changeSettings(got, []string{"projects=", "sound="}, projects)
	if err != nil || got.Projects == nil || len(got.Projects) != 0 || got.Sound != "" {
		t.Errorf("empty values: %+v, %v", got, err)
	}

	for _, bad := range []string{
		"theme", "theme=pink", "theme=", "nothing=1", "columns.0=idle", "columns=idle,x", "columns=", "sources=", "projects=/c", "sound=Nothing",
		"soundVolume=0", "soundVolume=101", "soundVolume=+50", "soundVolume=050", "soundVolume=", "soundDone=yes", "soundDone=null",
		"telegram.delaySecs=7", "telegram={}",
	} {
		if s, err := changeSettings(defaultSettings(), []string{"sort=title", bad}, projects); err == nil {
			t.Errorf("%s: no error", bad)
		} else if !reflect.DeepEqual(s, defaultSettings()) {
			t.Errorf("%s: the settings changed", bad)
		}
	}
}

// A new setting must also be in the command line.
func TestSettingKeysAreComplete(t *testing.T) {
	data, _ := json.Marshal(defaultSettings())
	var walk func(prefix string, v gjson.Result)
	walk = func(prefix string, v gjson.Result) {
		v.ForEach(func(k, v gjson.Result) bool {
			if v.IsObject() {
				walk(prefix+k.String()+".", v)
			} else if _, err := findSetting(prefix + k.String()); err != nil {
				t.Error(err)
			}
			return true
		})
	}
	walk("", gjson.ParseBytes(data))
}

func TestMutedAppIsSilent(t *testing.T) {
	a := newApp(t.TempDir(), t.TempDir())
	if _, err := a.command([]string{"set", "muted=true", "sound=Bell rise", "soundWaiting=true"}); err != nil {
		t.Fatal(err)
	}
	for _, kind := range []string{"done", "waiting"} {
		a.signal(Event{Kind: kind, Worked: time.Hour})
	}
	// The app makes the file of a tune each time it plays it.
	if _, err := os.Stat(filepath.Join(a.dataDir, "sounds")); !os.IsNotExist(err) {
		t.Error("the app played a sound")
	}
	if err := a.toggleMuted(); err != nil { // from the menu bar
		t.Fatal(err)
	}
	if s := a.settings.Get(); s.Muted || !s.SoundDone || !s.NotifyDone {
		t.Errorf("wrong settings: %+v", s)
	}
}

func TestMenuStateBeforeTheFirstList(t *testing.T) {
	data, err := menuState(Settings{MenuBar: true, Muted: true}, nil)
	if want := `{"chats":[],"menuBar":true,"muted":true}`; err != nil || string(data) != want {
		t.Errorf("got %s, %v; want %s", data, err, want)
	}
}

func TestCLI(t *testing.T) {
	// A socket path has a short limit, so t.TempDir is too long.
	home, err := os.MkdirTemp("/tmp", "sarban")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(home)
	project := filepath.Join(home, "project")
	a := newApp(home, filepath.Join(home, "data"))
	a.sessions = []Session{{ID: "1", Project: "project", ProjectDir: project}}

	socket := cliSocketPath(a.dataDir)
	stdin := ""
	run := func(args ...string) (string, int) {
		var out bytes.Buffer
		code := runCLI(socket, args, strings.NewReader(stdin), &out, &out)
		return strings.TrimSpace(out.String()), code
	}
	if out, code := run("get"); code != 1 || !strings.Contains(out, "not open") {
		t.Errorf("closed app: %d %s", code, out)
	}
	// Without the window there is nobody to tell about "set", so that goes to a.command.
	if err := listen(socket, func(c net.Conn) { a.handleCLI(c) }); err != nil {
		t.Fatal(err)
	}
	if _, err := a.command([]string{"set", "theme=dark", "projects=" + project}); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		args string
		code int
		want string
	}{
		{"get theme", 0, "dark"},
		{"get columns", 0, `["waiting","busy","idle"]`},
		{"get", 0, `"theme": "dark"`},
		{"get token", 1, "unknown setting"},
		{"set theme=pink", 1, "use system, light, dark"},
		{"projects", 0, project},
		{"sounds", 0, "Bell rise"},
		{"sound " + project + " Glass", 0, "Saved."},
		{"sound " + project + " Nothing", 1, "does not exist"},
		{"sound /other Glass", 1, "does not exist"},
		{"remove-project " + project, 1, "because of its chats"},
		{"add-project " + project, 1, "does not exist"},
		{"add-project " + home, 0, "Added " + home},
		{"projects", 0, `"dir": "` + home + `"`},
		{"remove-project " + home, 0, "Removed."},
		{"image " + project, 1, "sarban help"},
		{"set telegram.chatId=-5", 1, "private chat"},
		{"telegram", 1, "sarban help"},
		{"telegram dance", 1, "sarban help"},
		{"telegram token", 1, "no token"},
		{"telegram token 123:abc", 1, "not a bot token"},
		{"telegram find-chat", 1, "bot token first"},
		{"telegram test", 1, "bot token first"},
		{"dance", 1, "sarban help"},
		{"help", 0, "telegram.delaySecs"},
	} {
		if out, code := run(strings.Split(c.args, " ")...); code != c.code || !strings.Contains(out, c.want) {
			t.Errorf("%s: %d %s", c.args, code, out)
		}
	}
	stdin = "wrong\n"
	if out, code := run("telegram", "token"); code != 1 || !strings.Contains(out, "not a bot token") {
		t.Errorf("token from stdin: %d %s", code, out)
	}
	if out, err := a.command([]string{"telegram", "status"}); err != nil || !strings.Contains(out, `"hasToken": false`) {
		t.Errorf("status: %s %v", out, err)
	}
	if s := a.projects.Sound(project); s != "Glass" {
		t.Errorf("sound: %s", s)
	}
	saved, err := loadSettings(filepath.Join(a.dataDir, "settings.json"))
	if err != nil || saved.Get().Theme != "dark" {
		t.Errorf("file: %+v, %v", saved.Get(), err)
	}
}

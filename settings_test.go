package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestOpenAtLogin(t *testing.T) {
	home := t.TempDir()
	path := filepath.Join(home, "Library", "LaunchAgents", "com.mort3za.sarban.plist")
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	if err := writeFile(path, []byte("<string>/old/place/sarban</string>"), 0o644); err != nil {
		t.Fatal(err)
	}
	set := func(on bool) {
		t.Helper()
		if err := setOpenAtLogin(home, on); err != nil {
			t.Fatal(err)
		}
	}

	set(true)
	data, _ := os.ReadFile(path)
	if s := string(data); !strings.Contains(s, "<string>"+exe+"</string>") || strings.Contains(s, "/old/place") {
		t.Errorf("wrong place: %s", s)
	}
	before, _ := os.Stat(path)
	set(true)
	if after, _ := os.Stat(path); !os.SameFile(before, after) {
		t.Error("the file was written again without a change")
	}
	set(false)
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Error("the file is still there")
	}
}

func TestLightMode(t *testing.T) {
	busy, waiting, idle := Session{Status: "busy"}, Session{Status: "waiting"}, Session{Status: "idle"}
	for _, c := range []struct {
		light string
		muted bool
		chats []Session
		want  string
	}{
		{"off", false, []Session{busy, waiting}, ""},
		{"all", false, nil, "normal"},
		{"all", false, []Session{idle}, "normal"},
		{"all", false, []Session{idle, busy}, "busy"},
		{"all", false, []Session{busy, waiting}, "waiting"},
		{"all", true, []Session{busy, waiting}, "normal"},
		{"waiting", false, []Session{busy}, "normal"},
		{"waiting", false, []Session{busy, waiting}, "waiting"},
	} {
		if got := lightMode(Settings{CapsLight: c.light, Muted: c.muted}, c.chats); got != c.want {
			t.Errorf("%+v: got %q", c, got)
		}
	}
	if s := defaultSettings(); s.CapsLight != "off" {
		t.Errorf("the light is on at first: %q", s.CapsLight)
	}
}

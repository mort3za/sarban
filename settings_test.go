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

package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSetHook(t *testing.T) {
	const other = `{
  "zeta": 1,
  "hooks": {
    "Stop": [{"hooks": [{"type": "command", "command": "a && b <c>"}]}],
    "PermissionRequest": [
      {"matcher": "*", "hooks": [{"type": "command", "command": "other"}]}
    ]
  },
  "alpha": [1,   2]
}
`
	for name, before := range map[string]string{
		"other hooks": other, "no hooks": "{\n  \"model\": \"opus\"\n}\n", "empty": "{}",
	} {
		dir := t.TempDir()
		path := filepath.Join(dir, "settings.json")
		write(t, path, before)
		set := func(exe string, on bool) string {
			t.Helper()
			if err := setHook(path, filepath.Join(dir, "backup"), exe, on); err != nil {
				t.Fatal(err)
			}
			data, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			return string(data)
		}

		set("/Old Place/claude-deck", true)
		on := set("/Apps/Claude Deck.app/claude-deck", true)
		if strings.Count(on, "exec") != 1 || strings.Contains(on, "Old Place") || !strings.Contains(on, "/Apps/Claude Deck.app/claude-deck") {
			t.Errorf("%s: hook not updated in place:\n%s", name, on)
		}
		if name == "other hooks" && (!strings.Contains(on, `"command": "a && b <c>"`) || !strings.Contains(on, `"command": "other"`) || !strings.Contains(on, `[1,   2]`)) {
			t.Errorf("other settings changed:\n%s", on)
		}
		off := set("", false)
		if strings.Contains(off, "claude-deck") {
			t.Errorf("%s: hook not removed:\n%s", name, off)
		}
		if strings.Join(strings.Fields(off), "") != strings.Join(strings.Fields(before), "") && name == "other hooks" {
			t.Errorf("not the same as before:\n%s", off)
		}
		if backup, _ := os.ReadFile(filepath.Join(dir, "backup", "claude-settings-backup.json")); string(backup) != before {
			t.Errorf("%s: wrong backup", name)
		}
	}

	path := filepath.Join(t.TempDir(), "settings.json")
	write(t, path, "{broken")
	if err := setHook(path, t.TempDir(), "/x/claude-deck", true); err == nil {
		t.Error("a broken settings file must not be changed")
	}
}

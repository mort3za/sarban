package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/tidwall/gjson"
	"github.com/tidwall/sjson"
)

// Claude Code runs "claude-deck hook" when it asks the user for something. The
// hook gives the request to the app and waits. If the user answers in VS Code
// first, Claude Code stops the hook. No output means "no decision".

const (
	hookEvent       = "PermissionRequest"
	hookTimeoutSecs = 6 * 60 * 60
	hookMarker      = "claude-deck\" hook"
)

func runHook(socket string) {
	input, err := io.ReadAll(os.Stdin)
	if err != nil {
		return
	}
	var line bytes.Buffer
	if json.Compact(&line, input) != nil {
		return
	}
	line.WriteByte('\n')
	conn, err := net.DialTimeout("unix", socket, time.Second)
	if err != nil {
		return // the app is not running
	}
	defer conn.Close()
	if _, err := conn.Write(line.Bytes()); err != nil {
		return
	}
	_, _ = io.Copy(os.Stdout, conn)
}

func hookCommand(exe string) string {
	quoted := `"` + strings.NewReplacer(`\`, `\\`, `"`, `\"`, `$`, `\$`, "`", "\\`").Replace(exe) + `"`
	return fmt.Sprintf(`[ -x %s ] && exec %s hook; exit 0`, quoted, quoted)
}

// setHook adds, updates or removes our hook in Claude's settings.json. All other
// text in the file stays the same. The first change makes a copy in backupDir.
func setHook(settingsPath, backupDir, exe string, on bool) error {
	path := settingsPath
	if real, err := filepath.EvalSymlinks(path); err == nil {
		path = real
	}
	before, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		if !on {
			return nil
		}
		before = []byte("{}\n")
	} else if err != nil {
		return err
	}
	if !json.Valid(before) {
		return fmt.Errorf("%s is not valid JSON; fix it first", path)
	}

	data := before
	key := "hooks." + hookEvent
	groups := gjson.GetBytes(data, key).Array()
	found := -1
	for i, g := range groups {
		if strings.Contains(g.Get("hooks.0.command").String(), hookMarker) {
			found = i
		}
	}
	switch {
	case on:
		group := map[string]any{"matcher": "*", "hooks": []any{map[string]any{
			"type": "command", "command": hookCommand(exe), "timeout": hookTimeoutSecs,
		}}}
		at := key + ".-1"
		if found >= 0 {
			if groups[found].Get("hooks.0.command").String() == hookCommand(exe) {
				return nil
			}
			at = fmt.Sprintf("%s.%d", key, found)
		}
		data, err = sjson.SetBytes(data, at, group)
	case found >= 0 && len(groups) == 1:
		data, err = sjson.DeleteBytes(data, key)
	case found >= 0:
		data, err = sjson.DeleteBytes(data, fmt.Sprintf("%s.%d", key, found))
	default:
		return nil
	}
	if err != nil {
		return err
	}
	if !json.Valid(data) {
		return errors.New("could not edit Claude's settings.json safely; nothing was changed")
	}
	backup := filepath.Join(backupDir, "claude-settings-backup.json")
	if _, err := os.Stat(backup); errors.Is(err, os.ErrNotExist) {
		if err := writeFile(backup, before, 0o600); err != nil {
			return err
		}
	}
	mode := os.FileMode(0o600)
	if info, err := os.Stat(path); err == nil {
		mode = info.Mode().Perm()
	}
	return writeFile(path, data, mode)
}

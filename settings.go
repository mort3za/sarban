package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
)

// Settings are the user's preferences. The window edits them and saves the full set.
type Settings struct {
	Theme     string   `json:"theme"`     // system, light or dark
	CardStyle string   `json:"cardStyle"` // plain, color or image
	Sort      string   `json:"sort"`      // newest, oldest, title or project
	Columns   []string `json:"columns"`   // statuses that the board shows
	Projects  []string `json:"projects"`  // folders to show; empty means all
	Sources   []string `json:"sources"`   // apps to show: vscode, paseo

	Muted bool `json:"muted"` // no sounds, notifications and Telegram messages; the other switches stay

	SoundDone     bool `json:"soundDone"`
	SoundWaiting  bool `json:"soundWaiting"`
	SoundVolume   int  `json:"soundVolume"` // percent
	NotifyDone    bool `json:"notifyDone"`
	NotifyWaiting bool `json:"notifyWaiting"`
	MinWorkSecs   int  `json:"minWorkSecs"` // shorter work ends without a signal

	CapsLight string `json:"capsLight"` // the Caps Lock light blinks: off, waiting or all (waiting and busy)

	Sound string `json:"sound"` // one sound for all projects; empty means each has its own

	MenuBar     bool `json:"menuBar"`
	OpenAtLogin bool `json:"openAtLogin"`
	AutoUpdate  bool `json:"autoUpdate"` // look for updates; the user installs them

	Telegram TelegramSettings `json:"telegram"`
}

type TelegramSettings struct {
	Enabled   bool   `json:"enabled"`
	ChatID    string `json:"chatId"`
	Done      bool   `json:"done"`
	Waiting   bool   `json:"waiting"`
	Answer    bool   `json:"answer"`    // answer Claude with buttons; needs the hook
	DelaySecs int    `json:"delaySecs"` // time to answer on the Mac first
}

func defaultSettings() Settings {
	return Settings{
		Theme: "system", CardStyle: "image", Sort: "newest",
		Columns: []string{"waiting", "busy", "idle"}, Projects: []string{}, Sources: []string{"vscode", "paseo"},
		SoundDone: true, SoundVolume: 60,
		NotifyDone: true, NotifyWaiting: true, MinWorkSecs: 60,
		CapsLight: "off", MenuBar: true, AutoUpdate: true,
		Telegram: TelegramSettings{Done: true, Waiting: true, Answer: true, DelaySecs: 15},
	}
}

type SettingsFile struct {
	path string
	mu   sync.Mutex
	now  Settings
}

func loadSettings(path string) (*SettingsFile, error) {
	f := &SettingsFile{path: path, now: defaultSettings()}
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return f, nil
	}
	if err != nil {
		return f, err
	}
	if err := json.Unmarshal(data, &f.now); err != nil {
		f.now = defaultSettings()
		return f, fmt.Errorf("%s: %w", path, err)
	}
	return f, nil
}

func (f *SettingsFile) Get() Settings {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.now
}

func (f *SettingsFile) Set(s Settings) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	data, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return err
	}
	if err := writeFile(f.path, data, 0o600); err != nil {
		return err
	}
	f.now = s
	return nil
}

// writeFile replaces a file in one step, so a crash never leaves half a file.
func writeFile(path string, data []byte, mode os.FileMode) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".sarban-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	_, err = tmp.Write(data)
	if err = errors.Join(err, tmp.Chmod(mode), tmp.Close()); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}

// The Telegram token is in the macOS keychain, not in the settings file.

var tokenPattern = regexp.MustCompile(`^\d+:[A-Za-z0-9_-]{20,}$`)

func readToken() string {
	out, err := exec.Command("security", "find-generic-password", "-s", "sarban", "-a", "telegram", "-w").Output()
	if err != nil {
		return "" // not saved yet
	}
	return strings.TrimSpace(string(out))
}

func saveToken(token string) error {
	if !tokenPattern.MatchString(token) {
		return errors.New("this is not a bot token; copy it from @BotFather, for example 123456:ABC…")
	}
	// The command goes through stdin, so the token is not visible in the process list.
	cmd := exec.Command("security", "-i")
	cmd.Stdin = strings.NewReader("add-generic-password -U -s sarban -a telegram -w " + token + "\n")
	if out, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("keychain: %w: %s", err, out)
	}
	if readToken() != token {
		return errors.New("the keychain did not save the token")
	}
	return nil
}

func deleteToken() {
	_ = exec.Command("security", "delete-generic-password", "-s", "sarban", "-a", "telegram").Run()
}

// setOpenAtLogin adds or removes the launch agent that starts the app at login.
func setOpenAtLogin(home string, on bool) error {
	path := filepath.Join(home, "Library", "LaunchAgents", "com.mort3za.sarban.plist")
	if !on {
		if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
		return nil
	}
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	exe = strings.NewReplacer("&", "&amp;", "<", "&lt;").Replace(exe)
	plist := []byte(`<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
  <key>Label</key><string>com.mort3za.sarban</string>
  <key>ProgramArguments</key><array><string>` + exe + `</string><string>--background</string></array>
  <key>RunAtLoad</key><true/>
</dict>
</plist>
`)
	if old, err := os.ReadFile(path); err == nil && bytes.Equal(old, plist) {
		return nil // macOS can show a message when this file changes
	}
	return writeFile(path, plist, 0o644)
}

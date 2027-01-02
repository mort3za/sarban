package main

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"sync"
	"time"

	"github.com/wailsapp/wails/v2/pkg/runtime"
)

const refreshEvery = 2 * time.Second

// App has the methods that the window can call.
type App struct {
	ctx      context.Context
	home     string
	dataDir  string
	store    *Store
	settings *SettingsFile
	projects *Projects
	bridge   *Bridge

	mu       sync.Mutex
	sessions []Session // the last list
	token    string
	update   release // empty if there is none

	updating sync.Mutex
	cli      sync.Mutex // two agents, or an agent and the menu, can change settings at the same time
}

// State is what the window needs to start.
type State struct {
	Sessions      []Session `json:"sessions"`
	Settings      Settings  `json:"settings"`
	HasToken      bool      `json:"hasToken"`
	TelegramError string    `json:"telegramError"`
	Projects      []Project `json:"projects"`
	Sounds        []string  `json:"sounds"`
	Version       string    `json:"version"`
	Update        string    `json:"update"`   // version of the update, if there is one
	HasLight      bool      `json:"hasLight"` // this Mac has a Caps Lock light that can blink
}

func newApp(home, dataDir string) *App {
	settings, err := loadSettings(filepath.Join(dataDir, "settings.json"))
	if err != nil {
		log.Print(err) // the defaults are in use
	}
	a := &App{home: home, dataDir: dataDir, store: NewStore(filepath.Join(home, ".claude"), filepath.Join(home, ".paseo")), settings: settings,
		projects: loadProjects(filepath.Join(dataDir, "projects.json"), soundNames())}
	a.bridge = NewBridge(a.telegram, a.findSession, func() bool { return settings.Get().Muted })
	return a
}

func (a *App) startup(ctx context.Context) {
	a.ctx = ctx
	a.token = readToken()
	onOpenChat = func(id string) {
		if err := a.Open(id); err != nil {
			log.Print(err)
		}
	}
	onMenuAction = a.menuAction
	nativeStart()
	if err := a.bridge.Listen(socketPath(a.dataDir)); err != nil {
		log.Print(err)
	}
	if err := listen(cliSocketPath(a.dataDir), a.handleCLI); err != nil {
		log.Print(err)
	}
	// The app can have a new place on disk since the last start.
	s := a.settings.Get()
	if wantsHook(s) {
		if err := a.setHook(true); err != nil {
			log.Print(err)
		}
	}
	// A "dev" build must not replace the installed app at login.
	if _, err := appBundle(); err == nil && s.OpenAtLogin && version != "dev" {
		if err := setOpenAtLogin(a.home, true); err != nil {
			log.Print(err)
		}
	}
	go a.watch()
	go a.watchUpdates()
}

func (a *App) menuAction(name string) {
	if name == "quit" {
		runtime.Quit(a.ctx)
		return
	}
	if name == "mute" {
		if err := a.toggleMuted(); err != nil {
			log.Print(err)
		}
		a.emitSettings()
		return
	}
	runtime.WindowShow(a.ctx)
	runtime.WindowUnminimise(a.ctx)
	if name == "settings" || name == "about" {
		runtime.EventsEmit(a.ctx, "show-"+name)
	}
}

func (a *App) toggleMuted() error {
	a.cli.Lock()
	defer a.cli.Unlock()
	s := a.settings.Get()
	s.Muted = !s.Muted
	return a.SaveSettings(s)
}

// emitSettings tells the window about a change from another place. The window saves the
// full set, so it must not keep the old values.
func (a *App) emitSettings() {
	bot, _ := a.telegram()
	runtime.EventsEmit(a.ctx, "settings", a.settings.Get(), bot.token != "")
}

// watch reads the chats all the time, also when the window is closed.
func (a *App) watch() {
	var monitor Monitor
	last := ""
	for ; ; time.Sleep(refreshEvery) {
		sessions, err := a.store.List()
		if err != nil {
			log.Print(err)
			continue
		}
		a.mu.Lock()
		a.sessions = sessions
		a.mu.Unlock()
		projects := a.projects.List(sessions) // before the signals: they need the sounds
		for _, e := range monitor.Update(sessions, time.Now()) {
			go a.signal(e)
		}
		data, err := json.Marshal([]any{sessions, projects})
		if err != nil {
			log.Print(err)
			continue
		}
		if string(data) != last {
			last = string(data)
			updateMenuBar(a.settings.Get(), sessions)
			updateLight(lightMode(a.settings.Get(), sessions))
			runtime.EventsEmit(a.ctx, "chats", sessions, projects)
		}
	}
}

// signal tells the user about one event: sound, macOS and Telegram.
func (a *App) signal(e Event) {
	set, s := a.settings.Get(), e.Session
	if set.Muted {
		return
	}
	if e.Kind == "done" {
		if s.Helper || e.Worked < time.Duration(set.MinWorkSecs)*time.Second {
			return
		}
		if set.SoundDone {
			a.play(a.soundOf(s.ProjectDir))
		}
		if set.NotifyDone {
			body := "Done after " + formatDuration(e.Worked)
			if s.LastReply != "" {
				body = truncate(s.LastReply, 180)
			}
			notifyMac(s.ID, s.Title, "Done", body)
		}
		if set.Telegram.Enabled && set.Telegram.Done && a.stays(s.ID, "idle", set) && !(s.Source == "paseo" && a.store.paseo.IsRead(s.ID)) {
			a.bridge.SendDone("🟢 <b>"+telegramHTML(s.Title, 200)+"</b>\n\nDone after "+formatDuration(e.Worked), s.LastReply)
		}
		return
	}

	if set.SoundWaiting {
		a.play(a.soundOf(s.ProjectDir))
	}
	if set.NotifyWaiting {
		body := "Claude waits for your answer."
		if s.Detail != "" {
			body = "Claude waits: " + s.Detail
		}
		notifyMac(s.ID, s.Title, "Needs you", body)
	}
	if set.Telegram.Enabled && set.Telegram.Waiting {
		began := time.Now().Add(-10 * time.Second)
		if !a.stays(s.ID, "waiting", set) {
			return
		}
		// With the hook, the bridge sends a better message with buttons.
		if set.Telegram.Answer && a.bridge.SawRequest(s.ID, began) {
			return
		}
		a.sendTelegram(set, "🟡 <b>"+telegramHTML(s.Title, 200)+"</b>\n\nClaude waits for you in "+appName(s.Source)+".")
	}
}

// stays waits for the Telegram delay and reports if the chat still has the status and the
// user did not mute the app.
func (a *App) stays(id, status string, set Settings) bool {
	time.Sleep(time.Duration(set.Telegram.DelaySecs)*time.Second + refreshEvery)
	s, ok := a.findSession(id)
	return ok && s.Status == status && !a.settings.Get().Muted
}

func (a *App) sendTelegram(set Settings, text string) {
	bot, tg := a.telegram()
	if bot.token == "" || !privateChatID.MatchString(tg.ChatID) {
		return
	}
	if _, err := bot.send(a.ctx, tg.ChatID, text, nil); err != nil {
		a.bridge.fail(err)
	}
}

func (a *App) telegram() (Telegram, TelegramSettings) {
	a.mu.Lock()
	defer a.mu.Unlock()
	return Telegram{api: telegramAPI, token: a.token}, a.settings.Get().Telegram
}

func (a *App) findSession(id string) (Session, bool) {
	a.mu.Lock()
	defer a.mu.Unlock()
	i := slices.IndexFunc(a.sessions, func(s Session) bool { return s.ID == id && s.Status != "closed" })
	if i < 0 {
		return Session{}, false
	}
	return a.sessions[i], true
}

// soundOf returns the one sound of all projects, or else the sound of this project.
func (a *App) soundOf(dir string) string {
	if sound := a.settings.Get().Sound; slices.Contains(soundNames(), sound) {
		return sound
	}
	return a.projects.Sound(dir)
}

func (a *App) play(sound string) {
	path, err := soundFile(filepath.Join(a.dataDir, "sounds"), sound)
	if err == nil {
		// The macOS sounds are quiet, so 100 % is two times their normal volume.
		volume := strconv.FormatFloat(float64(a.settings.Get().SoundVolume)/50, 'f', 2, 64)
		err = run("afplay", "-v", volume, path)
	}
	if err != nil {
		log.Print(err)
	}
}

func appName(source string) string {
	if source == "paseo" {
		return "Paseo"
	}
	return "VS Code"
}

// Methods for the window.

func (a *App) State() (State, error) {
	sessions, err := a.store.List()
	if err != nil {
		return State{}, err
	}
	a.mu.Lock()
	hasToken, update := a.token != "", a.update.Version
	a.mu.Unlock()
	return State{sessions, a.settings.Get(), hasToken, a.bridge.LastError(), a.projects.List(sessions), soundNames(), version, update, hasLight()}, nil
}

func (a *App) Details(id string) (Details, error) { return a.store.Details(id) }

func (a *App) SaveSettings(s Settings) error {
	old := a.settings.Get()
	if s.Telegram.ChatID != "" && !privateChatID.MatchString(s.Telegram.ChatID) {
		return errors.New("the chat ID must be the number of your private chat with the bot")
	}
	if s.CapsLight != old.CapsLight && s.CapsLight != "off" && !hasLight() {
		return errors.New("the light needs a MacBook with macOS 26 or newer")
	}
	if s.OpenAtLogin != old.OpenAtLogin {
		if err := setOpenAtLogin(a.home, s.OpenAtLogin); err != nil {
			return err
		}
	}
	if wantsHook(s) != wantsHook(old) {
		if err := a.setHook(wantsHook(s)); err != nil {
			return err
		}
	}
	if err := a.settings.Set(s); err != nil {
		return err
	}
	if s.AutoUpdate && !old.AutoUpdate && version != "dev" {
		go a.autoCheckUpdate()
	}
	if s.MenuBar != old.MenuBar || s.Muted != old.Muted || s.CapsLight != old.CapsLight {
		a.mu.Lock()
		sessions := a.sessions
		a.mu.Unlock()
		updateMenuBar(s, sessions)
		updateLight(lightMode(s, sessions))
	}
	return nil
}

func wantsHook(s Settings) bool {
	return s.Telegram.Enabled && s.Telegram.Waiting && s.Telegram.Answer
}

func (a *App) setHook(on bool) error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	return setHook(filepath.Join(a.home, ".claude", "settings.json"), a.dataDir, exe, on)
}

// SetToken checks the bot token, saves it and returns the bot's name. An empty token removes it.
func (a *App) SetToken(token string) (string, error) {
	if token == "" {
		deleteToken()
		a.setToken("")
		return "", nil
	}
	if !tokenPattern.MatchString(token) {
		return "", saveToken(token) // returns the explanation
	}
	var me struct {
		Username string `json:"username"`
	}
	if err := (Telegram{telegramAPI, token}).call(a.ctx, "getMe", map[string]any{}, &me); err != nil {
		return "", err
	}
	if err := saveToken(token); err != nil {
		return "", err
	}
	a.setToken(token)
	return me.Username, nil
}

func (a *App) setToken(token string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.token = token
}

func (a *App) FindTelegramChat() (string, error) {
	bot, _ := a.telegram()
	a.bridge.forgetReplies() // Telegram allows only one reader per bot
	return bot.findChat(a.ctx, 30*time.Second)
}

func (a *App) TestTelegram() error {
	bot, set := a.telegram()
	_, err := bot.send(a.ctx, set.ChatID, "👋 Sarban is connected.", nil)
	return err
}

// PlaySound plays a sound once, so the user can hear it.
func (a *App) PlaySound(name string) { go a.play(name) }

func (a *App) SetProjectSound(dir, sound string) error { return a.projects.SetSound(dir, sound) }

// AddProject asks the user for a folder and returns its project, or "" if the user cancels.
func (a *App) AddProject() (string, error) {
	dir, err := runtime.OpenDirectoryDialog(a.ctx, runtime.OpenDialogOptions{Title: "Add a project"})
	if err != nil || dir == "" {
		return "", err
	}
	dir = projectDir(dir)
	return dir, a.projects.Add(dir)
}

func (a *App) RemoveProject(dir string) error { return a.projects.Remove(dir) }

func (a *App) NewProjectImage(dir string) error { return a.projects.NewImage(dir) }

// TestNotification gives the same signals as a chat that needs the user.
func (a *App) TestNotification() {
	if a.settings.Get().SoundWaiting {
		a.PlaySound(cmp.Or(a.settings.Get().Sound, defaultSound))
	}
	notifyMac("", "Sarban", "Test", "Notifications work.")
}

func (a *App) ShowFolder(id string) error {
	d, err := a.store.Details(id)
	if err != nil {
		return err
	}
	return run("open", d.Folder)
}

// Open shows the chat in its app. For VS Code, the link goes to the window that has
// focus, so we bring the window of the chat's folder to the front first.
func (a *App) Open(id string) error {
	d, err := a.store.Details(id)
	if err != nil {
		return err
	}
	if d.Source == "paseo" {
		link, err := a.store.PaseoURL(id)
		if err != nil {
			return err
		}
		return run("open", link)
	}
	return a.openVSCode(d.Folder, newChatURL+"?session="+url.QueryEscape(id))
}

// NewChat opens an empty chat for a project, in the app of its newest chat. A project
// without chats opens in VS Code.
func (a *App) NewChat(dir string) error {
	sessions, err := a.store.List()
	if err != nil {
		return err
	}
	last, ok := newestChat(sessions, dir)
	if !ok && !a.projects.IsAdded(dir) {
		return errors.New("this project has no chats any more")
	}
	if last.Source != "paseo" {
		return a.openVSCode(dir, newChatURL)
	}
	// Paseo has no link for a new chat in a given project. Its "New" screen takes
	// the project of the chat that was open before, so we open that chat first.
	wait := time.Second
	if exec.Command("pgrep", "-a", "-x", "Paseo").Run() != nil {
		wait = 8 * time.Second // Paseo must start first
	}
	link, err := a.store.PaseoURL(last.ID)
	if err != nil {
		return err
	}
	if err := run("open", link); err != nil {
		return err
	}
	time.Sleep(wait)
	return run("open", "paseo://new")
}

// newestChat returns the last used chat of a project. The list starts with the newest one.
func newestChat(sessions []Session, dir string) (Session, bool) {
	i := slices.IndexFunc(sessions, func(s Session) bool { return s.ProjectDir == dir })
	if i < 0 {
		return Session{}, false
	}
	return sessions[i], true
}

const newChatURL = "vscode://anthropic.claude-code/open"

// openVSCode brings the window of the folder to the front and opens the link there.
func (a *App) openVSCode(folder, link string) error {
	wasOpen := a.hasWindow(folder)
	if err := run("open", "-a", "Visual Studio Code", folder); err != nil {
		return err
	}
	if !wasOpen {
		a.waitForWindow(folder, 15*time.Second)
	}
	time.Sleep(700 * time.Millisecond) // time for macOS to move the focus
	return run("open", link)
}

func (a *App) waitForWindow(folder string, timeout time.Duration) {
	for end := time.Now().Add(timeout); time.Now().Before(end) && !a.hasWindow(folder); {
		time.Sleep(200 * time.Millisecond)
	}
}

// hasWindow reports if a VS Code window with the Claude extension has this folder open.
// The extension writes one lock file per window in ~/.claude/ide.
func (a *App) hasWindow(folder string) bool {
	paths, _ := filepath.Glob(filepath.Join(a.store.dir, "ide", "*.lock"))
	for _, path := range paths {
		var lock struct {
			PID              int      `json:"pid"`
			WorkspaceFolders []string `json:"workspaceFolders"`
		}
		data, err := os.ReadFile(path)
		if err == nil && json.Unmarshal(data, &lock) == nil &&
			isRunning(lock.PID) && slices.Contains(lock.WorkspaceFolders, folder) {
			return true
		}
	}
	return false
}

func socketPath(dataDir string) string { return filepath.Join(dataDir, "hook.sock") }

func formatDuration(d time.Duration) string {
	switch {
	case d < time.Minute:
		return fmt.Sprintf("%d s", int(d.Seconds()))
	case d < time.Hour:
		return fmt.Sprintf("%d min", int(d.Minutes()))
	}
	return fmt.Sprintf("%d h %d min", int(d.Hours()), int(d.Minutes())%60)
}

func run(name string, args ...string) error {
	if out, err := exec.Command(name, args...).CombinedOutput(); err != nil {
		return fmt.Errorf("%s: %w: %s", name, err, out)
	}
	return nil
}

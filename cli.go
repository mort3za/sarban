package main

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/tidwall/gjson"
	"github.com/tidwall/sjson"
)

// "sarban set theme=dark" and the other commands let agents change the app from a shell.
// The command goes to the running app, so the window and the files always agree.

type settingKey struct {
	name   string
	kind   string   // choice, list, number or text
	values []string // for a number: the lowest and the highest one
	about  string
}

var onOff = []string{"true", "false"}

// settingKeys has the same limits as the window.
var settingKeys = []settingKey{
	{"theme", "choice", []string{"system", "light", "dark"}, ""},
	{"cardStyle", "choice", []string{"plain", "color", "image"}, "background of the cards"},
	{"sort", "choice", []string{"newest", "oldest", "title", "project"}, ""},
	{"columns", "list", []string{"waiting", "busy", "idle", "closed"}, "columns on the board"},
	{"sources", "list", []string{"vscode", "paseo"}, "apps on the board"},
	{"projects", "list", nil, "folders on the board, from \"sarban projects\"; empty means all"},
	{"muted", "choice", onOff, "true stops all sounds, macOS notifications, Telegram messages and the blinking light; the other settings stay"},
	{"soundDone", "choice", onOff, "sound when a chat is done"},
	{"soundWaiting", "choice", onOff, "sound when a chat needs the user"},
	{"soundVolume", "number", []string{"10", "100"}, "percent"},
	{"sound", "choice", nil, "one sound for all projects, from \"sarban sounds\"; empty means each has its own"},
	{"notifyDone", "choice", onOff, "macOS notification when a chat is done"},
	{"notifyWaiting", "choice", onOff, "macOS notification when a chat needs the user"},
	{"capsLight", "choice", []string{"off", "waiting", "all"}, "the Caps Lock light of a MacBook blinks when a chat needs the user; all: also while a chat works"},
	{"minWorkSecs", "number", []string{"0", "599940"}, "shorter work ends without a signal"},
	{"menuBar", "choice", onOff, "menu bar icon"},
	{"openAtLogin", "choice", onOff, ""},
	{"autoUpdate", "choice", onOff, "look for updates"},
	{"telegram.enabled", "choice", onOff, ""},
	{"telegram.done", "choice", onOff, "message when a chat is done"},
	{"telegram.waiting", "choice", onOff, "message when a chat needs the user"},
	{"telegram.answer", "choice", onOff, "answer with buttons; adds a hook to ~/.claude/settings.json"},
	{"telegram.delaySecs", "choice", []string{"0", "15", "60", "300"}, "time to answer on the Mac first"},
	{"telegram.chatId", "text", nil, "number of the user's private chat with the bot; \"sarban telegram find-chat\" finds it"},
}

func cliHelp() string {
	var b strings.Builder
	b.WriteString(`Change the settings of Sarban. The app must be open.

  sarban get                     show all settings as JSON
  sarban get KEY                 show one setting
  sarban set KEY=VALUE ...       change settings; all of them, or none if one is wrong
  sarban projects                show the projects and their sounds as JSON
  sarban sounds                  show the names of all sounds
  sarban sound FOLDER SOUND      change the sound of a project
  sarban add-project FOLDER      add a project that has no chats yet
  sarban remove-project FOLDER   remove an added project; one with chats stays
  sarban test-notification       show a test notification on the Mac

  sarban telegram status         show if there is a bot token, and the last error
  sarban telegram token          save the bot token; it comes from stdin, not as an argument
  sarban telegram remove-token   remove the bot token
  sarban telegram find-chat      find and save the chat ID; the user must send the bot a
                                 message in the next 30 seconds, so tell the user first
  sarban telegram test           send a test message

Settings (put a comma between the values of a list):

`)
	for _, k := range settingKeys {
		values := strings.Join(k.values, " | ")
		switch k.kind {
		case "list":
			values = strings.Join(k.values, ",")
		case "number":
			values = strings.Join(k.values, " to ")
		}
		text := strings.Trim(values+"; "+k.about, "; ")
		fmt.Fprintf(&b, "  %-20s %s\n", k.name, text)
	}
	b.WriteString(`
Examples:

  sarban set theme=dark soundVolume=40 columns=waiting,busy
  sarban set muted=true
  sarban sound . "Bell rise"
  sarban telegram token < token.txt
`)
	return b.String()
}

type cliAnswer struct {
	Text  string `json:"text"`
	Error string `json:"error"`
}

func cliSocketPath(dataDir string) string { return filepath.Join(dataDir, "cli.sock") }

// cliTimeout is longer than the search for the Telegram chat.
const cliTimeout = time.Minute

// runCLI sends one command to the app and returns the exit code.
func runCLI(socket string, args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	switch args[0] {
	case "help", "-h", "--help":
		fmt.Fprint(stdout, cliHelp())
		return 0
	case "telegram":
		if slices.Equal(args[1:], []string{"token"}) {
			// Not an argument, because other processes can see those.
			data, err := io.ReadAll(io.LimitReader(stdin, 1000))
			token := strings.TrimSpace(string(data))
			if err != nil || token == "" {
				fmt.Fprintln(stderr, "sarban: no token; give it through stdin: sarban telegram token < token.txt")
				return 1
			}
			args = []string{"telegram", "token", token}
		}
	case "sound", "add-project", "remove-project":
		if len(args) > 1 { // the app has another working folder
			if dir, err := filepath.Abs(args[1]); err == nil {
				args = slices.Clone(args)
				args[1] = dir
			}
			if info, err := os.Stat(args[1]); args[0] == "add-project" && (err != nil || !info.IsDir()) {
				fmt.Fprintln(stderr, "sarban: this folder does not exist:", args[1])
				return 1
			}
		}
	}
	answer, err := askApp(socket, args)
	if err == nil && answer.Error != "" {
		err = errors.New(answer.Error)
	}
	if err != nil {
		fmt.Fprintln(stderr, "sarban:", err)
		return 1
	}
	fmt.Fprintln(stdout, answer.Text)
	return 0
}

func askApp(socket string, args []string) (answer cliAnswer, err error) {
	conn, err := net.DialTimeout("unix", socket, time.Second)
	if err != nil {
		return answer, errors.New("the app is not open, or it is an older version; start it with: open -a Sarban --args --background")
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(cliTimeout))
	if err := json.NewEncoder(conn).Encode(args); err != nil {
		return answer, err
	}
	if err := json.NewDecoder(conn).Decode(&answer); err != nil {
		return answer, fmt.Errorf("no answer from the app: %w", err)
	}
	return answer, nil
}

// handleCLI answers one command in the app.
func (a *App) handleCLI(conn net.Conn) {
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(cliTimeout))
	var args []string
	if json.NewDecoder(bufio.NewReader(conn)).Decode(&args) != nil || len(args) == 0 {
		return
	}
	var answer cliAnswer
	text, err := a.command(args)
	if err != nil {
		answer.Error = err.Error()
	} else {
		answer.Text = text
		if args[0] == "set" || args[0] == "telegram" {
			a.emitSettings()
		}
	}
	if err := json.NewEncoder(conn).Encode(answer); err != nil {
		log.Print(err)
	}
}

func (a *App) command(args []string) (string, error) {
	name, args := args[0], args[1:]
	switch {
	case name == "get" && len(args) == 0:
		return indented(a.settings.Get())
	case name == "get" && len(args) == 1:
		key, err := findSetting(args[0])
		if err != nil {
			return "", err
		}
		data, err := json.Marshal(a.settings.Get())
		return gjson.GetBytes(data, key.name).String(), err
	case name == "set" && len(args) > 0:
		return "Saved.", a.set(args)
	case name == "projects" && len(args) == 0:
		type project struct {
			Dir   string `json:"dir"`
			Name  string `json:"name"`
			Sound string `json:"sound"`
		}
		list := []project{}
		for _, p := range a.projectList() {
			list = append(list, project{p.Dir, p.Name, p.Sound})
		}
		return indented(list)
	case name == "sounds" && len(args) == 0:
		return strings.Join(soundNames(), "\n"), nil
	case name == "sound" && len(args) == 2:
		if err := a.SetProjectSound(projectDir(args[0]), args[1]); err != nil {
			return "", err
		}
		if all := a.settings.Get().Sound; all != "" {
			return fmt.Sprintf("Saved. But all projects use %q now; \"sarban set sound=\" gives each its own.", all), nil
		}
		return "Saved.", nil
	case name == "add-project" && len(args) == 1:
		dir := projectDir(args[0])
		return "Added " + dir + ".", a.projects.Add(dir)
	case name == "remove-project" && len(args) == 1:
		dir := projectDir(args[0])
		if !a.projects.IsAdded(dir) {
			return "", errors.New("nobody added this project; if it is in the list, that is because of its chats")
		}
		return "Removed.", a.projects.Remove(dir)
	case name == "test-notification" && len(args) == 0:
		a.TestNotification()
		return "Sent.", nil
	case name == "telegram" && len(args) > 0:
		return a.telegramCommand(args[0], args[1:])
	}
	return "", errWrongCommand
}

var errWrongCommand = errors.New("wrong command; see \"sarban help\"")

func (a *App) telegramCommand(name string, args []string) (string, error) {
	bot, _ := a.telegram()
	switch {
	case name == "token" && len(args) == 1 && args[0] != "":
		user, err := a.SetToken(args[0])
		return "Connected to @" + user + ".", err
	case len(args) > 0:
		return "", errWrongCommand
	case name == "status":
		return indented(map[string]any{"hasToken": bot.token != "", "error": a.bridge.LastError()})
	case name == "remove-token":
		_, err := a.SetToken("")
		return "The token is removed.", err
	case name != "find-chat" && name != "test":
		return "", errWrongCommand
	case bot.token == "":
		return "", errors.New("save a bot token first: sarban telegram token < token.txt")
	case name == "test":
		return "Sent.", a.TestTelegram()
	}
	chat, err := a.FindTelegramChat()
	if err != nil {
		return "", err
	}
	return "Found and saved the chat " + chat + ".", a.set([]string{"telegram.chatId=" + chat})
}

// set changes settings, each as KEY=VALUE.
func (a *App) set(changes []string) error {
	projects := []string{}
	for _, p := range a.projectList() {
		projects = append(projects, p.Dir)
	}
	a.cli.Lock()
	defer a.cli.Unlock()
	s, err := changeSettings(a.settings.Get(), changes, projects)
	if err != nil {
		return err
	}
	return a.SaveSettings(s)
}

func (a *App) projectList() []Project {
	a.mu.Lock()
	sessions := a.sessions
	a.mu.Unlock()
	return a.projects.List(sessions)
}

func indented(v any) (string, error) {
	data, err := json.MarshalIndent(v, "", "  ")
	return string(data), err
}

func findSetting(name string) (settingKey, error) {
	i := slices.IndexFunc(settingKeys, func(k settingKey) bool { return k.name == name })
	if i < 0 {
		return settingKey{}, fmt.Errorf("unknown setting %q; see \"sarban help\"", name)
	}
	return settingKeys[i], nil
}

// changeSettings returns the settings with all changes, each as KEY=VALUE.
func changeSettings(s Settings, changes, projects []string) (Settings, error) {
	data, err := json.Marshal(s)
	if err != nil {
		return s, err
	}
	for _, change := range changes {
		name, text, ok := strings.Cut(change, "=")
		if !ok {
			return s, fmt.Errorf("%q must have the form KEY=VALUE", change)
		}
		key, err := findSetting(name)
		if err != nil {
			return s, err
		}
		value, err := key.parse(text, projects)
		if err != nil {
			return s, fmt.Errorf("%s: %w", name, err)
		}
		// The old value tells if a choice is text, a number or true/false.
		if _, isList := value.([]string); !isList && gjson.GetBytes(data, name).Type != gjson.String {
			data, err = sjson.SetRawBytes(data, name, []byte(text))
		} else {
			data, err = sjson.SetBytes(data, name, value)
		}
		if err != nil {
			return s, err
		}
	}
	var changed Settings
	if err := json.Unmarshal(data, &changed); err != nil {
		return s, err
	}
	return changed, nil
}

// parse checks the text. It returns a list as []string and all others as string.
func (k settingKey) parse(text string, projects []string) (any, error) {
	values, hint := k.values, "use "+strings.Join(k.values, ", ")
	switch k.name {
	case "sound":
		values, hint = append(soundNames(), ""), "see \"sarban sounds\""
	case "projects":
		values, hint = projects, "see \"sarban projects\""
	}
	switch k.kind {
	case "text":
		return text, nil // SaveSettings checks it
	case "number":
		low, _ := strconv.Atoi(k.values[0])
		high, _ := strconv.Atoi(k.values[1])
		// Only the normal form, because the text goes into the JSON: not "+5" or "05".
		if n, err := strconv.Atoi(text); err != nil || n < low || n > high || strconv.Itoa(n) != text {
			return nil, fmt.Errorf("%q is not a whole number from %d to %d", text, low, high)
		}
		return text, nil
	case "list":
		list := []string{}
		for _, item := range strings.Split(text, ",") {
			if text == "" || slices.Contains(list, item) {
				continue
			}
			if !slices.Contains(values, item) {
				return nil, fmt.Errorf("%q is not possible; %s", item, hint)
			}
			list = append(list, item)
		}
		if len(list) == 0 && k.name != "projects" {
			return nil, errors.New("one must stay; " + hint) // an empty board looks broken
		}
		return list, nil
	}
	if !slices.Contains(values, text) {
		return nil, fmt.Errorf("%q is not possible; %s", text, hint)
	}
	return text, nil
}

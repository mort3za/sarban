package main

import (
	"bufio"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"syscall"
	"time"
)

const (
	closedMaxAge     = 7 * 24 * time.Hour
	agentMaxQuiet    = 15 * time.Minute // a background agent that is quiet for longer is dead
	vscodeEntrypoint = "claude-vscode"
)

// Session is one Claude Code chat, as a card shows it.
type Session struct {
	ID           string `json:"id"`
	Title        string `json:"title"`
	Folder       string `json:"folder"`
	ProjectDir   string `json:"projectDir"` // the folder, or the main folder of a git worktree
	Project      string `json:"project"`
	Source       string `json:"source"` // vscode or paseo
	Status       string `json:"status"` // waiting, busy, idle or closed
	Detail       string `json:"detail"`
	LastActivity int64  `json:"lastActivity"` // Unix milliseconds
	Interrupted  bool   `json:"-"`            // the user stopped the last work
	Helper       bool   `json:"-"`            // another agent started this chat
	LastReply    string `json:"-"`
}

// Details is everything we know about one chat.
type Details struct {
	Session
	Workspace      string        `json:"workspace"` // in Paseo
	FirstPrompt    string        `json:"firstPrompt"`
	LastPrompt     string        `json:"lastPrompt"`
	LastReply      string        `json:"lastReply"`
	Pending        []PendingTool `json:"pending"`
	Agents         []string      `json:"agents"`
	PullRequests   []PullRequest `json:"pullRequests"`
	Model          string        `json:"model"`
	Effort         string        `json:"effort"`
	PermissionMode string        `json:"permissionMode"`
	Branch         string        `json:"branch"`
	Version        string        `json:"version"`
	PID            int           `json:"pid"`
	StartedAt      int64         `json:"startedAt"`
	Prompts        int           `json:"prompts"`
	ToolCalls      int           `json:"toolCalls"`
	ContextTokens  int           `json:"contextTokens"`
	CostUSD        float64       `json:"costUsd"`
	LinesAdded     int           `json:"linesAdded"`
	LinesRemoved   int           `json:"linesRemoved"`
	Transcript     string        `json:"transcript"`
}

type PendingTool struct {
	ID    string          `json:"id"`
	Name  string          `json:"name"`
	Input json.RawMessage `json:"input"`
}

type PullRequest struct {
	Number     int    `json:"number"`
	URL        string `json:"url"`
	Repository string `json:"repository"`
}

// liveFile is ~/.claude/sessions/<pid>.json. Claude Code writes one per running session.
type liveFile struct {
	PID             int    `json:"pid"`
	SessionID       string `json:"sessionId"`
	Cwd             string `json:"cwd"`
	Entrypoint      string `json:"entrypoint"`
	Name            string `json:"name"`
	NameSource      string `json:"nameSource"`
	Status          string `json:"status"`
	WaitingFor      string `json:"waitingFor"`
	StatusUpdatedAt int64  `json:"statusUpdatedAt"`
	Version         string `json:"version"`
}

// transcript is what we keep from ~/.claude/projects/<project>/<session>.jsonl.
type transcript struct {
	offset       int64 // bytes already read
	customTitle  string
	aiTitle      string
	cwd          string
	entrypoint   string
	lastActivity int64
	interrupted  bool
	agents       map[string]string // running background agents: ID -> description
	d            Details
}

func (t *transcript) title() string {
	for _, s := range []string{t.customTitle, t.aiTitle, t.d.LastPrompt} {
		if s = strings.Join(strings.Fields(s), " "); s != "" {
			return truncate(s, 200)
		}
	}
	return ""
}

// Store reads sessions from the Claude folder. It remembers how far it read
// each transcript, so a refresh reads only the new lines.
type Store struct {
	dir   string
	paseo Paseo
	mu    sync.Mutex
	cache map[string]*transcript
}

func NewStore(claudeDir, paseoDir string) *Store {
	return &Store{dir: claudeDir, paseo: Paseo{dir: paseoDir}, cache: map[string]*transcript{}}
}

// List returns the chats of VS Code and Paseo, newest first: all running ones, and the
// closed ones of the last 7 days.
func (s *Store) List() ([]Session, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	live, err := s.readLive()
	if err != nil {
		return nil, err
	}
	paths, err := filepath.Glob(filepath.Join(s.dir, "projects", "*", "*.jsonl"))
	if err != nil {
		return nil, err
	}

	paseo := s.paseo.Chats()
	sessions := []Session{}
	for _, path := range paths {
		id := sessionID(path)
		l, isLive := live[id]
		_, inPaseo := paseo[id]
		if isLive && l.Entrypoint != vscodeEntrypoint && !inPaseo {
			continue // a chat in a terminal
		}
		info, err := os.Stat(path)
		if err != nil || (!isLive && time.Since(info.ModTime()) > closedMaxAge) {
			continue
		}
		t, err := s.readTranscript(path, info.Size())
		if err != nil {
			continue
		}
		// Closed chats with no title come from scripts and tools, not from the user.
		if isLive || ((t.entrypoint == vscodeEntrypoint || inPaseo) && t.title() != "" && isDir(t.cwd)) {
			sessions = append(sessions, s.session(path, l, isLive, t, paseo))
		}
	}
	slices.SortFunc(sessions, func(a, b Session) int { return int(b.LastActivity - a.LastActivity) })
	return sessions, nil
}

// Details returns all information about one session.
func (s *Store) Details(id string) (Details, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	paths, _ := filepath.Glob(filepath.Join(s.dir, "projects", "*", "*.jsonl"))
	i := slices.IndexFunc(paths, func(p string) bool { return sessionID(p) == id })
	if i < 0 {
		return Details{}, errors.New("this chat does not exist any more")
	}
	info, err := os.Stat(paths[i])
	if err != nil {
		return Details{}, err
	}
	t, err := s.readTranscript(paths[i], info.Size())
	if err != nil {
		return Details{}, err
	}
	live, err := s.readLive()
	if err != nil {
		return Details{}, err
	}
	l, isLive := live[id]

	d := t.d
	paseo := s.paseo.Chats()
	d.Session = s.session(paths[i], l, isLive, t, paseo)
	d.Workspace = paseo[id].Workspace
	d.Transcript = paths[i]
	d.PID = l.PID
	d.Agents = s.runningAgents(paths[i], t)
	d.PullRequests = slices.Clone(d.PullRequests)
	d.Pending = slices.Clone(d.Pending)
	if !isLive {
		d.Pending = nil
	}
	return d, nil
}

// PaseoURL returns the link that opens the chat in Paseo.
func (s *Store) PaseoURL(id string) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	chat, ok := s.paseo.Chats()[id]
	if !ok {
		return "", errors.New("this chat is not in Paseo any more")
	}
	return s.paseo.chatURL(chat.AgentID)
}

func (s *Store) session(path string, l liveFile, isLive bool, t *transcript, paseo map[string]paseoChat) Session {
	r := Session{
		ID: sessionID(path), Title: t.title(), Folder: t.cwd, Source: "vscode", Status: "closed",
		LastActivity: t.lastActivity, Interrupted: t.interrupted, LastReply: t.d.LastReply,
	}
	entrypoint := t.entrypoint
	if isLive {
		entrypoint = l.Entrypoint
	}
	if chat, ok := paseo[r.ID]; ok && entrypoint != vscodeEntrypoint {
		r.Source, r.Helper = "paseo", chat.Helper != 0
	}
	if isLive {
		// A "derived" name is only the folder name plus a random suffix.
		if l.Name != "" && l.NameSource != "derived" {
			r.Title = l.Name
		}
		r.Folder = l.Cwd
		r.LastActivity = max(l.StatusUpdatedAt, t.lastActivity)
		switch l.Status {
		case "waiting":
			r.Status, r.Detail = "waiting", l.WaitingFor
		case "busy":
			r.Status = "busy"
		case "shell":
			r.Status, r.Detail = "busy", "background command"
		default:
			r.Status = "idle"
			// The main chat continues by itself when its background agents finish.
			if n := len(s.runningAgents(path, t)); n > 0 {
				r.Status, r.Detail = "busy", "agents are working"
			}
		}
	}
	if r.Title == "" {
		r.Title = "Untitled"
	}
	r.ProjectDir = projectDir(r.Folder)
	r.Project = filepath.Base(r.ProjectDir)
	return r
}

// runningAgents returns the descriptions of the background agents that did not finish.
func (s *Store) runningAgents(path string, t *transcript) []string {
	running := []string{}
	for id, description := range t.agents {
		info, err := os.Stat(filepath.Join(strings.TrimSuffix(path, ".jsonl"), "subagents", "agent-"+id+".jsonl"))
		if err == nil && time.Since(info.ModTime()) < agentMaxQuiet {
			running = append(running, description)
		}
	}
	slices.Sort(running)
	return running
}

// readLive returns the running sessions by session ID.
func (s *Store) readLive() (map[string]liveFile, error) {
	paths, err := filepath.Glob(filepath.Join(s.dir, "sessions", "*.json"))
	if err != nil {
		return nil, err
	}
	live := map[string]liveFile{}
	for _, path := range paths {
		var l liveFile
		data, err := os.ReadFile(path)
		if err != nil || json.Unmarshal(data, &l) != nil || !isRunning(l.PID) {
			continue // the session ended, or the file is being written now
		}
		if old, ok := live[l.SessionID]; !ok || l.StatusUpdatedAt > old.StatusUpdatedAt {
			live[l.SessionID] = l
		}
	}
	return live, nil
}

func (s *Store) readTranscript(path string, size int64) (*transcript, error) {
	t := s.cache[path]
	if t == nil || size < t.offset {
		t = &transcript{agents: map[string]string{}}
		s.cache[path] = t
	}
	if size == t.offset {
		return t, nil
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	if _, err := f.Seek(t.offset, io.SeekStart); err != nil {
		return nil, err
	}
	r := bufio.NewReaderSize(f, 1<<20)
	for {
		line, err := r.ReadBytes('\n')
		if err == io.EOF {
			return t, nil // an incomplete last line is read again next time
		}
		if err != nil {
			return nil, err
		}
		t.offset += int64(len(line))
		t.addLine(line)
	}
}

// record is one transcript line. Only the fields that we use.
type record struct {
	Type           string          `json:"type"`
	CustomTitle    string          `json:"customTitle"`
	AITitle        string          `json:"aiTitle"`
	LastPrompt     string          `json:"lastPrompt"`
	Cwd            string          `json:"cwd"`
	Entrypoint     string          `json:"entrypoint"`
	Timestamp      time.Time       `json:"timestamp"`
	PermissionMode string          `json:"permissionMode"`
	GitBranch      string          `json:"gitBranch"`
	Version        string          `json:"version"`
	Effort         string          `json:"effort"`
	IsMeta         bool            `json:"isMeta"`
	IsSidechain    bool            `json:"isSidechain"`
	Content        json.RawMessage `json:"content"`
	ToolUseResult  json.RawMessage `json:"toolUseResult"`
	Origin         struct {
		Kind string `json:"kind"`
	} `json:"origin"`
	Message struct {
		Model   string          `json:"model"`
		Content json.RawMessage `json:"content"`
		Usage   struct {
			Input         int `json:"input_tokens"`
			CacheRead     int `json:"cache_read_input_tokens"`
			CacheCreation int `json:"cache_creation_input_tokens"`
		} `json:"usage"`
	} `json:"message"`
	PRNumber     int     `json:"prNumber"`
	PRURL        string  `json:"prUrl"`
	PRRepository string  `json:"prRepository"`
	TotalCost    float64 `json:"totalCostUSD"`
	LinesAdded   int     `json:"totalLinesAdded"`
	LinesRemoved int     `json:"totalLinesRemoved"`
}

type block struct {
	Type      string          `json:"type"`
	Text      string          `json:"text"`
	ID        string          `json:"id"`
	Name      string          `json:"name"`
	Input     json.RawMessage `json:"input"`
	ToolUseID string          `json:"tool_use_id"`
}

var taskID = regexp.MustCompile(`<task-id>([^<]+)</task-id>`)

func (t *transcript) addLine(line []byte) {
	var r record
	if json.Unmarshal(line, &r) != nil {
		return
	}
	switch r.Type {
	case "custom-title":
		t.customTitle = r.CustomTitle
	case "ai-title":
		t.aiTitle = r.AITitle
	case "last-prompt":
		if r.LastPrompt != "" {
			t.d.LastPrompt = r.LastPrompt
		}
	case "permission-mode":
		t.d.PermissionMode = r.PermissionMode
	case "cost-state":
		t.d.CostUSD, t.d.LinesAdded, t.d.LinesRemoved = r.TotalCost, r.LinesAdded, r.LinesRemoved
	case "pr-link":
		pr := PullRequest{r.PRNumber, r.PRURL, r.PRRepository}
		if !slices.Contains(t.d.PullRequests, pr) {
			t.d.PullRequests = append(t.d.PullRequests, pr)
		}
	case "queue-operation":
		t.agentsDone(r.Content)
	case "user", "assistant":
		if !r.IsSidechain {
			t.addMessage(&r)
		}
	}
}

func (t *transcript) addMessage(r *record) {
	if t.cwd == "" {
		t.cwd = r.Cwd // the first folder is the one VS Code has open
	}
	set := func(to *string, value string) {
		if value != "" {
			*to = value
		}
	}
	set(&t.entrypoint, r.Entrypoint)
	set(&t.d.Branch, r.GitBranch)
	set(&t.d.Version, r.Version)
	set(&t.d.PermissionMode, r.PermissionMode)
	if !r.Timestamp.IsZero() {
		t.lastActivity = r.Timestamp.UnixMilli()
		if t.d.StartedAt == 0 {
			t.d.StartedAt = t.lastActivity
		}
	}

	var blocks []block
	var text string
	if json.Unmarshal(r.Message.Content, &text) == nil {
		blocks = []block{{Type: "text", Text: text}}
	} else if json.Unmarshal(r.Message.Content, &blocks) != nil {
		return
	}

	if r.Type == "assistant" {
		t.interrupted = false
		if r.Message.Model != "<synthetic>" {
			set(&t.d.Model, r.Message.Model)
		}
		set(&t.d.Effort, r.Effort)
		if u := r.Message.Usage; u.Input+u.CacheRead+u.CacheCreation > 0 {
			t.d.ContextTokens = u.Input + u.CacheRead + u.CacheCreation
		}
		for _, b := range blocks {
			switch b.Type {
			case "text":
				set(&t.d.LastReply, strings.TrimSpace(b.Text))
			case "tool_use":
				t.d.ToolCalls++
				t.d.Pending = append(t.d.Pending, PendingTool{b.ID, b.Name, b.Input})
			}
		}
		return
	}

	t.agentStarted(r.ToolUseResult)
	for _, b := range blocks {
		switch b.Type {
		case "tool_result":
			t.d.Pending = slices.DeleteFunc(t.d.Pending, func(p PendingTool) bool { return p.ID == b.ToolUseID })
		case "text":
			if strings.HasPrefix(b.Text, "[Request interrupted by user") {
				t.interrupted = true
				t.d.Pending = nil
			} else if r.Origin.Kind == "human" && !r.IsMeta {
				t.interrupted = false
				t.d.Prompts++
				t.d.LastPrompt = b.Text
				if t.d.FirstPrompt == "" {
					t.d.FirstPrompt = b.Text
				}
			}
			t.agentsDone(json.RawMessage(b.Text))
		}
	}
}

func (t *transcript) agentStarted(result json.RawMessage) {
	var agent struct {
		Status      string `json:"status"`
		AgentID     string `json:"agentId"`
		Description string `json:"description"`
	}
	if json.Unmarshal(result, &agent) == nil && agent.Status == "async_launched" && agent.AgentID != "" {
		t.agents[agent.AgentID] = agent.Description
	}
}

func (t *transcript) agentsDone(text []byte) {
	for _, m := range taskID.FindAllSubmatch(text, -1) {
		delete(t.agents, string(m[1]))
	}
}

func sessionID(path string) string {
	return strings.TrimSuffix(filepath.Base(path), ".jsonl")
}

func truncate(s string, n int) string {
	if r := []rune(s); len(r) > n {
		return strings.TrimSpace(string(r[:n-1])) + "…"
	}
	return s
}

func isRunning(pid int) bool {
	if pid <= 0 {
		return false
	}
	err := syscall.Kill(pid, 0)
	return err == nil || err == syscall.EPERM
}

func isDir(path string) bool {
	if isProtected(path) {
		return true // we cannot look without a question to the user
	}
	info, err := os.Stat(path)
	return err == nil && info.IsDir()
}

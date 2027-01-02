package main

import (
	"encoding/json"
	"fmt"
	"log"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// Paseo starts Claude Code for its chats. Its database tells which Claude
// session belongs to which Paseo chat. We only read it.

type paseoChat struct {
	SessionID string `json:"session_id"`
	AgentID   string `json:"agent_id"`
	Workspace string `json:"workspace"`
	Helper    int    `json:"helper"` // another agent started this one
}

// Archived chats and Paseo's own background chats are not in the list.
const paseoQuery = `
SELECT s.session_id, a.id AS agent_id,
  coalesce(json_extract(w.record_json, '$.title'), '') AS workspace,
  coalesce(json_extract(a.record_json, '$.labels') LIKE '%"paseo.parent-agent-id"%', 0) AS helper
FROM agent_provider_sessions s
JOIN agents a ON a.id = s.agent_id
LEFT JOIN workspaces w ON w.workspace_id = a.workspace_id
WHERE s.provider = 'claude' AND s.is_current = 1
  AND a.archived_at IS NULL AND a.internal = 0 AND a.background = 0`

type Paseo struct {
	dir   string
	state string               // size and time of the database files at the last read
	chats map[string]paseoChat // Claude session ID -> chat
}

// Chats returns the Paseo chats by Claude session ID. It is empty without Paseo.
func (p *Paseo) Chats() map[string]paseoChat {
	db := filepath.Join(p.dir, "paseo.db")
	state := ""
	for _, path := range []string{db, db + "-wal"} {
		if info, err := os.Stat(path); err == nil {
			state += fmt.Sprint(info.Size(), info.ModTime().UnixNano(), " ")
		}
	}
	if state == p.state {
		return p.chats
	}
	p.state = state
	if state == "" {
		p.chats = nil
		return nil
	}
	out, err := exec.Command("/usr/bin/sqlite3", "-readonly", "-json", db, paseoQuery).Output()
	if err != nil {
		log.Print("paseo: ", err) // keep the last list
		return p.chats
	}
	var rows []paseoChat
	if len(strings.TrimSpace(string(out))) > 0 { // no rows: sqlite3 prints nothing
		if err := json.Unmarshal(out, &rows); err != nil {
			log.Print("paseo: ", err)
			return p.chats
		}
	}
	p.chats = map[string]paseoChat{}
	for _, r := range rows {
		p.chats[r.SessionID] = r
	}
	return p.chats
}

// A chat that still works is not read: Paseo marks it as unread only at the end.
const paseoReadQuery = `
SELECT 1
FROM agent_provider_sessions s
JOIN agents a ON a.id = s.agent_id
WHERE s.provider = 'claude' AND s.is_current = 1 AND s.session_id = '%s'
  AND json_extract(a.record_json, '$.lastStatus') IN ('idle', 'error', 'closed')
  AND json_extract(a.record_json, '$.requiresAttention') = 0`

// IsRead reports if the user saw the last reply in Paseo. It is false when we do not know.
func (p *Paseo) IsRead(sessionID string) bool {
	query := fmt.Sprintf(paseoReadQuery, strings.ReplaceAll(sessionID, "'", "''"))
	out, err := exec.Command("/usr/bin/sqlite3", "-readonly", filepath.Join(p.dir, "paseo.db"), query).Output()
	if err != nil {
		log.Print("paseo: ", err)
		return false
	}
	return strings.TrimSpace(string(out)) == "1"
}

func (p *Paseo) chatURL(agentID string) (string, error) {
	server, err := os.ReadFile(filepath.Join(p.dir, "server-id"))
	if err != nil {
		return "", fmt.Errorf("could not read the Paseo server ID: %w", err)
	}
	return "paseo://h/" + url.PathEscape(strings.TrimSpace(string(server))) + "/agent/" + url.PathEscape(agentID), nil
}

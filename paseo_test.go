package main

import (
	"os/exec"
	"path/filepath"
	"testing"
)

func TestPaseoIsRead(t *testing.T) {
	dir := t.TempDir()
	sql := `CREATE TABLE agents (id TEXT, record_json TEXT);
CREATE TABLE agent_provider_sessions (agent_id TEXT, provider TEXT, session_id TEXT, is_current INTEGER);`
	for id, record := range map[string]string{
		"read":    `{"lastStatus":"idle","requiresAttention":false}`,
		"unread":  `{"lastStatus":"idle","requiresAttention":true}`,
		"working": `{"lastStatus":"running","requiresAttention":false}`,
		"changed": `{"lastStatus":"idle"}`, // a Paseo version without the field
	} {
		sql += "INSERT INTO agents VALUES ('" + id + "', '" + record + "');" +
			"INSERT INTO agent_provider_sessions VALUES ('" + id + "', 'claude', '" + id + "', 1);"
	}
	if out, err := exec.Command("/usr/bin/sqlite3", filepath.Join(dir, "paseo.db"), sql).CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	p := Paseo{dir: dir}
	for id, want := range map[string]bool{"read": true, "unread": false, "working": false, "changed": false, "missing": false, "it's": false} {
		if got := p.IsRead(id); got != want {
			t.Errorf("%s: got %v, want %v", id, got, want)
		}
	}
	if (&Paseo{dir: t.TempDir()}).IsRead("read") {
		t.Error("without a database: got true")
	}
}

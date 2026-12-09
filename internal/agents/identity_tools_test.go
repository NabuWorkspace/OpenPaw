package agents

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/openpaw/openpaw/internal/database"
)

func newIdentityTestManager(t *testing.T) (*Manager, *database.DB, string) {
	t.Helper()
	db, err := database.New(t.TempDir())
	if err != nil {
		t.Fatalf("open test db: %v", err)
	}
	t.Cleanup(func() { db.Close() })

	if _, err := db.Exec(
		"INSERT INTO agent_roles (id, slug, name, description, system_prompt, model, enabled, identity_initialized) VALUES ('a1', 'scout', 'Scout', '', '', 'sonnet', 1, 1)",
	); err != nil {
		t.Fatalf("insert agent role: %v", err)
	}

	dataDir := t.TempDir()
	m := &Manager{db: db, DataDir: dataDir, broadcast: func(string, interface{}) {}}
	agentDir := AgentDir(dataDir, "scout")
	if err := os.MkdirAll(agentDir, 0755); err != nil {
		t.Fatalf("create agent dir: %v", err)
	}
	return m, db, agentDir
}

func invokeIdentity(t *testing.T, m *Manager, name string, args map[string]interface{}) (string, bool) {
	t.Helper()
	h, ok := m.MakeIdentityToolHandlers("scout")[name]
	if !ok {
		t.Fatalf("tool %q not found", name)
	}
	raw, _ := json.Marshal(args)
	res := h(context.Background(), "", raw)
	return res.Output, res.IsError
}

func TestIdentityWriteAndReadRoundTrip(t *testing.T) {
	m, _, agentDir := newIdentityTestManager(t)

	body := "# Runbook\n\n## Lessons Learned\n- Ship the frontend before the binary.\n"
	if out, isErr := invokeIdentity(t, m, "my_identity_write", map[string]interface{}{
		"file": FileRunbook, "content": body,
	}); isErr {
		t.Fatalf("write failed: %s", out)
	}

	onDisk, err := os.ReadFile(filepath.Join(agentDir, FileRunbook))
	if err != nil {
		t.Fatalf("file was not written: %v", err)
	}
	if string(onDisk) != body {
		t.Errorf("on-disk content = %q, want %q", onDisk, body)
	}

	out, isErr := invokeIdentity(t, m, "my_identity_read", map[string]interface{}{"file": FileRunbook})
	if isErr {
		t.Fatalf("read failed: %s", out)
	}
	var got struct {
		Content string `json:"content"`
		Empty   bool   `json:"empty"`
		Purpose string `json:"purpose"`
	}
	json.Unmarshal([]byte(out), &got)
	if got.Content != body || got.Empty {
		t.Errorf("read back %q (empty=%v)", got.Content, got.Empty)
	}
	if got.Purpose == "" {
		t.Error("read returned no purpose, so the agent cannot explain the file to the user")
	}
}

// Append is the mode that matters for a runbook: an agent adding one lesson
// should not have to restate everything it already knew.
func TestIdentityWriteAppendPreservesExisting(t *testing.T) {
	m, _, agentDir := newIdentityTestManager(t)

	if err := os.WriteFile(filepath.Join(agentDir, FileRunbook), []byte("# Runbook\n\nOriginal rule.\n"), 0644); err != nil {
		t.Fatalf("seed runbook: %v", err)
	}

	if out, isErr := invokeIdentity(t, m, "my_identity_write", map[string]interface{}{
		"file": FileRunbook, "content": "New lesson.", "mode": "append",
	}); isErr {
		t.Fatalf("append failed: %s", out)
	}

	onDisk, _ := os.ReadFile(filepath.Join(agentDir, FileRunbook))
	if !strings.Contains(string(onDisk), "Original rule.") {
		t.Error("append discarded the existing content")
	}
	if !strings.Contains(string(onDisk), "New lesson.") {
		t.Error("append did not add the new content")
	}
}

// The enum in a tool schema is a hint, not a guarantee — models pass values
// outside it, and a filename is one "../" away from an arbitrary write to disk.
func TestIdentityToolsRefuseFilesOutsideTheAllowlist(t *testing.T) {
	m, _, agentDir := newIdentityTestManager(t)

	for _, name := range []string{
		"../../../etc/passwd",
		"../other-agent/SOUL.md",
		"/etc/hosts",
		"skills/evil/SKILL.md",
		"GOAL.md", // real file, but the gateway's — not this agent's to write
		"",
	} {
		if out, isErr := invokeIdentity(t, m, "my_identity_write", map[string]interface{}{
			"file": name, "content": "owned",
		}); !isErr {
			t.Errorf("write to %q was allowed: %s", name, out)
		}
		if out, isErr := invokeIdentity(t, m, "my_identity_read", map[string]interface{}{
			"file": name,
		}); !isErr {
			t.Errorf("read of %q was allowed: %s", name, out)
		}
	}

	// Nothing should have escaped the agent's own directory.
	if entries, err := os.ReadDir(agentDir); err == nil {
		for _, e := range entries {
			if identityFilePurpose(e.Name()) == "" {
				t.Errorf("unexpected file created in the agent dir: %s", e.Name())
			}
		}
	}
}

// These files are concatenated into the system prompt on every message, so an
// agent that writes an essay into one pays for it on every request forever.
func TestIdentityWriteEnforcesSizeCap(t *testing.T) {
	m, _, agentDir := newIdentityTestManager(t)

	out, isErr := invokeIdentity(t, m, "my_identity_write", map[string]interface{}{
		"file": FileSoul, "content": strings.Repeat("x", identityFileWriteCap+1),
	})
	if !isErr {
		t.Fatalf("oversized write was allowed: %s", out)
	}
	if _, err := os.Stat(filepath.Join(agentDir, FileSoul)); !os.IsNotExist(err) {
		t.Error("the oversized content was written despite the refusal")
	}
}

func TestIdentityWriteClearsCachedProviderSessions(t *testing.T) {
	m, _, _ := newIdentityTestManager(t)
	m.db.PutProviderSession("t1", "scout", "claude-code", "sess-scout")
	m.db.PutProviderSession("t1", "chief", "claude-code", "sess-chief")

	if out, isErr := invokeIdentity(t, m, "my_identity_write", map[string]interface{}{
		"file": FileRunbook, "content": "# Updated\n",
	}); isErr {
		t.Fatalf("write failed: %s", out)
	}

	if got := m.db.GetProviderSession("t1", "scout", "claude-code"); got != "" {
		t.Errorf("scout session should be cleared after identity write, got %q", got)
	}
	if got := m.db.GetProviderSession("t1", "chief", "claude-code"); got != "sess-chief" {
		t.Errorf("other agent's session should stay intact, got %q", got)
	}
}

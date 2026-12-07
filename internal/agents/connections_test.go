package agents

import (
	"context"
	"database/sql"
	"os"
	"path/filepath"
	"strings"
	"testing"

	llm "github.com/openpaw/openpaw/internal/llm"
)

// Only the chief, in a live chat, may write to the Brain. Teammates and
// scheduled runs read it but get its write tools blocked.
func TestBrainWritesOnlyForChiefInLiveChat(t *testing.T) {
	m, db, _ := newIdentityTestManager(t)
	db.Exec("INSERT INTO agent_roles (id, slug, name, system_prompt, enabled) VALUES ('c1', 'chief', 'Chief', '', 1)")

	run := func(ctx context.Context, slug string, teammate bool) llm.AgentConfig {
		var cfg llm.AgentConfig
		m.applyConnections(ctx, &cfg, slug, teammate)
		return cfg
	}
	live := context.Background()

	chief := run(live, "chief", false)
	if len(chief.MCPDenyTools) != 0 || !strings.Contains(chief.System, "only one who writes") {
		t.Errorf("chief in live chat should write: deny=%v", chief.MCPDenyTools)
	}
	for name, cfg := range map[string]llm.AgentConfig{
		"chief as teammate": run(live, "chief", true),
		"chief scheduled":   run(WithUnattended(live), "chief", false),
		"scout":             run(live, "scout", false),
	} {
		if len(cfg.MCPDenyTools[brainServer]) == 0 {
			t.Errorf("%s: Brain writes not blocked", name)
		}
	}

	// A saved empty list means "no connections", not "use the preset".
	SetAgentMCPServers(db, "chief", nil)
	if got := run(live, "chief", false); len(got.MCPServers) != 0 || got.System != "" {
		t.Errorf("cleared connections still applied: %v", got.MCPServers)
	}
}

// Upgrading must not silently drop what the old memory and knowledge stores held.
func TestArchiveLegacyKnowledgeKeepsMemoriesAndDocs(t *testing.T) {
	_, db, _ := newIdentityTestManager(t)
	dataDir := t.TempDir()

	memPath := filepath.Join(dataDir, "agents", "scout", "memory.db")
	os.MkdirAll(filepath.Dir(memPath), 0755)
	mdb, err := sql.Open("sqlite3", memPath)
	if err != nil {
		t.Fatal(err)
	}
	mdb.Exec("CREATE TABLE memories (content TEXT, category TEXT, importance INTEGER, archived INTEGER, created_at DATETIME)")
	mdb.Exec("INSERT INTO memories VALUES ('Prefers Postmark', 'preference', 9, 0, CURRENT_TIMESTAMP), ('old', 'x', 1, 1, CURRENT_TIMESTAMP)")
	mdb.Close()

	os.MkdirAll(filepath.Join(dataDir, "context"), 0755)
	os.WriteFile(filepath.Join(dataDir, "context", "abc.md"), []byte("# PRD"), 0644)
	db.Exec("INSERT INTO context_files (id, name, filename, created_at, updated_at) VALUES ('f1', 'Launch PRD', 'abc.md', CURRENT_TIMESTAMP, CURRENT_TIMESTAMP)")
	db.Exec("INSERT OR REPLACE INTO settings (key, value) VALUES ('about_you', 'I build in Go.')")

	ArchiveLegacyKnowledge(db, dataDir)

	notes, _ := os.ReadFile(filepath.Join(dataDir, "agents", "scout", "MEMORY-archive.md"))
	if !strings.Contains(string(notes), "Prefers Postmark") || strings.Contains(string(notes), "] old") {
		t.Errorf("memory archive = %q", notes)
	}
	knowledge := filepath.Join(dataDir, "workspaces", "00000000-0000-0000-0000-000000000001", "files", "Knowledge")
	if doc, _ := os.ReadFile(filepath.Join(knowledge, "Launch PRD.md")); string(doc) != "# PRD" {
		t.Errorf("context doc not copied: %q", doc)
	}
	if about, _ := os.ReadFile(filepath.Join(knowledge, "About You.md")); string(about) != "I build in Go." {
		t.Errorf("about you not copied: %q", about)
	}
}

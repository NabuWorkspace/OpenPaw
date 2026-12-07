package agents

import (
	"database/sql"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/openpaw/openpaw/internal/database"
	"github.com/openpaw/openpaw/internal/logger"
)

// ArchiveLegacyKnowledge runs once per install on the way to 2.1, which drops
// per-agent memory databases, knowledge documents and About You in favour of
// the Brain plus plain files. Nothing is deleted: memories become
// MEMORY-archive.md in each agent's folder, and documents plus About You are
// copied into each workspace's Team folder under Knowledge/.
func ArchiveLegacyKnowledge(db *database.DB, dataDir string) {
	const marker = "legacy_knowledge_archived"
	var done string
	if db.QueryRow("SELECT value FROM settings WHERE key = ?", marker).Scan(&done) == nil {
		return
	}
	archiveMemories(dataDir)
	archiveContextFiles(db, dataDir)
	// Old installs created these in every agent folder; drop them if empty
	// (os.Remove refuses a non-empty dir, so nothing with content is lost).
	for _, sub := range []string{"memory", "skills"} {
		dirs, _ := filepath.Glob(filepath.Join(dataDir, "agents", "*", sub))
		for _, d := range dirs {
			os.Remove(d)
		}
	}
	db.Exec("INSERT OR REPLACE INTO settings (key, value) VALUES (?, '1')", marker)
}

func archiveMemories(dataDir string) {
	dbs, _ := filepath.Glob(filepath.Join(dataDir, "agents", "*", "memory.db"))
	for _, path := range dbs {
		out := filepath.Join(filepath.Dir(path), "MEMORY-archive.md")
		if _, err := os.Stat(out); err == nil {
			continue
		}
		mdb, err := sql.Open("sqlite3", path+"?mode=ro")
		if err != nil {
			continue
		}
		rows, err := mdb.Query("SELECT category, importance, content FROM memories WHERE archived = 0 ORDER BY importance DESC, created_at")
		if err != nil {
			mdb.Close()
			continue
		}
		var b strings.Builder
		n := 0
		for rows.Next() {
			var cat, content string
			var imp int
			if rows.Scan(&cat, &imp, &content) == nil {
				fmt.Fprintf(&b, "- [%s, %d] %s\n", cat, imp, strings.ReplaceAll(strings.TrimSpace(content), "\n", " "))
				n++
			}
		}
		rows.Close()
		mdb.Close()
		if n > 0 {
			os.WriteFile(out, []byte("# Memories (archived in 2.1)\n\nOpenPaw 2.1 keeps an agent's working notes in RUNBOOK.md and long-term facts in the Brain. These were in the old memory database.\n\n"+b.String()), 0644)
			logger.Info("Archived %d memories to %s", n, out)
		}
	}
}

func archiveContextFiles(db *database.DB, dataDir string) {
	teamKnowledge := func(wsID string) string {
		dir := filepath.Join(dataDir, "workspaces", wsID, "files", "Knowledge")
		os.MkdirAll(dir, 0755)
		return dir
	}

	rows, err := db.Query("SELECT name, filename, COALESCE(workspace_id, ?) FROM context_files", database.DefaultWorkspaceID)
	if err == nil {
		type doc struct{ name, file, ws string }
		var docs []doc
		for rows.Next() {
			var d doc
			if rows.Scan(&d.name, &d.file, &d.ws) == nil {
				docs = append(docs, d)
			}
		}
		rows.Close()
		for _, d := range docs {
			src := filepath.Join(dataDir, "context", filepath.Base(d.file))
			name := filepath.Base(d.name)
			if filepath.Ext(name) == "" {
				name += filepath.Ext(d.file)
			}
			copyIfAbsent(src, filepath.Join(teamKnowledge(d.ws), name))
		}
	}

	var about string
	if db.QueryRow("SELECT value FROM settings WHERE key = 'about_you'").Scan(&about) == nil && strings.TrimSpace(about) != "" {
		dst := filepath.Join(teamKnowledge(database.DefaultWorkspaceID), "About You.md")
		if _, err := os.Stat(dst); err != nil {
			os.WriteFile(dst, []byte(about), 0644)
		}
	}
}

func copyIfAbsent(src, dst string) {
	if _, err := os.Stat(dst); err == nil {
		return
	}
	in, err := os.Open(src)
	if err != nil {
		return
	}
	defer in.Close()
	out, err := os.Create(dst)
	if err != nil {
		return
	}
	defer out.Close()
	io.Copy(out, in)
}

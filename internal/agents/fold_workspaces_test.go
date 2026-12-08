package agents

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/openpaw/openpaw/internal/database"
)

func TestFoldWorkspaces(t *testing.T) {
	dataDir := t.TempDir()
	db, err := database.New(dataDir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	def := database.DefaultWorkspaceID
	db.Exec("INSERT INTO workspaces (id, name) VALUES ('ws2', 'Side Project')")
	db.Exec("INSERT INTO chat_threads (id, title, workspace_id, is_room) VALUES ('r1', 'Team', ?, 1), ('r2', 'Team', 'ws2', 1)", def)
	db.Exec("INSERT INTO todo_lists (id, name, workspace_id) VALUES ('l2', 'L', 'ws2')")
	src := filepath.Join(dataDir, "workspaces", "ws2", "files")
	os.MkdirAll(src, 0755)
	os.WriteFile(filepath.Join(src, "notes.md"), []byte("hi"), 0644)

	FoldWorkspaces(db, dataDir)

	var n int
	db.QueryRow("SELECT COUNT(*) FROM workspaces").Scan(&n)
	if n != 1 {
		t.Fatalf("workspaces left = %d, want 1", n)
	}
	db.QueryRow("SELECT COUNT(*) FROM chat_threads WHERE workspace_id = ? AND is_room = 1", def).Scan(&n)
	if n != 1 {
		t.Fatalf("rooms in Default = %d, want 1", n)
	}
	db.QueryRow("SELECT COUNT(*) FROM chat_threads WHERE workspace_id = ?", def).Scan(&n)
	if n != 2 {
		t.Fatalf("chats in Default = %d, want 2", n)
	}
	db.QueryRow("SELECT COUNT(*) FROM todo_lists WHERE workspace_id = ?", def).Scan(&n)
	if n != 1 {
		t.Fatalf("lists in Default = %d, want 1", n)
	}
	if _, err := os.Stat(filepath.Join(dataDir, "workspaces", def, "files", "Side Project", "notes.md")); err != nil {
		t.Fatalf("files not moved: %v", err)
	}
	FoldWorkspaces(db, dataDir) // second run is a no-op
}

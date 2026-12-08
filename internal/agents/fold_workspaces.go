package agents

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/openpaw/openpaw/internal/database"
	"github.com/openpaw/openpaw/internal/logger"
)

// FoldWorkspaces runs on every start and is a no-op once only Default is left.
// 3.0 has one team and one room, so any other workspace from an older install
// is merged into Default: its chats become past chats, its lists, attached
// folders and inbox posts move over, workspace-only agents and schedules become
// team-wide, and its Team folder moves under Default's as a subfolder.
func FoldWorkspaces(db *database.DB, dataDir string) {
	def := database.DefaultWorkspaceID
	rows, err := db.Query("SELECT id, name FROM workspaces WHERE id <> ?", def)
	if err != nil {
		return
	}
	type ws struct{ id, name string }
	var others []ws
	for rows.Next() {
		var w ws
		if rows.Scan(&w.id, &w.name) == nil {
			others = append(others, w)
		}
	}
	rows.Close()

	root := filepath.Join(dataDir, "workspaces")
	for _, w := range others {
		db.Exec("UPDATE chat_threads SET is_room = 0 WHERE workspace_id = ? AND is_room = 1", w.id)
		for _, tbl := range []string{"chat_threads", "todo_lists", "workspace_directories", "notifications"} {
			db.Exec("UPDATE "+tbl+" SET workspace_id = ? WHERE workspace_id = ?", def, w.id)
		}
		for _, tbl := range []string{"agent_roles", "schedules"} {
			db.Exec("UPDATE "+tbl+" SET workspace_id = NULL WHERE workspace_id = ?", w.id)
		}
		moveFiles(filepath.Join(root, w.id, "files"), filepath.Join(root, def, "files"), w.name)
		os.RemoveAll(filepath.Join(root, w.id))
		db.Exec("DELETE FROM workspaces WHERE id = ?", w.id)
		logger.Info("Folded workspace %q into the team", w.name)
	}
	db.Exec("UPDATE settings SET value = ? WHERE key = 'active_workspace_id'", def)
}

// moveFiles renames src into dstParent/<name>, picking a free name. Empty or
// missing src is skipped.
func moveFiles(src, dstParent, name string) {
	entries, err := os.ReadDir(src)
	if err != nil || len(entries) == 0 {
		return
	}
	name = strings.NewReplacer("/", "-", "\\", "-").Replace(strings.TrimSpace(name))
	if name == "" || name == "." || name == ".." {
		name = "Workspace"
	}
	os.MkdirAll(dstParent, 0755)
	dst := filepath.Join(dstParent, name)
	for i := 2; ; i++ {
		if _, err := os.Stat(dst); os.IsNotExist(err) {
			break
		}
		dst = filepath.Join(dstParent, fmt.Sprintf("%s %d", name, i))
	}
	if err := os.Rename(src, dst); err != nil {
		logger.Warn("could not move workspace files %s: %v", src, err)
	}
}

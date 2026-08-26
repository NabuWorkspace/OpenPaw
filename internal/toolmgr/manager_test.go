package toolmgr

import (
	"net"
	"path/filepath"
	"testing"

	"github.com/openpaw/openpaw/internal/database"
)

func TestAllocatePortSkipsOccupiedPort(t *testing.T) {
	occupied, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	defer occupied.Close()

	port := occupied.Addr().(*net.TCPAddr).Port
	if port == 65535 {
		t.Skip("ephemeral listener used the last available TCP port")
	}
	manager := &Manager{
		tools:    make(map[string]*RunningTool),
		nextPort: port,
	}

	got, err := manager.allocatePort()
	if err != nil {
		t.Fatalf("allocatePort: %v", err)
	}
	if got == port {
		t.Fatalf("allocatePort returned occupied port %d", port)
	}
	if got <= port {
		t.Fatalf("allocatePort = %d, want a port above %d", got, port)
	}
}

func TestStartupToolIDsIncludesAttachedServices(t *testing.T) {
	db, err := database.New(filepath.Join(t.TempDir(), "data"))
	if err != nil {
		t.Fatalf("open database: %v", err)
	}
	defer db.Close()

	for _, tool := range []struct {
		id, owner string
		enabled   bool
	}{
		{"enabled", "", true},
		{"owned", "agent", false},
		{"granted", "", false},
		{"disabled", "", false},
	} {
		if _, err := db.Exec(
			"INSERT INTO tools (id, name, enabled, owner_agent_slug) VALUES (?, ?, ?, ?)",
			tool.id, tool.id, tool.enabled, tool.owner,
		); err != nil {
			t.Fatalf("insert %s: %v", tool.id, err)
		}
	}
	if _, err := db.Exec(
		"INSERT INTO agent_tool_access (id, agent_role_slug, tool_id) VALUES ('grant', 'agent', 'granted')",
	); err != nil {
		t.Fatalf("attach service: %v", err)
	}

	ids, err := (&Manager{db: db}).startupToolIDs()
	if err != nil {
		t.Fatalf("startup service ids: %v", err)
	}
	want := map[string]bool{"enabled": true, "owned": true, "granted": true}
	for _, id := range ids {
		if !want[id] {
			t.Fatalf("unexpected startup service %q", id)
		}
		delete(want, id)
	}
	if len(want) != 0 {
		t.Fatalf("startup services missing %v", want)
	}
}

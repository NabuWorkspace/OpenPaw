package agents

import (
	"strings"
	"testing"
	"time"
)

func TestTeammateJoinsChatWithContextAndVisibleReply(t *testing.T) {
	db, _ := newDatabaseToolsTestDB(t)
	if err := SeedPresetRoles(db, t.TempDir(), nil); err != nil {
		t.Fatal(err)
	}
	var events []string
	m := NewManager(db, func(kind string, _ interface{}) { events = append(events, kind) })

	db.Exec("INSERT INTO chat_threads (id, title) VALUES ('t1', 'x')")
	base := time.Now().UTC()
	db.Exec("INSERT INTO chat_messages (id, thread_id, role, content, agent_role_slug, created_at) VALUES ('m1','t1','user','Plan the launch','',?)", base)
	db.Exec("INSERT INTO chat_messages (id, thread_id, role, content, agent_role_slug, created_at) VALUES ('m2','t1','assistant','On it','chief',?)", base.Add(time.Second))

	tr := threadTranscript(m, "t1", 12)
	if !strings.Contains(tr, "User:\n> Plan the launch\n\nChief:\n> On it") {
		t.Fatalf("transcript out of order or unnamed:\n%s", tr)
	}

	id := m.postTeammateMessage("t1", "critic", &subAgentResult{text: "Cut scope."})
	var slug string
	db.QueryRow("SELECT agent_role_slug FROM chat_messages WHERE id = ?", id).Scan(&slug)
	var member int
	db.QueryRow("SELECT COUNT(*) FROM thread_members WHERE thread_id='t1' AND agent_role_slug='critic'").Scan(&member)
	if slug != "critic" || member != 1 {
		t.Fatalf("reply slug=%q member=%d", slug, member)
	}
	if strings.Join(events, ",") != "thread_member_joined,agent_status" {
		t.Fatalf("events = %v", events)
	}
}

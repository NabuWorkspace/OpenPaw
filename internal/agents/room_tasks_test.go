package agents

import (
	"context"
	"strings"
	"testing"
	"time"

	llm "github.com/openpaw/openpaw/internal/llm"
)

func TestSyncRoomTasksAddsAndTicksOff(t *testing.T) {
	db, _ := newDatabaseToolsTestDB(t)
	m := NewManager(db, func(string, interface{}) {})
	db.Exec("INSERT INTO chat_threads (id, title, is_room) VALUES ('room', 'Team', 1)")
	at := time.Now().UTC()
	say := func(id, role, slug, text string) {
		at = at.Add(time.Second)
		db.Exec("INSERT INTO chat_messages (id, thread_id, role, content, agent_role_slug, created_at) VALUES (?, 'room', ?, ?, ?, ?)", id, role, text, slug, at)
	}
	say("m1", "user", "", "I have added tracking to the bridge page")
	say("m2", "assistant", "hermes", "Good. Two things still open: verify the opt-in email and add the Search Console property.")

	calls := 0
	var lastPrompt string
	reply := `{"add":[{"title":"Verify the opt-in email","notes":"Enki"},{"title":"Add Search Console property","notes":"Enki"}],"done":[]}`
	fake := func(_ context.Context, prompt string) (string, *llm.UsageInfo, error) {
		calls++
		lastPrompt = prompt
		return "```json\n" + reply + "\n```", nil, nil
	}
	if err := m.syncRoomTasksWith("room", fake); err != nil {
		t.Fatal(err)
	}
	var n int
	db.QueryRow("SELECT COUNT(*) FROM todo_items i JOIN todo_lists l ON l.id = i.list_id WHERE l.name = 'Team' AND i.completed = 0").Scan(&n)
	if n != 2 || !strings.Contains(lastPrompt, "Two things still open") {
		t.Fatalf("open Team tasks = %d, prompt:\n%s", n, lastPrompt)
	}

	// Nothing new: no call.
	m.syncRoomTasksWith("room", fake)
	if calls != 1 {
		t.Fatalf("synced old messages again: %d calls", calls)
	}

	// A later message finishes one; only the new message is sent.
	var id string
	db.QueryRow("SELECT id FROM todo_items WHERE title = 'Verify the opt-in email'").Scan(&id)
	say("m3", "user", "", "The opt-in email is verified and landing in the inbox now.")
	reply = `{"add":[],"done":["` + id + `","not-a-real-id"]}`
	if err := m.syncRoomTasksWith("room", fake); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(lastPrompt, "Two things still open") || !strings.Contains(lastPrompt, id) {
		t.Fatalf("second sync prompt wrong:\n%s", lastPrompt)
	}
	var done int
	db.QueryRow("SELECT completed FROM todo_items WHERE id = ?", id).Scan(&done)
	if done != 1 {
		t.Fatal("task not ticked off")
	}
}

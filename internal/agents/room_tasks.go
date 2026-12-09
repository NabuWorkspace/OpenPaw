package agents

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	llm "github.com/openpaw/openpaw/internal/llm"
	"github.com/openpaw/openpaw/internal/logger"
)

// roomTasksList is where tasks picked up from the room land.
const roomTasksList = "Team"

const roomTasksPrompt = `You keep a team's task list in sync with its chat room.

## Open tasks
%s

## New messages in the room
%s

Reply with JSON only, no prose:
{"add":[{"title":"...","notes":"..."}],"done":["<open task id>"]}

- add: concrete action items from the new messages that are still to do: things the user asked for, things someone committed to, or open blockers someone named ("two things still open: X and Y"). Title: short imperative, under 80 characters; prefix with "[CASH] " or "[PLAY] " when the lane is clear. Notes: one line saying who owns it and any key detail.
- Skip anything already in the open tasks, even if worded differently. Skip chit-chat, questions answered on the spot, work finished in the same messages, and tentative offers the user has NOT accepted ("want me to draft X?", "should I start Y?").
- done: ids of open tasks that the new messages clearly say are finished or no longer needed.
- Nothing to change: {"add":[],"done":[]}`

type oneShotFunc func(ctx context.Context, prompt string) (string, *llm.UsageInfo, error)

// SyncRoomTasks reads new room messages and adds the tasks they mention to the
// Team list, ticking off ones they say are done. It runs in the background
// after every reply, one sync per room at a time, so every teammate (Hermes
// included, which has no todo tools) feeds the Tasks page.
func (m *Manager) SyncRoomTasks(threadID string) {
	utility := m.UtilityProvider() // never agy for one-shots
	if utility == nil {
		return
	}
	err := m.syncRoomTasksWith(threadID, func(ctx context.Context, prompt string) (string, *llm.UsageInfo, error) {
		ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
		defer cancel()
		return utility.RunOneShot(ctx, utility.ResolveModel(m.GatewayModel, llm.ModelSonnet), "", prompt)
	})
	if err != nil {
		logger.Warn("room task sync failed for %s: %v", threadID, err)
	}
}

func (m *Manager) syncRoomTasksWith(threadID string, oneShot oneShotFunc) error {
	if _, busy := m.taskSyncGuard.LoadOrStore(threadID, true); busy {
		m.taskSyncAgain.Store(threadID, true) // the running sync picks it up
		return nil
	}
	defer m.taskSyncGuard.Delete(threadID)
	for {
		m.taskSyncAgain.Delete(threadID)
		if err := m.syncRoomTasksOnce(threadID, oneShot); err != nil {
			return err
		}
		if _, again := m.taskSyncAgain.Load(threadID); !again {
			return nil
		}
	}
}

func (m *Manager) syncRoomTasksOnce(threadID string, oneShot oneShotFunc) error {
	key := "room_tasks_through:" + threadID
	var through string
	m.db.QueryRow("SELECT value FROM settings WHERE key = ?", key).Scan(&through)

	// First run: only the recent conversation, not the whole history.
	cols := `SELECT m.id, m.role, m.content, COALESCE(ar.name, m.agent_role_slug), m.agent_role_slug
		 FROM chat_messages m LEFT JOIN agent_roles ar ON ar.slug = m.agent_role_slug`
	query := cols + ` WHERE m.thread_id = ? ORDER BY m.created_at DESC, m.id DESC LIMIT 10`
	args := []interface{}{threadID}
	if through != "" {
		query = cols + ` WHERE m.thread_id = ? AND (m.created_at, m.id) > (SELECT created_at, id FROM chat_messages WHERE id = ?)
		 ORDER BY m.created_at ASC, m.id ASC LIMIT 20`
		args = append(args, through)
	}
	rows, err := m.db.Query(query, args...)
	if err != nil {
		return err
	}
	type msg struct{ id, role, text, author, slug string }
	var msgs []msg
	for rows.Next() {
		var x msg
		if rows.Scan(&x.id, &x.role, &x.text, &x.author, &x.slug) == nil {
			msgs = append(msgs, x)
		}
	}
	rows.Close()
	if through == "" { // fetched newest first
		for i, j := 0, len(msgs)-1; i < j; i, j = i+1, j-1 {
			msgs[i], msgs[j] = msgs[j], msgs[i]
		}
	}
	var transcript strings.Builder
	var lastID, lastAgent string
	chars := 0
	for _, x := range msgs {
		author := x.author
		if x.role == "user" || author == "" {
			author = "User"
		} else {
			lastAgent = x.slug
		}
		fmt.Fprintf(&transcript, "[%s]: %s\n\n", author, trimTaskText(x.text, 3000))
		chars += len(x.text)
		lastID = x.id
	}
	if lastID == "" {
		return nil
	}
	advance := func() {
		if through == "" {
			m.db.Exec("INSERT INTO settings (id, key, value) VALUES (?, ?, ?) ON CONFLICT(key) DO UPDATE SET value = excluded.value", uuid.New().String(), key, lastID)
		} else {
			m.db.Exec("UPDATE settings SET value = ? WHERE key = ? AND value = ?", lastID, key, through)
		}
	}
	if chars < 30 { // "thanks", "ok": nothing to track
		advance()
		return nil
	}

	listID := m.ensureRoomTasksList()
	open, openIDs := m.openTasksForPrompt()
	out, usage, err := oneShot(context.Background(), fmt.Sprintf(roomTasksPrompt, open, transcript.String()))
	if err != nil {
		return err
	}
	var plan struct {
		Add []struct {
			Title string `json:"title"`
			Notes string `json:"notes"`
		} `json:"add"`
		Done []string `json:"done"`
	}
	if i, j := strings.Index(out, "{"), strings.LastIndex(out, "}"); i >= 0 && j > i {
		out = out[i : j+1]
	}
	if err := json.Unmarshal([]byte(out), &plan); err != nil {
		return fmt.Errorf("task sync reply wasn't JSON: %w", err)
	}

	if lastAgent == "" {
		lastAgent = "chief"
	}
	tools := MakeTodoToolHandlers(m.db, lastAgent, m.broadcast)
	for _, t := range plan.Add {
		if t.Title = strings.TrimSpace(t.Title); t.Title == "" {
			continue
		}
		in, _ := json.Marshal(map[string]string{"list_id": listID, "title": t.Title, "notes": strings.TrimSpace(t.Notes)})
		tools["todo_add_item"](context.Background(), "", in)
	}
	for _, id := range plan.Done {
		if !openIDs[id] {
			continue // only ids we showed it
		}
		in, _ := json.Marshal(map[string]string{"item_id": id, "note": "Marked done from the team room"})
		tools["todo_check_item"](context.Background(), "", in)
	}
	if usage != nil {
		m.db.Exec("UPDATE system_stats SET value = value + ? WHERE key = 'live_cost_usd'", usage.CostUSD)
	}
	advance()
	return nil
}

// ensureRoomTasksList returns the Team list's id, creating it on first use.
func (m *Manager) ensureRoomTasksList() string {
	var id string
	if m.db.QueryRow("SELECT id FROM todo_lists WHERE name = ? ORDER BY created_at LIMIT 1", roomTasksList).Scan(&id) == nil {
		return id
	}
	id = uuid.New().String()
	m.db.Exec("INSERT INTO todo_lists (id, name, description, sort_order) VALUES (?, ?, 'Tasks the team picks up from the room', -1)", id, roomTasksList)
	m.broadcast("todo_updated", map[string]interface{}{"type": "list_created", "list_id": id})
	return id
}

// openTasksForPrompt lists every open task (any list) for dedupe and ticking off.
func (m *Manager) openTasksForPrompt() (string, map[string]bool) {
	ids := map[string]bool{}
	rows, err := m.db.Query(`SELECT i.id, i.title, l.name FROM todo_items i JOIN todo_lists l ON l.id = i.list_id
		WHERE i.completed = 0 ORDER BY i.created_at DESC LIMIT 60`)
	if err != nil {
		return "(none)", ids
	}
	defer rows.Close()
	var b strings.Builder
	for rows.Next() {
		var id, title, list string
		if rows.Scan(&id, &title, &list) == nil {
			fmt.Fprintf(&b, "- [%s] %s (list: %s)\n", id, title, list)
			ids[id] = true
		}
	}
	if b.Len() == 0 {
		return "(none)", ids
	}
	return b.String(), ids
}

func trimTaskText(s string, max int) string {
	if r := []rune(s); len(r) > max {
		return string(r[:max]) + "…"
	}
	return s
}

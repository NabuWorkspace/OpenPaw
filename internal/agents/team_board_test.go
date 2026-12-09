package agents

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestTeamBoardSnapshotAggregatesWholeOperation(t *testing.T) {
	db, wsID := newDatabaseToolsTestDB(t)
	if err := SeedPresetRoles(db, t.TempDir(), nil); err != nil {
		t.Fatal(err)
	}

	// Seed a running and a failed delegation
	now := time.Now().UTC()
	db.Exec(
		`INSERT INTO subagent_tasks (id, thread_id, parent_agent_slug, agent_slug, task_description, status, started_at, created_at)
		 VALUES ('sub-run', 't1', 'chief', 'scout', 'Check competitor launch', 'running', ?, ?)`,
		now, now,
	)
	db.Exec(
		`INSERT INTO subagent_tasks (id, thread_id, parent_agent_slug, agent_slug, task_description, status, error, started_at, completed_at, created_at)
		 VALUES ('sub-fail', 't1', 'chief', 'foreman', 'Ship release', 'failed', 'timed out', ?, ?, ?)`,
		now.Add(-10*time.Minute), now.Add(-5*time.Minute), now.Add(-10*time.Minute),
	)

	// Seed a todo item and an unread inbox post
	db.Exec(`INSERT INTO todo_lists (id, name, description, workspace_id) VALUES ('l1', 'Team', 'Team board', ?)`, wsID)
	db.Exec(`INSERT INTO todo_items (id, list_id, title, notes, completed, in_progress, started_by_agent_slug) VALUES ('td1', 'l1', '[CASH] Add SalesFunnels free tier', 'Blocker', 0, 1, 'foreman')`)
	db.Exec(`INSERT INTO notifications (id, title, body, priority, source_agent_slug, source_type, workspace_id, read, dismissed) VALUES ('n1', 'Morning brief', 'Cash first', 'high', 'chief', 'schedule', ?, 0, 0)`, wsID)

	// Seed a build dispatch + mock Build server
	db.Exec(`INSERT INTO build_dispatches (id, dedupe_key, session_id, title, cwd, harness, agent_role_slug, thread_id) VALUES ('bd1', 'k1', 'sess-1', 'Fix SalesFunnels bridge', '/Users/test/Work/sf', 'claude', 'chief', 't1')`)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/sessions" {
			json.NewEncoder(w).Encode([]map[string]interface{}{
				{
					"id":        "sess-1",
					"title":     "Fix SalesFunnels bridge",
					"cwd":       "/Users/test/Work/sf",
					"harness":   "claude",
					"status":    "waiting",
					"archived":  false,
					"updatedAt": now.Format(time.RFC3339),
					"summary": map[string]string{
						"state":     "waiting_on_user",
						"direction": "Ready for review",
						"latest":    "Needs approval on free-tier gate",
					},
				},
			})
			return
		}
		http.NotFound(w, r)
	}))
	defer srv.Close()

	mgr := NewManager(db, func(string, interface{}) {})
	mgr.Build = &BuildClient{BaseURL: srv.URL, http: srv.Client()}
	mgr.liveSubAgents.Store("sub-run", LiveSubAgent{ThreadID: "t1", SubAgentID: "sub-run", AgentSlug: "scout", AgentName: "Scout"})

	handler := mgr.MakeTeamBoardToolHandlers(wsID)["team_board"]
	res := handler(context.Background(), "", json.RawMessage(`{}`))
	if res.IsError {
		t.Fatalf("team_board failed: %s", res.Output)
	}

	var out struct {
		Roster      []boardRosterItem `json:"roster"`
		Delegations struct {
			RunningCount int                   `json:"running_count"`
			Recent       []boardDelegationItem `json:"recent"`
		} `json:"delegations"`
		Build struct {
			Reachable bool                `json:"reachable"`
			Sessions  []boardBuildSession `json:"sessions"`
		} `json:"build"`
		Todos struct {
			OpenCount       int             `json:"open_count"`
			InProgressCount int             `json:"in_progress_count"`
			Items           []boardTodoItem `json:"items"`
		} `json:"todos"`
		Inbox struct {
			UnreadCount int              `json:"unread_count"`
			Recent      []boardInboxItem `json:"recent"`
		} `json:"inbox"`
		Schedules []boardScheduleItem `json:"schedules"`
	}
	if err := json.Unmarshal([]byte(res.Output), &out); err != nil {
		t.Fatalf("decode team_board JSON: %v\nraw: %s", err, res.Output)
	}

	if len(out.Roster) != len(PresetRoles) {
		t.Errorf("roster len = %d, want %d", len(out.Roster), len(PresetRoles))
	}
	if out.Delegations.RunningCount != 1 || len(out.Delegations.Recent) != 2 {
		t.Errorf("delegations = %+v, want 1 running and 2 recent", out.Delegations)
	}
	if !out.Build.Reachable || len(out.Build.Sessions) != 1 || out.Build.Sessions[0].DispatchedBy != "chief" {
		t.Errorf("build = %+v, want reachable session dispatched by chief", out.Build)
	}
	if out.Todos.OpenCount != 1 || out.Todos.InProgressCount != 1 {
		t.Errorf("todos = %+v, want 1 open and 1 in_progress", out.Todos)
	}
	if out.Inbox.UnreadCount != 1 || len(out.Inbox.Recent) != 1 {
		t.Errorf("inbox = %+v, want 1 unread", out.Inbox)
	}
	if len(out.Schedules) != 1 || out.Schedules[0].Name != "Morning brief" {
		t.Errorf("schedules = %+v, want Morning brief", out.Schedules)
	}
}

func TestIsChiefRole(t *testing.T) {
	db, _ := newDatabaseToolsTestDB(t)
	if err := SeedPresetRoles(db, t.TempDir(), nil); err != nil {
		t.Fatal(err)
	}
	if !isChiefRole(db, "chief") {
		t.Error("expected chief to be recognized as chief role")
	}
	if isChiefRole(db, "scout") {
		t.Error("expected scout not to be recognized as chief role")
	}
}

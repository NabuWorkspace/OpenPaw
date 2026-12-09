package agents

import (
	"context"
	"database/sql"
	"encoding/json"
	"sort"
	"strings"
	"time"

	"github.com/openpaw/openpaw/internal/database"
	llm "github.com/openpaw/openpaw/internal/llm"
)

// isChiefRole reports whether slug is the Chief of Staff: either the preset
// chief slug or the first enabled agent by sort order (matching default routing).
func isChiefRole(db *database.DB, slug string) bool {
	if slug == "" {
		return false
	}
	if slug == PresetRoles[0].Slug {
		return true
	}
	if db == nil {
		return false
	}
	var first string
	db.QueryRow("SELECT slug FROM agent_roles WHERE enabled = 1 ORDER BY sort_order ASC LIMIT 1").Scan(&first)
	return first != "" && first == slug
}

// BuildTeamBoardToolDefs defines the whole-picture snapshot tool for the Chief
// of Staff so it can inspect the entire operation in one call instead of
// guessing about teammates or issuing half a dozen fragmented lookups.
func BuildTeamBoardToolDefs() []llm.ToolDef {
	return []llm.ToolDef{
		databaseToolDef("team_board",
			"Get a single whole-picture operational snapshot: enabled teammates, running and recent delegations (with status, errors, and previews), live Build sessions and recent dispatches, open todos, unread Inbox reports, and enabled schedules. Call this first when checking status, triaging, writing a brief, or verifying whether a teammate finished.",
			map[string]interface{}{
				"type": "object",
				"properties": map[string]interface{}{
					"delegation_limit": map[string]interface{}{"type": "integer", "minimum": 1, "maximum": 25, "default": 10},
					"build_limit":      map[string]interface{}{"type": "integer", "minimum": 1, "maximum": 30, "default": 12},
					"todo_limit":       map[string]interface{}{"type": "integer", "minimum": 1, "maximum": 100, "default": 30},
					"inbox_limit":      map[string]interface{}{"type": "integer", "minimum": 1, "maximum": 30, "default": 10},
				},
			}),
	}
}

func buildTeamBoardPromptSection() string {
	return "## WHOLE-PICTURE RADAR (`team_board`)\n" +
		"Call `team_board` when you need the state of the whole board (status checks, morning briefs, \"what's next?\", or checking on a teammate like Enki/Scout/Critic/Foreman). " +
		"It returns running and recent delegations, live Build sessions, open todos, unread Inbox reports, and enabled schedules in one shot. " +
		"Pair it with `where_am_i` in the Brain for project/strategy context. Never guess whether a teammate finished — check `team_board`."
}

type boardRosterItem struct {
	Slug        string `json:"slug"`
	Name        string `json:"name"`
	Provider    string `json:"provider,omitempty"`
	Description string `json:"description"`
}

type boardDelegationItem struct {
	ID            string `json:"id"`
	AgentSlug     string `json:"agent_slug"`
	AgentName     string `json:"agent_name"`
	Status        string `json:"status"`
	Task          string `json:"task"`
	StartedAt     string `json:"started_at"`
	CompletedAt   string `json:"completed_at,omitempty"`
	Error         string `json:"error,omitempty"`
	ResultPreview string `json:"result_preview,omitempty"`
}

type boardBuildSession struct {
	ID           string `json:"id"`
	Title        string `json:"title"`
	Cwd          string `json:"cwd"`
	Harness      string `json:"harness"`
	Status       string `json:"status"`
	UpdatedAt    string `json:"updated_at"`
	State        string `json:"state,omitempty"`
	Direction    string `json:"direction,omitempty"`
	Latest       string `json:"latest,omitempty"`
	DispatchedBy string `json:"dispatched_by,omitempty"`
}

type boardBuildDispatch struct {
	SessionID     string `json:"session_id"`
	Title         string `json:"title"`
	Cwd           string `json:"cwd"`
	AgentRoleSlug string `json:"agent_role_slug"`
	CreatedAt     string `json:"created_at"`
}

type boardTodoItem struct {
	ID         string `json:"id"`
	List       string `json:"list"`
	Title      string `json:"title"`
	InProgress bool   `json:"in_progress"`
	StartedBy  string `json:"started_by,omitempty"`
	Notes      string `json:"notes,omitempty"`
	CreatedAt  string `json:"created_at"`
}

type boardInboxItem struct {
	ID              string `json:"id"`
	Title           string `json:"title"`
	Priority        string `json:"priority"`
	SourceAgentSlug string `json:"source_agent_slug,omitempty"`
	SourceType      string `json:"source_type,omitempty"`
	Read            bool   `json:"read"`
	Body            string `json:"body,omitempty"`
	CreatedAt       string `json:"created_at"`
}

type boardScheduleItem struct {
	ID            string `json:"id"`
	Name          string `json:"name"`
	AgentRoleSlug string `json:"agent_role_slug"`
	CronExpr      string `json:"cron_expr"`
	LastRunAt     string `json:"last_run_at,omitempty"`
	NextRunAt     string `json:"next_run_at,omitempty"`
}

// MakeTeamBoardToolHandlers builds the team_board handler scoped to a workspace.
func (m *Manager) MakeTeamBoardToolHandlers(workspaceID string) map[string]llm.ToolHandler {
	return map[string]llm.ToolHandler{
		"team_board": func(ctx context.Context, _ string, input json.RawMessage) llm.ToolResult {
			var in struct {
				DelegationLimit int `json:"delegation_limit"`
				BuildLimit      int `json:"build_limit"`
				TodoLimit       int `json:"todo_limit"`
				InboxLimit      int `json:"inbox_limit"`
			}
			_ = json.Unmarshal(input, &in)
			if in.DelegationLimit <= 0 || in.DelegationLimit > 25 {
				in.DelegationLimit = 10
			}
			if in.BuildLimit <= 0 || in.BuildLimit > 30 {
				in.BuildLimit = 12
			}
			if in.TodoLimit <= 0 || in.TodoLimit > 100 {
				in.TodoLimit = 30
			}
			if in.InboxLimit <= 0 || in.InboxLimit > 30 {
				in.InboxLimit = 10
			}

			snapshot := map[string]interface{}{
				"as_of":       time.Now().Format(time.RFC3339),
				"roster":      m.boardRoster(workspaceID),
				"delegations": m.boardDelegations(in.DelegationLimit),
				"build":       m.boardBuild(ctx, in.BuildLimit),
				"todos":       m.boardTodos(in.TodoLimit),
				"inbox":       m.boardInbox(workspaceID, in.InboxLimit),
				"schedules":   m.boardSchedules(),
			}
			return databaseToolJSON(snapshot)
		},
	}
}

func (m *Manager) boardRoster(workspaceID string) []boardRosterItem {
	rows, err := m.db.Query(
		`SELECT slug, name, provider, description
		 FROM agent_roles
		 WHERE enabled = 1 AND (workspace_id IS NULL OR workspace_id = '' OR workspace_id = ?)
		 ORDER BY sort_order ASC`,
		workspaceID,
	)
	if err != nil {
		return nil
	}
	defer rows.Close()

	var out []boardRosterItem
	for rows.Next() {
		var r boardRosterItem
		if rows.Scan(&r.Slug, &r.Name, &r.Provider, &r.Description) == nil {
			out = append(out, r)
		}
	}
	return out
}

func (m *Manager) boardDelegations(limit int) map[string]interface{} {
	liveIDs := map[string]bool{}
	m.liveSubAgents.Range(func(k, _ interface{}) bool {
		if id, ok := k.(string); ok {
			liveIDs[id] = true
		}
		return true
	})

	rows, err := m.db.Query(
		`SELECT t.id, t.agent_slug, COALESCE(ar.name, t.agent_slug), t.status,
		        t.task_description, t.started_at, t.completed_at, t.error, t.result_text
		 FROM subagent_tasks t
		 LEFT JOIN agent_roles ar ON ar.slug = t.agent_slug
		 ORDER BY t.started_at DESC
		 LIMIT ?`,
		limit,
	)
	if err != nil {
		return map[string]interface{}{"running_count": len(liveIDs), "recent": []boardDelegationItem{}}
	}
	defer rows.Close()

	var items []boardDelegationItem
	running := 0
	for rows.Next() {
		var (
			id, slug, name, status, task, errStr, resText string
			startedAt                                     time.Time
			completedAt                                   sql.NullTime
		)
		if rows.Scan(&id, &slug, &name, &status, &task, &startedAt, &completedAt, &errStr, &resText) != nil {
			continue
		}
		// If a process restarted while a DB row was still marked running, surface it accurately.
		if status == "running" && !liveIDs[id] && time.Since(startedAt) > 2*time.Minute {
			status = "stale_or_interrupted"
		}
		if status == "running" {
			running++
		}
		item := boardDelegationItem{
			ID:            id,
			AgentSlug:     slug,
			AgentName:     name,
			Status:        status,
			Task:          truncateStr(strings.TrimSpace(task), 180, true),
			StartedAt:     startedAt.UTC().Format(time.RFC3339),
			Error:         truncateStr(strings.TrimSpace(errStr), 200, true),
			ResultPreview: truncateStr(strings.TrimSpace(resText), 240, true),
		}
		if completedAt.Valid {
			item.CompletedAt = completedAt.Time.UTC().Format(time.RFC3339)
		}
		items = append(items, item)
	}
	return map[string]interface{}{
		"running_count": running,
		"recent":        items,
	}
}

func (m *Manager) boardBuild(ctx context.Context, limit int) map[string]interface{} {
	dispatchedBy := map[string]string{}
	var dispatches []boardBuildDispatch
	if rows, err := m.db.Query(
		`SELECT session_id, title, cwd, agent_role_slug, created_at
		 FROM build_dispatches
		 ORDER BY created_at DESC LIMIT ?`,
		limit,
	); err == nil {
		for rows.Next() {
			var d boardBuildDispatch
			var at time.Time
			if rows.Scan(&d.SessionID, &d.Title, &d.Cwd, &d.AgentRoleSlug, &at) == nil {
				d.CreatedAt = at.UTC().Format(time.RFC3339)
				dispatches = append(dispatches, d)
				if _, exists := dispatchedBy[d.SessionID]; !exists {
					dispatchedBy[d.SessionID] = d.AgentRoleSlug
				}
			}
		}
		rows.Close()
	}

	out := map[string]interface{}{
		"reachable":         false,
		"recent_dispatches": dispatches,
	}
	if m.Build == nil {
		out["error"] = "Build client not configured"
		return out
	}

	bctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	sessions, err := m.Build.Sessions(bctx)
	if err != nil {
		out["error"] = err.Error()
		return out
	}
	out["reachable"] = true

	var active []BuildSession
	for _, s := range sessions {
		if !s.Archived {
			active = append(active, s)
		}
	}
	sort.Slice(active, func(i, j int) bool { return active[i].UpdatedAt > active[j].UpdatedAt })
	if len(active) > limit {
		active = active[:limit]
	}

	mapped := make([]boardBuildSession, 0, len(active))
	for _, s := range active {
		bs := boardBuildSession{
			ID:           s.ID,
			Title:        s.Title,
			Cwd:          s.Cwd,
			Harness:      s.Harness,
			Status:       s.Status,
			UpdatedAt:    s.UpdatedAt,
			DispatchedBy: dispatchedBy[s.ID],
		}
		if s.Summary != nil {
			bs.State = s.Summary.State
			bs.Direction = truncateStr(strings.TrimSpace(s.Summary.Direction), 180, true)
			bs.Latest = truncateStr(strings.TrimSpace(s.Summary.Latest), 220, true)
		}
		mapped = append(mapped, bs)
	}
	out["sessions"] = mapped
	return out
}

func (m *Manager) boardTodos(limit int) map[string]interface{} {
	var openCount, inProgCount int
	m.db.QueryRow("SELECT COUNT(*) FROM todo_items WHERE completed = 0").Scan(&openCount)
	m.db.QueryRow("SELECT COUNT(*) FROM todo_items WHERE completed = 0 AND in_progress = 1").Scan(&inProgCount)

	rows, err := m.db.Query(
		`SELECT i.id, l.name, i.title, i.in_progress, COALESCE(i.started_by_agent_slug, ''), i.notes, i.created_at
		 FROM todo_items i
		 JOIN todo_lists l ON l.id = i.list_id
		 WHERE i.completed = 0
		 ORDER BY i.in_progress DESC, i.created_at DESC
		 LIMIT ?`,
		limit,
	)
	if err != nil {
		return map[string]interface{}{"open_count": openCount, "in_progress_count": inProgCount, "items": []boardTodoItem{}}
	}
	defer rows.Close()

	var items []boardTodoItem
	for rows.Next() {
		var (
			item boardTodoItem
			at   time.Time
		)
		if rows.Scan(&item.ID, &item.List, &item.Title, &item.InProgress, &item.StartedBy, &item.Notes, &at) == nil {
			item.Notes = truncateStr(strings.TrimSpace(item.Notes), 160, true)
			item.CreatedAt = at.UTC().Format(time.RFC3339)
			items = append(items, item)
		}
	}
	return map[string]interface{}{
		"open_count":        openCount,
		"in_progress_count": inProgCount,
		"items":             items,
	}
}

func (m *Manager) boardInbox(workspaceID string, limit int) map[string]interface{} {
	scope, args := inboxWorkspaceClause(workspaceID)
	var unreadCount int
	m.db.QueryRow("SELECT COUNT(*) FROM notifications WHERE "+scope+" AND dismissed = 0 AND read = 0", args...).Scan(&unreadCount)

	queryArgs := append(append([]interface{}{}, args...), limit)
	rows, err := m.db.Query(
		`SELECT id, title, priority, source_agent_slug, source_type, read, body, created_at
		 FROM notifications
		 WHERE `+scope+` AND dismissed = 0
		 ORDER BY read ASC, created_at DESC
		 LIMIT ?`,
		queryArgs...,
	)
	if err != nil {
		return map[string]interface{}{"unread_count": unreadCount, "recent": []boardInboxItem{}}
	}
	defer rows.Close()

	var items []boardInboxItem
	for rows.Next() {
		var (
			item boardInboxItem
			at   time.Time
		)
		if rows.Scan(&item.ID, &item.Title, &item.Priority, &item.SourceAgentSlug, &item.SourceType, &item.Read, &item.Body, &at) == nil {
			item.Body = truncateStr(strings.TrimSpace(item.Body), 180, true)
			item.CreatedAt = at.UTC().Format(time.RFC3339)
			items = append(items, item)
		}
	}
	return map[string]interface{}{
		"unread_count": unreadCount,
		"recent":       items,
	}
}

func (m *Manager) boardSchedules() []boardScheduleItem {
	rows, err := m.db.Query(
		`SELECT id, name, agent_role_slug, cron_expr, last_run_at, next_run_at
		 FROM schedules
		 WHERE enabled = 1
		 ORDER BY name ASC`,
	)
	if err != nil {
		return nil
	}
	defer rows.Close()

	var items []boardScheduleItem
	for rows.Next() {
		var (
			item        boardScheduleItem
			last, nextT sql.NullTime
		)
		if rows.Scan(&item.ID, &item.Name, &item.AgentRoleSlug, &item.CronExpr, &last, &nextT) == nil {
			if last.Valid {
				item.LastRunAt = last.Time.UTC().Format(time.RFC3339)
			}
			if nextT.Valid {
				item.NextRunAt = nextT.Time.UTC().Format(time.RFC3339)
			}
			items = append(items, item)
		}
	}
	return items
}

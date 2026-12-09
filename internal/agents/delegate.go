package agents

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/google/uuid"
	llm "github.com/openpaw/openpaw/internal/llm"
	"github.com/openpaw/openpaw/internal/logger"
)

const (
	maxSubAgentTasks   = 5
	maxConcurrentSubAg = 5
	subAgentMaxTurns   = 10
	subAgentTimeoutMin = 10
	// Hermes does long remote jobs (write and publish a post), so it gets longer.
	remoteTimeoutMin = 30
)

// delegateAgentInfo holds info about an agent available for delegation.
type delegateAgentInfo struct {
	Slug        string `json:"slug"`
	Name        string `json:"name"`
	Description string `json:"description"`
}

// delegateTaskInput is the parsed input from the delegate_task tool call.
type delegateTaskInput struct {
	Tasks []struct {
		AgentSlug string `json:"agent_slug"`
		Task      string `json:"task"`
	} `json:"tasks"`
	// Wait blocks the lead's turn until every teammate answers. Off by default
	// so the lead replies right away and the work runs in the background.
	Wait bool `json:"wait"`
}

// delegateTaskResult is the result from a single sub-agent.
type delegateTaskResult struct {
	AgentSlug string  `json:"agent_slug"`
	AgentName string  `json:"agent_name"`
	Task      string  `json:"task"`
	Status    string  `json:"status"`
	Result    string  `json:"result"`
	Error     string  `json:"error,omitempty"`
	CostUSD   float64 `json:"cost_usd"`
	// MessageID is the teammate's reply as posted in the thread.
	MessageID string `json:"message_id,omitempty"`
}

// getAvailableAgentsForDelegation returns enabled agents that can be delegated to,
// excluding the parent agent itself.
func (m *Manager) getAvailableAgentsForDelegation(parentSlug, workspaceID string) []delegateAgentInfo {
	rows, err := m.db.Query(
		"SELECT slug, name, description FROM agent_roles WHERE enabled = 1 AND slug != ? AND remote_provider = '' AND (workspace_id IS NULL OR workspace_id = ?) ORDER BY sort_order ASC",
		parentSlug, workspaceID,
	)
	if err != nil {
		return nil
	}
	defer rows.Close()

	var agents []delegateAgentInfo
	for rows.Next() {
		var a delegateAgentInfo
		if err := rows.Scan(&a.Slug, &a.Name, &a.Description); err != nil {
			continue
		}
		agents = append(agents, a)
	}
	return agents
}

// buildDelegationPromptSection teaches an agent to pull teammates into the
// current chat. Teammates answer in the thread as themselves, so the user
// watches the team work instead of reading a summary of hidden sub-tasks.
func buildDelegationPromptSection(agents []delegateAgentInfo, isChief bool) string {
	var sb strings.Builder
	sb.WriteString("## YOUR TEAM (bring them into this chat)\n\n")
	sb.WriteString("Use `delegate_task` to bring teammates into this conversation. Each one sees the recent chat, ")
	sb.WriteString("answers in their own voice as a message the user can read, and works in parallel with the others.\n\n")
	if isChief {
		sb.WriteString("- Stay at Chief-of-Staff altitude: look at the whole board, make the prioritization call, and delegate single-task deep dives immediately instead of doing specialist work yourself.\n")
	}
	sb.WriteString("- Keep the chat moving. For anything that takes more than a minute (writing, drafting, research, verification checks, plans), hand it off FIRST, before searching or reading anything yourself, then reply in one or two lines: who is on it and what they'll bring back.\n")
	sb.WriteString("- By default teammates work in the background and post when done; the user watches them work live. Use `wait: true` only for a quick opinion you need before you can answer.\n")
	sb.WriteString("- Bring someone in when their job fits better than yours, or when two views beat one (research + critique).\n")
	sb.WriteString("- Give each a crisp ask: lane (`[CASH]` or `[PLAY]` when relevant), what you need back, and in what shape. Max 5 per call.\n")
	sb.WriteString("- Their replies land in the chat under their own names. Never repeat them; with `wait: true`, add only the synthesis, the decision, or the next step.\n")
	if !isChief {
		sb.WriteString("- Skip the team for quick answers you can give yourself.\n")
	}
	sb.WriteString("\nTeammates:\n")
	for _, a := range agents {
		sb.WriteString(fmt.Sprintf("- **%s** (slug: `%s`) — %s\n", a.Name, a.Slug, a.Description))
	}
	return sb.String()
}

// makeDelegateTaskHandler creates the tool handler for delegate_task.
func (m *Manager) makeDelegateTaskHandler(threadID, parentSlug string) llm.ToolHandler {
	return func(ctx context.Context, workDir string, input json.RawMessage) llm.ToolResult {
		var params delegateTaskInput
		if err := json.Unmarshal(input, &params); err != nil {
			return llm.ToolResult{Output: "Invalid input: " + err.Error(), IsError: true}
		}

		if len(params.Tasks) == 0 {
			return llm.ToolResult{Output: "No tasks provided", IsError: true}
		}
		if len(params.Tasks) > maxSubAgentTasks {
			return llm.ToolResult{
				Output:  fmt.Sprintf("Too many tasks: %d (max %d)", len(params.Tasks), maxSubAgentTasks),
				IsError: true,
			}
		}

		// Check global concurrent sub-agent limit
		current := atomic.LoadInt32(&m.activeSubAgents)
		if int(current)+len(params.Tasks) > maxConcurrentSubAg {
			return llm.ToolResult{
				Output:  fmt.Sprintf("Too many concurrent sub-agents: %d active + %d requested (max %d)", current, len(params.Tasks), maxConcurrentSubAg),
				IsError: true,
			}
		}

		// Validate all agent slugs exist and are enabled (scoped to the thread's workspace)
		availableAgents := m.getAvailableAgentsForDelegation(parentSlug, m.threadWorkspaceID(threadID))
		agentMap := make(map[string]delegateAgentInfo)
		for _, a := range availableAgents {
			agentMap[a.Slug] = a
		}

		for _, task := range params.Tasks {
			if _, ok := agentMap[task.AgentSlug]; !ok {
				return llm.ToolResult{
					Output:  fmt.Sprintf("Agent '%s' not found or not available for delegation", task.AgentSlug),
					IsError: true,
				}
			}
		}

		// Broadcast delegation started
		m.broadcast("subagent_status", map[string]interface{}{
			"thread_id":   threadID,
			"parent_slug": parentSlug,
			"status":      "delegation_started",
			"task_count":  len(params.Tasks),
		})

		// In the background the teammates outlive this turn, so they get their
		// own context; Stop on the thread cancels it (StopBackground).
		runCtx := ctx
		bgID := ""
		if !params.Wait {
			var cancel context.CancelFunc
			runCtx, cancel = context.WithCancel(context.WithoutCancel(ctx))
			bgID = m.addBackground(threadID, cancel)
		}

		// Spawn all sub-agents in parallel
		var wg sync.WaitGroup
		results := make([]delegateTaskResult, len(params.Tasks))

		for i, task := range params.Tasks {
			wg.Add(1)
			atomic.AddInt32(&m.activeSubAgents, 1)
			subAgentID := uuid.New().String()
			m.liveSubAgents.Store(subAgentID, LiveSubAgent{ThreadID: threadID, SubAgentID: subAgentID, AgentSlug: task.AgentSlug, AgentName: agentMap[task.AgentSlug].Name})

			go func(idx int, agentSlug, taskDesc, subAgentID string) {
				defer wg.Done()
				defer atomic.AddInt32(&m.activeSubAgents, -1)
				defer m.liveSubAgents.Delete(subAgentID)

				agentInfo := agentMap[agentSlug]
				startedAt := time.Now().UTC()

				// Record sub-agent task in DB
				m.db.Exec(
					`INSERT INTO subagent_tasks (id, thread_id, parent_agent_slug, agent_slug, task_description, status, started_at, created_at)
					 VALUES (?, ?, ?, ?, ?, 'running', ?, ?)`,
					subAgentID, threadID, parentSlug, agentSlug, taskDesc, startedAt, startedAt,
				)

				// Broadcast sub-agent started
				m.broadcast("subagent_status", map[string]interface{}{
					"thread_id":    threadID,
					"parent_slug":  parentSlug,
					"subagent_id":  subAgentID,
					"agent_slug":   agentSlug,
					"agent_name":   agentInfo.Name,
					"status":       "started",
					"task_summary": truncateStr(taskDesc, 100, true),
				})

				result, err := m.roleChatSubAgent(runCtx, agentSlug, taskDesc, threadID, parentSlug, subAgentID)

				completedAt := time.Now().UTC()
				taskResult := delegateTaskResult{
					AgentSlug: agentSlug,
					AgentName: agentInfo.Name,
					Task:      taskDesc,
				}

				if err != nil {
					taskResult.Status = "failed"
					taskResult.Error = err.Error()
					m.db.Exec(
						"UPDATE subagent_tasks SET status = 'failed', error = ?, completed_at = ? WHERE id = ?",
						err.Error(), completedAt, subAgentID,
					)
					// In the background nobody is waiting on the result, so say
					// so in the room. A user Stop cancels runCtx and stays quiet.
					if bgID != "" && runCtx.Err() == nil {
						taskResult.MessageID = m.postTeammateMessage(threadID, agentSlug, &subAgentResult{text: "I couldn't finish this one: " + err.Error() + "."})
					}
				} else {
					taskResult.Status = "completed"
					taskResult.Result = result.text
					taskResult.MessageID = m.postTeammateMessage(threadID, agentSlug, result)
					taskResult.CostUSD = result.costUSD
					m.db.Exec(
						"UPDATE subagent_tasks SET status = 'completed', result_text = ?, cost_usd = ?, input_tokens = ?, output_tokens = ?, completed_at = ? WHERE id = ?",
						result.text, result.costUSD, result.inputTokens, result.outputTokens, completedAt, subAgentID,
					)
				}

				results[idx] = taskResult

				// Broadcast sub-agent completed/failed
				preview := taskResult.Result
				if len(preview) > 200 {
					preview = preview[:200] + "..."
				}
				m.broadcast("subagent_status", map[string]interface{}{
					"thread_id":      threadID,
					"parent_slug":    parentSlug,
					"subagent_id":    subAgentID,
					"agent_slug":     agentSlug,
					"agent_name":     agentInfo.Name,
					"status":         taskResult.Status,
					"task_summary":   truncateStr(taskDesc, 100, true),
					"result_preview": preview,
					"cost_usd":       taskResult.CostUSD,
					"message_id":     taskResult.MessageID,
				})
			}(i, task.AgentSlug, task.Task, subAgentID)
		}

		finish := func() string {
			wg.Wait()
			m.broadcast("subagent_status", map[string]interface{}{
				"thread_id":   threadID,
				"parent_slug": parentSlug,
				"status":      "delegation_completed",
				"task_count":  len(params.Tasks),
			})
			logger.Info("Delegation from %s completed: %d tasks", parentSlug, len(params.Tasks))
			outputJSON, _ := json.Marshal(results)
			return string(outputJSON) + "\n\nThese replies are already posted in the chat under each teammate's name. Don't repeat them; add only your synthesis, decision, or next step."
		}
		if params.Wait {
			return llm.ToolResult{Output: finish()}
		}
		go func() {
			finish()
			m.removeBackground(threadID, bgID)
		}()
		names := make([]string, 0, len(params.Tasks))
		for _, t := range params.Tasks {
			names = append(names, agentMap[t.AgentSlug].Name)
		}
		return llm.ToolResult{Output: fmt.Sprintf("Started in the background: %s. Each posts its reply in this chat under its own name when done, often a few minutes from now; the user sees them working live. "+
			"Now reply in one or two lines: who is on it and what they'll bring back. Don't wait for them, don't do their work yourself, and don't promise a summary of their replies.", strings.Join(names, ", "))}
	}
}

type subAgentResult struct {
	text         string
	costUSD      float64
	inputTokens  int64
	outputTokens int64
}

// roleChatSubAgent runs a constrained agent loop for a delegated sub-task.
func (m *Manager) roleChatSubAgent(ctx context.Context, agentSlug, task, threadID, parentSlug, subAgentID string) (*subAgentResult, error) {
	// Look up agent role
	var systemPrompt, model, providerName string
	var identityInitialized bool
	err := m.db.QueryRow(
		"SELECT system_prompt, model, provider, identity_initialized FROM agent_roles WHERE slug = ? AND enabled = 1",
		agentSlug,
	).Scan(&systemPrompt, &model, &providerName, &identityInitialized)
	if err != nil {
		return nil, fmt.Errorf("agent role %q not found or disabled: %w", agentSlug, err)
	}

	// If identity system is initialized, use assembled prompt
	if identityInitialized {
		assembled, err := AssembleSystemPrompt(m.DataDir, agentSlug)
		if err == nil {
			systemPrompt = assembled
		}
	}

	var parentName, selfName string
	m.db.QueryRow("SELECT name FROM agent_roles WHERE slug = ?", parentSlug).Scan(&parentName)
	m.db.QueryRow("SELECT name FROM agent_roles WHERE slug = ?", agentSlug).Scan(&selfName)
	if parentName == "" {
		parentName = parentSlug
	}
	if selfName == "" {
		selfName = agentSlug
	}
	systemPrompt += fmt.Sprintf("\n\n## IN THE CHAT\nYou are %[1]s. %[2]s brought you into this conversation with the ask below. "+
		"Your reply is posted in the chat under your name, so speak in your own voice to the user and the team. "+
		"Speak only as %[1]s: other teammates answer in their own messages, so never write lines for them or comment on whether they can reply. "+
		"Don't prefix your reply with your name. Answer the ask directly and concisely; no follow-up questions, no narrating what you're about to do.", selfName, parentName)
	task = threadTranscript(m, threadID, 12) + task

	// Add current time
	systemPrompt += fmt.Sprintf("\n\nCurrent time: %s", time.Now().Format("Monday, January 2, 2006 at 3:04 PM MST"))

	// Sub-agent timeout
	timeoutMin := subAgentTimeoutMin
	if providerName == llm.ProviderHermes {
		timeoutMin = remoteTimeoutMin
	}
	subCtx, cancel := context.WithTimeout(llm.WithNested(ctx), time.Duration(timeoutMin)*time.Minute)
	defer cancel()

	provider := m.ProviderFor(providerName)
	cfg := llm.AgentConfig{
		Model:    provider.ResolveModel(model, llm.ModelSonnet),
		System:   systemPrompt,
		MaxTurns: subAgentMaxTurns,
		OnEvent: func(ev StreamEvent) {
			// Broadcast sub-agent streaming events
			if ev.Type == EventTextDelta && ev.Text != "" {
				m.broadcast("subagent_stream", map[string]interface{}{
					"thread_id":   threadID,
					"parent_slug": parentSlug,
					"subagent_id": subAgentID,
					"agent_slug":  agentSlug,
					"text":        ev.Text,
				})
			}
		},
	}

	m.applyConnections(subCtx, &cfg, agentSlug, true)

	// Teammates can hand work to Build (Foreman's whole job) but can't bring
	// in further teammates, so a huddle never recurses.
	if m.Build != nil {
		cfg.System += "\n\n---\n\n" + buildBuildPromptSection(m.Build.Up(subCtx))
		cfg.ExtraTools = BuildBuildToolDefs()
		cfg.ExtraHandlers = MakeBuildToolHandlers(m.db, m.Build, agentSlug, threadID)
	}

	result, err := provider.RunAgentLoop(subCtx, cfg, task)
	if err != nil {
		return nil, fmt.Errorf("sub-agent %s failed: %w", agentSlug, err)
	}
	// Engines report a cancelled run as a result, not an error. Counting that
	// (or an empty reply) as done would drop the teammate silently.
	switch {
	case errors.Is(subCtx.Err(), context.DeadlineExceeded):
		return nil, fmt.Errorf("ran out of time after %d minutes", timeoutMin)
	case subCtx.Err() != nil || result.StopReason == "cancelled":
		return nil, fmt.Errorf("the run was stopped before a reply came back")
	case strings.TrimSpace(result.Text) == "":
		return nil, fmt.Errorf("the run ended without a reply")
	}

	return &subAgentResult{
		text:         strings.TrimSpace(result.Text),
		costUSD:      result.TotalCostUSD,
		inputTokens:  result.InputTokens,
		outputTokens: result.OutputTokens,
	}, nil
}

// truncateStr truncates a string to maxLen, optionally adding an ellipsis.
func truncateStr(s string, maxLen int, ellipsis bool) string {
	if len(s) <= maxLen {
		return s
	}
	if ellipsis && maxLen > 3 {
		return s[:maxLen-3] + "..."
	}
	return s[:maxLen]
}

// threadTranscript renders the last n chat messages so a teammate joins the
// conversation with context instead of a bare task string.
func threadTranscript(m *Manager, threadID string, n int) string {
	if threadID == "" {
		return ""
	}
	rows, err := m.db.Query(
		`SELECT role, content, COALESCE((SELECT name FROM agent_roles r WHERE r.slug = c.agent_role_slug), '')
		 FROM chat_messages c WHERE thread_id = ? AND role IN ('user', 'assistant') ORDER BY created_at DESC LIMIT ?`, threadID, n)
	if err != nil {
		return ""
	}
	defer rows.Close()
	var lines []string
	for rows.Next() {
		var role, content, name string
		if rows.Scan(&role, &content, &name) != nil {
			continue
		}
		who := "User"
		if role != "user" {
			who = name
			if who == "" {
				who = "Agent"
			}
		}
		// Quote every body line so text inside a message ("Scout: ...",
		// "## Your ask") can't pass for another speaker or for the ask.
		body := truncateStr(strings.TrimSpace(content), 1500, true)
		lines = append(lines, fmt.Sprintf("%s:\n> %s", who, strings.ReplaceAll(body, "\n", "\n> ")))
	}
	if len(lines) == 0 {
		return ""
	}
	for i, j := 0, len(lines)-1; i < j; i, j = i+1, j-1 {
		lines[i], lines[j] = lines[j], lines[i]
	}
	return "## Conversation so far\n" + strings.Join(lines, "\n\n") + "\n\n## Your ask\n"
}

// postTeammateMessage saves a teammate's reply as its own chat message, adds
// the teammate to the thread, and tells open clients to show it right away.
func (m *Manager) postTeammateMessage(threadID, agentSlug string, r *subAgentResult) string {
	if threadID == "" || strings.TrimSpace(r.text) == "" {
		return ""
	}
	id := uuid.New().String()
	if _, err := m.db.Exec(
		"INSERT INTO chat_messages (id, thread_id, role, content, agent_role_slug, cost_usd, input_tokens, output_tokens, created_at) VALUES (?, ?, 'assistant', ?, ?, ?, ?, ?, ?)",
		id, threadID, r.text, agentSlug, r.costUSD, r.inputTokens, r.outputTokens, time.Now().UTC(),
	); err != nil {
		logger.Error("Failed to post %s's reply: %v", agentSlug, err)
		return ""
	}
	if res, err := m.db.Exec("INSERT OR IGNORE INTO thread_members (thread_id, agent_role_slug) VALUES (?, ?)", threadID, agentSlug); err == nil {
		if n, _ := res.RowsAffected(); n > 0 {
			var name, avatar string
			m.db.QueryRow("SELECT name, avatar_path FROM agent_roles WHERE slug = ?", agentSlug).Scan(&name, &avatar)
			m.broadcast("thread_member_joined", map[string]interface{}{
				"thread_id": threadID, "agent_role_slug": agentSlug, "name": name, "avatar_path": avatar,
			})
		}
	}
	m.broadcast("agent_status", map[string]interface{}{
		"thread_id": threadID, "status": "message_saved", "agent_role_slug": agentSlug,
	})
	var isRoom bool
	if m.db.QueryRow("SELECT is_room FROM chat_threads WHERE id = ?", threadID).Scan(&isRoom) == nil && isRoom {
		go m.SyncRoomTasks(threadID)
	}
	return id
}

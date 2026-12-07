package handlers

import (
	"context"
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/openpaw/openpaw/internal/agents"
	"github.com/openpaw/openpaw/internal/logger"
	"github.com/openpaw/openpaw/internal/models"
)

func (h *ChatHandler) loadRolesCache() []struct{ slug, name string } {
	h.roleCache.RLock()
	if time.Now().Before(h.roleCache.expiresAt) {
		roles := h.roleCache.roles
		h.roleCache.RUnlock()
		return roles
	}
	h.roleCache.RUnlock()

	h.roleCache.Lock()
	defer h.roleCache.Unlock()

	// Double-check after acquiring write lock
	if time.Now().Before(h.roleCache.expiresAt) {
		return h.roleCache.roles
	}

	rows, err := h.db.Query("SELECT slug, name FROM agent_roles WHERE enabled = 1 ORDER BY sort_order ASC")
	if err != nil {
		return nil
	}
	defer rows.Close()

	var roles []struct{ slug, name string }
	for rows.Next() {
		var r struct{ slug, name string }
		if err := rows.Scan(&r.slug, &r.name); err != nil {
			logger.Warn("scan role cache row: %v", err)
			continue
		}
		roles = append(roles, r)
	}

	h.roleCache.roles = roles
	h.roleCache.expiresAt = time.Now().Add(30 * time.Second)
	return roles
}

var mentionRegex = regexp.MustCompile(`@([a-z0-9]+(?:-[a-z0-9]+)*)`)

func (h *ChatHandler) extractMention(content string) string {
	matches := mentionRegex.FindStringSubmatch(content)
	if len(matches) < 2 {
		return ""
	}
	slug := matches[1]

	// Verify the slug matches a known enabled agent
	roles := h.loadRolesCache()
	for _, r := range roles {
		if r.slug == slug {
			return slug
		}
	}
	return ""
}

// extractMentions returns all valid @mentioned agent slugs in order of appearance.
func (h *ChatHandler) extractMentions(content string) []string {
	allMatches := mentionRegex.FindAllStringSubmatch(content, -1)
	if len(allMatches) == 0 {
		return nil
	}
	roles := h.loadRolesCache()
	roleSet := make(map[string]bool)
	for _, r := range roles {
		roleSet[r.slug] = true
	}
	seen := make(map[string]bool)
	var slugs []string
	for _, match := range allMatches {
		if len(match) < 2 {
			continue
		}
		slug := match[1]
		if roleSet[slug] && !seen[slug] {
			seen[slug] = true
			slugs = append(slugs, slug)
		}
	}
	return slugs
}

func (h *ChatHandler) setThreadTitle(threadID, title string) {
	title = truncateStr(strings.TrimSpace(title), maxThreadTitleLength, false)
	now := time.Now().UTC()
	if _, err := h.db.Exec("UPDATE chat_threads SET title = ?, updated_at = ? WHERE id = ?", title, now, threadID); err != nil {
		logger.Error("Failed to set thread title: %v", err)
	}
	h.agentManager.Broadcast("thread_updated", models.WSThreadUpdated{
		ThreadID: threadID,
		Title:    title,
	})
}

func (h *ChatHandler) broadcastStatus(threadID, status, message string) {
	h.agentManager.Broadcast("agent_status", models.WSAgentStatus{
		ThreadID: threadID,
		Status:   status,
		Message:  message,
	})
}

func (h *ChatHandler) broadcastRoutingIndicator(threadID, agentSlug string) {
	var name string
	h.db.QueryRow("SELECT name FROM agent_roles WHERE slug = ?", agentSlug).Scan(&name)
	if name == "" {
		name = agentSlug
	}
	h.agentManager.Broadcast("agent_status", models.WSAgentStatus{
		ThreadID:      threadID,
		Status:        "routing",
		Message:       fmt.Sprintf("Routing to @%s...", name),
		AgentRoleSlug: agentSlug,
	})
}

// beginAgentWork broadcasts the routing indicator followed by "thinking" status.
// Used when handing off to a specialist agent for conversation.
func (h *ChatHandler) beginAgentWork(threadID, agentSlug string) {
	h.broadcastRoutingIndicator(threadID, agentSlug)
	h.broadcastStatus(threadID, "thinking", "Thinking...")
}

// endAgentWork broadcasts the "message_saved" and "done" status sequence.
// Used after saving a direct response (non-streaming) to signal the frontend.
func (h *ChatHandler) endAgentWork(threadID string) {
	h.broadcastStatus(threadID, "message_saved", "")
	h.broadcastStatus(threadID, "done", "")
}

func (h *ChatHandler) handleAgentRouting(threadID, content, userID, agentRoleSlug string, isFirstMsg bool) {
	// Create a cancellable parent context for the entire routing lifecycle
	parentCtx, parentCancel := context.WithCancel(context.Background())
	h.threadCancels.Store(threadID, parentCancel)
	defer func() {
		parentCancel()
		h.threadCancels.Delete(threadID)
	}()

	if isFirstMsg {
		h.setThreadTitle(threadID, localThreadTitle(content))
	}

	// Auto-compact check: if context usage exceeds threshold, compact before routing
	if h.shouldAutoCompact(threadID) {
		h.broadcastStatus(threadID, "compacting", "Auto-compacting context...")
		if err := h.doAutoCompact(parentCtx, threadID); err != nil {
			logger.Warn("Auto-compact failed for thread %s: %v", threadID, err)
		} else {
			h.broadcastStatus(threadID, "message_saved", "")
		}
	}

	// Routing is deterministic — no LLM call before the agent starts:
	// @mentions, then an explicit pick, then whoever last answered in this
	// thread, then the chief of staff (who can delegate_task to a specialist).
	slugs := h.extractMentions(content)
	reason := "routing_mention"
	if len(slugs) == 0 {
		reason = "routing_thread"
		slug := agentRoleSlug
		if slug == "" || slug == "gateway" {
			slug = h.resolveAgentSlug(h.getLastResponder(threadID))
		}
		if slug == "" {
			slug = h.getDefaultAgentSlug()
		}
		slugs = []string{slug}
	}
	h.db.LogAudit(userID, reason, "agent", "agent_role", slugs[0], strings.Join(slugs, ","))

	if len(slugs) > 1 {
		h.handleMultiAgentResponse(parentCtx, threadID, content, userID, slugs)
		return
	}
	h.addThreadMember(threadID, slugs[0])
	h.beginAgentWork(threadID, slugs[0])
	roleChatCtx, roleChatCancel := context.WithTimeout(parentCtx, h.agentManager.AgentTimeout())
	defer roleChatCancel()
	h.handleRoleChatWithDepth(roleChatCtx, threadID, content, slugs[0], 0)
}

// localThreadTitle names a thread from its first message without an LLM call.
func localThreadTitle(content string) string {
	title := strings.Join(strings.Fields(content), " ")
	for _, r := range []string{"@"} {
		title = strings.TrimLeft(title, r)
	}
	if runes := []rune(title); len(runes) > 60 {
		title = strings.TrimSpace(string(runes[:57])) + "…"
	}
	if title == "" {
		return "New chat"
	}
	return title
}

// resolveAgentSlug maps whatever the gateway said to a real enabled agent slug,
// or "" if there is no such agent. Tolerant of the near-misses a model actually
// produces — wrong case, the display name, spaces instead of hyphens.
func (h *ChatHandler) resolveAgentSlug(slug string) string {
	slug = strings.TrimSpace(slug)
	if slug == "" {
		return ""
	}

	var found string
	h.db.QueryRow("SELECT slug FROM agent_roles WHERE slug = ? AND enabled = 1", slug).Scan(&found)
	if found != "" {
		return found
	}

	// Case-insensitive slug, then the display name, then the name run through
	// the same slugification the app uses when creating agents.
	normalized := strings.ToLower(strings.ReplaceAll(strings.TrimSpace(slug), " ", "-"))
	h.db.QueryRow(
		`SELECT slug FROM agent_roles
		 WHERE enabled = 1 AND (LOWER(slug) = ? OR LOWER(name) = ? OR LOWER(REPLACE(name, ' ', '-')) = ?)
		 LIMIT 1`,
		normalized, strings.ToLower(slug), normalized,
	).Scan(&found)
	if found == "" {
		logger.Warn("Gateway assigned unknown agent %q — falling back to thread routing", slug)
	}
	return found
}

// threadFallbackAgent picks an agent that can answer for this thread when the
// one that was asked for cannot: the thread's own specialist if it has exactly
// one, otherwise any enabled agent. Both are checked against enabled, because a
// thread keeps its members after an agent is switched off.
func (h *ChatHandler) threadFallbackAgent(threadID string) string {
	for _, slug := range h.specialistMembers(threadID) {
		var found string
		h.db.QueryRow("SELECT slug FROM agent_roles WHERE slug = ? AND enabled = 1", slug).Scan(&found)
		if found != "" {
			return found
		}
	}
	return h.getDefaultAgentSlug()
}

// getDefaultAgentSlug returns the chief of staff: the first enabled agent by
// sort order.
func (h *ChatHandler) getDefaultAgentSlug() string {
	var slug string
	h.db.QueryRow("SELECT slug FROM agent_roles WHERE enabled = 1 ORDER BY sort_order ASC LIMIT 1").Scan(&slug)
	return slug
}

// handleMultiAgentResponse runs multiple agents sequentially, deferring agent_completed until the last one.
func (h *ChatHandler) handleMultiAgentResponse(parentCtx context.Context, threadID, content, userID string, agentSlugs []string) {
	if len(agentSlugs) > 3 {
		agentSlugs = agentSlugs[:3]
	}

	h.multiAgentActive.Store(threadID, true)
	defer h.multiAgentActive.Delete(threadID)

	for _, slug := range agentSlugs {
		h.addThreadMember(threadID, slug)
		h.beginAgentWork(threadID, slug)

		roleChatCtx, roleChatCancel := context.WithTimeout(parentCtx, h.agentManager.AgentTimeout())
		h.handleRoleChatWithDepth(roleChatCtx, threadID, content, slug, 0)
		roleChatCancel()

		if parentCtx.Err() != nil {
			break
		}
	}

	// Final agent_completed after all agents are done
	h.agentManager.Broadcast("agent_completed", models.WSAgentCompleted{ThreadID: threadID})
}

const maxMentionDepth = 3

func (h *ChatHandler) handleRoleChatWithDepth(ctx context.Context, threadID, content, agentRoleSlug string, depth int) {
	// Try the slug as given, then a tolerant match, then whoever is actually in
	// this thread.
	//
	// This is the one place every route lands, and the slug reaching it can come
	// from a stale UI selection, an @mention the user typed by hand, one agent
	// naming a colleague, or the gateway writing a slug from memory. Any of those
	// can name an agent that was renamed, disabled or deleted, and the answer
	// used to be an apology that ended the turn with the user's message dropped.
	// Answering with a different agent is worse than answering with the right
	// one, and far better than not answering at all.
	candidates := []string{agentRoleSlug}
	if resolved := h.resolveAgentSlug(agentRoleSlug); resolved != "" && resolved != agentRoleSlug {
		candidates = append(candidates, resolved)
	}
	if fallback := h.threadFallbackAgent(threadID); fallback != "" {
		candidates = append(candidates, fallback)
	}

	// Look up the role from the database
	var systemPrompt, model, providerOverride, agentName string
	var identityInitialized bool
	var err error
	for i, slug := range candidates {
		err = h.db.QueryRow(
			"SELECT system_prompt, model, provider, identity_initialized, name FROM agent_roles WHERE slug = ? AND enabled = 1",
			slug,
		).Scan(&systemPrompt, &model, &providerOverride, &identityInitialized, &agentName)
		if err == nil {
			if i > 0 {
				logger.Warn("Agent %q is not available — answering with %q instead", agentRoleSlug, slug)
				h.addThreadMember(threadID, slug)
				agentRoleSlug = slug
			}
			break
		}
	}
	if err != nil {
		// Genuinely nothing to answer with, which is a setup problem rather than
		// a routing one — say what to do about it.
		h.saveAssistantMessage(threadID, "", "There are no enabled agents to answer with. Create or enable one on the **Agents** page.", 0, 0, 0)
		h.broadcastStatus(threadID, "done", "")
		return
	}

	// Each specialist can use its own engine. The provider pin stays on this
	// context through RoleChat and all of its tools/delegation without changing
	// the app-wide provider used by the gateway or other concurrent agents.
	ctx = agents.WithProvider(ctx, providerOverride)

	// If identity system is initialized, assemble prompt from files
	var agentDir string
	if identityInitialized {
		assembled, err := agents.AssembleSystemPrompt(h.dataDir, agentRoleSlug)
		if err == nil {
			systemPrompt = assembled
			agentDir = agents.AgentDir(h.dataDir, agentRoleSlug)
		}
	}

	// Inject About You context from context files
	aboutYou := GetAboutYouContent(h.db, h.dataDir)
	if aboutYou != "" {
		systemPrompt += "\n\n## USER CONTEXT (About You)\n" + aboutYou
	}

	// Inject thread member awareness so agents know who else is in the conversation
	memberContext := h.buildThreadMemberContext(threadID, agentRoleSlug)
	if memberContext != "" {
		systemPrompt += "\n\n" + memberContext
	}

	// Inject SQLite memory into system prompt (mirrors heartbeat.go behavior)
	if h.agentManager.MemoryMgr != nil {
		h.agentManager.MemoryMgr.EnsureMigrated(agentRoleSlug)
		if memSection := h.agentManager.MemoryMgr.BuildMemoryPromptSection(agentRoleSlug); memSection != "" {
			systemPrompt += "\n\n---\n\n" + memSection
		}
	}

	// Fetch thread history for multi-turn context (excludes current message)
	history := h.fetchThreadHistory(threadID)
	// Remove the last message (it's the current user message we're about to send separately)
	// but capture its ID so we can prefix the content with [msg_id:xxx] for reaction support.
	userMsgID := ""
	if len(history) > 0 && history[len(history)-1].Role == "user" {
		userMsgID = history[len(history)-1].ID
		history = history[:len(history)-1]
	}
	// Prepend msg_id so the agent can react to the current user message
	msgContent := content
	if userMsgID != "" {
		msgContent = fmt.Sprintf("[msg_id:%s]\n%s", userMsgID, content)
	}

	response, usage, widgetJSON, toolCallsJSON, err := h.agentManager.RoleChat(ctx, systemPrompt, model, history, msgContent, threadID, agentDir, agentRoleSlug, agentName)
	if err != nil {
		h.agentManager.ClearStreamState(threadID)
		// A user-initiated stop is not an error to report. StopThread has
		// already saved the partial reply; adding "I encountered an error:
		// context canceled" behind it was the second of the two junk messages
		// every stop used to produce.
		if ctx.Err() == context.Canceled {
			h.broadcastStatus(threadID, "done", "")
			return
		}
		errMsg := "I'm sorry, I encountered an error: " + err.Error()
		if ctx.Err() == context.DeadlineExceeded {
			errMsg = "The operation timed out. This usually happens with long-running coding tasks. You can say **continue** to pick up where I left off, or adjust the timeout in Settings."
		}
		h.saveAssistantMessage(threadID, agentRoleSlug, errMsg, 0, 0, 0)
		h.broadcastStatus(threadID, "done", "")
		return
	}

	var costUSD float64
	var inTok, outTok int
	if usage != nil {
		costUSD = usage.CostUSD
		inTok = int(usage.InputTokens)
		outTok = int(usage.OutputTokens)
	}
	responseMessageID := h.saveAssistantMessage(threadID, agentRoleSlug, response, costUSD, inTok, outTok, widgetJSON, "", toolCallsJSON)

	// Look over the exchange for anything worth remembering.
	//
	// Detached and after the save, because it must not delay or endanger a reply
	// that is already correct: agents in practice almost never call memory_save
	// mid-turn, so without this pass an agent's memory stays empty however much
	// its prompt encourages it. `content` is passed rather than msgContent —
	// the [msg_id:…] prefix is plumbing for the reaction tools, not something to
	// commit to memory.
	if h.Reflector != nil {
		go h.Reflector.Reflect(agentRoleSlug, content, response)
	}

	h.agentManager.ClearStreamState(threadID)

	// Notify frontend the message is saved before clearing streaming state
	h.broadcastStatus(threadID, "message_saved", "")

	// Only broadcast agent_completed if not in multi-agent mode (final broadcast is deferred)
	if _, multi := h.multiAgentActive.Load(threadID); !multi {
		h.agentManager.Broadcast("agent_completed", models.WSAgentCompleted{
			ThreadID:      threadID,
			AgentRoleSlug: agentRoleSlug,
		})
	}

	// Check for agent-to-agent @mentions in the response (with depth limit)
	if depth < maxMentionDepth {
		if mentionedSlug := h.extractMention(response); mentionedSlug != "" && mentionedSlug != agentRoleSlug {
			h.evaluateAgentMention(ctx, threadID, responseMessageID, agentRoleSlug, mentionedSlug, response, depth)
		}
	}
}

// dataURIImageRe matches self-contained base64 data-URI images embedded in
// agent reply text (e.g. data:image/png;base64,iVBORw0...).
var dataURIImageRe = regexp.MustCompile(`data:image/(png|jpeg|jpg|webp|gif);base64,([A-Za-z0-9+/=\s]+)`)

func (h *ChatHandler) fetchThreadHistory(threadID string, limits ...int) []agents.ThreadMessage {
	limit := threadHistoryLimit
	if len(limits) > 0 && limits[0] > 0 {
		limit = limits[0]
	}
	rows, err := h.db.Query(
		fmt.Sprintf(
			"SELECT id, role, content, agent_role_slug FROM (SELECT id, role, content, agent_role_slug, created_at FROM chat_messages WHERE thread_id = ? ORDER BY created_at DESC LIMIT %d) sub ORDER BY created_at ASC",
			limit,
		),
		threadID,
	)
	if err != nil {
		return nil
	}
	defer rows.Close()

	var msgs []agents.ThreadMessage
	haveSummary := false
	for rows.Next() {
		var id, role, content, agentSlug string
		if err := rows.Scan(&id, &role, &content, &agentSlug); err != nil {
			continue
		}
		if role == "system" {
			haveSummary = true
		}
		msgs = append(msgs, agents.ThreadMessage{ID: id, Role: role, Content: content, AgentSlug: agentSlug})
	}

	// The compaction summary carries the timestamp of the oldest message it
	// replaced, so it is the first to fall outside the LIMIT window as the
	// thread grows. Without this the agent loses every pre-compaction fact — the
	// whole point of compacting. Re-attach it at the front when it dropped out.
	if !haveSummary {
		var id, content string
		if err := h.db.QueryRow(
			`SELECT id, content FROM chat_messages
			 WHERE thread_id = ? AND role = 'system' AND content != ''
			 ORDER BY created_at DESC LIMIT 1`, threadID,
		).Scan(&id, &content); err == nil {
			msgs = append([]agents.ThreadMessage{{ID: id, Role: "system", Content: content}}, msgs...)
		}
	}

	// A focused message thread owns an independent context window. Its only
	// inheritance is the exact message it was opened from; the rest of the
	// parent chat is deliberately absent. Present the anchor as system context
	// so an assistant-authored anchor never looks like a fresh assistant turn.
	var rootID, rootRole, rootContent, rootAgent string
	if err := h.db.QueryRow(
		`SELECT root.id, root.role, root.content, root.agent_role_slug
		 FROM chat_threads child
		 JOIN chat_messages root ON root.id = child.root_message_id
		 WHERE child.id = ? AND child.root_message_id != ''`,
		threadID,
	).Scan(&rootID, &rootRole, &rootContent, &rootAgent); err == nil {
		anchor := agents.ThreadMessage{
			ID:   "thread-anchor:" + rootID,
			Role: "user",
			Content: "This is a focused message thread with its own context window. " +
				"The thread was opened from the following " + rootRole + " message; " +
				"use it as the subject of this thread, without assuming access to the rest of the parent chat:\n\n" +
				rootContent,
			AgentSlug: rootAgent,
		}
		// RoleChat expects completed history turns (user → assistant) before the
		// new user message. Pair the anchor with a terse acknowledgement so it
		// survives that normalization instead of being mistaken for the current
		// unpaired prompt and dropped.
		ack := agents.ThreadMessage{
			ID:      "thread-anchor-ack:" + rootID,
			Role:    "assistant",
			Content: "Understood. I will keep this focused thread limited to that original message and the replies here.",
		}
		msgs = append([]agents.ThreadMessage{anchor, ack}, msgs...)
	}

	return msgs
}

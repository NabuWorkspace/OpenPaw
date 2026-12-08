package handlers

import (
	"context"
	"fmt"
	"net/http"
	"regexp"
	"strings"
	"time"

	llm "github.com/openpaw/openpaw/internal/llm"
	"github.com/openpaw/openpaw/internal/logger"
	"github.com/openpaw/openpaw/internal/middleware"
	"github.com/openpaw/openpaw/internal/models"
)

// The team room is one forever chat per workspace. Each run sees the last
// threadHistoryLimit messages plus a running digest and FTS recall of older
// messages; nothing is ever deleted or compacted.
const (
	roomResponderWindow = 20 * time.Minute
	roomDigestMinBatch  = 20   // fold once this many messages sit outside the window
	roomDigestMaxBatch  = 80   // bound one fold's transcript; the rest waits for the next reply
	roomRecallLimit     = 5    // recalled older messages per run
	roomSnippetChars    = 600  // per recalled message
	roomDigestChars     = 4500 // digest share of the memory section
	roomMemoryChars     = 6000 // whole memory section
)

// GetRoom returns the active workspace's room, creating it on first use.
func (h *ChatHandler) GetRoom(w http.ResponseWriter, r *http.Request) {
	ws := activeWorkspaceID(h.db)
	now := time.Now().UTC()
	// The partial unique index on (workspace_id) WHERE is_room = 1 makes this
	// idempotent even when two requests race.
	res, err := h.db.Exec(
		"INSERT OR IGNORE INTO chat_threads (id, title, workspace_id, is_room, created_at, updated_at) VALUES (?, 'Team', ?, 1, ?, ?)",
		generateID(), ws, now, now,
	)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to create team room")
		return
	}
	var t models.ChatThread
	if err := h.db.QueryRow(
		`SELECT t.id, t.title, COALESCE((SELECT SUM(cost_usd) FROM chat_messages WHERE thread_id = t.id), 0),
		        t.pinned, t.is_room, t.created_at, t.updated_at
		 FROM chat_threads t WHERE t.workspace_id = ? AND t.is_room = 1`, ws,
	).Scan(&t.ID, &t.Title, &t.TotalCostUSD, &t.Pinned, &t.IsRoom, &t.CreatedAt, &t.UpdatedAt); err != nil {
		writeError(w, http.StatusInternalServerError, "failed to load team room")
		return
	}
	if n, _ := res.RowsAffected(); n > 0 {
		h.db.LogAudit(middleware.GetUserID(r.Context()), "chat_room_created", "chat", "chat_thread", t.ID, ws)
	}
	writeJSON(w, http.StatusOK, t)
}

func (h *ChatHandler) threadIsRoom(threadID string) bool {
	var isRoom bool
	h.db.QueryRow("SELECT is_room FROM chat_threads WHERE id = ?", threadID).Scan(&isRoom)
	return isRoom
}

// recentRoomResponder is the agent who last answered in the room, but only if
// that was within roomResponderWindow; otherwise "" so routing falls to Chief.
func (h *ChatHandler) recentRoomResponder(threadID string, now time.Time) string {
	var slug string
	var at time.Time
	if err := h.db.QueryRow(
		`SELECT agent_role_slug, created_at FROM chat_messages
		 WHERE thread_id = ? AND role = 'assistant' AND agent_role_slug != ''
		 ORDER BY created_at DESC, id DESC LIMIT 1`, threadID,
	).Scan(&slug, &at); err != nil || now.Sub(at) >= roomResponderWindow {
		return ""
	}
	return slug
}

var ftsWordRe = regexp.MustCompile(`[\p{L}\p{N}]+`)

var ftsStopWords = map[string]bool{
	"the": true, "and": true, "for": true, "you": true, "are": true, "was": true,
	"with": true, "that": true, "this": true, "what": true, "have": true, "has": true,
	"from": true, "but": true, "not": true, "can": true, "all": true, "any": true,
	"our": true, "your": true, "about": true, "would": true, "could": true, "should": true,
	"there": true, "their": true, "they": true, "them": true, "then": true, "than": true,
	"just": true, "into": true, "will": true, "been": true, "were": true, "does": true,
	"how": true, "why": true, "who": true, "when": true, "where": true, "which": true,
	"please": true, "thanks": true, "msg": true,
}

// roomFTSQuery turns free text into an FTS5 query of quoted OR'd terms. Only
// letters and digits survive, so user text can never produce FTS syntax.
func roomFTSQuery(text string) string {
	seen := map[string]bool{}
	var terms []string
	for _, w := range ftsWordRe.FindAllString(strings.ToLower(text), -1) {
		if len([]rune(w)) < 3 || ftsStopWords[w] || seen[w] {
			continue
		}
		seen[w] = true
		terms = append(terms, `"`+w+`"`)
		if len(terms) == 16 {
			break
		}
	}
	return strings.Join(terms, " OR ")
}

func trimRunes(s string, max int) string {
	s = strings.TrimSpace(s)
	if r := []rune(s); len(r) > max {
		return strings.TrimSpace(string(r[:max])) + "…"
	}
	return s
}

// roomMemorySection is the digest plus recalled older messages for one run.
func (h *ChatHandler) roomMemorySection(threadID, content string) string {
	var digest string
	h.db.QueryRow("SELECT room_digest FROM chat_threads WHERE id = ?", threadID).Scan(&digest)

	var sb strings.Builder
	sb.WriteString("## Team room memory\nThis is the team's long-running room. You only see its latest messages above; this is what came before.\n")
	if digest = strings.TrimSpace(digest); digest != "" {
		sb.WriteString("\n### Digest of earlier discussion\n" + trimRunes(digest, roomDigestChars) + "\n")
	}
	recalled := h.roomRecall(threadID, content)
	if len(recalled) > 0 {
		sb.WriteString("\n### Older messages that may be relevant\n")
		for _, snippet := range recalled {
			if sb.Len()+len(snippet) > roomMemoryChars {
				break
			}
			sb.WriteString(snippet)
		}
	}
	if digest == "" && len(recalled) == 0 {
		return ""
	}
	return sb.String()
}

// roomRecall finds older room messages (outside the live window) matching the
// new message's words. Any FTS error just means no recall.
func (h *ChatHandler) roomRecall(threadID, content string) []string {
	query := roomFTSQuery(content)
	if query == "" {
		return nil
	}
	rows, err := h.db.Query(
		`SELECT m.role, m.content, COALESCE(ar.name, m.agent_role_slug), m.created_at
		 FROM chat_messages_fts
		 JOIN chat_messages m ON m.id = chat_messages_fts.message_id
		 LEFT JOIN agent_roles ar ON ar.slug = m.agent_role_slug
		 WHERE chat_messages_fts MATCH ? AND chat_messages_fts.thread_id = ? AND m.thread_id = ?
		   AND m.id NOT IN (SELECT id FROM chat_messages WHERE thread_id = ? ORDER BY created_at DESC, id DESC LIMIT ?)
		 ORDER BY chat_messages_fts.rank LIMIT ?`,
		query, threadID, threadID, threadID, threadHistoryLimit, roomRecallLimit,
	)
	if err != nil {
		logger.Warn("room recall skipped for %s: %v", threadID, err)
		return nil
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var role, text, author string
		var at time.Time
		if rows.Scan(&role, &text, &author, &at) != nil {
			continue
		}
		if role == "user" || author == "" {
			author = "You"
		}
		out = append(out, fmt.Sprintf("- **%s**, %s: %s\n", author, at.Format("2006-01-02"), trimRunes(text, roomSnippetChars)))
	}
	return out
}

const roomDigestPrompt = `You keep the running digest of a team chat room between a user and their AI agents. Fold the new messages below into the existing digest and return the complete updated digest.

Rules:
- Markdown bullets under short headings. At most ~700 words.
- Keep: decisions and why, who owns what, open questions, commitments, and facts about the user's projects, preferences and people.
- Drop small talk and anything superseded; when something changed, keep the latest state.
- No preamble. Start directly with the digest.

## Existing digest
%s

## New messages
%s`

// foldRoomDigest runs one digest fold in the background, one per room.
func (h *ChatHandler) foldRoomDigest(threadID string) {
	if h.agentManager == nil {
		return
	}
	err := h.foldRoomDigestWith(context.Background(), threadID, func(ctx context.Context, prompt string) (string, *llm.UsageInfo, error) {
		ctx, cancel := context.WithTimeout(ctx, 3*time.Minute)
		defer cancel()
		utility := h.agentManager.UtilityProvider() // never agy for one-shots
		if utility == nil {
			return "", nil, fmt.Errorf("room digest needs the claude or codex CLI")
		}
		return utility.RunOneShot(ctx, utility.ResolveModel(h.agentManager.GatewayModel, llm.ModelSonnet), "", prompt)
	})
	if err != nil {
		logger.Warn("room digest fold failed for %s: %v", threadID, err)
	}
}

// foldRoomDigestWith folds messages that are older than the live window and
// newer than digest_through into room_digest once there are enough of them.
// Messages are only read, never changed.
func (h *ChatHandler) foldRoomDigestWith(ctx context.Context, threadID string, summarize summarizeFunc) error {
	if _, busy := h.digestGuard.LoadOrStore(threadID, true); busy {
		return nil
	}
	defer h.digestGuard.Delete(threadID)

	var digest, through string
	if err := h.db.QueryRow("SELECT room_digest, digest_through FROM chat_threads WHERE id = ? AND is_room = 1", threadID).Scan(&digest, &through); err != nil {
		return err
	}
	rows, err := h.db.Query(
		`SELECT m.id, m.role, m.content, COALESCE(ar.name, m.agent_role_slug), m.created_at
		 FROM chat_messages m
		 LEFT JOIN agent_roles ar ON ar.slug = m.agent_role_slug
		 WHERE m.thread_id = ?
		   AND m.id NOT IN (SELECT id FROM chat_messages WHERE thread_id = ? ORDER BY created_at DESC, id DESC LIMIT ?)
		   AND (? = '' OR (m.created_at, m.id) > (SELECT created_at, id FROM chat_messages WHERE id = ?))
		 ORDER BY m.created_at ASC, m.id ASC LIMIT ?`,
		threadID, threadID, threadHistoryLimit, through, through, roomDigestMaxBatch,
	)
	if err != nil {
		return err
	}
	var transcript strings.Builder
	var lastID string
	n := 0
	for rows.Next() {
		var id, role, text, author string
		var at time.Time
		if rows.Scan(&id, &role, &text, &author, &at) != nil {
			continue
		}
		if role == "user" || author == "" {
			author = "You"
		}
		fmt.Fprintf(&transcript, "[%s, %s]: %s\n\n", author, at.Format("2006-01-02 15:04"), trimRunes(text, 2000))
		lastID = id
		n++
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	if n < roomDigestMinBatch {
		return nil
	}

	existing := strings.TrimSpace(digest)
	if existing == "" {
		existing = "(none yet)"
	}
	newDigest, usage, err := summarize(ctx, fmt.Sprintf(roomDigestPrompt, existing, transcript.String()))
	if err != nil {
		return err
	}
	if newDigest = strings.TrimSpace(newDigest); newDigest == "" {
		return fmt.Errorf("summarizer returned an empty digest")
	}
	// Conditional on the old watermark so a stale fold can never move it back.
	if _, err := h.db.Exec(
		"UPDATE chat_threads SET room_digest = ?, digest_through = ? WHERE id = ? AND digest_through = ?",
		newDigest, lastID, threadID, through,
	); err != nil {
		return err
	}
	if usage != nil && (usage.CostUSD > 0 || usage.InputTokens > 0 || usage.OutputTokens > 0) {
		h.db.Exec("UPDATE system_stats SET value = value + ? WHERE key = 'live_cost_usd'", usage.CostUSD)
		h.db.Exec("UPDATE system_stats SET value = value + ? WHERE key = 'live_input_tokens'", float64(usage.InputTokens))
		h.db.Exec("UPDATE system_stats SET value = value + ? WHERE key = 'live_output_tokens'", float64(usage.OutputTokens))
	}
	return nil
}

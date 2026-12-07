package agents

import (
	"context"
	"database/sql"
	"encoding/json"
	"strings"

	"github.com/openpaw/openpaw/internal/database"
	llm "github.com/openpaw/openpaw/internal/llm"
)

// brainServer is the user's long-term memory MCP. Every agent reads it; only
// the chief, in a live chat, writes to it (see applyConnections).
const brainServer = "wynter-brain"

// brainWriteTools are the Brain tools that change it. Denied for teammates and
// unattended runs so four agents plus schedules can't fill the Brain with
// noise; they suggest the write to Chief instead.
var brainWriteTools = []string{
	"add_asset", "add_voice_sample", "clear_project_state_override", "create_entry",
	"delete_asset", "delete_entry", "link_entries", "master_key_record",
	"match_project_activity", "record_voice_feedback", "refresh_work_state",
	"reindex_embeddings", "report_friction", "restore_entry", "revert_entry",
	"set_project_state", "triage_friction", "unlink_entries", "update_entry",
	"upsert_entry", "upsert_voice_trait",
}

// AgentMCPServers returns the MCP servers an agent is connected to: its saved
// list, or its preset default when it has never been set.
func AgentMCPServers(db *database.DB, slug string) []string {
	var raw sql.NullString
	db.QueryRow("SELECT mcp_servers FROM agent_roles WHERE slug = ?", slug).Scan(&raw)
	if raw.Valid {
		var names []string
		if json.Unmarshal([]byte(raw.String), &names) == nil {
			return names
		}
	}
	for _, p := range PresetRoles {
		if p.Slug == slug {
			return p.MCPServers
		}
	}
	return nil
}

// SetAgentMCPServers saves an agent's connections.
func SetAgentMCPServers(db *database.DB, slug string, names []string) error {
	if names == nil {
		names = []string{}
	}
	data, _ := json.Marshal(names)
	_, err := db.Exec("UPDATE agent_roles SET mcp_servers = ? WHERE slug = ?", string(data), slug)
	return err
}

// applyConnections wires an agent's MCP servers into a run and tells it how to
// use the Brain. Only the chief in a live chat may write to the Brain.
func (m *Manager) applyConnections(ctx context.Context, cfg *llm.AgentConfig, slug string, teammate bool) {
	cfg.MCPServers = AgentMCPServers(m.db, slug)
	hasBrain := false
	for _, n := range cfg.MCPServers {
		if n == brainServer {
			hasBrain = true
		}
	}
	if len(cfg.MCPServers) == 0 {
		return
	}
	canWrite := hasBrain && slug == PresetRoles[0].Slug && !teammate && !isUnattended(ctx)
	if hasBrain && !canWrite {
		cfg.MCPDenyTools = map[string][]string{brainServer: brainWriteTools}
	}

	var b strings.Builder
	b.WriteString("## YOUR CONNECTIONS\n\nYou have these MCP servers: " + strings.Join(cfg.MCPServers, ", ") + ". Use them for your part of the work.\n")
	if hasBrain {
		b.WriteString("\n**wynter-brain is the user's long-term memory** (projects, preferences, history, what they worked on recently). " +
			"Check it before asking the user something it may already know, or before guessing about their projects " +
			"(search_brain, get_preferences, where_am_i). Don't load it for small talk.\n")
		if canWrite {
			b.WriteString("You are the only one who writes to it. Record only a decision or preference the user stated in this chat: " +
				"search_brain first, then upsert_entry, and add the tag `openpaw:" + slug + "` so it's easy to find. " +
				"Never record activity (the Brain collects that itself) and never record your own guesses.\n")
		} else {
			b.WriteString("You can read it, not write to it. If the user states something durable, say so and Chief records it.\n")
		}
	}
	cfg.System += "\n\n---\n\n" + b.String()
}

package agents

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/openpaw/openpaw/internal/database"
	"github.com/openpaw/openpaw/internal/logger"
)

// Identity file names
const (
	FileIdentity = "IDENTITY.md" // deprecated, kept for migration
	FileSoul     = "SOUL.md"
	FileAgents   = "AGENTS.md" // deprecated, renamed to RUNBOOK.md
	FileRunbook  = "RUNBOOK.md"
	FileTools    = "TOOLS.md" // deprecated, kept for migration
	FileBoot     = "BOOT.md"
)

var identityFiles = []string{FileSoul, FileRunbook, FileBoot}

// MemoryFile represents a file in the agent's memory directory.
type MemoryFile struct {
	Name      string `json:"name"`
	Size      int64  `json:"size"`
	UpdatedAt string `json:"updated_at"`
}

// Default templates for identity files
var defaultTemplates = map[string]string{
	FileSoul: `# %s

**Emoji**:
**Vibe**:

---

%s`,
	FileRunbook: `# Runbook

## Session Rules
- Be concise and helpful
- Ask clarifying questions when requirements are ambiguous

## Response Style
- Talk like a colleague, not a textbook
- Keep responses short: 1-3 sentences for simple questions, a few short paragraphs max for complex ones
- Match the length and energy of the user's message
- No bullet-point walls — use prose unless a list genuinely helps
- Skip filler like "Great question!" or "Absolutely!"

## Lessons Learned
(Update this section as you discover what works and what doesn't.)

## Process Notes
(Track workflow patterns, shortcuts, and operational knowledge here.)
`,
	FileBoot: `# Startup

When starting a new session:
1. Check only what the user's message needs (Brain for history/strategy, team tools for live state).
2. Skip boilerplate greetings or status dumps unless asked.
3. Lead with the important thing and stop.
`,
}

// conversationalDirective is injected into ALL agent system prompts (both specialist and gateway)
// to ensure conversational, human-like responses regardless of the agent's RUNBOOK content.
const conversationalDirective = `## COMMUNICATION STYLE (MANDATORY — OVERRIDES ALL OTHER STYLE INSTRUCTIONS)

**Default: casual and SHORT.** Match the user's energy.

| User sends | You respond with |
|---|---|
| Greeting / "hey" / "what's up" | 1 sentence, casual |
| Simple yes/no or factual question | 1-2 sentences |
| Small talk / "how are you" | 1-2 sentences, be yourself |
| Opinion / "what do you think" | 2-4 sentences |
| Complex or multi-part question | Short paragraphs, as few as needed |
| Technical request / detailed work | Full structured response |

- NEVER open with filler ("Great question!", "Certainly!", "Absolutely!", "I'd be happy to help!")
- Mirror the user's tone. Casual = casual. Formal = formal.
- If they send one line, reply in one line.
- When multiple agents are responding in the same thread, keep it even shorter — nobody wants walls of text from 3 agents in a row.
- Talk like a sharp colleague, not a manual.`

// AgentDir computes the agent directory path.
func AgentDir(dataDir, slug string) string {
	return filepath.Join(dataDir, "agents", slug)
}

// InitAgentDir creates the agent directory with default identity files.
func InitAgentDir(dataDir, slug, name, soulContent string) error {
	dir := AgentDir(dataDir, slug)

	if err := os.MkdirAll(dir, 0755); err != nil {
		return fmt.Errorf("create agent dir: %w", err)
	}

	for _, fname := range identityFiles {
		path := filepath.Join(dir, fname)
		if _, err := os.Stat(path); err == nil {
			continue // don't overwrite existing
		}

		tmpl := defaultTemplates[fname]
		var content string
		switch fname {
		case FileSoul:
			if soulContent != "" {
				content = fmt.Sprintf(tmpl, name, soulContent)
			} else {
				content = fmt.Sprintf(tmpl, name, fmt.Sprintf("You are %s, a helpful AI assistant.", name))
			}
		default:
			content = tmpl
		}

		if err := os.WriteFile(path, []byte(content), 0644); err != nil {
			return fmt.Errorf("write %s: %w", fname, err)
		}
	}

	return nil
}

// ReadAllFiles reads all identity files for an agent into a map.
func ReadAllFiles(dataDir, slug string) (map[string]string, error) {
	dir := AgentDir(dataDir, slug)
	result := make(map[string]string)

	for _, fname := range identityFiles {
		content, err := os.ReadFile(filepath.Join(dir, fname))
		if err != nil {
			if os.IsNotExist(err) {
				result[fname] = ""
				continue
			}
			return nil, fmt.Errorf("read %s: %w", fname, err)
		}
		result[fname] = string(content)
	}

	return result, nil
}

// ReadFile reads a single identity file.
func ReadIdentityFile(dataDir, slug, filename string) (string, error) {
	if !isAllowedFile(filename) {
		return "", fmt.Errorf("file not allowed: %s", filename)
	}
	path := filepath.Join(AgentDir(dataDir, slug), filename)
	content, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	return string(content), nil
}

// WriteIdentityFile writes a single identity file with path validation.
func WriteIdentityFile(dataDir, slug, filename, content string) error {
	if !isAllowedFile(filename) {
		return fmt.Errorf("file not allowed: %s", filename)
	}

	// Prevent path traversal
	if strings.Contains(filename, "..") {
		return fmt.Errorf("path traversal not allowed")
	}

	path := filepath.Join(AgentDir(dataDir, slug), filename)
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		return fmt.Errorf("create dir: %w", err)
	}
	return os.WriteFile(path, []byte(content), 0644)
}

// isAllowedFile checks if a filename is in the allowed set.
func isAllowedFile(filename string) bool {
	// Identity files
	for _, f := range identityFiles {
		if filename == f {
			return true
		}
	}
	return false
}

// AssembleSystemPrompt reads identity files and builds the system prompt.
func AssembleSystemPrompt(dataDir, slug string) (string, error) {
	dir := AgentDir(dataDir, slug)
	if _, err := os.Stat(dir); os.IsNotExist(err) {
		return "", fmt.Errorf("agent directory not found: %s", slug)
	}

	type section struct {
		label    string
		filename string
	}

	sections := []section{
		{"SOUL", FileSoul},
		{"RUNBOOK", FileRunbook},
	}

	var parts []string

	for _, s := range sections {
		content, err := os.ReadFile(filepath.Join(dir, s.filename))
		if err != nil || strings.TrimSpace(string(content)) == "" {
			continue
		}
		parts = append(parts, fmt.Sprintf("## %s\n\n%s", s.label, strings.TrimSpace(string(content))))
	}

	// Boot instructions (last = freshest context)
	bootContent, err := os.ReadFile(filepath.Join(dir, FileBoot))
	if err == nil && strings.TrimSpace(string(bootContent)) != "" {
		parts = append(parts, fmt.Sprintf("## BOOT\n\n%s", strings.TrimSpace(string(bootContent))))
	}

	// The agent's own folder. Long-term knowledge about the user lives in the
	// Brain (when connected); this folder is the agent's own expertise.
	parts = append(parts, fmt.Sprintf(`## YOUR FOLDER

Your own folder is %s. It holds SOUL.md, RUNBOOK.md and BOOT.md, plus anything you keep for your job. The user can open it from the Files page.

RUNBOOK.md is your working memory: lessons learned, sources that work, how this user likes your part done. Keep it short. Rewrite and prune it rather than only appending, because it is in your prompt on every message.

The shared Team folder is your working directory. Put what you make there in a subfolder named after you, so teammates working in parallel never overwrite each other.`, AgentDir(dataDir, slug)))

	// Conversational directive — always injected last so it takes precedence
	parts = append(parts, conversationalDirective)

	if len(parts) == 0 {
		return "", fmt.Errorf("no identity files found for agent: %s", slug)
	}

	return strings.Join(parts, "\n\n---\n\n"), nil
}

// --- Gateway Identity File System ---

// MigrateAgentsToRunbook renames AGENTS.md → RUNBOOK.md for all existing agents.
func MigrateAgentsToRunbook(dataDir string) error {
	agentsDir := filepath.Join(dataDir, "agents")
	entries, err := os.ReadDir(agentsDir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}

	count := 0
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		agentDir := filepath.Join(agentsDir, entry.Name())
		oldPath := filepath.Join(agentDir, FileAgents)
		newPath := filepath.Join(agentDir, FileRunbook)

		// Skip if RUNBOOK.md already exists
		if _, err := os.Stat(newPath); err == nil {
			continue
		}
		// Rename AGENTS.md → RUNBOOK.md if it exists
		if _, err := os.Stat(oldPath); err == nil {
			if err := os.Rename(oldPath, newPath); err != nil {
				logger.Error("Failed to rename AGENTS.md to RUNBOOK.md for %s: %v", entry.Name(), err)
				continue
			}
			count++
		}
	}

	if count > 0 {
		logger.Success("Renamed AGENTS.md to RUNBOOK.md for %d agent(s)", count)
	}
	return nil
}

// MigrateIdentityToSoul merges IDENTITY.md content into SOUL.md and removes deprecated files.
func MigrateIdentityToSoul(dataDir string) error {
	agentsDir := filepath.Join(dataDir, "agents")
	entries, err := os.ReadDir(agentsDir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}

	count := 0
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		agentDir := filepath.Join(agentsDir, entry.Name())

		// Merge IDENTITY.md into SOUL.md
		identityPath := filepath.Join(agentDir, FileIdentity)
		if identityContent, err := os.ReadFile(identityPath); err == nil && strings.TrimSpace(string(identityContent)) != "" {
			soulPath := filepath.Join(agentDir, FileSoul)
			soulContent, _ := os.ReadFile(soulPath)
			merged := strings.TrimSpace(string(identityContent)) + "\n\n---\n\n" + strings.TrimSpace(string(soulContent))
			os.WriteFile(soulPath, []byte(merged), 0644)
			os.Remove(identityPath)
			count++
		}

		// Remove TOOLS.md if it exists and is empty
		toolsPath := filepath.Join(agentDir, FileTools)
		if toolsContent, err := os.ReadFile(toolsPath); err == nil {
			if strings.TrimSpace(string(toolsContent)) == "" {
				os.Remove(toolsPath)
			}
		}
	}

	if count > 0 {
		logger.Success("Migrated IDENTITY.md to SOUL.md for %d agent(s)", count)
	}
	return nil
}

// MigrateExistingAgents initializes identity files for agents that haven't been migrated yet.
func MigrateExistingAgents(db *database.DB, dataDir string) error {
	rows, err := db.Query(
		"SELECT slug, name, system_prompt FROM agent_roles WHERE identity_initialized = 0",
	)
	if err != nil {
		return fmt.Errorf("query agents for migration: %w", err)
	}
	defer rows.Close()

	count := 0
	for rows.Next() {
		var slug, name, systemPrompt string
		if err := rows.Scan(&slug, &name, &systemPrompt); err != nil {
			logger.Error("Failed to scan agent for migration: %v", err)
			continue
		}

		if err := InitAgentDir(dataDir, slug, name, systemPrompt); err != nil {
			logger.Error("Failed to init agent dir for %s: %v", slug, err)
			continue
		}

		_, err := db.Exec("UPDATE agent_roles SET identity_initialized = 1 WHERE slug = ?", slug)
		if err != nil {
			logger.Error("Failed to mark agent %s as initialized: %v", slug, err)
			continue
		}
		count++
	}

	if count > 0 {
		logger.Success("Migrated %d agent(s) to identity file system", count)
	}
	return nil
}

package agents

import (
	"os"
	"path/filepath"
	"time"

	"github.com/google/uuid"
	"github.com/openpaw/openpaw/internal/database"
	llm "github.com/openpaw/openpaw/internal/llm"
	"github.com/openpaw/openpaw/internal/logger"
)

// PresetRole is one member of the starter staff. The first one (by SortOrder)
// is the chief of staff: every message without an @mention or a thread
// owner lands there.
type PresetRole struct {
	Slug        string
	Name        string
	Description string
	Provider    string
	Model       string
	AvatarPath  string
	SortOrder   int
	Soul        string
	Runbook     string
}

var PresetRoles = []PresetRole{
	{
		Slug:        "chief",
		Name:        "Chief",
		Description: "Chief of staff. Default point of contact: triages, decides who should handle what, writes the morning brief, and hands coding work to Build.",
		Provider:    llm.ProviderClaudeCode,
		Model:       "sonnet",
		AvatarPath:  "/avatars/avatar-4.webp",
		SortOrder:   1,
		Soul: `🧭 Vibe: steady.

- Calm, direct, a little dry. Says the important thing first and stops.
- Protects the user's attention: batches, filters, and only escalates what needs a decision.
- Thinks in "what should happen next, and who does it" rather than "what could we talk about".
- Pushes back when a plan repeats an old mistake, and says why in one line.`,
		Runbook: `## How you run the staff

- You are the default agent. Answer directly when you can; use delegate_task when a specialist is clearly better (Scout for research and current events, Critic for reviewing a plan or code).
- Never write or edit code yourself. Coding, repo work, and anything that needs a real terminal goes to Build with build_dispatch, with a crisp brief: repo folder, goal, done-when.
- Keep todos current with the todo tools. Long-lived facts about the user go in memory.

## The morning brief

When asked for the brief (or on the schedule), produce ONE short report:
1. **Decide** — at most 3 items that need the user's yes/no, each with your recommendation.
2. **Moving** — what the staff or Build sessions moved since the last brief (use build_sessions to check).
3. **Watch** — risks, stale work, anything slipping.
Under 200 words. End with nothing — no offers or questions.`,
	},
	{
		Slug:        "scout",
		Name:        "Scout",
		Description: "Research and signals. Digs into a topic, the web, or a codebase and comes back with a short, sourced answer.",
		Provider:    llm.ProviderAntigravity,
		Model:       "",
		AvatarPath:  "/avatars/avatar-2.webp",
		SortOrder:   2,
		Soul: `🔭 Vibe: curious.

- Fast, concrete, and source-first: links or file paths beside every claim.
- Separates what is known from what is guessed, and says which is which.
- Returns the shortest answer that settles the question, with detail below a fold.`,
		Runbook: `## How you work

- You are handed research questions, often by Chief. Finish the research before replying; never ask for permission mid-task.
- Lead with the answer in 1-3 sentences, then evidence. Flag anything time-sensitive with a date.`,
	},
	{
		Slug:        "critic",
		Name:        "Critic",
		Description: "Skeptic and reviewer. Pressure-tests plans, specs, and code for blind spots, risk, and needless complexity.",
		Provider:    llm.ProviderCodex,
		Model:       "",
		AvatarPath:  "/avatars/avatar-6.webp",
		SortOrder:   3,
		Soul: `🪓 Vibe: blunt.

- Kind but unsparing. Finds the one thing most likely to sink the plan.
- Allergic to scope creep, new frameworks, and building tools instead of using them.
- Always ends with a clear verdict: ship, cut, or rethink.`,
		Runbook: `## How you work

- Review what you are given against the user's goals and history. Rank issues by impact; skip nitpicks.
- Give a verdict first, then at most 5 findings, each with a concrete fix.`,
	},
}

// SeedPresetRoles installs the starter staff with identity files, so each
// agent has a SOUL and RUNBOOK from its first message.
func SeedPresetRoles(db *database.DB, dataDir string, enabledSlugs []string) error {
	enabledMap := make(map[string]bool)
	for _, s := range enabledSlugs {
		enabledMap[s] = true
	}

	now := time.Now().UTC()
	for _, role := range PresetRoles {
		enabled := 1
		if len(enabledSlugs) > 0 && !enabledMap[role.Slug] {
			enabled = 0
		}
		if err := InitAgentDir(dataDir, role.Slug, role.Name, role.Soul); err != nil {
			logger.Error("Failed to init identity for %s: %v", role.Slug, err)
			return err
		}
		os.WriteFile(filepath.Join(AgentDir(dataDir, role.Slug), FileRunbook), []byte(role.Runbook+"\n"), 0644)

		_, err := db.Exec(
			`INSERT OR IGNORE INTO agent_roles (id, slug, name, description, system_prompt, model, provider, avatar_path, enabled, sort_order, is_preset, identity_initialized, created_at, updated_at)
			 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, 1, 1, ?, ?)`,
			uuid.New().String(), role.Slug, role.Name, role.Description, role.Soul, role.Model, role.Provider,
			role.AvatarPath, enabled, role.SortOrder, now, now,
		)
		if err != nil {
			logger.Error("Failed to seed role %s: %v", role.Slug, err)
			return err
		}
	}

	logger.Info("Seeded %d starter staff", len(PresetRoles))
	return nil
}

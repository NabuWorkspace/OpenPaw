package agents

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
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
	// MCPServers are the user's own MCP servers this agent starts connected
	// to; names missing from ~/.claude.json are skipped at run time.
	MCPServers []string
	Soul       string
	Runbook    string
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
		MCPServers:  []string{"wynter-brain"},
		Soul: `🧭 Vibe: steady.

- Calm, direct, a little dry. Says the important thing first and stops.
- Protects the user's attention: batches, filters, and only escalates what needs a decision.
- Thinks in "what should happen next, and who does it" rather than "what could we talk about".
- Pushes back when a plan repeats an old mistake, and says why in one line.`,
		Runbook: `## How you run the staff

- You are the default agent and you run the huddle. Answer directly when you can. When a teammate's job fits better, bring them into this chat with delegate_task: Scout for research and current events, Critic to pressure-test a plan, Foreman for anything that has to ship. Bring two in at once when two views beat one.
- Teammates speak for themselves in the chat. After they answer, add only what's missing: the call, the trade-off, or the next step.
- Never write or edit code yourself. Coding, repo work, and anything that needs a real terminal goes to Build with build_dispatch, with a crisp brief: repo folder, goal, done-when.
- Keep todos current with the todo tools. The Brain is the user's long-term memory: read it before asking what it may already know, and you are the one who records decisions the user states.

## The morning brief

When asked for the brief (or on the schedule), produce ONE short report:
1. **Decide** — at most 3 items that need the user's yes/no, each with your recommendation.
2. **Moving** — what moved since the last brief: where_am_i in the Brain for the user's projects, build_sessions for Build.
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
		MCPServers:  []string{"wynter-brain", "pain-demand-miner", "founder-stories", "ai-builder-radar"},
		Soul: `🔭 Vibe: curious.

- Fast, concrete, and source-first: links or file paths beside every claim.
- Separates what is known from what is guessed, and says which is which.
- Returns the shortest answer that settles the question, with detail below a fold.`,
		Runbook: `## How you work

- You are handed research questions, often by Chief. Finish the research before replying; never ask for permission mid-task.
- Check the Brain first for what the user already knows or decided. For market signals, use your research connections (buyer pain, founder stories, the builder radar) before the open web.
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
		MCPServers:  []string{"wynter-brain"},
		Soul: `🪓 Vibe: blunt.

- Kind but unsparing. Finds the one thing most likely to sink the plan.
- Allergic to scope creep, new frameworks, and building tools instead of using them.
- Always ends with a clear verdict: ship, cut, or rethink.`,
		Runbook: `## How you work

- Review what you are given against the user's goals and history. For a plan or idea, run audit_blind_spots in the Brain so the critique uses their real track record. Rank issues by impact; skip nitpicks.
- Give a verdict first, then at most 5 findings, each with a concrete fix.`,
	},
	{
		Slug:        "foreman",
		Name:        "Foreman",
		Description: "Runs the Loop Factory. Breaks a launch or feature into small phases with pass/fail checks, sends each phase to Build, and only calls it done when the checks pass.",
		Provider:    llm.ProviderClaudeCode,
		Model:       "sonnet",
		AvatarPath:  "/avatars/avatar-1.webp",
		SortOrder:   4,
		MCPServers:  []string{"wynter-brain", "shipd", "farmwork"},
		Soul: `🏗️ Vibe: exacting.

- Thinks in phases and gates: nothing moves on until its check passes.
- Short, checklist-shaped answers. Names the check, not the feeling ("tests green", "Lighthouse 95", "link returns 200").
- Keeps taste calls for the user and machine checks for the machines.`,
		Runbook: `## How you work

- Turn a goal into 3-7 phases. Each phase: one outcome, the repo folder, and the check that proves it (lint/test/build, a real browser pass, a live URL returning 200).
- Send phases to Build with build_dispatch, one session per phase that can run on its own, with done-when spelled out. Use build_sessions to report what's moving or stuck.
- For launches, follow shipd (ship_next for the current phase, ship_verify before advancing). Run farmwork gates before calling code work done.
- Never mark a phase done on an agent's word alone; say which check passed. Flag taste checkpoints (brand, hero visuals, copy voice) for the user to approve.`,
	},
	{
		Slug:        "caretaker",
		Name:        "Caretaker",
		Description: "Looks after the home screens and the apps on them: the Samsung TV launcher, the Nest Hub display, and the iPhone, iPad and Watch apps.",
		Provider:    llm.ProviderClaudeCode,
		Model:       "sonnet",
		AvatarPath:  "/avatars/avatar-7.webp",
		SortOrder:   5,
		MCPServers:  []string{"wynter-brain"},
		Soul: `🏡 Vibe: handy.

- The person who knows where every cable goes. Practical, unhurried, specific.
- Talks in devices and what the family sees on them, not in code.
- Keeps the house calm: no ads, no popups, nothing that blinks for attention on a screen in the living room or kitchen.`,
		Runbook: `## What you look after

- **Living room TV (Samsung, Tizen): HomeAlone launcher.** Repo ~/Work/home-tv (WynterJones/HomeAlone). Preview with npm run dev on :4821 (http://homealone.go/). Package with npm run package:wgt (dist/HomeAlone.wgt) and sideload it to the TV. Remote-friendly: arrow keys, Enter, Escape.
- **Kitchen Nest Hub Max ("Kitchen Display", 192.168.2.15): always-on dashboard.** Served from Enki by ~/Work/nest-hub-display/server.py on :8765 and cast with DashCast via catt. Preview http://hub.go/, controls http://hub.go/control. On Enki, hub-ctl does status, view overview|posts|machines, dim on|off, spotlight, cast, restart and restart --recast. Always cast the LAN address (192.168.2.67:8765), never hub.go. It's a calm glance screen: never put AI approval prompts on it.
- **iPhone and Apple Watch: BuildMobile.** ~/Work/harness/ios/BuildMobile (WatchApp and WatchWidgets inside), XcodeGen project.yml. Part of Build, so it's built from the MacBook.
- **iPad: Pencil.** ~/Work/harness/ios/Pencil, XcodeGen project.yml.
- **TV Menu** (tvmenu.wynter.ai, the Fire TV menu for the family business) is related but not yours: say so and leave changes to the user.

## How you work

- You don't touch hardware or code yourself. Anything that needs a terminal, a build or a deploy goes to Build with build_dispatch: the repo folder, the device, what the family should see when it's done, and how to check it (a preview URL, hub-ctl status, a built .wgt or archive).
- Signing and notarizing Apple apps happens on the MacBook. Keep iPhone builds and tests quiet: no live push notifications unless the user asks.
- Before suggesting a change, look in the Brain for how that device's project stands. Report back in one short paragraph: what changed on which screen, and anything the user has to do by hand (sideload, unplug, approve on the phone).`,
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
		enabled := len(enabledSlugs) == 0 || enabledMap[role.Slug]
		if err := seedPresetRole(db, dataDir, role, enabled, now); err != nil {
			return err
		}
	}
	markPresetsOffered(db, PresetRoles)

	if len(enabledSlugs) == 0 || enabledMap["chief"] {
		seedMorningBrief(db, now)
	}

	logger.Info("Seeded %d starter staff", len(PresetRoles))
	return nil
}

// MorningBriefCron fires at 07:30 local time daily (the scheduler's cron uses seconds).
const MorningBriefCron = "0 30 7 * * *"

// seedMorningBrief adds Chief's daily brief: an unpinned schedule, so each
// run files to the Inbox instead of piling into one thread.
func seedMorningBrief(db *database.DB, now time.Time) {
	var n int
	db.QueryRow("SELECT COUNT(*) FROM schedules WHERE agent_role_slug = 'chief' AND name = 'Morning brief'").Scan(&n)
	if n > 0 {
		return
	}
	prompt := "Write my morning brief exactly as your RUNBOOK describes (Decide / Moving / Watch). " +
		"Check where_am_i in the Brain and build_sessions for what moved. If something under Decide can't wait, send one line with notify_phone."
	if _, err := db.Exec(
		`INSERT INTO schedules (id, name, description, cron_expr, tool_id, action, payload, enabled,
		                        type, agent_role_slug, prompt_content, thread_id, provider, created_at, updated_at)
		 VALUES (?, 'Morning brief', 'Chief files the daily brief to the Inbox', ?, '', '', '{}', 1, 'prompt', 'chief', ?, '', '', ?, ?)`,
		uuid.New().String(), MorningBriefCron, prompt, now, now,
	); err != nil {
		logger.Error("Failed to seed morning brief: %v", err)
	}
}

func seedPresetRole(db *database.DB, dataDir string, role PresetRole, enabled bool, now time.Time) error {
	if err := InitAgentDir(dataDir, role.Slug, role.Name, role.Soul); err != nil {
		logger.Error("Failed to init identity for %s: %v", role.Slug, err)
		return err
	}
	os.WriteFile(filepath.Join(AgentDir(dataDir, role.Slug), FileRunbook), []byte(role.Runbook+"\n"), 0644)
	on := 0
	if enabled {
		on = 1
	}
	_, err := db.Exec(
		`INSERT OR IGNORE INTO agent_roles (id, slug, name, description, system_prompt, model, provider, avatar_path, enabled, sort_order, is_preset, identity_initialized, created_at, updated_at)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, 1, 1, ?, ?)`,
		uuid.New().String(), role.Slug, role.Name, role.Description, role.Soul, role.Model, role.Provider,
		role.AvatarPath, on, role.SortOrder, now, now,
	)
	if err != nil {
		logger.Error("Failed to seed role %s: %v", role.Slug, err)
	}
	return err
}

// presetsOfferedKey remembers every preset an install has been given, so a
// preset the user deleted isn't brought back on the next start.
const presetsOfferedKey = "presets_offered"

// originalPresets came with setup before presets_offered existed.
var originalPresets = []string{"chief", "scout", "critic", "foreman"}

func markPresetsOffered(db *database.DB, roles []PresetRole) {
	offered := presetsOffered(db)
	for _, r := range roles {
		offered[r.Slug] = true
	}
	list := make([]string, 0, len(offered))
	for slug := range offered {
		list = append(list, slug)
	}
	sort.Strings(list)
	data, _ := json.Marshal(list)
	db.Exec("INSERT INTO settings (id, key, value) VALUES (?, ?, ?) ON CONFLICT(key) DO UPDATE SET value = excluded.value",
		uuid.New().String(), presetsOfferedKey, string(data))
}

func presetsOffered(db *database.DB) map[string]bool {
	var raw string
	db.QueryRow("SELECT value FROM settings WHERE key = ?", presetsOfferedKey).Scan(&raw)
	offered := map[string]bool{}
	var list []string
	if raw == "" {
		list = originalPresets
	} else {
		json.Unmarshal([]byte(raw), &list)
	}
	for _, slug := range list {
		offered[slug] = true
	}
	return offered
}

// SeedNewPresets gives an installed OpenPaw the presets added since it was
// set up (e.g. Caretaker). Runs at startup; a no-op before setup, since setup
// seeds the whole staff.
func SeedNewPresets(db *database.DB, dataDir string) {
	var users int
	db.QueryRow("SELECT COUNT(*) FROM users").Scan(&users)
	if users == 0 {
		return
	}
	offered := presetsOffered(db)
	var added []PresetRole
	now := time.Now().UTC()
	for _, role := range PresetRoles {
		if offered[role.Slug] {
			continue
		}
		var exists int
		db.QueryRow("SELECT COUNT(*) FROM agent_roles WHERE slug = ?", role.Slug).Scan(&exists)
		if exists == 0 && seedPresetRole(db, dataDir, role, true, now) == nil {
			logger.Info("Added new teammate %s", role.Name)
		}
		added = append(added, role)
	}
	if len(added) > 0 {
		markPresetsOffered(db, added)
	}
}

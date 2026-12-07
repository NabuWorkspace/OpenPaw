package handlers

import (
	"strings"
	"testing"

	"github.com/openpaw/openpaw/internal/agents"
	"github.com/openpaw/openpaw/internal/database"
)

func insertAgentRole(t *testing.T, db *database.DB, slug, name string, enabled bool) {
	t.Helper()
	on := 0
	if enabled {
		on = 1
	}
	if _, err := db.Exec(
		"INSERT INTO agent_roles (slug, name, description, system_prompt, model, enabled) VALUES (?, ?, '', '', 'sonnet', ?)",
		slug, name, on,
	); err != nil {
		t.Fatalf("insert agent role: %v", err)
	}
}

// Routing is deterministic now: a slug from an @mention, the UI, or the last
// responder is resolved tolerantly, and an unknown or disabled one resolves to
// nothing so the turn falls through to the chief of staff.
func TestResolveAgentSlug(t *testing.T) {
	db := newTestDB(t)
	h := &ChatHandler{db: db}

	insertAgentRole(t, db, "research-assistant", "Research Assistant", true)
	insertAgentRole(t, db, "retired", "Retired Helper", false)

	cases := map[string]string{
		"research-assistant":  "research-assistant",
		"Research-Assistant":  "research-assistant",
		"Research Assistant":  "research-assistant",
		"research assistant":  "research-assistant",
		"feedback-specialist": "",
		"retired":             "",
		"":                    "",
	}
	for in, want := range cases {
		if got := h.resolveAgentSlug(in); got != want {
			t.Errorf("resolveAgentSlug(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestDefaultAgentIsFirstEnabledBySortOrder(t *testing.T) {
	db := newTestDB(t)
	h := &ChatHandler{db: db}
	if err := agents.SeedPresetRoles(db, t.TempDir(), nil); err != nil {
		t.Fatal(err)
	}
	if got := h.getDefaultAgentSlug(); got != "chief" {
		t.Fatalf("default agent = %q, want chief", got)
	}
	db.Exec("UPDATE agent_roles SET enabled = 0 WHERE slug = 'chief'")
	if got := h.getDefaultAgentSlug(); got != "scout" {
		t.Fatalf("with chief disabled, default = %q, want scout", got)
	}
}

func TestLocalThreadTitle(t *testing.T) {
	cases := map[string]string{
		"":                       "New chat",
		"  plan   my\nweek  ":    "plan my week",
		"@scout what changed":    "scout what changed",
		strings.Repeat("a", 100): strings.Repeat("a", 57) + "…",
	}
	for in, want := range cases {
		if got := localThreadTitle(in); got != want {
			t.Errorf("localThreadTitle(%q) = %q, want %q", in, got, want)
		}
	}
}

package agents

import (
	"testing"

	"github.com/openpaw/openpaw/internal/database"
)

// An install set up before Caretaker existed gets it on the next start, and
// once the user deletes it, it stays deleted.
func TestSeedNewPresetsAddsOnceAndRespectsDeletes(t *testing.T) {
	dir := t.TempDir()
	db, err := database.New(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	count := func(slug string) int {
		var n int
		db.QueryRow("SELECT COUNT(*) FROM agent_roles WHERE slug = ?", slug).Scan(&n)
		return n
	}

	SeedNewPresets(db, dir)
	if count("caretaker") != 0 {
		t.Fatal("must not seed before setup")
	}

	db.Exec("INSERT INTO users (id, username, password_hash) VALUES ('u1', 'w', 'x')")
	db.Exec("INSERT INTO agent_roles (id, slug, name, is_preset, created_at, updated_at) VALUES ('r1', 'critic', 'Critic', 1, CURRENT_TIMESTAMP, CURRENT_TIMESTAMP)")
	SeedNewPresets(db, dir)
	if count("caretaker") != 1 {
		t.Fatal("caretaker should be added to an existing install")
	}
	for _, slug := range originalPresets {
		if slug != "critic" && count(slug) != 0 {
			t.Errorf("%s came with setup and must not be re-added", slug)
		}
	}

	db.Exec("DELETE FROM agent_roles WHERE slug = 'caretaker'")
	SeedNewPresets(db, dir)
	if count("caretaker") != 0 {
		t.Error("a deleted preset must stay deleted")
	}
}

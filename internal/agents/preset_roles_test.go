package agents

import "testing"

func TestSeedPresetRolesSeedsStaffAndOneBrief(t *testing.T) {
	db, _ := newDatabaseToolsTestDB(t)
	dir := t.TempDir()
	for i := 0; i < 2; i++ { // second run must not duplicate anything
		if err := SeedPresetRoles(db, dir, nil); err != nil {
			t.Fatal(err)
		}
	}
	var roles, briefs int
	db.QueryRow("SELECT COUNT(*) FROM agent_roles WHERE is_preset = 1").Scan(&roles)
	db.QueryRow("SELECT COUNT(*) FROM schedules WHERE agent_role_slug = 'chief' AND enabled = 1").Scan(&briefs)
	if roles != len(PresetRoles) || briefs != 1 {
		t.Fatalf("roles=%d briefs=%d, want %d and 1", roles, briefs, len(PresetRoles))
	}

	db2, _ := newDatabaseToolsTestDB(t)
	if err := SeedPresetRoles(db2, t.TempDir(), []string{"scout"}); err != nil {
		t.Fatal(err)
	}
	db2.QueryRow("SELECT COUNT(*) FROM schedules").Scan(&briefs)
	if briefs != 0 {
		t.Fatalf("brief seeded with chief disabled")
	}
}

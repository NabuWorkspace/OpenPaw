package handlers

import (
	"reflect"
	"testing"
)

// The composer's @ menu inserts display names, so routing has to accept them
// as well as slugs, in any case, without matching inside longer words.
func TestExtractMentionsByNameOrSlug(t *testing.T) {
	h := newTestHandler(t)
	for _, r := range [][2]string{{"chief", "Chief of Staff"}, {"caretaker", "Caretaker"}, {"scout", "Scout"}} {
		if _, err := h.db.Exec(
			"INSERT INTO agent_roles (slug, name, description, system_prompt, model, enabled) VALUES (?, ?, '', '', 'sonnet', 1)",
			r[0], r[1],
		); err != nil {
			t.Fatal(err)
		}
	}
	cases := map[string][]string{
		"@Caretaker can you check the TV?":        {"caretaker"},
		"ask @chief of staff then @scout":         {"chief", "scout"},
		"@Scout and @Chief of Staff, also @SCOUT": {"scout", "chief"},
		"email me at a@scouting.com":              nil,
		"@caretakers is not a teammate":           nil,
		"no mentions here":                        nil,
	}
	for in, want := range cases {
		if got := h.extractMentions(in); !reflect.DeepEqual(got, want) {
			t.Errorf("extractMentions(%q) = %v, want %v", in, got, want)
		}
	}
}

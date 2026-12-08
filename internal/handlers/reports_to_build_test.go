package handlers

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/openpaw/openpaw/internal/agents"
	"github.com/openpaw/openpaw/internal/database"
)

// A forwarded report must arrive in Build with its full text and the right
// priority, keyed by the OpenPaw id so reposting replaces instead of duplicating.
func TestForwardReportToBuild(t *testing.T) {
	db, err := database.New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	if _, err := db.Exec(`INSERT INTO notifications
		(id, title, body, detail, prompt, workspace_id, priority, source_agent_slug, source_type, source_id, link)
		VALUES ('n1', 'Morning sweep', 'Two things need you', 'Full report text', '', '', 'high', '', 'schedule', 'job-1', '')`); err != nil {
		t.Fatal(err)
	}

	var got map[string]interface{}
	build := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/api/reports" {
			t.Errorf("unexpected %s %s", r.Method, r.URL.Path)
		}
		_ = json.NewDecoder(r.Body).Decode(&got)
		w.Write([]byte(`{}`))
	}))
	defer build.Close()
	t.Setenv("OPENPAW_BUILD_URL", build.URL)
	t.Setenv("OPENPAW_BUILD_TOKEN_FILE", t.TempDir()+"/missing")

	if err := ForwardReportToBuild(context.Background(), db, agents.NewBuildClient(), "n1"); err != nil {
		t.Fatalf("forward: %v", err)
	}
	want := map[string]string{"id": "n1", "source": "openpaw", "jobName": "Morning sweep",
		"summary": "Two things need you", "body": "Full report text", "priority": "needs_you", "jobId": "job-1"}
	for k, v := range want {
		if got[k] != v {
			t.Errorf("%s = %v, want %q", k, got[k], v)
		}
	}
	if ReportsToBuild(db) {
		t.Error("setting should default to off")
	}
}

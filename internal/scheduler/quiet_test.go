package scheduler

import (
	"testing"

	"github.com/openpaw/openpaw/internal/models"
)

// A routine check with nothing to say must not file an Inbox report; a real
// report or a failure still does.
func TestFileReportSkipsQuietRuns(t *testing.T) {
	s := New(newSchedulerTestDB(t))
	filed := 0
	s.SetNotifyFunc(func(models.NotificationInput) { filed++ })
	cfg := ScheduleConfig{ID: "s1", AgentRoleSlug: "chief", PromptContent: "check"}

	s.fileReport(cfg, "e1", "success", " **NOTHING_TO_REPORT** ", "", "")
	if filed != 0 {
		t.Fatalf("quiet run filed %d reports", filed)
	}
	s.fileReport(cfg, "e2", "success", "Two launches need a decision.", "", "")
	s.fileReport(cfg, "e3", "error", "NOTHING_TO_REPORT", "boom", "")
	if filed != 2 {
		t.Fatalf("filed %d, want 2 (real report + failure)", filed)
	}
}

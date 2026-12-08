package agents

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	llm "github.com/openpaw/openpaw/internal/llm"
)

// blockingProvider answers only when released, or fails when its run is cancelled.
type blockingProvider struct {
	agentProviderStub
	release chan struct{}
	text    string
}

func (p *blockingProvider) RunAgentLoop(ctx context.Context, _ llm.AgentConfig, _ string) (*llm.AgentResult, error) {
	select {
	case <-p.release:
		return &llm.AgentResult{Text: p.text}, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

func newBackgroundTestManager(t *testing.T) (*Manager, *blockingProvider) {
	return newBackgroundTestManagerReplying(t, "Draft ready.")
}

func newBackgroundTestManagerReplying(t *testing.T, text string) (*Manager, *blockingProvider) {
	t.Helper()
	db, _ := newDatabaseToolsTestDB(t)
	if err := SeedPresetRoles(db, t.TempDir(), nil); err != nil {
		t.Fatal(err)
	}
	p := &blockingProvider{release: make(chan struct{}), text: text}
	router := llm.NewProviderRouter()
	for _, name := range []string{llm.ProviderClaudeCode, llm.ProviderCodex, llm.ProviderAntigravity} {
		router.Register(&blockingProvider{agentProviderStub: agentProviderStub{name: name, configured: true}, release: p.release, text: text})
	}
	m := NewManager(db, func(string, interface{}) {})
	m.Providers = router
	db.Exec("INSERT INTO chat_threads (id, title) VALUES ('t1', 'x')")
	return m, p
}

func countTeammateReplies(m *Manager) int {
	var n int
	m.db.QueryRow("SELECT COUNT(*) FROM chat_messages WHERE thread_id = 't1' AND agent_role_slug = 'critic'").Scan(&n)
	return n
}

func TestDelegateRunsInBackgroundAndOutlivesLeadTurn(t *testing.T) {
	m, p := newBackgroundTestManager(t)
	ctx, endTurn := context.WithCancel(context.Background())
	in, _ := json.Marshal(map[string]interface{}{"tasks": []map[string]string{{"agent_slug": "critic", "task": "Draft the post"}}})

	res := m.makeDelegateTaskHandler("t1", "chief")(ctx, "", in)
	if res.IsError {
		t.Fatalf("delegate failed: %s", res.Output)
	}
	endTurn() // the lead's turn ends right after it replies
	if live := m.LiveSubAgents("t1"); len(live) != 1 || live[0].AgentSlug != "critic" {
		t.Fatalf("live teammates = %+v", live)
	}
	close(p.release)
	deadline := time.Now().Add(2 * time.Second)
	for countTeammateReplies(m) == 0 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if countTeammateReplies(m) != 1 {
		t.Fatal("background teammate never posted its reply")
	}
}

func TestStopBackgroundCancelsTeammates(t *testing.T) {
	m, _ := newBackgroundTestManager(t)
	in, _ := json.Marshal(map[string]interface{}{"tasks": []map[string]string{{"agent_slug": "critic", "task": "Draft the post"}}})
	m.makeDelegateTaskHandler("t1", "chief")(context.Background(), "", in)

	if !m.StopBackground("t1") {
		t.Fatal("StopBackground found nothing running")
	}
	deadline := time.Now().Add(2 * time.Second)
	for len(m.LiveSubAgents("t1")) > 0 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if len(m.LiveSubAgents("t1")) != 0 || countTeammateReplies(m) != 0 {
		t.Fatal("stopped teammate kept running or posted")
	}
}

func TestBackgroundTeammateWithNoReplySaysSo(t *testing.T) {
	m, p := newBackgroundTestManagerReplying(t, "")
	in, _ := json.Marshal(map[string]interface{}{"tasks": []map[string]string{{"agent_slug": "critic", "task": "Publish the post"}}})
	m.makeDelegateTaskHandler("t1", "chief")(context.Background(), "", in)
	close(p.release)
	deadline := time.Now().Add(2 * time.Second)
	for countTeammateReplies(m) == 0 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	var content, status string
	m.db.QueryRow("SELECT content FROM chat_messages WHERE thread_id = 't1' AND agent_role_slug = 'critic'").Scan(&content)
	m.db.QueryRow("SELECT status FROM subagent_tasks WHERE thread_id = 't1'").Scan(&status)
	if !strings.Contains(content, "couldn't finish") || status != "failed" {
		t.Fatalf("empty reply: content=%q status=%q", content, status)
	}
}

package providers

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	llm "github.com/openpaw/openpaw/internal/llm"
)

func TestHermesRunSendsHistoryAndStreamsReply(t *testing.T) {
	var runBody map[string]interface{}
	var approval map[string]interface{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/health" && r.Header.Get("Authorization") != "Bearer tok" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		switch r.URL.Path {
		case "/health":
		case "/v1/runs":
			json.NewDecoder(r.Body).Decode(&runBody)
			fmt.Fprint(w, `{"run_id":"r1"}`)
		case "/v1/runs/r1/approval":
			json.NewDecoder(r.Body).Decode(&approval)
		case "/v1/runs/r1/events":
			fmt.Fprint(w, "event: message.delta\ndata: {\"delta\":\"Hello \"}\n\n"+
				"data: {\"event\":\"tool.started\",\"tool\":\"terminal\"}\n\n"+
				"data: {\"event\":\"approval.request\",\"command\":\"rm -rf /tmp/x\",\"request_id\":\"a1\"}\n\n"+
				"data: {\"event\":\"tool.completed\",\"tool\":\"terminal\"}\n\n"+
				"data: {\"event\":\"message.delta\",\"delta\":\"there\"}\n\n"+
				"data: {\"event\":\"run.completed\",\"usage\":{\"input_tokens\":7,\"output_tokens\":3}}\n\n")
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	t.Setenv(hermesTokenEnv, "tok")
	p := NewHermesProvider(func() string { return srv.URL })
	if !p.IsConfigured() {
		t.Fatal("expected configured")
	}

	var events []string
	res, err := p.RunAgentLoop(context.Background(), llm.AgentConfig{
		Session: &llm.SessionKey{ThreadID: "t1", AgentSlug: "hermes"},
		History: []llm.HistoryMessage{{Role: "user", Content: "hi"}, {Role: "assistant", Content: "yo"}, {Role: "system", Content: "skip"}},
		OnEvent: func(ev llm.StreamEvent) { events = append(events, ev.Type) },
	}, "next")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(res.Text, "Hello there") || !strings.Contains(res.Text, "rm -rf /tmp/x") {
		t.Errorf("text = %q", res.Text)
	}
	if res.InputTokens != 7 || res.OutputTokens != 3 {
		t.Errorf("usage = %d/%d", res.InputTokens, res.OutputTokens)
	}
	if h, _ := runBody["conversation_history"].([]interface{}); len(h) != 2 || runBody["session_id"] != "openpaw-t1" || runBody["input"] != "next" {
		t.Errorf("run body = %v", runBody)
	}
	if approval["choice"] != "deny" || approval["request_id"] != "a1" {
		t.Errorf("approval = %v", approval)
	}
	if got := strings.Join(events, ","); got != "text_delta,tool_start,tool_end,text_delta,result" {
		t.Errorf("events = %s", got)
	}
}

// In a live chat the command waits for the user: the prompt goes out as an
// event, the user's choice goes back to Hermes, and nothing is auto-denied.
func TestHermesApprovalAsksTheUserInALiveChat(t *testing.T) {
	answered := make(chan string, 1)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/runs":
			fmt.Fprint(w, `{"run_id":"r2"}`)
		case "/v1/runs/r2/approval":
			var b map[string]string
			json.NewDecoder(r.Body).Decode(&b)
			answered <- b["choice"]
		case "/v1/runs/r2/events":
			fl := w.(http.Flusher)
			fmt.Fprint(w, "data: {\"event\":\"approval.request\",\"command\":\"sudo systemctl restart x\",\"description\":\"restarts a service\"}\n\n")
			fl.Flush()
			choice := <-answered
			fmt.Fprintf(w, "data: {\"event\":\"approval.responded\",\"choice\":%q}\n\n", choice)
			fmt.Fprint(w, "data: {\"event\":\"message.delta\",\"delta\":\"Restarted.\"}\n\ndata: {\"event\":\"run.completed\"}\n\n")
		}
	}))
	defer srv.Close()
	t.Setenv(hermesTokenEnv, "tok")
	p := NewHermesProvider(func() string { return srv.URL })

	if err := p.ResolveApproval(context.Background(), "r2", "once"); err == nil {
		t.Fatal("answering a prompt that was never shown must fail")
	}
	var events []string
	res, err := p.RunAgentLoop(context.Background(), llm.AgentConfig{
		Attended: true,
		OnEvent: func(ev llm.StreamEvent) {
			events = append(events, ev.Type)
			if ev.Type == llm.EventApproval {
				if ev.Approval.Command != "sudo systemctl restart x" || ev.Approval.Description != "restarts a service" {
					t.Errorf("approval = %+v", ev.Approval)
				}
				go func() {
					if err := p.ResolveApproval(context.Background(), ev.Approval.ID, "once"); err != nil {
						t.Errorf("resolve: %v", err)
					}
				}()
			}
		},
	}, "restart it")
	if err != nil {
		t.Fatal(err)
	}
	if res.Text != "Restarted." {
		t.Errorf("text = %q (no decline note expected)", res.Text)
	}
	if got := strings.Join(events, ","); got != "approval,approval_done,text_delta,result" {
		t.Errorf("events = %s", got)
	}
	if err := p.ResolveApproval(context.Background(), "r2", "once"); err == nil {
		t.Error("a finished prompt must not be answerable again")
	}
}

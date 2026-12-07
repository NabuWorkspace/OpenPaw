package providers

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	llm "github.com/openpaw/openpaw/internal/llm"
)

// fakeAgy speaks just enough ACP: initialize, session/new, then a prompt turn
// that streams two text chunks and one tool call before ending the turn.
const fakeAgy = `#!/usr/bin/env python3
import json, sys
if len(sys.argv) > 1 and sys.argv[1] == "--version":
    print("1.5.25"); sys.exit(0)
def out(o): sys.stdout.write(json.dumps(o) + "\n"); sys.stdout.flush()
def upd(u): out({"jsonrpc": "2.0", "method": "session/update", "params": {"sessionId": "s1", "update": u}})
for line in sys.stdin:
    m = json.loads(line)
    meth, mid = m.get("method"), m.get("id")
    if meth == "initialize":
        out({"jsonrpc": "2.0", "id": mid, "result": {"protocolVersion": 1}})
    elif meth == "session/new":
        sysprompt = m["params"].get("_meta", {}).get("antigravity", {}).get("systemPrompt", {}).get("append", "")
        open("sys.txt", "w").write(sysprompt)
        out({"jsonrpc": "2.0", "id": mid, "result": {"sessionId": "s1"}})
    elif meth == "session/set_model":
        out({"jsonrpc": "2.0", "id": mid, "result": {}})
    elif meth == "session/prompt":
        upd({"sessionUpdate": "agent_message_chunk", "content": {"type": "text", "text": "Hello "}})
        upd({"sessionUpdate": "tool_call", "toolCallId": "t1", "title": "run_command", "rawInput": {"CommandLine": "echo hi"}})
        upd({"sessionUpdate": "tool_call_update", "toolCallId": "t1", "status": "completed", "content": [{"type": "content", "content": {"type": "text", "text": "hi"}}]})
        upd({"sessionUpdate": "agent_message_chunk", "content": {"type": "text", "text": "world"}})
        out({"jsonrpc": "2.0", "id": mid, "result": {"stopReason": "end_turn", "usage": {"inputTokens": 12, "outputTokens": 3}}})
`

type memStore map[string]string

func (m memStore) GetProviderSession(t, a, p string) string { return m[t+a+p] }
func (m memStore) PutProviderSession(t, a, p, id string)    { m[t+a+p] = id }
func (m memStore) DeleteProviderSession(t, a, p string)     { delete(m, t+a+p) }

func TestAgyProviderRunsACPTurn(t *testing.T) {
	dir := t.TempDir()
	bin := filepath.Join(dir, "agy")
	if err := os.WriteFile(bin, []byte(fakeAgy), 0755); err != nil {
		t.Fatal(err)
	}
	store := memStore{}
	p := NewAgyProvider(store, nil)
	p.binName = bin

	var events []string
	res, err := p.RunAgentLoop(context.Background(), llm.AgentConfig{
		System:       "You are Scout.",
		WorkspaceDir: dir,
		Session:      &llm.SessionKey{ThreadID: "th", AgentSlug: "scout"},
		OnEvent: func(ev llm.StreamEvent) {
			events = append(events, ev.Type+":"+ev.Text+ev.ToolName+ev.ToolOutput)
		},
	}, "hi")
	if err != nil {
		t.Fatal(err)
	}
	if res.Text != "Hello world" || res.InputTokens != 12 || res.OutputTokens != 3 {
		t.Fatalf("result = %+v", res)
	}
	got := strings.Join(events, "|")
	for _, want := range []string{"text_delta:Hello ", "tool_start:run_command", "tool_end:run_commandhi", "text_delta:world", "result:"} {
		if !strings.Contains(got, want) {
			t.Errorf("events missing %q: %s", want, got)
		}
	}
	if store.GetProviderSession("th", "scout", llm.ProviderAntigravity) != "s1" {
		t.Error("session id was not stored for resume")
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "sys.txt")); string(b) != "You are Scout." {
		t.Errorf("system prompt not passed via _meta append: %q", b)
	}
	if _, _, err := p.RunOneShot(context.Background(), "", "", "x"); err == nil {
		t.Error("agy must refuse stateless one-shot calls")
	}
}

func TestTrackToolUseFlagsHandlerCalls(t *testing.T) {
	cfg, used := trackToolUse(llm.AgentConfig{ExtraHandlers: map[string]llm.ToolHandler{
		"x": func(context.Context, string, json.RawMessage) llm.ToolResult { return llm.ToolResult{} },
	}})
	if used.Load() {
		t.Fatal("flagged before any call")
	}
	cfg.ExtraHandlers["x"](context.Background(), "", nil)
	if !used.Load() {
		t.Fatal("handler call not flagged")
	}
}

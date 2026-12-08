package providers

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"sync"
	"time"

	llm "github.com/openpaw/openpaw/internal/llm"
)

// HermesProvider talks to a Hermes agent server (the user's always-on agent on
// another machine) over its HTTP runs API. Hermes keeps its own memory, skills
// and tools, so only the user's message is sent; OpenPaw's prompt and tools
// stay on this side.
//
// ponytail: one Hermes host. Add a host list when a second Hermes exists.
type HermesProvider struct {
	url func() string

	mu         sync.Mutex
	token      string
	tokenAt    time.Time
	healthy    bool
	healthURL  string
	healthAt   time.Time
	httpClient *http.Client

	// waiting holds the runs paused on an approval the user can answer, so
	// ResolveApproval only ever speaks for a prompt OpenPaw actually showed.
	waiting sync.Map // run id -> struct{}
}

const (
	hermesKeychainService = "openpaw-hermes"
	hermesKeychainAccount = "openpaw"
	hermesTokenEnv        = "OPENPAW_HERMES_TOKEN"
)

func NewHermesProvider(url func() string) *HermesProvider {
	return &HermesProvider{url: url, httpClient: &http.Client{Timeout: 25 * time.Second}}
}

func (p *HermesProvider) Name() string { return llm.ProviderHermes }

func (p *HermesProvider) baseURL() string {
	if p.url == nil {
		return ""
	}
	return strings.TrimRight(strings.TrimSpace(p.url()), "/")
}

// readToken returns the API token from the environment or the macOS Keychain.
// It is never logged or sent to the UI.
func (p *HermesProvider) readToken() string {
	if tok := strings.TrimSpace(os.Getenv(hermesTokenEnv)); tok != "" {
		return tok
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if time.Since(p.tokenAt) < 5*time.Minute {
		return p.token
	}
	p.token = ""
	if runtime.GOOS == "darwin" {
		out, err := exec.Command("/usr/bin/security", "find-generic-password", "-s", hermesKeychainService, "-a", hermesKeychainAccount, "-w").Output()
		if err == nil {
			p.token = strings.TrimSpace(string(out))
		}
	}
	p.tokenAt = time.Now()
	return p.token
}

// SaveHermesToken stores the token in the macOS Keychain. The token goes in on
// stdin, never in a process argument.
func (p *HermesProvider) SaveToken(token string) error {
	if runtime.GOOS != "darwin" {
		return fmt.Errorf("set %s in OpenPaw's environment on this system", hermesTokenEnv)
	}
	cmd := exec.Command("/usr/bin/security", "add-generic-password", "-U", "-s", hermesKeychainService, "-a", hermesKeychainAccount, "-w")
	cmd.Stdin = strings.NewReader(token + "\n" + token + "\n")
	if out, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("couldn't save to Keychain: %s", strings.TrimSpace(string(out)))
	}
	p.mu.Lock()
	p.tokenAt = time.Time{}
	p.healthAt = time.Time{}
	p.mu.Unlock()
	return nil
}

// Refresh drops cached health and token so the next check is live.
func (p *HermesProvider) Refresh() {
	p.mu.Lock()
	p.tokenAt, p.healthAt = time.Time{}, time.Time{}
	p.mu.Unlock()
}

func (p *HermesProvider) reachable(base string) bool {
	p.mu.Lock()
	if p.healthURL == base && time.Since(p.healthAt) < 15*time.Second {
		ok := p.healthy
		p.mu.Unlock()
		return ok
	}
	p.mu.Unlock()
	client := &http.Client{Timeout: 4 * time.Second}
	ok := false
	if resp, err := client.Get(base + "/health"); err == nil {
		resp.Body.Close()
		ok = resp.StatusCode == http.StatusOK
	}
	p.mu.Lock()
	p.healthy, p.healthURL, p.healthAt = ok, base, time.Now()
	p.mu.Unlock()
	return ok
}

func (p *HermesProvider) IsConfigured() bool {
	base := p.baseURL()
	return base != "" && p.readToken() != "" && p.reachable(base)
}

func (p *HermesProvider) StatusInfo() map[string]interface{} {
	base := p.baseURL()
	hasToken := p.readToken() != ""
	reachable := base != "" && p.reachable(base)
	return map[string]interface{}{
		"available": base != "" && hasToken && reachable,
		"url":       base,
		"has_token": hasToken,
		"reachable": reachable,
	}
}

func (p *HermesProvider) ResolveModel(string, string) string { return "" }

func (p *HermesProvider) ListModels(context.Context) ([]llm.ModelInfo, error) {
	return []llm.ModelInfo{{ID: "hermes-agent", Name: "Hermes"}}, nil
}

// RunOneShot is not offered: Hermes is a full agent, not a text-completion
// backend. The router never picks it for utility calls.
func (p *HermesProvider) RunOneShot(context.Context, string, string, string) (string, *llm.UsageInfo, error) {
	return "", nil, fmt.Errorf("Hermes doesn't do one-off helper calls")
}

func (p *HermesProvider) do(ctx context.Context, token, method, path string, body interface{}, headers map[string]string) (int, []byte, error) {
	var r io.Reader
	if body != nil {
		raw, _ := json.Marshal(body)
		r = bytes.NewReader(raw)
	}
	req, err := http.NewRequestWithContext(ctx, method, p.baseURL()+path, r)
	if err != nil {
		return 0, nil, err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	resp, err := p.httpClient.Do(req)
	if err != nil {
		return 0, nil, err
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	return resp.StatusCode, data, err
}

func (p *HermesProvider) RunAgentLoop(ctx context.Context, cfg llm.AgentConfig, userMessage string) (*llm.AgentResult, error) {
	base, token := p.baseURL(), p.readToken()
	switch {
	case base == "":
		return nil, fmt.Errorf("Hermes isn't set up. Add its address in Settings → Engines")
	case token == "":
		return nil, fmt.Errorf("Hermes needs its API token. Add it in Settings → Engines")
	}

	// The runs API doesn't load past turns from a session, so the chat
	// history goes with every run. The session id only groups the runs in
	// Hermes' own session list and scopes its long-term memory.
	history := make([]map[string]string, 0, len(cfg.History))
	for _, m := range cfg.History {
		if (m.Role == "user" || m.Role == "assistant") && strings.TrimSpace(m.Content) != "" {
			history = append(history, map[string]string{"role": m.Role, "content": m.Content})
		}
	}
	body := map[string]interface{}{"input": userMessage}
	if len(history) > 0 {
		body["conversation_history"] = history
	}
	headers := map[string]string{}
	if cfg.Session != nil {
		sid := "openpaw-" + cfg.Session.ThreadID
		body["session_id"] = sid
		headers["X-Hermes-Session-Id"] = sid
		headers["X-Hermes-Session-Key"] = "openpaw:" + cfg.Session.ThreadID
	}
	status, data, err := p.do(ctx, token, http.MethodPost, "/v1/runs", body, headers)
	if err != nil {
		return nil, fmt.Errorf("couldn't start a Hermes run: %w", err)
	}
	if status/100 != 2 {
		return nil, fmt.Errorf("Hermes rejected the run (HTTP %d): %s", status, strings.TrimSpace(string(data)))
	}
	var run struct {
		RunID string `json:"run_id"`
	}
	if json.Unmarshal(data, &run); run.RunID == "" {
		return nil, fmt.Errorf("Hermes didn't return a run id")
	}

	result, err := p.stream(ctx, token, run.RunID, cfg.OnEvent, cfg.Attended)
	if ctx.Err() != nil {
		stopCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		p.do(stopCtx, token, http.MethodPost, "/v1/runs/"+run.RunID+"/stop", map[string]string{}, nil)
		cancel()
		if result == nil {
			result = &llm.AgentResult{}
		}
		result.StopReason = "cancelled"
		return result, nil
	}
	return result, err
}

// stream reads the run's server-sent events until it finishes.
func (p *HermesProvider) stream(ctx context.Context, token, runID string, onEvent func(llm.StreamEvent), attended bool) (*llm.AgentResult, error) {
	defer p.waiting.Delete(runID)
	emit := func(ev llm.StreamEvent) {
		if onEvent != nil {
			onEvent(ev)
		}
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, p.baseURL()+"/v1/runs/"+runID+"/events", nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Accept", "text/event-stream")
	resp, err := (&http.Client{}).Do(req)
	if err != nil {
		return nil, fmt.Errorf("lost the Hermes stream: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode/100 != 2 {
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		return nil, fmt.Errorf("Hermes stream HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(b)))
	}

	result := &llm.AgentResult{StopReason: "stop", NumTurns: 1}
	var text strings.Builder
	var denied []string
	toolSeq := 0
	asking := false
	open := map[string][]string{}

	handle := func(kind, raw string) (done bool, err error) {
		var ev struct {
			Event     string `json:"event"`
			Delta     string `json:"delta"`
			Tool      string `json:"tool"`
			Preview   string `json:"preview"`
			Error     any    `json:"error"`
			Output    string `json:"output"`
			Command   string `json:"command"`
			Desc      string `json:"description"`
			Choice    string `json:"choice"`
			RequestID string `json:"request_id"`
			Goal      string `json:"goal"`
			Usage     *struct {
				InputTokens  int64 `json:"input_tokens"`
				OutputTokens int64 `json:"output_tokens"`
			} `json:"usage"`
		}
		if json.Unmarshal([]byte(raw), &ev) != nil {
			return false, nil
		}
		if ev.Event != "" {
			kind = ev.Event
		}
		// Hermes moving on while a prompt is open means it stopped waiting
		// (timed out), so close the prompt.
		if asking && (kind == "message.delta" || strings.HasPrefix(kind, "tool.") || strings.HasPrefix(kind, "run.")) {
			asking = false
			p.waiting.Delete(runID)
			emit(llm.StreamEvent{Type: llm.EventApprovalDone, Text: "expired", Approval: &llm.Approval{ID: runID}})
		}
		switch kind {
		case "message.delta":
			if ev.Delta != "" {
				text.WriteString(ev.Delta)
				emit(llm.StreamEvent{Type: llm.EventTextDelta, Text: ev.Delta})
			}
		case "tool.started", "subagent.start":
			name := "Subagent"
			if kind == "tool.started" {
				name = orDefault(ev.Tool, "Tool")
			}
			toolSeq++
			id := fmt.Sprintf("hermes-%s-%d", runID, toolSeq)
			open[name] = append(open[name], id)
			emit(llm.StreamEvent{Type: llm.EventToolStart, ToolName: name, ToolID: id, ToolInput: map[string]interface{}{"detail": orDefault(ev.Preview, ev.Goal)}})
		case "tool.completed", "subagent.complete":
			name := "Subagent"
			if kind == "tool.completed" {
				name = orDefault(ev.Tool, "Tool")
			}
			if q := open[name]; len(q) > 0 {
				open[name] = q[1:]
				emit(llm.StreamEvent{Type: llm.EventToolEnd, ToolName: name, ToolID: q[0]})
			}
		case "approval.request":
			cmd := orDefault(ev.Command, ev.Preview, "a command")
			if attended {
				// Someone is watching the chat: ask them. Hermes waits (its
				// approvals.timeout, 5 min by default) and denies if nobody answers.
				asking = true
				p.waiting.Store(runID, struct{}{})
				emit(llm.StreamEvent{Type: llm.EventApproval, Approval: &llm.Approval{ID: runID, Command: cmd, Description: ev.Desc}})
				break
			}
			// Nobody is watching (scheduled or delegated run), so risky
			// commands are declined and named in the reply.
			denied = append(denied, cmd)
			payload := map[string]interface{}{"choice": "deny"}
			if ev.RequestID != "" {
				payload["request_id"] = ev.RequestID
			}
			p.do(ctx, token, http.MethodPost, "/v1/runs/"+runID+"/approval", payload, nil)
		case "approval.responded":
			asking = false
			p.waiting.Delete(runID)
			emit(llm.StreamEvent{Type: llm.EventApprovalDone, Text: ev.Choice, Approval: &llm.Approval{ID: runID}})
		case "run.completed":
			if text.Len() == 0 && ev.Output != "" {
				text.WriteString(ev.Output)
				emit(llm.StreamEvent{Type: llm.EventTextDelta, Text: ev.Output})
			}
			if ev.Usage != nil {
				result.InputTokens, result.OutputTokens = ev.Usage.InputTokens, ev.Usage.OutputTokens
			}
			return true, nil
		case "run.failed":
			msg, _ := ev.Error.(string)
			return true, fmt.Errorf("Hermes run failed: %s", orDefault(msg, "no details"))
		case "run.cancelled":
			result.StopReason = "cancelled"
			return true, nil
		}
		return false, nil
	}

	sc := bufio.NewScanner(resp.Body)
	sc.Buffer(make([]byte, 0, 256*1024), 8<<20)
	var event string
	var lines []string
	flush := func() (bool, error) {
		raw := strings.TrimSpace(strings.Join(lines, "\n"))
		kind := event
		event, lines = "", nil
		if raw == "" || raw == "[DONE]" {
			return false, nil
		}
		return handle(kind, raw)
	}
	var runErr error
	finished := false
	for !finished && sc.Scan() {
		line := sc.Text()
		switch {
		case line == "":
			finished, runErr = flush()
		case strings.HasPrefix(line, ":"):
		case strings.HasPrefix(line, "event:"):
			event = strings.TrimSpace(strings.TrimPrefix(line, "event:"))
		case strings.HasPrefix(line, "data:"):
			lines = append(lines, strings.TrimSpace(strings.TrimPrefix(line, "data:")))
		}
	}
	if !finished {
		finished, runErr = flush()
	}

	out := strings.TrimSpace(text.String())
	if len(denied) > 0 {
		out += "\n\n---\n*Hermes asked to run something that needs approval, and OpenPaw declined it: `" +
			strings.Join(denied, "`, `") + "`. Run it on the Hermes machine if you want it done.*"
	}
	result.Text = out
	emit(llm.StreamEvent{Type: llm.EventResult, Result: out, Usage: &llm.ClaudeUsage{
		InputTokens: int(result.InputTokens), OutputTokens: int(result.OutputTokens),
	}})
	return result, runErr
}

// ResolveApproval answers a command Hermes is waiting on: "once" allows it,
// "deny" refuses it.
func (p *HermesProvider) ResolveApproval(ctx context.Context, runID, choice string) error {
	if choice != "once" && choice != "deny" {
		return fmt.Errorf("unknown choice %q", choice)
	}
	if _, ok := p.waiting.Load(runID); !ok {
		return fmt.Errorf("Hermes isn't waiting on that any more")
	}
	token := p.readToken()
	status, data, err := p.do(ctx, token, http.MethodPost, "/v1/runs/"+runID+"/approval", map[string]string{"choice": choice}, nil)
	if err != nil {
		return fmt.Errorf("couldn't reach Hermes: %w", err)
	}
	if status == http.StatusConflict || status == http.StatusNotFound {
		p.waiting.Delete(runID)
		return fmt.Errorf("Hermes stopped waiting (it times out after a few minutes)")
	}
	if status/100 != 2 {
		return fmt.Errorf("Hermes said HTTP %d: %s", status, strings.TrimSpace(string(data)))
	}
	p.waiting.Delete(runID)
	return nil
}

// orDefault returns the first non-blank value; the last one is the fallback.
func orDefault(values ...string) string {
	for _, v := range values {
		if strings.TrimSpace(v) != "" {
			return v
		}
	}
	return ""
}

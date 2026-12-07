package providers

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"
	"sync"
	"sync/atomic"

	llm "github.com/openpaw/openpaw/internal/llm"
	"github.com/openpaw/openpaw/internal/logger"
	"github.com/openpaw/openpaw/internal/mcp"
)

// AgyProvider runs agents on Google Antigravity through its supported Agent
// Client Protocol server (`agy acp`), unmodified, under the user's own login.
//
// It deliberately has no stateless one-shot path: Antigravity's terms forbid
// using the harness as a raw text-completion backend, so titles, summaries and
// compaction always run on Claude Code or Codex (see llm.ProviderRouter.Utility).
type AgyProvider struct {
	binName      string
	store        llm.SessionStore
	registry     *mcp.Registry
	mcpBaseURL   string
	sem          chan struct{}
	probe        probeState
	workspaceDir func() string
}

func NewAgyProvider(store llm.SessionStore, registry *mcp.Registry) *AgyProvider {
	return &AgyProvider{binName: "agy", store: store, registry: registry, sem: make(chan struct{}, maxConcurrentCLI)}
}

func (p *AgyProvider) SetMCPBaseURL(url string)             { p.mcpBaseURL = url }
func (p *AgyProvider) SetWorkspaceDirFunc(fn func() string) { p.workspaceDir = fn }
func (p *AgyProvider) Name() string                         { return llm.ProviderAntigravity }

func (p *AgyProvider) IsConfigured() bool {
	ok, _, _ := p.probe.probe(p.binName, nil)
	return ok
}

func (p *AgyProvider) StatusInfo() map[string]interface{} {
	available, version, path := p.probe.probe(p.binName, nil)
	return map[string]interface{}{"available": available, "version": version, "path": path, "logged_in": available}
}

var agyTierModels = map[string]string{
	"haiku":  "gemini-4-neon-low",
	"sonnet": "gemini-4-neon-medium",
	"opus":   "gemini-4-neon-high",
	"fable":  "gemini-4-neon-xhigh",
}

// ResolveModel passes native agy model ids through and maps tiers to Gemini Neon.
func (p *AgyProvider) ResolveModel(name, fallback string) string {
	n := strings.TrimSpace(name)
	if strings.HasPrefix(n, "gemini-") || strings.HasPrefix(n, "claude-") {
		return n
	}
	if n == "" {
		return "" // agy's own default
	}
	return agyTierModels[llm.TierForModel(n, fallback)]
}

func (p *AgyProvider) ListModels(ctx context.Context) ([]llm.ModelInfo, error) {
	return []llm.ModelInfo{
		{ID: "", Name: "Antigravity default"},
		{ID: "gemini-4-neon-low", Name: "Gemini 4 Neon (Low)"},
		{ID: "gemini-4-neon-medium", Name: "Gemini 4 Neon (Medium)"},
		{ID: "gemini-4-neon-high", Name: "Gemini 4 Neon (High)"},
		{ID: "gemini-4-carbon-medium", Name: "Gemini 4 Carbon (Medium)"},
		{ID: "claude-opus-5-5-medium", Name: "Claude Opus 5.5 via Antigravity"},
	}, nil
}

func (p *AgyProvider) RunOneShot(ctx context.Context, model, system, prompt string) (string, *llm.UsageInfo, error) {
	return "", nil, fmt.Errorf("antigravity is not used for stateless helper calls — use Claude Code or Codex")
}

func (p *AgyProvider) RunAgentLoop(ctx context.Context, cfg llm.AgentConfig, userMessage string) (*llm.AgentResult, error) {
	if !p.IsConfigured() {
		return nil, fmt.Errorf("Antigravity CLI (agy) not found — install it and sign in once")
	}
	if !llm.IsNested(ctx) {
		if err := acquireSem(ctx, p.sem); err != nil {
			return nil, err
		}
		defer func() { <-p.sem }()
	}

	var resumeID string
	if cfg.Session != nil && p.store != nil {
		resumeID = p.store.GetProviderSession(cfg.Session.ThreadID, cfg.Session.AgentSlug, p.Name())
	}
	cfg, toolsUsed := trackToolUse(cfg)
	result, sessionID, err := p.runOnce(ctx, cfg, userMessage, resumeID)
	if err != nil && resumeID != "" && ctx.Err() == nil && !toolsUsed.Load() {
		logger.Warn("agy resume failed (%v) — retrying with a fresh session", err)
		p.store.DeleteProviderSession(cfg.Session.ThreadID, cfg.Session.AgentSlug, p.Name())
		result, sessionID, err = p.runOnce(ctx, cfg, userMessage, "")
	}
	if err == nil && cfg.Session != nil && p.store != nil && sessionID != "" {
		p.store.PutProviderSession(cfg.Session.ThreadID, cfg.Session.AgentSlug, p.Name(), sessionID)
	}
	return result, err
}

// acpConn is a minimal JSON-RPC 2.0 client over an `agy acp` process.
type acpConn struct {
	w       io.Writer
	wmu     sync.Mutex
	nextID  atomic.Int64
	mu      sync.Mutex
	pending map[int64]chan acpFrame
	onNote  func(method string, params json.RawMessage)
	onReq   func(id json.RawMessage, method string, params json.RawMessage)
}

type acpFrame struct {
	ID     json.RawMessage `json:"id,omitempty"`
	Method string          `json:"method,omitempty"`
	Params json.RawMessage `json:"params,omitempty"`
	Result json.RawMessage `json:"result,omitempty"`
	Error  *struct {
		Code    int    `json:"code"`
		Message string `json:"message"`
	} `json:"error,omitempty"`
}

func (c *acpConn) send(v interface{}) error {
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	c.wmu.Lock()
	defer c.wmu.Unlock()
	_, err = c.w.Write(append(b, '\n'))
	return err
}

func (c *acpConn) call(ctx context.Context, method string, params interface{}) (json.RawMessage, error) {
	id := c.nextID.Add(1)
	ch := make(chan acpFrame, 1)
	c.mu.Lock()
	c.pending[id] = ch
	c.mu.Unlock()
	defer func() {
		c.mu.Lock()
		delete(c.pending, id)
		c.mu.Unlock()
	}()
	if err := c.send(map[string]interface{}{"jsonrpc": "2.0", "id": id, "method": method, "params": params}); err != nil {
		return nil, err
	}
	select {
	case f, ok := <-ch:
		if !ok {
			return nil, fmt.Errorf("agy exited during %s", method)
		}
		if f.Error != nil {
			return nil, fmt.Errorf("%s: %s", method, f.Error.Message)
		}
		return f.Result, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

// read dispatches frames until the stream closes, then fails pending calls.
func (c *acpConn) read(r io.Reader) {
	scanner := bufio.NewScanner(r)
	scanner.Buffer(make([]byte, 64<<10), scannerBuffer)
	for scanner.Scan() {
		var f acpFrame
		if json.Unmarshal(scanner.Bytes(), &f) != nil {
			continue
		}
		switch {
		case f.Method != "" && len(f.ID) > 0:
			c.onReq(f.ID, f.Method, f.Params)
		case f.Method != "":
			c.onNote(f.Method, f.Params)
		case len(f.ID) > 0:
			var id int64
			if json.Unmarshal(f.ID, &id) == nil {
				c.mu.Lock()
				ch := c.pending[id]
				c.mu.Unlock()
				if ch != nil {
					ch <- f
				}
			}
		}
	}
	c.mu.Lock()
	for id, ch := range c.pending {
		close(ch)
		delete(c.pending, id)
	}
	c.mu.Unlock()
}

// agyUpdate is the subset of an ACP session/update the provider consumes.
type agyUpdate struct {
	Update struct {
		SessionUpdate string                 `json:"sessionUpdate"`
		ToolCallID    string                 `json:"toolCallId"`
		Title         string                 `json:"title"`
		Name          string                 `json:"name"`
		Kind          string                 `json:"kind"`
		Status        string                 `json:"status"`
		RawInput      map[string]interface{} `json:"rawInput"`
		RawOutput     json.RawMessage        `json:"rawOutput"`
		Content       json.RawMessage        `json:"content"`
	} `json:"update"`
}

// contentText extracts text from an ACP content block or a list of them.
func contentText(raw json.RawMessage) string {
	if len(raw) == 0 {
		return ""
	}
	var one struct {
		Text    string          `json:"text"`
		Content json.RawMessage `json:"content"`
	}
	if json.Unmarshal(raw, &one) == nil {
		if one.Text != "" {
			return one.Text
		}
		if len(one.Content) > 0 {
			return contentText(one.Content)
		}
		return ""
	}
	var many []json.RawMessage
	if json.Unmarshal(raw, &many) == nil {
		var parts []string
		for _, m := range many {
			if t := contentText(m); t != "" {
				parts = append(parts, t)
			}
		}
		return strings.Join(parts, "\n")
	}
	return ""
}

func (p *AgyProvider) runOnce(ctx context.Context, cfg llm.AgentConfig, userMessage, resumeID string) (*llm.AgentResult, string, error) {
	emit := func(ev llm.StreamEvent) {
		if cfg.OnEvent != nil {
			cfg.OnEvent(ev)
		}
	}

	workDir := cfg.WorkspaceDir
	if workDir == "" && p.workspaceDir != nil {
		workDir = p.workspaceDir()
	}
	if workDir == "" {
		workDir = cfg.WorkDir
	}
	if workDir != "" {
		os.MkdirAll(workDir, 0755)
	}

	// Unattended staff work cannot stop on a permission prompt.
	args := []string{"acp", "--dangerously-skip-permissions"}
	for _, d := range cfg.ExtraDirs {
		args = append(args, "--add-dir", d)
	}
	cmd := exec.CommandContext(ctx, p.binName, args...)
	cmd.Dir = workDir
	cmd.Env = os.Environ()
	setupProcessGroup(cmd)
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return nil, "", err
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, "", err
	}
	if err := cmd.Start(); err != nil {
		return nil, "", fmt.Errorf("agy failed to start: %w", err)
	}
	defer func() {
		stdin.Close()
		if cmd.Process != nil {
			cmd.Cancel()
		}
		cmd.Wait()
	}()

	var (
		mu        sync.Mutex
		textBuf   strings.Builder
		toolNames = map[string]string{}
	)
	conn := &acpConn{w: stdin, pending: map[int64]chan acpFrame{}}
	conn.onReq = func(id json.RawMessage, method string, params json.RawMessage) {
		if method == "session/request_permission" {
			// Fallback for builds that still ask despite the flag: allow once.
			var req struct {
				Options []struct {
					OptionID string `json:"optionId"`
					Kind     string `json:"kind"`
				} `json:"options"`
			}
			json.Unmarshal(params, &req)
			choice := ""
			for _, o := range req.Options {
				if o.Kind == "allow_once" || (choice == "" && strings.HasPrefix(o.Kind, "allow")) {
					choice = o.OptionID
				}
			}
			conn.send(map[string]interface{}{"jsonrpc": "2.0", "id": id, "result": map[string]interface{}{
				"outcome": map[string]interface{}{"outcome": "selected", "optionId": choice},
			}})
			return
		}
		conn.send(map[string]interface{}{"jsonrpc": "2.0", "id": id, "error": map[string]interface{}{"code": -32601, "message": "unsupported"}})
	}
	conn.onNote = func(method string, params json.RawMessage) {
		if method != "session/update" {
			return
		}
		var u agyUpdate
		if json.Unmarshal(params, &u) != nil {
			return
		}
		up := u.Update
		switch up.SessionUpdate {
		case "agent_message_chunk":
			if t := contentText(up.Content); t != "" {
				mu.Lock()
				textBuf.WriteString(t)
				mu.Unlock()
				emit(llm.StreamEvent{Type: llm.EventTextDelta, Text: t})
			}
		case "tool_call":
			name := firstNonEmpty(up.Name, up.Title, up.Kind, "tool")
			mu.Lock()
			toolNames[up.ToolCallID] = name
			mu.Unlock()
			emit(llm.StreamEvent{Type: llm.EventToolStart, ToolName: name, ToolID: up.ToolCallID, ToolInput: up.RawInput})
		case "tool_call_update":
			if up.Status != "completed" && up.Status != "failed" {
				return
			}
			mu.Lock()
			name := toolNames[up.ToolCallID]
			mu.Unlock()
			out := contentText(up.Content)
			if out == "" && len(up.RawOutput) > 0 {
				out = string(up.RawOutput)
			}
			if up.Status == "failed" && !strings.HasPrefix(out, "ERROR") {
				out = "ERROR: " + out
			}
			emit(llm.StreamEvent{Type: llm.EventToolEnd, ToolName: name, ToolID: up.ToolCallID, ToolOutput: out})
		}
	}
	go conn.read(stdout)

	if _, err := conn.call(ctx, "initialize", map[string]interface{}{"protocolVersion": 1, "clientCapabilities": map[string]interface{}{}}); err != nil {
		return nil, "", fmt.Errorf("agy initialize: %w", err)
	}

	mcpServers := []interface{}{}
	var mcpSession *mcp.Session
	if len(cfg.ExtraHandlers) > 0 && p.registry != nil && p.mcpBaseURL != "" {
		if exe, err := os.Executable(); err == nil {
			session := p.registry.Create(&mcp.Session{
				AgentSlug: sessionAgentSlug(cfg),
				ThreadID:  sessionThreadID(cfg),
				WorkDir:   cfg.WorkDir,
				Tools:     cfg.ExtraTools,
				Handlers:  cfg.ExtraHandlers,
			})
			defer p.registry.Release(session.Token)
			mcpSession = session
			mcpServers = append(mcpServers, map[string]interface{}{
				"name": "openpaw", "command": exe, "args": []string{"mcp-stdio", p.mcpBaseURL + session.Token}, "env": []interface{}{},
			})
		}
	}
	params := map[string]interface{}{"cwd": workDir, "mcpServers": mcpServers}
	if cfg.System != "" {
		params["_meta"] = map[string]interface{}{"antigravity": map[string]interface{}{"systemPrompt": map[string]interface{}{"append": cfg.System}}}
	}
	if len(cfg.ExtraDirs) > 0 {
		params["additionalDirectories"] = cfg.ExtraDirs
	}

	sessionID := ""
	prompt := userMessage
	if resumeID != "" {
		params["sessionId"] = resumeID
		if _, err := conn.call(ctx, "session/resume", params); err != nil {
			return nil, "", err
		}
		sessionID = resumeID
	} else {
		delete(params, "sessionId")
		raw, err := conn.call(ctx, "session/new", params)
		if err != nil {
			return nil, "", fmt.Errorf("agy session/new: %w", err)
		}
		var resp struct {
			SessionID string `json:"sessionId"`
		}
		json.Unmarshal(raw, &resp)
		sessionID = resp.SessionID
		prompt = buildReplayPrompt(cfg.History, userMessage)
	}
	emit(llm.StreamEvent{Type: llm.EventInit, SessionID: sessionID})

	if model := p.ResolveModel(cfg.Model, ""); model != "" {
		conn.call(ctx, "session/set_model", map[string]interface{}{"sessionId": sessionID, "modelId": model})
	}

	raw, err := conn.call(ctx, "session/prompt", map[string]interface{}{
		"sessionId": sessionID,
		"prompt":    []map[string]interface{}{{"type": "text", "text": prompt}},
	})
	if err != nil {
		return nil, sessionID, fmt.Errorf("agy run failed: %w", err)
	}
	var done struct {
		StopReason string `json:"stopReason"`
		Usage      *struct {
			InputTokens  int64 `json:"inputTokens"`
			OutputTokens int64 `json:"outputTokens"`
		} `json:"usage"`
	}
	json.Unmarshal(raw, &done)

	mu.Lock()
	result := &llm.AgentResult{Text: strings.TrimSpace(textBuf.String()), StopReason: "stop"}
	mu.Unlock()
	if done.StopReason == "max_turn_requests" || done.StopReason == "max_tokens" {
		result.StopReason = "max_turns"
	}
	if done.Usage != nil {
		result.InputTokens, result.OutputTokens = done.Usage.InputTokens, done.Usage.OutputTokens
	}
	if mcpSession != nil {
		result.ImageURL = mcpSession.ImageURL()
	}
	emit(llm.StreamEvent{Type: llm.EventResult, Result: result.Text, Usage: &llm.ClaudeUsage{
		InputTokens: int(result.InputTokens), OutputTokens: int(result.OutputTokens),
	}})
	return result, sessionID, nil
}

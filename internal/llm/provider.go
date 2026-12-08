package llm

import (
	"context"
	"fmt"
	"strings"
	"sync"
)

const (
	ProviderClaudeCode  = "claude-code"
	ProviderCodex       = "codex"
	ProviderAntigravity = "agy"
	// ProviderHermes is a remote Hermes agent server. It runs one agent (the
	// Hermes teammate); it is never the app default or a utility engine.
	ProviderHermes = "hermes"
)

// Provider abstracts a local, subscription-authenticated agent CLI
// (Claude Code, Codex, Antigravity). There is no API-key backend.
type Provider interface {
	Name() string
	IsConfigured() bool
	RunAgentLoop(ctx context.Context, cfg AgentConfig, userMessage string) (*AgentResult, error)
	RunOneShot(ctx context.Context, model, system, prompt string) (string, *UsageInfo, error)
	// ResolveModel translates a stored model string (legacy short name, full
	// tier or provider-native ID) into this provider's native model argument.
	ResolveModel(name, fallback string) string
	ListModels(ctx context.Context) ([]ModelInfo, error)
}

// SessionKey identifies a chat thread + agent pair for CLI providers that
// support native session resume. Nil means always run a fresh session.
type SessionKey struct {
	ThreadID  string
	AgentSlug string
}

// SessionStore persists CLI provider session IDs per thread+agent.
type SessionStore interface {
	GetProviderSession(threadID, agentSlug, provider string) string
	PutProviderSession(threadID, agentSlug, provider, sessionID string)
	DeleteProviderSession(threadID, agentSlug, provider string)
}

// TierForModel maps any stored model string to a canonical cross-provider
// tier: "haiku", "sonnet", or "opus". Unknown names fall back to the tier of
// the fallback model ID, defaulting to sonnet.
func TierForModel(name, fallback string) string {
	if tier := tierOf(name); tier != "" {
		return tier
	}
	if tier := tierOf(fallback); tier != "" {
		return tier
	}
	return "sonnet"
}

func tierOf(name string) string {
	n := strings.ToLower(strings.TrimSpace(name))
	switch {
	case n == "":
		return ""
	case strings.Contains(n, "haiku"):
		return "haiku"
	case strings.Contains(n, "fable"), strings.Contains(n, "mythos"):
		return "fable"
	case strings.Contains(n, "opus"):
		return "opus"
	case strings.Contains(n, "sonnet"):
		return "sonnet"
	}
	return ""
}

// ProviderRouter holds all registered providers and the app-wide default.
type ProviderRouter struct {
	mu        sync.RWMutex
	active    string
	providers map[string]Provider
	order     []string
}

func NewProviderRouter() *ProviderRouter {
	return &ProviderRouter{active: ProviderClaudeCode, providers: map[string]Provider{}}
}

func (r *ProviderRouter) Register(p Provider) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, ok := r.providers[p.Name()]; !ok {
		r.order = append(r.order, p.Name())
	}
	r.providers[p.Name()] = p
}

// Active returns the default provider, or the first registered one if the
// default is unknown.
func (r *ProviderRouter) Active() Provider {
	r.mu.RLock()
	defer r.mu.RUnlock()
	if p, ok := r.providers[r.active]; ok {
		return p
	}
	if len(r.order) > 0 {
		return r.providers[r.order[0]]
	}
	return nil
}

// Utility returns a provider safe for stateless, tool-less helper calls
// (titles, summaries, compaction). Antigravity is never used for these: its
// terms forbid using the harness as a raw text-completion backend.
func (r *ProviderRouter) Utility() Provider {
	if p := r.Active(); p != nil && (p.Name() == ProviderClaudeCode || p.Name() == ProviderCodex) && p.IsConfigured() {
		return p
	}
	for _, name := range []string{ProviderClaudeCode, ProviderCodex} {
		if p := r.Get(name); p != nil && p.IsConfigured() {
			return p
		}
	}
	return nil
}

func (r *ProviderRouter) ActiveName() string {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return r.active
}

func (r *ProviderRouter) Get(name string) Provider {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return r.providers[name]
}

func (r *ProviderRouter) Names() []string {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return append([]string(nil), r.order...)
}

func (r *ProviderRouter) SetActive(name string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, ok := r.providers[name]; !ok {
		return fmt.Errorf("unknown provider %q", name)
	}
	r.active = name
	return nil
}

type nestedCtxKey struct{}

// WithNested marks a run started from inside another agent's turn (delegation).
// Providers skip their concurrency semaphore for nested runs: the parent
// already holds a slot while it waits, so making the child queue for one too
// deadlocks once every slot is held by a delegating parent.
func WithNested(ctx context.Context) context.Context {
	return context.WithValue(ctx, nestedCtxKey{}, true)
}

// IsNested reports whether ctx belongs to a delegated sub-run.
func IsNested(ctx context.Context) bool {
	v, _ := ctx.Value(nestedCtxKey{}).(bool)
	return v
}

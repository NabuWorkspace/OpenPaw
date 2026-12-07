package llm

import (
	"context"
	"testing"
)

func TestTierForModel(t *testing.T) {
	cases := []struct {
		name     string
		fallback string
		want     string
	}{
		{"haiku", "", "haiku"},
		{"sonnet", "", "sonnet"},
		{"opus", "", "opus"},
		{"fable", "", "fable"},
		{"anthropic/claude-haiku-4-5", "", "haiku"},
		{"anthropic/claude-sonnet-4-6", "", "sonnet"},
		{"anthropic/claude-opus-4-6", "", "opus"},
		{"anthropic/claude-fable-5", "", "fable"},
		{"", ModelFable, "fable"},
		{"", ModelHaiku, "haiku"},
		{"", ModelSonnet, "sonnet"},
		{"", "", "sonnet"},
		{"gpt-5.1-codex", ModelHaiku, "haiku"},
		{"google/gemini-2.0-flash-001", ModelSonnet, "sonnet"},
		{"openrouter/auto", "", "sonnet"},
	}
	for _, c := range cases {
		if got := TierForModel(c.name, c.fallback); got != c.want {
			t.Errorf("TierForModel(%q, %q) = %q, want %q", c.name, c.fallback, got, c.want)
		}
	}
}

func TestContextWindowForModel(t *testing.T) {
	for model, want := range map[string]int{"haiku": 200_000, "sonnet": 200_000, "fable": 1_000_000, "unknown": 200_000, "": 200_000} {
		if got := ContextWindowForModel(model); got != want {
			t.Errorf("ContextWindowForModel(%q) = %d, want %d", model, got, want)
		}
	}
}

type fakeProvider struct {
	name       string
	configured bool
}

func (f fakeProvider) Name() string       { return f.name }
func (f fakeProvider) IsConfigured() bool { return f.configured }
func (f fakeProvider) RunAgentLoop(context.Context, AgentConfig, string) (*AgentResult, error) {
	return nil, nil
}
func (f fakeProvider) RunOneShot(context.Context, string, string, string) (string, *UsageInfo, error) {
	return "", nil, nil
}
func (f fakeProvider) ResolveModel(name, fallback string) string       { return name }
func (f fakeProvider) ListModels(context.Context) ([]ModelInfo, error) { return nil, nil }

func TestProviderRouter(t *testing.T) {
	r := NewProviderRouter()
	if r.Active() != nil || r.Utility() != nil {
		t.Fatal("empty router should have no providers")
	}
	r.Register(fakeProvider{ProviderAntigravity, true})
	r.Register(fakeProvider{ProviderCodex, true})
	if err := r.SetActive("nonexistent"); err == nil {
		t.Fatal("SetActive with unknown provider should error")
	}
	if err := r.SetActive(ProviderAntigravity); err != nil {
		t.Fatal(err)
	}
	if r.Active().Name() != ProviderAntigravity {
		t.Fatalf("active = %q", r.Active().Name())
	}
	// Antigravity must never serve stateless utility calls.
	if u := r.Utility(); u == nil || u.Name() != ProviderCodex {
		t.Fatalf("utility = %v, want codex", u)
	}
}

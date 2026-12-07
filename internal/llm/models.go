package llm

import "strings"

// Canonical cross-provider model tiers.
const (
	ModelHaiku  = "haiku"
	ModelSonnet = "sonnet"
	ModelOpus   = "opus"
	ModelFable  = "fable"
)

// CLIContextWindow is the session context window for the CLI subscription
// providers with the 1M-context capability — matches the frontend's
// CLI_CONTEXT_LIMIT so the usage bar and auto-compaction agree.
const CLIContextWindow = 1_000_000

var staticContextWindows = map[string]int{
	"haiku":  200_000,
	"sonnet": 200_000,
	"opus":   200_000,
	"fable":  1_000_000,
}

// ContextWindowForModel returns the session context window for a CLI model.
func ContextWindowForModel(model string) int {
	if w, ok := staticContextWindows[strings.ToLower(model)]; ok {
		return w
	}
	return 200_000
}

// ModelInfo describes a model a CLI provider accepts.
type ModelInfo struct {
	ID            string `json:"id"`
	Name          string `json:"name"`
	ContextLength int    `json:"context_length,omitempty"`
}

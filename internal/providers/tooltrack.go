package providers

import (
	"context"
	"encoding/json"
	"sync/atomic"

	llm "github.com/openpaw/openpaw/internal/llm"
)

// trackToolUse wraps the run's tool handlers so the caller can tell whether
// any of them fired. A failed resumed run is only retried fresh when nothing
// happened yet: replaying a turn whose tools already ran would post teammate
// replies, dispatches or todos a second time.
func trackToolUse(cfg llm.AgentConfig) (llm.AgentConfig, *atomic.Bool) {
	used := new(atomic.Bool)
	if len(cfg.ExtraHandlers) == 0 {
		return cfg, used
	}
	wrapped := make(map[string]llm.ToolHandler, len(cfg.ExtraHandlers))
	for name, h := range cfg.ExtraHandlers {
		h := h
		wrapped[name] = func(ctx context.Context, workDir string, input json.RawMessage) llm.ToolResult {
			used.Store(true)
			return h(ctx, workDir, input)
		}
	}
	cfg.ExtraHandlers = wrapped
	return cfg, used
}

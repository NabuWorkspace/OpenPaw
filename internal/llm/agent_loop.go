package llm

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
)

type HistoryMessage struct {
	Role    string
	Content string
}

type AgentConfig struct {
	Model     string
	System    string
	MaxTokens int64
	MaxTurns  int
	Tools     []string
	WorkDir   string
	// WorkspaceDir is the resolved files dir of the chat thread's own
	// workspace (data/workspaces/<threadWorkspaceID>/files). CLI providers
	// (Claude Code / Codex) prefer this for their shelled-out process cwd over
	// their global active-workspace resolver, so concurrent chats in
	// different workspaces don't share a cwd. Empty = fall back to the
	// provider's global resolver, then WorkDir. Ignored by the OpenRouter loop.
	WorkspaceDir string
	SandboxPaths []string
	// ExtraDirs are additional absolute paths (beyond WorkDir) a CLI provider
	// should grant the agent access to — e.g. Claude Code's --add-dir. Ignored
	// by the OpenRouter loop, which stays sandboxed to SandboxPaths.
	ExtraDirs     []string
	OnEvent       func(StreamEvent)
	History       []HistoryMessage
	ExtraTools    []ToolDef
	ExtraHandlers map[string]ToolHandler
	// Session enables native session resume for CLI providers (ignored by
	// the OpenRouter client, which always replays History). Nil = fresh run.
	Session *SessionKey
}

type AgentResult struct {
	Text         string
	InputTokens  int64
	OutputTokens int64
	TotalCostUSD float64
	NumTurns     int
	StopReason   string
	ImageURL     string // last image URL produced by generate_image tool
}

type UsageInfo struct {
	InputTokens  int64
	OutputTokens int64
	CostUSD      float64
}

var base64SampleRe = regexp.MustCompile(`^[A-Za-z0-9+/\s]{200,}={0,2}$`)

var binaryFieldNames = map[string]bool{
	"image_base64": true,
	"pdf_base64":   true,
	"image_data":   true,
	"imageData":    true,
	"screenshot":   true,
	"base64":       true,
	"data":         true,
}

// StripBinaryFields removes large base64-encoded values from JSON tool output
// so the LLM doesn't receive huge binary payloads as tokens. The widget
// collector should capture the full output before this is called.
func StripBinaryFields(output string) string {
	var raw map[string]json.RawMessage
	if err := json.Unmarshal([]byte(output), &raw); err != nil {
		return output
	}

	changed := false
	for key, val := range raw {
		if !binaryFieldNames[key] {
			continue
		}
		var s string
		if err := json.Unmarshal(val, &s); err != nil {
			continue
		}
		if len(s) < 500 {
			continue
		}
		sample := strings.ReplaceAll(s[:200], "\n", "")
		sample = strings.ReplaceAll(sample, "\r", "")
		if !base64SampleRe.MatchString(sample) {
			continue
		}
		sizeKB := len(s) * 3 / 4 / 1024
		replacement := fmt.Sprintf("[binary data stripped — %dKB, displayed in widget]", sizeKB)
		b, _ := json.Marshal(replacement)
		raw[key] = b
		changed = true
	}

	if !changed {
		return output
	}

	b, err := json.Marshal(raw)
	if err != nil {
		return output
	}
	return string(b)
}

// truncateToolOutput caps tool output size for the LLM context window.
// Keeps the first headBytes and last tailBytes with a truncation notice in between.
// The full output is already captured by the widget collector via OnEvent.
func truncateToolOutput(output string, maxBytes int) string {
	if len(output) <= maxBytes {
		return output
	}
	headBytes := maxBytes * 2 / 3 // ~5.3KB of 8KB
	tailBytes := maxBytes / 4     // ~2KB of 8KB
	truncatedKB := (len(output) - headBytes - tailBytes) / 1024
	return output[:headBytes] +
		fmt.Sprintf("\n\n...[truncated %dKB of tool output for context management — full output displayed in widget]...\n\n", truncatedKB) +
		output[len(output)-tailBytes:]
}

package llm

import (
	"regexp"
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
	// provider's global resolver, then WorkDir.
	WorkspaceDir string
	SandboxPaths []string
	// ReadOnly runs the CLI with a read-only sandbox (one-shot helper calls).
	ReadOnly bool
	// DisableShell withholds native shell tools (e.g. Bash) so a coordinating
	// role such as the Chief of Staff delegates tactical execution to Build or
	// teammates instead of running commands itself.
	DisableShell bool
	// MCPServers names the user's own MCP servers (from ~/.claude.json) this
	// agent is connected to, e.g. "wynter-brain". agy loads its own set.
	MCPServers []string
	// MCPDenyTools blocks specific tools per server, e.g. Brain writes for
	// teammates and scheduled runs.
	MCPDenyTools map[string][]string
	// ExtraDirs are additional absolute paths (beyond WorkDir) a CLI provider
	// should grant the agent access to — e.g. Claude Code's --add-dir. Ignored
	// by providers without an equivalent flag.
	ExtraDirs []string
	OnEvent   func(StreamEvent)
	// Attended means a person is watching this chat live and can answer an
	// approval prompt. Scheduled and delegated runs leave it false.
	Attended      bool
	History       []HistoryMessage
	ExtraTools    []ToolDef
	ExtraHandlers map[string]ToolHandler
	// Session enables native session resume for CLI providers (ignored by
	// providers without resume, which replay History). Nil = fresh run.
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

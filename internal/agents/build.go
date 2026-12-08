package agents

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/openpaw/openpaw/internal/database"
	llm "github.com/openpaw/openpaw/internal/llm"
)

// BuildClient talks to the local Build daemon (buildd). OpenPaw never runs
// coding sessions itself: the staff hands repo work to Build, watches it, and
// reaches the iPhone through Build's push relay.
type BuildClient struct {
	BaseURL   string
	TokenFile string
	http      *http.Client

	upMu sync.Mutex
	upAt time.Time
	up   bool
}

// Up reports whether Build answers on this machine. Any HTTP reply counts;
// only a connection failure or timeout means it is not running. Cached for a
// minute so prompt assembly never waits on it more than once.
func (c *BuildClient) Up(ctx context.Context) bool {
	c.upMu.Lock()
	defer c.upMu.Unlock()
	if !c.upAt.IsZero() && time.Since(c.upAt) < time.Minute {
		return c.up
	}
	ctx, cancel := context.WithTimeout(ctx, 1500*time.Millisecond)
	defer cancel()
	c.up = false
	if req, err := http.NewRequestWithContext(ctx, http.MethodHead, c.BaseURL+"/api/sessions", nil); err == nil {
		if resp, err := c.http.Do(req); err == nil {
			resp.Body.Close()
			c.up = true
		}
	}
	c.upAt = time.Now()
	return c.up
}

// NewBuildClient points at buildd on this machine. OPENPAW_BUILD_URL and
// OPENPAW_BUILD_TOKEN_FILE override the defaults.
func NewBuildClient() *BuildClient {
	base := os.Getenv("OPENPAW_BUILD_URL")
	if base == "" {
		base = "http://127.0.0.1:7420"
	}
	tokenFile := os.Getenv("OPENPAW_BUILD_TOKEN_FILE")
	if tokenFile == "" {
		home, _ := os.UserHomeDir()
		tokenFile = filepath.Join(home, ".build", "auth.token")
	}
	return &BuildClient{BaseURL: strings.TrimRight(base, "/"), TokenFile: tokenFile, http: &http.Client{Timeout: 20 * time.Second}}
}

func (c *BuildClient) do(ctx context.Context, method, path string, body, out interface{}) error {
	var rdr io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return err
		}
		rdr = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.BaseURL+path, rdr)
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	// Read per call: Build may rotate the token while OpenPaw is running.
	if tok, err := os.ReadFile(c.TokenFile); err == nil {
		req.Header.Set("Authorization", "Bearer "+strings.TrimSpace(string(tok)))
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return fmt.Errorf("Build is not reachable at %s — is the Build app running? (%v)", c.BaseURL, err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if resp.StatusCode >= 300 {
		return fmt.Errorf("Build %s %s: HTTP %d: %s", method, path, resp.StatusCode, strings.TrimSpace(string(raw)))
	}
	if out != nil && len(raw) > 0 {
		return json.Unmarshal(raw, out)
	}
	return nil
}

// BuildSession is the subset of a Build session summary the staff reads.
type BuildSession struct {
	ID        string `json:"id"`
	Title     string `json:"title"`
	MachineID string `json:"machineId"`
	Cwd       string `json:"cwd"`
	Harness   string `json:"harness"`
	Status    string `json:"status"`
	Archived  bool   `json:"archived"`
	UpdatedAt string `json:"updatedAt"`
	Summary   *struct {
		State     string `json:"state"`
		Direction string `json:"direction"`
		Latest    string `json:"latest"`
	} `json:"summary"`
}

func (c *BuildClient) Sessions(ctx context.Context) ([]BuildSession, error) {
	var out []BuildSession
	err := c.do(ctx, http.MethodGet, "/api/sessions?summary=1", nil, &out)
	return out, err
}

// Dispatch creates a Build chat in cwd and sends it the brief.
func (c *BuildClient) Dispatch(ctx context.Context, title, cwd, harness, model, machineID, prompt string) (string, error) {
	var created struct {
		ID string `json:"id"`
	}
	body := map[string]interface{}{
		"title": title, "cwd": cwd, "harness": harness, "model": model,
		"machineId": machineID, "chatMode": "build",
	}
	if err := c.do(ctx, http.MethodPost, "/api/sessions", body, &created); err != nil {
		return "", err
	}
	if created.ID == "" {
		return "", fmt.Errorf("Build created a session without an id")
	}
	if err := c.do(ctx, http.MethodPost, "/api/sessions/"+created.ID+"/messages", map[string]interface{}{"text": prompt}, nil); err != nil {
		return created.ID, fmt.Errorf("session %s created but the brief was not sent: %w", created.ID, err)
	}
	return created.ID, nil
}

// Notify sends an iPhone push through Build's relay.
func (c *BuildClient) Notify(ctx context.Context, title, body, dedupeKey string) error {
	no := false
	return c.do(ctx, http.MethodPost, "/api/push/notify", map[string]interface{}{
		"title": title, "body": body, "dedupeKey": dedupeKey, "appendToChat": &no,
	}, nil)
}

// BuildReport is one inbox report sent to Build's reports inbox.
type BuildReport struct {
	ID       string
	Title    string
	Summary  string
	Body     string
	Priority string // OpenPaw priority: low | normal | high
	JobID    string
	RunAt    time.Time
}

// PostReport files a report in Build's reports inbox, next to Hermes'.
// Posting the same id again replaces it.
func (c *BuildClient) PostReport(ctx context.Context, r BuildReport) error {
	priority := "fyi"
	if r.Priority == "high" {
		priority = "needs_you"
	}
	return c.do(ctx, http.MethodPost, "/api/reports", map[string]interface{}{
		"source": "openpaw", "sourceLabel": "OpenPaw", "id": r.ID,
		"jobId": r.JobID, "jobName": r.Title, "summary": r.Summary, "body": r.Body,
		"priority": priority, "runAt": r.RunAt.UTC().Format(time.RFC3339),
	}, nil)
}

func BuildBuildToolDefs() []llm.ToolDef {
	return []llm.ToolDef{
		databaseToolDef("build_dispatch",
			"Hand coding or repo work to a new Build chat (the user's coding studio). Write a self-contained brief: goal, constraints, and done-when. Calling again with the same title, cwd, and prompt returns the existing session instead of creating a duplicate.",
			map[string]interface{}{
				"type": "object",
				"properties": map[string]interface{}{
					"title":      map[string]interface{}{"type": "string", "description": "Short chat title"},
					"cwd":        map[string]interface{}{"type": "string", "description": "Absolute repo/folder path, e.g. /Users/me/Work/project"},
					"prompt":     map[string]interface{}{"type": "string", "description": "The full brief for the coding agent"},
					"harness":    map[string]interface{}{"type": "string", "enum": []string{"claude", "codex", "antigravity"}, "default": "claude"},
					"model":      map[string]interface{}{"type": "string", "description": "Optional model, e.g. opus, sonnet, gpt-5.5"},
					"machine_id": map[string]interface{}{"type": "string", "description": "Optional Build machine id; default is this machine"},
				},
				"required": []string{"title", "cwd", "prompt"},
			}),
		databaseToolDef("build_sessions",
			"List recent Build chats with status and an AI summary (state, direction, latest). Use to report what is moving, blocked, or finished.",
			map[string]interface{}{
				"type": "object",
				"properties": map[string]interface{}{
					"query":           map[string]interface{}{"type": "string", "description": "Filter by title or folder (case-insensitive)"},
					"only_dispatched": map[string]interface{}{"type": "boolean", "default": false, "description": "Only chats the staff dispatched"},
					"limit":           map[string]interface{}{"type": "integer", "minimum": 1, "maximum": 50, "default": 15},
				},
			}),
		databaseToolDef("notify_phone",
			"Send a short push notification to the user's iPhone via Build. Only for things that need attention soon; never for routine updates.",
			map[string]interface{}{
				"type": "object",
				"properties": map[string]interface{}{
					"title": map[string]interface{}{"type": "string"},
					"body":  map[string]interface{}{"type": "string", "description": "One or two sentences"},
				},
				"required": []string{"title", "body"},
			}),
	}
}

func buildBuildPromptSection(buildUp bool) string {
	if !buildUp {
		return "## BUILD (CODING STUDIO)\n" +
			"Build, the user's coding app, is not running on this machine, so `build_dispatch` and `build_sessions` will fail. " +
			"When the user explicitly asks for coding work, you may do it directly in the workspace folder with your own tools. " +
			"For bigger jobs, suggest they install or open Build and hand it over there. Do not start coding unasked.\n"
	}
	return "## BUILD (CODING STUDIO)\n" +
		"You do not write code here. Coding, repo changes, tests, and anything needing a terminal go to Build with `build_dispatch` " +
		"(a clear brief: folder, goal, done-when). Check progress with `build_sessions`. Use `notify_phone` sparingly, only for decisions or blockers.\n"
}

func dispatchKey(threadID, title, cwd, prompt string) string {
	h := sha256.Sum256([]byte(threadID + "\x00" + title + "\x00" + cwd + "\x00" + prompt))
	return hex.EncodeToString(h[:16])
}

// MakeBuildToolHandlers wires the Build tools for one agent turn.
func MakeBuildToolHandlers(db *database.DB, client *BuildClient, agentSlug, threadID string) map[string]llm.ToolHandler {
	return map[string]llm.ToolHandler{
		"build_dispatch": func(ctx context.Context, _ string, input json.RawMessage) llm.ToolResult {
			var in struct {
				Title, Cwd, Prompt, Harness, Model string
				MachineID                          string `json:"machine_id"`
			}
			if err := json.Unmarshal(input, &in); err != nil {
				return databaseToolError(err)
			}
			in.Title, in.Cwd, in.Prompt = strings.TrimSpace(in.Title), strings.TrimSpace(in.Cwd), strings.TrimSpace(in.Prompt)
			if in.Title == "" || in.Cwd == "" || in.Prompt == "" {
				return databaseToolError(fmt.Errorf("title, cwd, and prompt are required"))
			}
			if !filepath.IsAbs(in.Cwd) {
				return databaseToolError(fmt.Errorf("cwd must be an absolute path"))
			}
			if in.Harness == "" {
				in.Harness = "claude"
			}
			key := dispatchKey(threadID, in.Title, in.Cwd, in.Prompt)
			var existing string
			if db.QueryRow("SELECT session_id FROM build_dispatches WHERE dedupe_key = ?", key).Scan(&existing) == nil {
				return databaseToolJSON(map[string]string{"session_id": existing, "status": "already dispatched"})
			}
			id, err := client.Dispatch(ctx, in.Title, in.Cwd, in.Harness, in.Model, in.MachineID, in.Prompt)
			if id != "" {
				db.Exec(`INSERT OR IGNORE INTO build_dispatches (id, dedupe_key, session_id, title, cwd, harness, agent_role_slug, thread_id)
					VALUES (?, ?, ?, ?, ?, ?, ?, ?)`, uuid.New().String(), key, id, in.Title, in.Cwd, in.Harness, agentSlug, threadID)
				db.LogAudit("system", "build_dispatch", "agent", "agent_role", agentSlug, in.Title)
			}
			if err != nil {
				return databaseToolError(err)
			}
			return databaseToolJSON(map[string]string{"session_id": id, "status": "dispatched"})
		},
		"build_sessions": func(ctx context.Context, _ string, input json.RawMessage) llm.ToolResult {
			var in struct {
				Query          string
				OnlyDispatched bool `json:"only_dispatched"`
				Limit          int
			}
			json.Unmarshal(input, &in)
			if in.Limit <= 0 || in.Limit > 50 {
				in.Limit = 15
			}
			sessions, err := client.Sessions(ctx)
			if err != nil {
				return databaseToolError(err)
			}
			dispatched := map[string]bool{}
			if in.OnlyDispatched {
				rows, err := db.Query("SELECT session_id FROM build_dispatches")
				if err == nil {
					for rows.Next() {
						var id string
						if rows.Scan(&id) == nil {
							dispatched[id] = true
						}
					}
					rows.Close()
				}
			}
			q := strings.ToLower(strings.TrimSpace(in.Query))
			var out []BuildSession
			for _, s := range sessions {
				if s.Archived || (in.OnlyDispatched && !dispatched[s.ID]) {
					continue
				}
				if q != "" && !strings.Contains(strings.ToLower(s.Title+" "+s.Cwd), q) {
					continue
				}
				out = append(out, s)
			}
			sort.Slice(out, func(i, j int) bool { return out[i].UpdatedAt > out[j].UpdatedAt })
			if len(out) > in.Limit {
				out = out[:in.Limit]
			}
			return databaseToolJSON(out)
		},
		"notify_phone": func(ctx context.Context, _ string, input json.RawMessage) llm.ToolResult {
			var in struct{ Title, Body string }
			if err := json.Unmarshal(input, &in); err != nil || strings.TrimSpace(in.Body) == "" {
				return databaseToolError(fmt.Errorf("title and body are required"))
			}
			key := "openpaw:" + dispatchKey(agentSlug, in.Title, "", in.Body)
			if err := client.Notify(ctx, in.Title, in.Body, key); err != nil {
				return databaseToolError(err)
			}
			return llm.ToolResult{Output: "Sent."}
		},
	}
}

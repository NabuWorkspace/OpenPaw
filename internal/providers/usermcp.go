package providers

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"

	llm "github.com/openpaw/openpaw/internal/llm"
)

// Agents reach the user's own MCP servers (Brain, shipd, farmwork...) through
// the definitions already in ~/.claude.json. OpenPaw never copies or stores
// their secrets: each run reads the definition and hands the agent only the
// servers it was given. agy loads its own MCP setup, so it isn't scoped here.

type userMCPServer struct {
	Type    string            `json:"type,omitempty"`
	URL     string            `json:"url,omitempty"`
	Headers map[string]string `json:"headers,omitempty"`
	Command string            `json:"command,omitempty"`
	Args    []string          `json:"args,omitempty"`
	Env     map[string]string `json:"env,omitempty"`
}

// UserMCPServer is the secret-free view shown in the agent editor.
type UserMCPServer struct {
	Name      string `json:"name"`
	Transport string `json:"transport"`
}

var userMCPCache struct {
	sync.Mutex
	mod     time.Time
	servers map[string]userMCPServer
}

// userMCPConfigPath is a var so tests can point it elsewhere.
var userMCPConfigPath = func() string {
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return filepath.Join(home, ".claude.json")
}

func loadUserMCPServers() map[string]userMCPServer {
	path := userMCPConfigPath()
	info, err := os.Stat(path)
	if err != nil {
		return nil
	}
	userMCPCache.Lock()
	defer userMCPCache.Unlock()
	if userMCPCache.servers != nil && info.ModTime().Equal(userMCPCache.mod) {
		return userMCPCache.servers
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	var cfg struct {
		MCPServers map[string]userMCPServer `json:"mcpServers"`
	}
	if json.Unmarshal(data, &cfg) != nil {
		return nil
	}
	delete(cfg.MCPServers, "openpaw") // OpenPaw's own bridge is added per run
	userMCPCache.mod, userMCPCache.servers = info.ModTime(), cfg.MCPServers
	return cfg.MCPServers
}

// ListUserMCPServers returns the servers an agent can be connected to.
func ListUserMCPServers() []UserMCPServer {
	servers := loadUserMCPServers()
	out := make([]UserMCPServer, 0, len(servers))
	for name, s := range servers {
		t := "stdio"
		if s.URL != "" {
			t = "http"
		}
		out = append(out, UserMCPServer{Name: name, Transport: t})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

// selectUserMCP resolves an agent's server names, skipping any that aren't
// configured on this machine. Sorted so argv stays stable across runs.
func selectUserMCP(names []string) ([]string, map[string]userMCPServer) {
	if len(names) == 0 {
		return nil, nil
	}
	all := loadUserMCPServers()
	picked := map[string]userMCPServer{}
	var order []string
	for _, n := range names {
		if s, ok := all[n]; ok && (s.URL != "" || s.Command != "") {
			if _, dup := picked[n]; !dup {
				picked[n] = s
				order = append(order, n)
			}
		}
	}
	sort.Strings(order)
	return order, picked
}

// writeClaudeMCPConfig writes a private per-run --mcp-config file, so header
// tokens never appear in the process list.
func writeClaudeMCPConfig(servers map[string]interface{}) (string, func(), error) {
	f, err := os.CreateTemp("", "openpaw-mcp-*.json")
	if err != nil {
		return "", nil, err
	}
	cleanup := func() { os.Remove(f.Name()) }
	if err := f.Chmod(0600); err != nil {
		f.Close()
		cleanup()
		return "", nil, err
	}
	err = json.NewEncoder(f).Encode(map[string]interface{}{"mcpServers": servers})
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		cleanup()
		return "", nil, err
	}
	return f.Name(), cleanup, nil
}

// codexUserMCP turns the agent's servers into `-c` overrides (codex runs with
// --ignore-user-config in scoped mode, so they must be passed explicitly).
// Header and env values travel as environment variables, never as argv.
func codexUserMCP(cfg llm.AgentConfig) (args []string, env []string) {
	order, servers := selectUserMCP(cfg.MCPServers)
	n := 0
	envRef := func(val string) string {
		key := fmt.Sprintf("OPENPAW_MCP_SECRET_%d", n)
		n++
		env = append(env, key+"="+val)
		return key
	}
	for _, name := range order {
		s := servers[name]
		// codex's -c parser splits on dots and doesn't unquote, so only
		// bare-key names (letters, digits, - and _) can be passed.
		if !bareTOMLKey.MatchString(name) {
			continue
		}
		key := "mcp_servers." + name
		if s.URL != "" {
			args = append(args, "-c", fmt.Sprintf("%s.url=%q", key, s.URL))
			if len(s.Headers) > 0 {
				args = append(args, "-c", fmt.Sprintf("%s.env_http_headers=%s", key, tomlInlineTable(s.Headers, envRef)))
			}
		} else {
			args = append(args, "-c", fmt.Sprintf("%s.command=%q", key, s.Command))
			if len(s.Args) > 0 {
				quoted := make([]string, len(s.Args))
				for i, a := range s.Args {
					quoted[i] = fmt.Sprintf("%q", a)
				}
				args = append(args, "-c", fmt.Sprintf("%s.args=[%s]", key, strings.Join(quoted, ",")))
			}
			if len(s.Env) > 0 {
				// codex passes env_vars through from its own environment.
				keys := sortedKeys(s.Env)
				quoted := make([]string, len(keys))
				for i, k := range keys {
					env = append(env, k+"="+s.Env[k])
					quoted[i] = fmt.Sprintf("%q", k)
				}
				args = append(args, "-c", fmt.Sprintf("%s.env_vars=[%s]", key, strings.Join(quoted, ",")))
			}
		}
		if deny := cfg.MCPDenyTools[name]; len(deny) > 0 {
			quoted := make([]string, len(deny))
			for i, t := range deny {
				quoted[i] = fmt.Sprintf("%q", t)
			}
			args = append(args, "-c", fmt.Sprintf("%s.disabled_tools=[%s]", key, strings.Join(quoted, ",")))
		}
		args = append(args, "-c", key+`.default_tools_approval_mode="approve"`)
	}
	return args, env
}

var bareTOMLKey = regexp.MustCompile(`^[A-Za-z0-9_-]+$`)

func tomlInlineTable(m map[string]string, value func(string) string) string {
	keys := sortedKeys(m)
	parts := make([]string, len(keys))
	for i, k := range keys {
		parts[i] = fmt.Sprintf("%q=%q", k, value(m[k]))
	}
	return "{" + strings.Join(parts, ",") + "}"
}

func sortedKeys(m map[string]string) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

// claudeDeniedTools lists blocked MCP tools in Claude's mcp__server__tool form.
func claudeDeniedTools(cfg llm.AgentConfig) []string {
	var out []string
	for server, tools := range cfg.MCPDenyTools {
		for _, t := range tools {
			out = append(out, "mcp__"+server+"__"+t)
		}
	}
	sort.Strings(out)
	return out
}

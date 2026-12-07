package providers

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	llm "github.com/openpaw/openpaw/internal/llm"
)

func TestUserMCPScopesServersAndKeepsSecretsOffArgv(t *testing.T) {
	path := filepath.Join(t.TempDir(), "claude.json")
	os.WriteFile(path, []byte(`{"mcpServers":{
		"brain":{"type":"http","url":"https://brain.example/mcp","headers":{"Authorization":"Bearer s3cret"}},
		"shipd":{"command":"/bin/shipd","args":["mcp"],"env":{"SHIPD_TOKEN":"t0k"}},
		"other":{"type":"http","url":"https://other.example/mcp"}}}`), 0600)
	old := userMCPConfigPath
	userMCPConfigPath = func() string { return path }
	defer func() { userMCPConfigPath = old }()

	names, _ := selectUserMCP([]string{"shipd", "missing", "brain"})
	if strings.Join(names, ",") != "brain,shipd" {
		t.Fatalf("selected %v, want brain,shipd (missing skipped, other not given)", names)
	}

	args, env := codexUserMCP(llm.AgentConfig{MCPServers: []string{"brain", "shipd"}, MCPDenyTools: map[string][]string{"brain": {"upsert_entry"}}})
	argv := strings.Join(args, " ")
	if strings.Contains(argv, "s3cret") || strings.Contains(argv, "t0k") || strings.Contains(argv, "other") {
		t.Fatalf("secret or unselected server leaked into argv: %s", argv)
	}
	for _, want := range []string{
		`mcp_servers.brain.url="https://brain.example/mcp"`,
		`mcp_servers.brain.env_http_headers={"Authorization"="OPENPAW_MCP_SECRET_0"}`,
		`mcp_servers.shipd.command="/bin/shipd"`,
		`mcp_servers.shipd.env_vars=["SHIPD_TOKEN"]`,
		`mcp_servers.brain.disabled_tools=["upsert_entry"]`,
	} {
		if !strings.Contains(argv, want) {
			t.Errorf("argv missing %s\n%s", want, argv)
		}
	}
	if strings.Join(env, ";") != "OPENPAW_MCP_SECRET_0=Bearer s3cret;SHIPD_TOKEN=t0k" {
		t.Errorf("env = %v", env)
	}
}

// runJSONL used to reset cmd.Env, silently dropping MCP secrets and the
// Claude tool-timeout settings every provider sets.
func TestRunJSONLKeepsCallerEnv(t *testing.T) {
	cmd := exec.CommandContext(context.Background(), "sh", "-c", `printf '{"v":"%s"}\n' "$OPENPAW_TEST_VAR"`)
	cmd.Env = append(os.Environ(), "OPENPAW_TEST_VAR=kept")
	var got string
	if _, err := runJSONL(cmd, "", func(line []byte) { got = string(line) }); err != nil {
		t.Fatal(err)
	}
	if got != `{"v":"kept"}` {
		t.Fatalf("env var lost: %s", got)
	}
}

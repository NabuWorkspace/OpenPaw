package agents

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/openpaw/openpaw/internal/tmux"
	"github.com/openpaw/openpaw/internal/worktree"
)

// The reported failure, run for real: an agent's working directory is not the
// repository, and the repository is named by a leading `cd` in the command.
// Before the fix this errored with "not inside a git repository" and no
// isolation happened at all.
func TestLive_WorktreeDispatchFindsTheRepoNamedInTheCommand(t *testing.T) {
	requireLiveTools(t)

	repo := newLiveRepo(t)
	agentDir := t.TempDir() // where the agent lives — deliberately not a repo

	m := &Manager{}
	session := fmt.Sprintf("openpaw-wt-%d", time.Now().UnixNano())
	t.Cleanup(func() { tmux.Kill(context.Background(), session) })

	args, _ := json.Marshal(map[string]interface{}{
		"command":  fmt.Sprintf("cd %s && pwd > where.txt && git rev-parse --abbrev-ref HEAD >> where.txt", repo),
		"session":  session,
		"worktree": true,
		"watch":    false,
	})
	res := m.handleTmuxRun("")(context.Background(), agentDir, args)

	if res.IsError {
		t.Fatalf("dispatch failed: %s", res.Output)
	}
	if !strings.Contains(res.Output, "own worktree") {
		t.Fatalf("no isolation was reported:\n%s", res.Output)
	}

	trees, err := worktree.List(context.Background(), repo)
	if err != nil {
		t.Fatalf("listing worktrees: %v", err)
	}
	if len(trees) != 1 {
		t.Fatalf("got %d worktrees, want 1 — the repo in the command was not found", len(trees))
	}
	t.Cleanup(func() { worktree.Remove(context.Background(), trees[0].Path) })

	// The command must actually run inside the worktree. A surviving `cd` to the
	// original checkout would walk straight back out of the isolation, and the
	// result would look identical from the outside.
	where := filepath.Join(trees[0].Path, "where.txt")
	if !waitForFile(where, 10*time.Second) {
		logs, _ := tmux.Logs(context.Background(), session, 40)
		t.Fatalf("the command did not run in the worktree at %s. Pane:\n%s", trees[0].Path, logs)
	}

	body, err := os.ReadFile(where)
	if err != nil {
		t.Fatalf("reading %s: %v", where, err)
	}
	got := strings.TrimSpace(string(body))
	if strings.Contains(got, repo+"\n") || strings.HasPrefix(got, repo) {
		t.Errorf("the session ran in the shared checkout, not the worktree:\n%s", got)
	}
	if !strings.Contains(got, trees[0].Branch) {
		t.Errorf("the session is not on the isolated branch %q:\n%s", trees[0].Branch, got)
	}
}

// An explicit cwd is the clearer way to say the same thing, and has to work
// whether or not the command carries a cd of its own.
func TestLive_WorktreeDispatchHonoursCwd(t *testing.T) {
	requireLiveTools(t)

	repo := newLiveRepo(t)
	m := &Manager{}
	session := fmt.Sprintf("openpaw-wt-cwd-%d", time.Now().UnixNano())
	t.Cleanup(func() { tmux.Kill(context.Background(), session) })

	args, _ := json.Marshal(map[string]interface{}{
		"command":  "pwd > where.txt",
		"cwd":      repo,
		"session":  session,
		"worktree": true,
		"watch":    false,
	})
	res := m.handleTmuxRun("")(context.Background(), t.TempDir(), args)

	if res.IsError {
		t.Fatalf("dispatch failed: %s", res.Output)
	}
	trees, err := worktree.List(context.Background(), repo)
	if err != nil || len(trees) != 1 {
		t.Fatalf("worktrees = %v, err = %v — cwd was not used to find the repo", trees, err)
	}
	t.Cleanup(func() { worktree.Remove(context.Background(), trees[0].Path) })

	if !waitForFile(filepath.Join(trees[0].Path, "where.txt"), 10*time.Second) {
		t.Errorf("the command did not run in the worktree at %s", trees[0].Path)
	}
}

func requireLiveTools(t *testing.T) {
	t.Helper()
	if !tmux.Available() {
		t.Skip("tmux is not installed")
	}
	if !worktree.Available() {
		t.Skip("git is not installed")
	}
}

func newLiveRepo(t *testing.T) string {
	t.Helper()

	repo := filepath.Join(t.TempDir(), "app")
	if err := os.MkdirAll(repo, 0755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	for _, args := range [][]string{
		{"init", "-b", "main"},
		{"config", "user.email", "test@example.com"},
		{"config", "user.name", "Test"},
	} {
		cmd := exec.Command("git", args...)
		cmd.Dir = repo
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %s: %v\n%s", strings.Join(args, " "), err, out)
		}
	}
	if err := os.WriteFile(filepath.Join(repo, "README.md"), []byte("hi\n"), 0644); err != nil {
		t.Fatalf("write: %v", err)
	}
	for _, args := range [][]string{{"add", "."}, {"commit", "-m", "first"}} {
		cmd := exec.Command("git", args...)
		cmd.Dir = repo
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %s: %v\n%s", strings.Join(args, " "), err, out)
		}
	}

	// git resolves worktree paths through their real location, and a macOS temp
	// dir is reached through a symlink.
	real, err := filepath.EvalSymlinks(repo)
	if err != nil {
		t.Fatalf("resolving %s: %v", repo, err)
	}
	return real
}

func waitForFile(path string, limit time.Duration) bool {
	deadline := time.Now().Add(limit)
	for time.Now().Before(deadline) {
		if info, err := os.Stat(path); err == nil && info.Size() > 0 {
			return true
		}
		time.Sleep(150 * time.Millisecond)
	}
	return false
}

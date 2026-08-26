package toolmgr

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/openpaw/openpaw/internal/database"
	"github.com/openpaw/openpaw/internal/logger"
	"github.com/openpaw/openpaw/internal/toollibrary"
)

type BroadcastFunc func(msgType string, payload interface{})

// SecretDecryptor decrypts secret values. Satisfied by secrets.Manager.
type SecretDecryptor interface {
	Decrypt(encrypted string) (string, error)
}

type RunningTool struct {
	ToolID    string
	Port      int
	PID       int
	Status    string // "starting", "running", "stopped", "error"
	Cmd       *exec.Cmd
	Cancel    context.CancelFunc
	Dir       string
	Error     string
	StartedAt time.Time
	Restarts  int
	logFile   *os.File
}

type Manager struct {
	db           *database.DB
	toolsDir     string
	toolDataDir  string
	tools        map[string]*RunningTool
	mu           sync.RWMutex
	nextPort     int
	broadcast    BroadcastFunc
	ctx          context.Context
	cancel       context.CancelFunc
	httpClient   *http.Client
	healthClient *http.Client
	secrets      SecretDecryptor
}

func New(db *database.DB, toolsDir, toolDataDir string, broadcast BroadcastFunc, secrets SecretDecryptor) *Manager {
	ctx, cancel := context.WithCancel(context.Background())
	return &Manager{
		db:           db,
		toolsDir:     toolsDir,
		toolDataDir:  toolDataDir,
		tools:        make(map[string]*RunningTool),
		nextPort:     9100,
		broadcast:    broadcast,
		ctx:          ctx,
		cancel:       cancel,
		httpClient:   &http.Client{Timeout: 45 * time.Minute},
		healthClient: &http.Client{Timeout: 2 * time.Second},
		secrets:      secrets,
	}
}

func (m *Manager) Start() {
	ids, err := m.startupToolIDs()
	if err != nil {
		logger.Error("Failed to query tools for startup: %v", err)
		return
	}

	for _, id := range ids {
		toolDir := filepath.Join(m.toolsDir, id)
		binaryPath := filepath.Join(toolDir, "tool")
		if _, err := os.Stat(binaryPath); os.IsNotExist(err) {
			if err := m.CompileTool(id); err != nil {
				logger.Error("Failed to compile tool %s on startup: %v", id, err)
				continue
			}
		}
		if err := m.StartTool(id); err != nil {
			logger.Error("Failed to start tool %s on startup: %v", id, err)
		}
	}
}

func (m *Manager) startupToolIDs() ([]string, error) {
	rows, err := m.db.Query(
		`SELECT t.id
		 FROM tools t
		 WHERE t.deleted_at IS NULL
		   AND (t.enabled = 1
		        OR t.owner_agent_slug != ''
		        OR EXISTS (SELECT 1 FROM agent_tool_access ata WHERE ata.tool_id = t.id))
		 ORDER BY t.created_at, t.id`,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return ids, nil
}

func (m *Manager) Shutdown() {
	m.cancel()

	m.mu.Lock()
	toolsCopy := make(map[string]*RunningTool)
	for k, v := range m.tools {
		toolsCopy[k] = v
	}
	m.mu.Unlock()

	for id, rt := range toolsCopy {
		if rt.Cmd != nil && rt.Cmd.Process != nil {
			rt.Cmd.Process.Signal(os.Interrupt)
			done := make(chan error, 1)
			go func() { done <- rt.Cmd.Wait() }()
			select {
			case <-done:
			case <-time.After(5 * time.Second):
				rt.Cmd.Process.Kill()
			}
		}
		closeLogFile(rt)
		m.updateToolDB(id, "stopped", 0, 0)
		logger.Tool("stopped", id)
	}

	m.mu.Lock()
	m.tools = make(map[string]*RunningTool)
	m.mu.Unlock()
}

func (m *Manager) ensureToolDataDir(toolID string) {
	if m.toolDataDir == "" {
		return
	}
	os.MkdirAll(m.toolDataDir, 0755)
	// Also create a per-tool subdirectory using the library slug if available
	var slug string
	if err := m.db.QueryRow("SELECT COALESCE(library_slug, '') FROM tools WHERE id = ?", toolID).Scan(&slug); err == nil && slug != "" {
		os.MkdirAll(filepath.Join(m.toolDataDir, slug), 0755)
	}
}

func (m *Manager) CompileTool(toolID string) error {
	toolDir := filepath.Join(m.toolsDir, toolID)
	if _, err := os.Stat(filepath.Join(toolDir, "main.go")); os.IsNotExist(err) {
		return fmt.Errorf("no main.go found in service directory")
	}

	m.ensureToolDataDir(toolID)
	m.updateToolStatus(toolID, "compiling")

	// Ensure go.sum is up to date before building
	if _, err := os.Stat(filepath.Join(toolDir, "go.mod")); err == nil {
		tidy := exec.Command("go", "mod", "tidy")
		tidy.Dir = toolDir
		tidy.Env = append(filterEnv(os.Environ()), "CGO_ENABLED=0")
		var tidyErr bytes.Buffer
		tidy.Stderr = &tidyErr
		if err := tidy.Run(); err != nil {
			m.setToolError(toolID, fmt.Sprintf("go mod tidy failed: %s", tidyErr.String()))
			return fmt.Errorf("go mod tidy failed: %s", tidyErr.String())
		}
	}

	cmd := exec.Command("go", "build", "-o", "tool", ".")
	cmd.Dir = toolDir
	cmd.Env = append(filterEnv(os.Environ()), "CGO_ENABLED=0")

	var stderr bytes.Buffer
	cmd.Stderr = &stderr

	if err := cmd.Run(); err != nil {
		errMsg := stderr.String()
		m.setToolError(toolID, fmt.Sprintf("compile failed: %s", errMsg))
		return fmt.Errorf("compile failed: %s", errMsg)
	}

	now := time.Now().UTC()
	m.db.Exec("UPDATE tools SET status = 'active', updated_at = ? WHERE id = ?", now, toolID)
	m.broadcast("tool_status", map[string]interface{}{
		"tool_id": toolID,
		"status":  "active",
	})

	if err := toollibrary.RecordIntegrity(m.db, toolID, toolDir); err != nil {
		logger.Warn("Failed to record integrity for tool %s: %v", toolID, err)
	}

	logger.Tool("compiled", toolID)
	return nil
}

func (m *Manager) StartTool(toolID string) error {
	m.mu.Lock()
	if rt, exists := m.tools[toolID]; exists && rt.Status == "running" {
		m.mu.Unlock()
		return fmt.Errorf("service already running on port %d", rt.Port)
	}
	m.mu.Unlock()

	toolDir := filepath.Join(m.toolsDir, toolID)
	binaryPath := filepath.Join(toolDir, "tool")
	if _, err := os.Stat(binaryPath); os.IsNotExist(err) {
		return fmt.Errorf("service binary not found, compile first")
	}

	m.ensureToolDataDir(toolID)

	port, err := m.allocatePort()
	if err != nil {
		return err
	}

	ctx, cancel := context.WithCancel(m.ctx)
	cmd := exec.CommandContext(ctx, binaryPath)
	cmd.Dir = toolDir

	// Inject secrets required by this tool; refuse to start if any are missing
	secretEnvs, missingSecrets := m.getToolSecrets(toolID)
	if len(missingSecrets) > 0 {
		cancel()
		errMsg := fmt.Sprintf("missing secrets: %s — configure them in Settings → Secrets before starting", strings.Join(missingSecrets, ", "))
		m.setToolError(toolID, errMsg)
		return fmt.Errorf("%s", errMsg)
	}

	// Build clean environment: strip any tool-declared env vars from parent env
	// so stale/empty values from the parent process can't shadow injected secrets.
	// On Unix, duplicate env keys resolve to the FIRST match, so we must remove
	// parent entries before appending the injected values.
	envDefs := m.resolveToolEnvDefs(toolID)
	declaredKeys := make(map[string]struct{}, len(envDefs))
	for _, ev := range envDefs {
		declaredKeys[ev.Name] = struct{}{}
	}
	baseEnv := filterEnv(os.Environ())
	cleanEnv := make([]string, 0, len(baseEnv))
	for _, e := range baseEnv {
		key := e
		if idx := strings.Index(e, "="); idx >= 0 {
			key = e[:idx]
		}
		if _, isDeclared := declaredKeys[key]; !isDeclared {
			cleanEnv = append(cleanEnv, e)
		}
	}
	cmd.Env = append(cleanEnv, fmt.Sprintf("PORT=%d", port), fmt.Sprintf("TOOL_DATA_DIR=%s", m.toolDataDir))
	cmd.Env = append(cmd.Env, secretEnvs...)

	logFile, err := os.OpenFile(
		filepath.Join(toolDir, "tool.log"),
		os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0644,
	)
	if err == nil {
		cmd.Stdout = logFile
		cmd.Stderr = logFile
	}

	rt := &RunningTool{
		ToolID:    toolID,
		Port:      port,
		Status:    "starting",
		Cmd:       cmd,
		Cancel:    cancel,
		Dir:       toolDir,
		StartedAt: time.Now(),
		logFile:   logFile,
	}

	m.mu.Lock()
	m.tools[toolID] = rt
	m.mu.Unlock()

	if err := cmd.Start(); err != nil {
		cancel()
		m.mu.Lock()
		delete(m.tools, toolID)
		m.mu.Unlock()
		m.setToolError(toolID, fmt.Sprintf("start failed: %v", err))
		return fmt.Errorf("failed to start service: %w", err)
	}

	rt.PID = cmd.Process.Pid
	m.updateToolDB(toolID, "running", port, rt.PID)

	m.broadcast("tool_status", map[string]interface{}{
		"tool_id": toolID,
		"status":  "starting",
		"port":    port,
		"pid":     rt.PID,
	})

	// Wait for health check
	go func() {
		if err := m.WaitForHealth(toolID, 10*time.Second); err != nil {
			rt.Status = "running" // still running, just health check didn't pass yet
		} else {
			rt.Status = "running"
			m.broadcast("tool_status", map[string]interface{}{
				"tool_id": toolID,
				"status":  "running",
				"port":    port,
				"pid":     rt.PID,
			})
			logger.Tool("running", toolID)
		}
	}()

	// Monitor process
	go m.monitorProcess(toolID)

	return nil
}

func (m *Manager) StopTool(toolID string) error {
	m.mu.Lock()
	rt, exists := m.tools[toolID]
	if !exists {
		m.mu.Unlock()
		return fmt.Errorf("service not running")
	}
	delete(m.tools, toolID)
	m.mu.Unlock()

	if rt.Cancel != nil {
		rt.Cancel()
	}
	if rt.Cmd != nil && rt.Cmd.Process != nil {
		rt.Cmd.Process.Signal(os.Interrupt)
		done := make(chan error, 1)
		go func() { done <- rt.Cmd.Wait() }()
		select {
		case <-done:
		case <-time.After(5 * time.Second):
			rt.Cmd.Process.Kill()
		}
	}
	closeLogFile(rt)

	m.updateToolDB(toolID, "stopped", 0, 0)
	m.broadcast("tool_status", map[string]interface{}{
		"tool_id": toolID,
		"status":  "stopped",
	})

	logger.Tool("stopped", toolID)
	return nil
}

func (m *Manager) RestartTool(toolID string) error {
	_ = m.StopTool(toolID)
	time.Sleep(500 * time.Millisecond)
	return m.StartTool(toolID)
}

func (m *Manager) WaitForHealth(toolID string, timeout time.Duration) error {
	m.mu.RLock()
	rt, exists := m.tools[toolID]
	m.mu.RUnlock()
	if !exists {
		return fmt.Errorf("service not running")
	}

	deadline := time.Now().Add(timeout)
	url := fmt.Sprintf("http://127.0.0.1:%d/health", rt.Port)

	for time.Now().Before(deadline) {
		resp, err := m.healthClient.Get(url)
		if err == nil {
			resp.Body.Close()
			if resp.StatusCode == http.StatusOK {
				return nil
			}
		}
		time.Sleep(500 * time.Millisecond)
	}
	return fmt.Errorf("health check timed out after %v", timeout)
}

// CallToolWithContext calls a tool endpoint with context propagation, allowing
// the caller to cancel in-flight HTTP requests (e.g. when a chat thread is stopped).
func (m *Manager) CallToolWithContext(ctx context.Context, toolID, endpoint string, payload []byte) ([]byte, error) {
	m.mu.RLock()
	rt, exists := m.tools[toolID]
	m.mu.RUnlock()
	if !exists {
		return nil, fmt.Errorf("service %s not running", toolID)
	}
	if rt.Status != "running" {
		return nil, fmt.Errorf("service %s status is %s, not running", toolID, rt.Status)
	}

	url := fmt.Sprintf("http://127.0.0.1:%d%s", rt.Port, endpoint)

	var body io.Reader
	method := "GET"
	if payload != nil && len(payload) > 0 {
		body = bytes.NewReader(payload)
		method = "POST"
	}

	req, err := http.NewRequestWithContext(ctx, method, url, body)
	if err != nil {
		return nil, fmt.Errorf("create request: %w", err)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}

	resp, err := m.httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("call service: %w", err)
	}
	defer resp.Body.Close()

	respBody, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("read response: %w", err)
	}

	if resp.StatusCode >= 400 {
		return respBody, fmt.Errorf("service returned status %d: %s", resp.StatusCode, string(respBody))
	}

	return respBody, nil
}

// CallTool calls a tool endpoint without context propagation (backward compat).
func (m *Manager) CallTool(toolID, endpoint string, payload []byte) ([]byte, error) {
	return m.CallToolWithContext(context.Background(), toolID, endpoint, payload)
}

type ProxyResponse struct {
	Body        []byte
	ContentType string
	StatusCode  int
}

func (m *Manager) ProxyRequest(toolID, path string) (*ProxyResponse, error) {
	m.mu.RLock()
	rt, exists := m.tools[toolID]
	m.mu.RUnlock()
	if !exists {
		return nil, fmt.Errorf("service %s not running", toolID)
	}
	if rt.Status != "running" {
		return nil, fmt.Errorf("service %s status is %s, not running", toolID, rt.Status)
	}

	url := fmt.Sprintf("http://127.0.0.1:%d%s", rt.Port, path)
	resp, err := m.httpClient.Get(url)
	if err != nil {
		return nil, fmt.Errorf("proxy request: %w", err)
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("read proxy response: %w", err)
	}

	return &ProxyResponse{
		Body:        body,
		ContentType: resp.Header.Get("Content-Type"),
		StatusCode:  resp.StatusCode,
	}, nil
}

func (m *Manager) FetchFile(toolID, path string) ([]byte, string, error) {
	resp, err := m.ProxyRequest(toolID, path)
	if err != nil {
		return nil, "", err
	}
	if resp.StatusCode >= 400 {
		return nil, "", fmt.Errorf("HTTP %d fetching %s", resp.StatusCode, path)
	}
	return resp.Body, resp.ContentType, nil
}

func (m *Manager) GetStatus(toolID string) map[string]interface{} {
	m.mu.RLock()
	rt, exists := m.tools[toolID]
	m.mu.RUnlock()

	if !exists {
		return map[string]interface{}{
			"tool_id": toolID,
			"status":  "stopped",
		}
	}

	return map[string]interface{}{
		"tool_id":    toolID,
		"status":     rt.Status,
		"port":       rt.Port,
		"pid":        rt.PID,
		"started_at": rt.StartedAt,
		"restarts":   rt.Restarts,
		"error":      rt.Error,
	}
}

func (m *Manager) allocatePort() (int, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	// A previous desktop build could force-kill the backend before it had a
	// chance to stop service children. Skip any ports those stale processes
	// still own so enabled services can recover immediately on the next launch.
	for port := m.nextPort; port <= 65535; port++ {
		listener, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", port))
		if err != nil {
			continue
		}
		_ = listener.Close()
		m.nextPort = port + 1
		return port, nil
	}
	return 0, fmt.Errorf("no available service ports starting at %d", m.nextPort)
}

func (m *Manager) monitorProcess(toolID string) {
	m.mu.RLock()
	rt, exists := m.tools[toolID]
	m.mu.RUnlock()
	if !exists || rt.Cmd == nil {
		return
	}

	err := rt.Cmd.Wait()

	// Check if we're shutting down
	select {
	case <-m.ctx.Done():
		return
	default:
	}

	m.mu.Lock()
	current, stillExists := m.tools[toolID]
	if !stillExists || current != rt {
		m.mu.Unlock()
		return
	}
	delete(m.tools, toolID)
	m.mu.Unlock()

	closeLogFile(rt)

	if err != nil {
		logger.Tool("error", toolID)
	} else {
		logger.Tool("stopped", toolID)
	}

	m.broadcast("tool_status", map[string]interface{}{
		"tool_id": toolID,
		"status":  "crashed",
	})

	// Restart with backoff (max 5 retries)
	maxRetries := 5
	backoffs := []time.Duration{5 * time.Second, 15 * time.Second, 45 * time.Second, 2 * time.Minute, 5 * time.Minute}

	restartCount := rt.Restarts
	if restartCount >= maxRetries {
		m.setToolError(toolID, fmt.Sprintf("exceeded max restarts (%d)", maxRetries))
		logger.Tool("error", toolID)
		return
	}

	backoff := backoffs[restartCount]
	logger.Tool("restart", toolID)

	select {
	case <-time.After(backoff):
	case <-m.ctx.Done():
		return
	}

	if err := m.StartTool(toolID); err != nil {
		logger.Tool("error", toolID)
		m.setToolError(toolID, fmt.Sprintf("restart failed: %v", err))
		return
	}

	m.mu.Lock()
	if newRt, exists := m.tools[toolID]; exists {
		newRt.Restarts = restartCount + 1
	}
	m.mu.Unlock()
}

func closeLogFile(rt *RunningTool) {
	if rt.logFile != nil {
		rt.logFile.Close()
		rt.logFile = nil
	}
}

func (m *Manager) updateToolDB(toolID, status string, port, pid int) {
	now := time.Now().UTC()
	m.db.Exec("UPDATE tools SET status = ?, port = ?, pid = ?, updated_at = ? WHERE id = ?",
		status, port, pid, now, toolID)
}

func (m *Manager) updateToolStatus(toolID, status string) {
	now := time.Now().UTC()
	m.db.Exec("UPDATE tools SET status = ?, updated_at = ? WHERE id = ?", status, now, toolID)
	m.broadcast("tool_status", map[string]interface{}{
		"tool_id": toolID,
		"status":  status,
	})
}

var sensitiveEnvPrefixes = []string{
	"AWS_SECRET",
	"AWS_SESSION",
	"GOOGLE_APPLICATION_CREDENTIALS",
	"GCLOUD_",
	"AZURE_",
	"OPENAI_API",
	"OPENROUTER_API",
	"OPENPAW_JWT",
	"OPENPAW_ENCRYPTION",
	"SSH_",
	"GPG_",
}

var sensitiveEnvExact = []string{
	"AWS_ACCESS_KEY_ID",
	"DATABASE_URL",
	"DB_PASSWORD",
	"GITHUB_TOKEN",
	"GH_TOKEN",
	"GITLAB_TOKEN",
	"NPM_TOKEN",
	"DOCKER_PASSWORD",
}

func filterEnv(env []string) []string {
	var filtered []string
	for _, e := range env {
		key := e
		if idx := strings.Index(e, "="); idx >= 0 {
			key = e[:idx]
		}
		upper := strings.ToUpper(key)
		skip := false
		for _, prefix := range sensitiveEnvPrefixes {
			if strings.HasPrefix(upper, prefix) {
				skip = true
				break
			}
		}
		if !skip {
			for _, exact := range sensitiveEnvExact {
				if upper == exact {
					skip = true
					break
				}
			}
		}
		if !skip {
			filtered = append(filtered, e)
		}
	}
	return filtered
}

type toolEnvVar struct {
	Name     string
	Required bool
}

// getToolSecrets looks up the tool's required env vars (from its catalog entry
// or manifest.json on disk) and returns decrypted secrets as "KEY=VALUE" strings
// for injection into the environment.
// missing contains the names of any required secrets that are absent or still placeholder.
func (m *Manager) getToolSecrets(toolID string) (envVars []string, missing []string) {
	if m.secrets == nil {
		return nil, nil
	}

	envDefs := m.resolveToolEnvDefs(toolID)
	if len(envDefs) == 0 {
		return nil, nil
	}

	var injected, notFound, decryptFailed, placeholder int
	for _, ev := range envDefs {
		var encrypted string
		err := m.db.QueryRow("SELECT encrypted_value FROM secrets WHERE name = ?", ev.Name).Scan(&encrypted)
		if err != nil {
			notFound++
			if ev.Required {
				missing = append(missing, ev.Name)
			}
			continue
		}
		plaintext, err := m.secrets.Decrypt(encrypted)
		if err != nil {
			decryptFailed++
			if ev.Required {
				missing = append(missing, ev.Name)
			}
			continue
		}
		plaintext = strings.TrimSpace(plaintext)
		if plaintext == "REPLACE_ME" {
			placeholder++
			if ev.Required {
				missing = append(missing, ev.Name)
			}
			continue
		}
		if plaintext == "" {
			notFound++
			if ev.Required {
				missing = append(missing, ev.Name)
			}
			continue
		}
		injected++
		envVars = append(envVars, fmt.Sprintf("%s=%s", ev.Name, plaintext))
	}

	if len(missing) > 0 {
		logger.Warn("Tool %s: %d missing secrets: %v", toolID, len(missing), missing)
	}

	return envVars, missing
}

// resolveToolEnvDefs returns the env var definitions a tool needs.
// It first checks the built-in catalog, then falls back to the tool's
// manifest.json on disk (which external/user-built tools use).
func (m *Manager) resolveToolEnvDefs(toolID string) []toolEnvVar {
	var librarySlug string
	err := m.db.QueryRow("SELECT COALESCE(library_slug, '') FROM tools WHERE id = ?", toolID).Scan(&librarySlug)
	if err != nil {
		logger.Warn("Tool %s: failed to query library_slug: %v", toolID, err)
		return nil
	}

	// Try built-in catalog first (all env vars treated as required)
	if librarySlug != "" {
		if cat, err := toollibrary.GetCatalogTool(librarySlug); err == nil && len(cat.Env) > 0 {
			defs := make([]toolEnvVar, len(cat.Env))
			for i, name := range cat.Env {
				defs[i] = toolEnvVar{Name: name, Required: true}
			}
			return defs
		}
	}

	// Fall back to manifest.json on disk
	manifestPath := filepath.Join(m.toolsDir, toolID, "manifest.json")
	data, err := os.ReadFile(manifestPath)
	if err != nil {
		return nil
	}

	var manifest struct {
		Env json.RawMessage `json:"env"`
	}
	if err := json.Unmarshal(data, &manifest); err != nil || len(manifest.Env) == 0 {
		return nil
	}

	// Try object array format: [{"name": "FOO", "required": true}]
	var envObjs []struct {
		Name     string `json:"name"`
		Required *bool  `json:"required"`
	}
	if json.Unmarshal(manifest.Env, &envObjs) == nil && len(envObjs) > 0 {
		defs := make([]toolEnvVar, 0, len(envObjs))
		names := make([]string, 0, len(envObjs))
		for _, e := range envObjs {
			if e.Name != "" {
				required := true
				if e.Required != nil {
					required = *e.Required
				}
				defs = append(defs, toolEnvVar{Name: e.Name, Required: required})
				names = append(names, e.Name)
			}
		}
		if len(defs) > 0 {
			return defs
		}
	}

	// Try string array format: ["FOO", "BAR"]
	var envStrings []string
	if json.Unmarshal(manifest.Env, &envStrings) == nil {
		defs := make([]toolEnvVar, len(envStrings))
		for i, name := range envStrings {
			defs[i] = toolEnvVar{Name: name, Required: true}
		}
		return defs
	}

	return nil
}

func (m *Manager) FindToolsUsingSecret(secretName string) []string {
	m.mu.RLock()
	defer m.mu.RUnlock()

	var ids []string
	for toolID, rt := range m.tools {
		if rt.Status != "running" && rt.Status != "starting" {
			continue
		}
		for _, ev := range m.resolveToolEnvDefs(toolID) {
			if ev.Name == secretName {
				ids = append(ids, toolID)
				break
			}
		}
	}
	return ids
}

func (m *Manager) setToolError(toolID, errMsg string) {
	now := time.Now().UTC()
	m.db.Exec("UPDATE tools SET status = 'error', updated_at = ? WHERE id = ?", now, toolID)
	logger.Tool("error", toolID)

	m.broadcast("tool_status", map[string]interface{}{
		"tool_id": toolID,
		"status":  "error",
		"error":   errMsg,
	})
}

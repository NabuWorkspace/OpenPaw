package handlers

import (
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/openpaw/openpaw/internal/database"
	llm "github.com/openpaw/openpaw/internal/llm"
	"github.com/openpaw/openpaw/internal/logger"
	"github.com/openpaw/openpaw/internal/middleware"
	"github.com/openpaw/openpaw/internal/netutil"
	"github.com/openpaw/openpaw/internal/platform"
)

var startTime = time.Now()

// AppVersion is set from main at startup via ldflags or the VERSION file.
var AppVersion = "dev"

type SystemHandler struct {
	db        *database.DB
	dataDir   string
	providers *llm.ProviderRouter
	port      int
}

func NewSystemHandler(db *database.DB, dataDir string, providers *llm.ProviderRouter, port int) *SystemHandler {
	return &SystemHandler{db: db, dataDir: dataDir, providers: providers, port: port}
}

func (h *SystemHandler) Info(w http.ResponseWriter, r *http.Request) {
	uptime := time.Since(startTime)
	uptimeStr := formatDuration(uptime)

	dbSize := "unknown"
	dbPath := filepath.Join(h.dataDir, "openpaw.db")
	if info, err := os.Stat(dbPath); err == nil {
		dbSize = formatBytes(info.Size())
	}

	var scheduleCount int
	h.db.QueryRow("SELECT COUNT(*) FROM schedules").Scan(&scheduleCount)

	lanIP := netutil.GetLANIP()
	tailscaleIP := netutil.GetTailscaleIP()

	var tailscaleEnabled string
	h.db.QueryRow("SELECT value FROM settings WHERE key = 'tailscale_enabled'").Scan(&tailscaleEnabled)

	var bindAddress string
	h.db.QueryRow("SELECT value FROM settings WHERE key = 'bind_address'").Scan(&bindAddress)
	if bindAddress == "" {
		bindAddress = "127.0.0.1"
	}

	// Remote access is what the desktop app uses; the older bind_address /
	// tailscale_enabled pair stays for the npx build's existing settings.
	var remoteAccess string
	h.db.QueryRow("SELECT value FROM settings WHERE key = 'remote_access'").Scan(&remoteAccess)
	mode := netutil.ParseRemoteAccess(remoteAccess)

	// The URL a phone on the tailnet should open. Empty when remote access is
	// off or Tailscale is not up, which is what the UI keys off.
	remoteURL := ""
	if mode == netutil.RemoteTailscale && tailscaleIP != "" {
		remoteURL = fmt.Sprintf("http://%s:%d", tailscaleIP, h.port)
	} else if mode == netutil.RemoteLAN && lanIP != "" {
		remoteURL = fmt.Sprintf("http://%s:%d", lanIP, h.port)
	}

	writeJSON(w, http.StatusOK, map[string]interface{}{
		"version":           AppVersion,
		"go_version":        runtime.Version(),
		"os":                runtime.GOOS,
		"arch":              runtime.GOARCH,
		"uptime":            uptimeStr,
		"db_size":           dbSize,
		"schedule_count":    scheduleCount,
		"lan_ip":            lanIP,
		"tailscale_ip":      tailscaleIP,
		"port":              h.port,
		"tailscale_enabled": tailscaleEnabled == "true",
		"bind_address":      bindAddress,
		"remote_access":     string(mode),
		"remote_url":        remoteURL,
		"remote_active":     remoteURL != "",
	})
}

func (h *SystemHandler) DeleteData(w http.ResponseWriter, r *http.Request) {
	userID := middleware.GetUserID(r.Context())

	// Archive live counters before deletion
	var liveCost, liveInTok, liveOutTok float64
	h.db.QueryRow("SELECT COALESCE(value,0) FROM system_stats WHERE key='live_cost_usd'").Scan(&liveCost)
	h.db.QueryRow("SELECT COALESCE(value,0) FROM system_stats WHERE key='live_input_tokens'").Scan(&liveInTok)
	h.db.QueryRow("SELECT COALESCE(value,0) FROM system_stats WHERE key='live_output_tokens'").Scan(&liveOutTok)
	var activityCount int
	h.db.QueryRow("SELECT COUNT(*) FROM audit_logs").Scan(&activityCount)

	if _, err := h.db.Exec("UPDATE system_stats SET value = value + ? WHERE key = 'archived_cost_usd'", liveCost); err != nil {
		logger.Error("Failed to archive cost: %v", err)
	}
	if _, err := h.db.Exec("UPDATE system_stats SET value = value + ? WHERE key = 'archived_input_tokens'", liveInTok); err != nil {
		logger.Error("Failed to archive input tokens: %v", err)
	}
	if _, err := h.db.Exec("UPDATE system_stats SET value = value + ? WHERE key = 'archived_output_tokens'", liveOutTok); err != nil {
		logger.Error("Failed to archive output tokens: %v", err)
	}
	if _, err := h.db.Exec("UPDATE system_stats SET value = value + ? WHERE key = 'archived_activity_count'", float64(activityCount)); err != nil {
		logger.Error("Failed to archive activity count: %v", err)
	}
	// Reset live counters
	h.db.Exec("UPDATE system_stats SET value = 0 WHERE key IN ('live_cost_usd', 'live_input_tokens', 'live_output_tokens')")

	// Delete all application data. Order: standalone/child tables first,
	// then parent tables. CASCADE FKs auto-delete: tool_integrity,
	// schedule_executions, thread_members, chat_attachments,
	// dashboard_data_points.
	tablesToDelete := []string{
		"agent_tool_access",
		"context_files",
		"context_folders",
		"notifications",
		"heartbeat_executions",
		"chat_messages",
		"chat_threads",
		"work_orders",
		"agents",
		"schedules",
		"secrets",
		"dashboards",
		"user_databases",
		"todo_items",
		"todo_lists",
		"agent_tasks",
		"agent_roles",
		"audit_logs",
		"settings",
		"tools",
	}
	for _, table := range tablesToDelete {
		if _, err := h.db.Exec("DELETE FROM " + table); err != nil {
			logger.Error("Failed to delete %s: %v", table, err)
		}
	}

	// Clear filesystem data
	for _, dir := range []string{"skills", "agents", "gateway", "context"} {
		dirPath := filepath.Join(h.dataDir, dir)
		os.RemoveAll(dirPath)
		os.MkdirAll(dirPath, 0755)
	}

	h.db.LogAudit(userID, "data_deleted", "system", "system", "", "All application data deleted")
	writeJSON(w, http.StatusOK, map[string]string{"message": "all data deleted"})
}

func (h *SystemHandler) Health(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

func (h *SystemHandler) Prerequisites(w http.ResponseWriter, r *http.Request) {
	resp := map[string]interface{}{"provider": "", "provider_ready": false}
	if h.providers != nil {
		if p := h.providers.Active(); p != nil {
			resp["provider"] = p.Name()
			resp["provider_ready"] = p.IsConfigured()
		}
		// CLI availability so the setup wizard can offer each engine
		for _, name := range h.providers.Names() {
			resp[name+"_available"] = h.providers.Get(name).IsConfigured()
		}
	}
	writeJSON(w, http.StatusOK, resp)
}

// OpenExternal opens an http(s) URL in the user's default browser. Works for
// both the desktop app and the local npx server (the server runs on the same
// machine as the user), so a footer link reliably opens the real browser.
func (h *SystemHandler) OpenExternal(w http.ResponseWriter, r *http.Request) {
	var req struct {
		URL string `json:"url"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	u := strings.TrimSpace(req.URL)
	if !strings.HasPrefix(u, "http://") && !strings.HasPrefix(u, "https://") {
		writeError(w, http.StatusBadRequest, "only http(s) URLs are allowed")
		return
	}
	platform.OpenBrowser(u)
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

// PickFolder opens a native folder selection dialog and returns the chosen path.
func (h *SystemHandler) PickFolder(w http.ResponseWriter, r *http.Request) {
	var path string
	var err error

	switch runtime.GOOS {
	case "darwin":
		script := `tell application "System Events" to activate
set chosenFolder to choose folder with prompt "Select project folder"
return POSIX path of chosenFolder`
		out, e := exec.Command("osascript", "-e", script).Output()
		if e != nil {
			writeError(w, http.StatusInternalServerError, "dialog cancelled or failed")
			return
		}
		path = strings.TrimSpace(strings.TrimRight(string(out), "/\n"))
	case "linux":
		out, e := exec.Command("zenity", "--file-selection", "--directory", "--title=Select project folder").Output()
		if e != nil {
			writeError(w, http.StatusInternalServerError, "dialog cancelled or failed")
			return
		}
		path = strings.TrimSpace(string(out))
	default:
		writeError(w, http.StatusNotImplemented, "folder picker not supported on this platform")
		return
	}

	if path == "" {
		writeError(w, http.StatusBadRequest, "no folder selected")
		return
	}

	// Verify the path exists
	info, err := os.Stat(path)
	if err != nil || !info.IsDir() {
		writeError(w, http.StatusBadRequest, "selected path is not a valid directory")
		return
	}

	writeJSON(w, http.StatusOK, map[string]string{"path": path})
}

func formatDuration(d time.Duration) string {
	days := int(d.Hours()) / 24
	hours := int(d.Hours()) % 24
	minutes := int(d.Minutes()) % 60

	if days > 0 {
		return fmt.Sprintf("%dd %dh %dm", days, hours, minutes)
	}
	if hours > 0 {
		return fmt.Sprintf("%dh %dm", hours, minutes)
	}
	return fmt.Sprintf("%dm", minutes)
}

func formatBytes(b int64) string {
	const (
		KB = 1024
		MB = KB * 1024
		GB = MB * 1024
	)
	switch {
	case b >= GB:
		return fmt.Sprintf("%.1f GB", float64(b)/float64(GB))
	case b >= MB:
		return fmt.Sprintf("%.1f MB", float64(b)/float64(MB))
	case b >= KB:
		return fmt.Sprintf("%.1f KB", float64(b)/float64(KB))
	default:
		return fmt.Sprintf("%d B", b)
	}
}

// PathInfo resolves an arbitrary absolute path for the folder picker and for
// folder drops.
//
// A drop can land on a file as easily as a directory, and "open a terminal
// here" should mean the containing directory in that case rather than failing.
// It also lists child directories so the picker can browse anywhere on disk,
// not just inside the workspace's attached directories.
func (h *SystemHandler) PathInfo(w http.ResponseWriter, r *http.Request) {
	path := r.URL.Query().Get("path")
	if path == "" || !filepath.IsAbs(path) {
		writeError(w, http.StatusBadRequest, "an absolute path is required")
		return
	}
	path = filepath.Clean(path)

	info, err := os.Stat(path)
	if err != nil {
		writeError(w, http.StatusNotFound, "that path does not exist")
		return
	}

	dir := path
	if !info.IsDir() {
		dir = filepath.Dir(path)
	}

	// Child directories only: this backs "pick a folder", so files would be
	// noise the user cannot act on.
	children := []map[string]string{}
	if entries, err := os.ReadDir(dir); err == nil {
		for _, e := range entries {
			if !e.IsDir() || strings.HasPrefix(e.Name(), ".") {
				continue
			}
			children = append(children, map[string]string{
				"name": e.Name(),
				"path": filepath.Join(dir, e.Name()),
			})
		}
	}

	parent := filepath.Dir(dir)
	if parent == dir {
		parent = "" // at the filesystem root
	}

	writeJSON(w, http.StatusOK, map[string]interface{}{
		"path":     dir,
		"name":     filepath.Base(dir),
		"parent":   parent,
		"is_dir":   info.IsDir(),
		"children": children,
	})
}

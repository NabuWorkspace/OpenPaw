package handlers

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/openpaw/openpaw/internal/agents"
	"github.com/openpaw/openpaw/internal/database"
	llm "github.com/openpaw/openpaw/internal/llm"
	"github.com/openpaw/openpaw/internal/logger"
	"github.com/openpaw/openpaw/internal/middleware"
	"github.com/openpaw/openpaw/internal/providers"
)

type SettingsHandler struct {
	db        *database.DB
	agentMgr  *agents.Manager
	providers *llm.ProviderRouter
	dataDir   string
	port      int
}

func NewSettingsHandler(db *database.DB, agentMgr *agents.Manager, providers *llm.ProviderRouter, dataDir string, port int) *SettingsHandler {
	return &SettingsHandler{db: db, agentMgr: agentMgr, providers: providers, dataDir: dataDir, port: port}
}

func (h *SettingsHandler) Get(w http.ResponseWriter, r *http.Request) {
	rows, err := h.db.Query("SELECT key, value FROM settings ORDER BY key ASC")
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to get settings")
		return
	}
	defer rows.Close()

	settings := map[string]string{}
	for rows.Next() {
		var key, value string
		if err := rows.Scan(&key, &value); err != nil {
			logger.Warn("scan setting row: %v", err)
			continue
		}
		settings[key] = value
	}
	writeJSON(w, http.StatusOK, settings)
}

func (h *SettingsHandler) Update(w http.ResponseWriter, r *http.Request) {
	var req map[string]string
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}

	for key, value := range req {
		h.upsertSetting(key, value)
	}

	userID := middleware.GetUserID(r.Context())
	h.db.LogAudit(userID, "settings_updated", "settings", "settings", "", "")

	h.Get(w, r)
}

const defaultDesignConfig = `{
  "surface_0": "#000000",
  "surface_1": "#0a0a0a",
  "surface_2": "#141414",
  "surface_3": "#1f1f1f",
  "border_0": "#1a1a1a",
  "border_1": "#2a2a2a",
  "text_0": "#f5f5f5",
  "text_1": "#d4d4d4",
  "text_2": "#8a8a8a",
  "text_3": "#767676",
  "accent": "#E84BA5",
  "accent_hover": "#D43D95",
  "accent_muted": "rgba(232, 75, 165, 0.1)",
  "accent_text": "#F472B6",
  "danger": "#dc2626",
  "danger_hover": "#b91c1c",
  "font_family": "'Inter', system-ui, -apple-system, BlinkMacSystemFont, 'Segoe UI', Roboto, sans-serif",
  "bg_image": ""
}`

func (h *SettingsHandler) GetDesign(w http.ResponseWriter, r *http.Request) {
	var value string
	err := h.db.QueryRow("SELECT value FROM settings WHERE key = 'design_config'").Scan(&value)
	if err != nil || value == "" {
		value = defaultDesignConfig
	}

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	fmt.Fprintf(w, `{"design":%s}`, value)
}

func (h *SettingsHandler) UpdateDesign(w http.ResponseWriter, r *http.Request) {
	var raw json.RawMessage
	if err := decodeJSON(r, &raw); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON body")
		return
	}

	value := string(raw)
	h.upsertSetting("design_config", value)

	userID := middleware.GetUserID(r.Context())
	h.db.LogAudit(userID, "design_config_updated", "settings", "settings", "design_config", "")

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	w.Write([]byte(value))
}

// activeProviderName is the provider currently serving chat.
func (h *SettingsHandler) activeProviderName() string {
	if h.providers == nil {
		return llm.ProviderClaudeCode
	}
	return h.providers.ActiveName()
}

func (h *SettingsHandler) GetModels(w http.ResponseWriter, r *http.Request) {
	// ?provider= reads another provider's saved pair without switching to it,
	// which is what lets Settings show every provider's model at once.
	if name := r.URL.Query().Get("provider"); name != "" {
		writeJSON(w, http.StatusOK, LoadProviderModels(h.db, h.providers, name))
		return
	}

	writeJSON(w, http.StatusOK, map[string]interface{}{
		"gateway_model":          h.agentMgr.GatewayModel,
		"builder_model":          h.agentMgr.BuilderModel,
		"provider":               h.activeProviderName(),
		"max_turns":              h.agentMgr.MaxTurns,
		"agent_timeout_min":      h.agentMgr.AgentTimeoutMin,
		"auto_compact_enabled":   h.agentMgr.AutoCompactEnabled,
		"auto_compact_threshold": h.agentMgr.AutoCompactThreshold,
		"context_limit_override": h.agentMgr.ContextLimitOverride,
	})
}

func (h *SettingsHandler) UpdateModels(w http.ResponseWriter, r *http.Request) {
	var req struct {
		GatewayModel string `json:"gateway_model"`
		BuilderModel string `json:"builder_model"`
		// Provider scopes the model change. Empty means the active one, so
		// existing callers keep working unchanged.
		Provider             string `json:"provider"`
		MaxTurns             *int   `json:"max_turns"`
		AgentTimeoutMin      *int   `json:"agent_timeout_min"`
		AutoCompactEnabled   *bool  `json:"auto_compact_enabled"`
		AutoCompactThreshold *int   `json:"auto_compact_threshold"`
		ContextLimitOverride *int   `json:"context_limit_override"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}

	// Which provider these models belong to. Models are stored per provider
	// because an id is only meaningful to the provider it came from.
	target := req.Provider
	if target == "" {
		target = h.activeProviderName()
	}
	isActive := target == h.activeProviderName()

	if req.GatewayModel != "" {
		model := req.GatewayModel
		h.upsertSetting(providerModelKey("gateway_model", target), model)
		// Only touch the live manager when editing the provider in use;
		// otherwise this would repoint the running agents at another
		// provider's model.
		if isActive {
			h.agentMgr.GatewayModel = model
		}
	}
	if req.BuilderModel != "" {
		model := req.BuilderModel
		h.upsertSetting(providerModelKey("builder_model", target), model)
		if isActive {
			h.agentMgr.BuilderModel = model
		}
	}
	if req.MaxTurns != nil && *req.MaxTurns > 0 {
		h.agentMgr.MaxTurns = *req.MaxTurns
		h.upsertSetting("max_turns", fmt.Sprintf("%d", *req.MaxTurns))
	}
	if req.AgentTimeoutMin != nil && *req.AgentTimeoutMin > 0 {
		h.agentMgr.AgentTimeoutMin = *req.AgentTimeoutMin
		h.upsertSetting("agent_timeout_min", fmt.Sprintf("%d", *req.AgentTimeoutMin))
	}
	if req.AutoCompactEnabled != nil {
		h.agentMgr.AutoCompactEnabled = *req.AutoCompactEnabled
		val := "true"
		if !*req.AutoCompactEnabled {
			val = "false"
		}
		h.upsertSetting("auto_compact_enabled", val)
	}
	if req.AutoCompactThreshold != nil && *req.AutoCompactThreshold >= 50 && *req.AutoCompactThreshold <= 99 {
		h.agentMgr.AutoCompactThreshold = *req.AutoCompactThreshold
		h.upsertSetting("auto_compact_threshold", fmt.Sprintf("%d", *req.AutoCompactThreshold))
	}
	if req.ContextLimitOverride != nil && *req.ContextLimitOverride >= 0 {
		h.agentMgr.ContextLimitOverride = *req.ContextLimitOverride
		h.upsertSetting("context_limit_override", fmt.Sprintf("%d", *req.ContextLimitOverride))
	}

	userID := middleware.GetUserID(r.Context())
	h.db.LogAudit(userID, "model_settings_updated", "settings", "settings", "", "")

	writeJSON(w, http.StatusOK, map[string]interface{}{
		"gateway_model":          h.agentMgr.GatewayModel,
		"builder_model":          h.agentMgr.BuilderModel,
		"max_turns":              h.agentMgr.MaxTurns,
		"agent_timeout_min":      h.agentMgr.AgentTimeoutMin,
		"auto_compact_enabled":   h.agentMgr.AutoCompactEnabled,
		"auto_compact_threshold": h.agentMgr.AutoCompactThreshold,
		"context_limit_override": h.agentMgr.ContextLimitOverride,
	})
}

func (h *SettingsHandler) AvailableModels(w http.ResponseWriter, r *http.Request) {
	// ?provider= lists another provider's models without switching to it, so
	// Settings can offer a model for each engine side by side.
	target := r.URL.Query().Get("provider")
	if target == "" {
		target = h.activeProviderName()
	}

	{
		p := h.providers.Get(target)
		if p == nil {
			writeError(w, http.StatusBadRequest, "unknown provider: "+target)
			return
		}
		models, err := p.ListModels(r.Context())
		if err != nil {
			writeError(w, http.StatusInternalServerError, "failed to list models: "+err.Error())
			return
		}
		writeJSON(w, http.StatusOK, models)
		return
	}

}

// GetLLMProvider returns the active LLM provider and the status of every
// registered CLI provider (availability + auth).
func (h *SettingsHandler) GetLLMProvider(w http.ResponseWriter, r *http.Request) {
	active := llm.ProviderClaudeCode
	statuses := map[string]interface{}{}

	if h.providers != nil {
		active = h.providers.ActiveName()
		for _, name := range h.providers.Names() {
			p := h.providers.Get(name)
			if sp, ok := p.(interface{ StatusInfo() map[string]interface{} }); ok {
				statuses[name] = sp.StatusInfo()
			} else {
				statuses[name] = map[string]interface{}{"available": p.IsConfigured()}
			}
		}
	}

	writeJSON(w, http.StatusOK, map[string]interface{}{
		"active":    active,
		"providers": statuses,
	})
}

// UpdateLLMProvider switches the active engine. The CLI must be installed (and
// logged in) first.
func (h *SettingsHandler) UpdateLLMProvider(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Provider string `json:"provider"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	if h.providers == nil {
		writeError(w, http.StatusInternalServerError, "provider router not configured")
		return
	}

	p := h.providers.Get(req.Provider)
	if p == nil {
		writeError(w, http.StatusBadRequest, "unknown provider: "+req.Provider)
		return
	}
	if req.Provider == llm.ProviderHermes {
		writeError(w, http.StatusBadRequest, "Hermes is a teammate, not a default engine")
		return
	}
	if !p.IsConfigured() {
		writeError(w, http.StatusBadRequest, fmt.Sprintf("%s CLI is not available — install it and log in first", req.Provider))
		return
	}

	if err := h.providers.SetActive(req.Provider); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	h.upsertSetting("llm_provider", req.Provider)

	// Load the models this provider was last set to. Without this the previous
	// provider's ids would carry over and be coerced to a default, quietly
	// discarding whatever the user had chosen here before.
	ApplyProviderModels(h.db, h.providers, req.Provider, func(gateway, builder string) {
		h.agentMgr.GatewayModel = gateway
		h.agentMgr.BuilderModel = builder
	})

	userID := middleware.GetUserID(r.Context())
	h.db.LogAudit(userID, "llm_provider_updated", "settings", "settings", "llm_provider", req.Provider)

	h.GetLLMProvider(w, r)
}

func (h *SettingsHandler) GetGeneral(w http.ResponseWriter, r *http.Request) {
	var bindAddress string
	h.db.QueryRow("SELECT value FROM settings WHERE key = 'bind_address'").Scan(&bindAddress)
	if bindAddress == "" {
		bindAddress = "127.0.0.1"
	}

	writeJSON(w, http.StatusOK, map[string]interface{}{
		"bind_address": bindAddress,
		"port":         h.port,
		"data_dir":     h.dataDir,
	})
}

func (h *SettingsHandler) UpdateGeneral(w http.ResponseWriter, r *http.Request) {
	var req struct {
		BindAddress string `json:"bind_address"`
		Port        int    `json:"port"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}

	if req.BindAddress != "" {
		allowed := map[string]bool{"0.0.0.0": true, "127.0.0.1": true, "localhost": true}
		if !allowed[req.BindAddress] {
			writeError(w, http.StatusBadRequest, "bind_address must be 0.0.0.0, 127.0.0.1, or localhost")
			return
		}
		h.upsertSetting("bind_address", req.BindAddress)
	}

	if req.Port > 0 && req.Port < 65536 {
		h.upsertSetting("port", fmt.Sprintf("%d", req.Port))
	}

	userID := middleware.GetUserID(r.Context())
	h.db.LogAudit(userID, "general_settings_updated", "settings", "settings", "", "Restart required for changes to take effect")

	writeJSON(w, http.StatusOK, map[string]string{"message": "saved — restart required for changes to take effect"})
}

func (h *SettingsHandler) upsertSetting(key, value string) {
	if _, err := h.db.Exec(
		"INSERT INTO settings (id, key, value) VALUES (?, ?, ?) ON CONFLICT(key) DO UPDATE SET value = excluded.value",
		uuid.New().String(), key, value,
	); err != nil {
		logger.Error("Failed to upsert setting %s: %v", key, err)
	}
}

func generateID() string {
	return uuid.New().String()
}

// hermesControl is the part of the Hermes engine the settings page drives.
type hermesControl interface {
	StatusInfo() map[string]interface{}
	SaveToken(token string) error
	Refresh()
	ResolveApproval(ctx context.Context, runID, choice string) error
}

func (h *SettingsHandler) hermes() hermesControl {
	if h.providers == nil {
		return nil
	}
	hc, _ := h.providers.Get(llm.ProviderHermes).(hermesControl)
	return hc
}

// GetHermes reports whether the Hermes connection works. The token itself is
// never returned.
func (h *SettingsHandler) GetHermes(w http.ResponseWriter, r *http.Request) {
	hc := h.hermes()
	if hc == nil {
		writeError(w, http.StatusNotFound, "Hermes is not available")
		return
	}
	hc.Refresh()
	writeJSON(w, http.StatusOK, hc.StatusInfo())
}

// UpdateHermes saves the Hermes address and, when given, its token (into the
// Keychain), then adds the Hermes teammate once the connection works.
func (h *SettingsHandler) UpdateHermes(w http.ResponseWriter, r *http.Request) {
	hc := h.hermes()
	if hc == nil {
		writeError(w, http.StatusNotFound, "Hermes is not available")
		return
	}
	var req struct {
		URL   string `json:"url"`
		Token string `json:"token"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	u := strings.TrimRight(strings.TrimSpace(req.URL), "/")
	if u != "" {
		parsed, err := url.Parse(u)
		if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" {
			writeError(w, http.StatusBadRequest, "Use a full address like http://enki:8377")
			return
		}
	}
	h.upsertSetting("hermes_url", u)
	if tok := strings.TrimSpace(req.Token); tok != "" {
		if err := hc.SaveToken(tok); err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
	}
	hc.Refresh()
	status := hc.StatusInfo()
	if ok, _ := status["available"].(bool); ok {
		h.ensureHermesTeammate()
	}
	h.db.LogAudit(middleware.GetUserID(r.Context()), "hermes_updated", "settings", "settings", "hermes_url", u)
	writeJSON(w, http.StatusOK, status)
}

// ensureHermesTeammate adds the Hermes agent the first time Hermes connects.
// Hermes brings its own personality, memory and tools, so the role carries
// none of OpenPaw's identity files.
func (h *SettingsHandler) ensureHermesTeammate() {
	var n int
	h.db.QueryRow("SELECT COUNT(*) FROM agent_roles WHERE provider = ?", llm.ProviderHermes).Scan(&n)
	if n > 0 {
		return
	}
	var maxSort int
	h.db.QueryRow("SELECT COALESCE(MAX(sort_order), 0) FROM agent_roles").Scan(&maxSort)
	now := time.Now().UTC()
	if _, err := h.db.Exec(
		`INSERT OR IGNORE INTO agent_roles (id, slug, name, description, system_prompt, model, provider, avatar_path, enabled, sort_order, is_preset, identity_initialized, created_at, updated_at)
		 VALUES (?, 'hermes', 'Hermes', ?, '', '', ?, '/avatars/avatar-3.webp', 1, ?, 0, 0, ?, ?)`,
		uuid.New().String(), "Your always-on agent on another machine. Runs its own scheduled jobs, skills and memory.",
		llm.ProviderHermes, maxSort+1, now, now,
	); err != nil {
		logger.Error("Failed to add Hermes teammate: %v", err)
	}
}

// DiscoverHermes lists Hermes servers found on the user's tailnet.
func (h *SettingsHandler) DiscoverHermes(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()
	hosts, err := providers.DiscoverHermes(ctx)
	if err != nil {
		writeError(w, http.StatusBadGateway, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, hosts)
}

// ConnectHermes sets up a Hermes found on the tailnet in one step: it reads
// the API key over the user's SSH, keeps it in the Keychain, and saves the
// address. The key never reaches the browser.
func (h *SettingsHandler) ConnectHermes(w http.ResponseWriter, r *http.Request) {
	hc := h.hermes()
	if hc == nil {
		writeError(w, http.StatusNotFound, "Hermes is not available")
		return
	}
	var req struct {
		URL string `json:"url"`
	}
	if err := decodeJSON(r, &req); err != nil || req.URL == "" {
		writeError(w, http.StatusBadRequest, "url is required")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()
	key, err := providers.FetchHermesKey(ctx, req.URL)
	if err != nil {
		writeError(w, http.StatusBadGateway, err.Error())
		return
	}
	if err := hc.SaveToken(key); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	h.upsertSetting("hermes_url", strings.TrimRight(req.URL, "/"))
	hc.Refresh()
	status := hc.StatusInfo()
	if ok, _ := status["available"].(bool); ok {
		h.ensureHermesTeammate()
	}
	h.db.LogAudit(middleware.GetUserID(r.Context()), "hermes_connected", "settings", "settings", "hermes_url", req.URL)
	writeJSON(w, http.StatusOK, status)
}

// ResolveHermesApproval answers a command Hermes paused on in a live chat.
func (h *SettingsHandler) ResolveHermesApproval(w http.ResponseWriter, r *http.Request) {
	var req struct {
		RunID  string `json:"run_id"`
		Choice string `json:"choice"`
	}
	if err := decodeJSON(r, &req); err != nil || req.RunID == "" {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	hc := h.hermes()
	if hc == nil {
		writeError(w, http.StatusServiceUnavailable, "Hermes isn't set up")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()
	if err := hc.ResolveApproval(ctx, req.RunID, req.Choice); err != nil {
		writeError(w, http.StatusConflict, err.Error())
		return
	}
	h.db.LogAudit(middleware.GetUserID(r.Context()), "hermes_approval", "settings", "hermes_run", req.RunID, req.Choice)
	writeJSON(w, http.StatusOK, map[string]string{"choice": req.Choice})
}

// GetReports reports where Inbox reports go.
func (h *SettingsHandler) GetReports(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]bool{"to_build": ReportsToBuild(h.db)})
}

// UpdateReports switches reports between OpenPaw's Inbox and Build's. Turning
// it on sends the unread reports across first, so hiding the Inbox doesn't
// hide anything the user hasn't seen; if Build can't be reached, nothing
// changes.
func (h *SettingsHandler) UpdateReports(w http.ResponseWriter, r *http.Request) {
	var req struct {
		ToBuild bool `json:"to_build"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	sent := 0
	if req.ToBuild {
		if h.agentMgr == nil || h.agentMgr.Build == nil {
			writeError(w, http.StatusServiceUnavailable, "Build isn't connected")
			return
		}
		if _, err := h.agentMgr.Build.Sessions(r.Context()); err != nil {
			writeError(w, http.StatusBadGateway, "Couldn't reach Build. Is it running? Reports stay here for now.")
			return
		}
		rows, err := h.db.Query("SELECT id FROM notifications WHERE read = 0 AND dismissed = 0 ORDER BY created_at DESC LIMIT 50")
		if err != nil {
			writeError(w, http.StatusInternalServerError, "failed to read the Inbox")
			return
		}
		var ids []string
		for rows.Next() {
			var id string
			if rows.Scan(&id) == nil {
				ids = append(ids, id)
			}
		}
		rows.Close()
		for _, id := range ids {
			if err := ForwardReportToBuild(r.Context(), h.db, h.agentMgr.Build, id); err != nil {
				writeError(w, http.StatusBadGateway, "Couldn't reach Build. Is it running? Reports stay here for now.")
				return
			}
			sent++
		}
	}
	h.upsertSetting("reports_to_build", strconv.FormatBool(req.ToBuild))
	h.db.LogAudit(middleware.GetUserID(r.Context()), "reports_destination_updated", "settings", "settings", "reports_to_build", strconv.FormatBool(req.ToBuild))
	writeJSON(w, http.StatusOK, map[string]interface{}{"to_build": req.ToBuild, "sent": sent})
}

package handlers

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/openpaw/openpaw/internal/agents"
	"github.com/openpaw/openpaw/internal/auth"
	"github.com/openpaw/openpaw/internal/database"
	llm "github.com/openpaw/openpaw/internal/llm"
	"github.com/openpaw/openpaw/internal/middleware"
	"github.com/openpaw/openpaw/internal/models"
)

func validatePassword(password string) string {
	if len(password) < 8 {
		return "password must be at least 8 characters"
	}
	var hasUpper, hasLower, hasDigit bool
	for _, c := range password {
		switch {
		case 'A' <= c && c <= 'Z':
			hasUpper = true
		case 'a' <= c && c <= 'z':
			hasLower = true
		case '0' <= c && c <= '9':
			hasDigit = true
		}
	}
	if !hasUpper || !hasLower || !hasDigit {
		return "password must contain uppercase, lowercase, and a digit"
	}
	return ""
}

type AuthHandler struct {
	db      *database.DB
	auth    *auth.Service
	dataDir string
}

func NewAuthHandler(db *database.DB, authService *auth.Service, dataDir string) *AuthHandler {
	return &AuthHandler{db: db, auth: authService, dataDir: dataDir}
}

func (h *AuthHandler) Login(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Username   string `json:"username"`
		Password   string `json:"password"`
		RememberMe bool   `json:"remember_me"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}

	if req.Username == "" || req.Password == "" {
		writeError(w, http.StatusBadRequest, "username and password required")
		return
	}

	var user models.User
	err := h.db.QueryRow(
		"SELECT id, username, password_hash, display_name, avatar_path, created_at, updated_at FROM users WHERE username = ?",
		req.Username,
	).Scan(&user.ID, &user.Username, &user.PasswordHash, &user.DisplayName, &user.AvatarPath, &user.CreatedAt, &user.UpdatedAt)
	if err != nil {
		writeError(w, http.StatusUnauthorized, "invalid credentials")
		return
	}

	if err := h.auth.CheckPassword(user.PasswordHash, req.Password); err != nil {
		writeError(w, http.StatusUnauthorized, "invalid credentials")
		h.db.LogAudit("", "login_failed", "auth", "user", "", "Failed login attempt for user: "+req.Username)
		return
	}

	ttl := 24 * time.Hour
	maxAge := 86400
	if req.RememberMe {
		ttl = 30 * 24 * time.Hour
		maxAge = 30 * 86400
	}

	token, err := h.auth.GenerateTokenWithTTL(user.ID, user.Username, ttl)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to generate token")
		return
	}

	secure := r.TLS != nil || r.Header.Get("X-Forwarded-Proto") == "https"
	http.SetCookie(w, &http.Cookie{
		Name:     "openpaw_token",
		Value:    token,
		Path:     "/",
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
		Secure:   secure,
		MaxAge:   maxAge,
	})

	h.db.LogAudit(user.ID, "login", "auth", "user", user.ID, "User logged in")

	middleware.SetCSRFCookie(w, r)

	writeJSON(w, http.StatusOK, map[string]interface{}{
		"user": user,
	})
}

func (h *AuthHandler) Logout(w http.ResponseWriter, r *http.Request) {
	userID := middleware.GetUserID(r.Context())
	http.SetCookie(w, &http.Cookie{
		Name:     "openpaw_token",
		Value:    "",
		Path:     "/",
		HttpOnly: true,
		MaxAge:   -1,
	})
	h.db.LogAudit(userID, "logout", "auth", "user", userID, "User logged out")
	writeJSON(w, http.StatusOK, map[string]string{"message": "logged out"})
}

func (h *AuthHandler) ChangePassword(w http.ResponseWriter, r *http.Request) {
	userID := middleware.GetUserID(r.Context())
	var req struct {
		CurrentPassword string `json:"current_password"`
		NewPassword     string `json:"new_password"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	if msg := validatePassword(req.NewPassword); msg != "" {
		writeError(w, http.StatusBadRequest, msg)
		return
	}

	var currentHash string
	err := h.db.QueryRow("SELECT password_hash FROM users WHERE id = ?", userID).Scan(&currentHash)
	if err != nil {
		writeError(w, http.StatusNotFound, "user not found")
		return
	}
	if err := h.auth.CheckPassword(currentHash, req.CurrentPassword); err != nil {
		writeError(w, http.StatusUnauthorized, "current password is incorrect")
		return
	}

	newHash, err := h.auth.HashPassword(req.NewPassword)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to hash password")
		return
	}
	_, err = h.db.Exec("UPDATE users SET password_hash = ?, updated_at = ? WHERE id = ?", newHash, time.Now().UTC(), userID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to update password")
		return
	}

	h.db.LogAudit(userID, "password_changed", "auth", "user", userID, "")
	writeJSON(w, http.StatusOK, map[string]string{"message": "password changed"})
}

func (h *AuthHandler) UpdateProfile(w http.ResponseWriter, r *http.Request) {
	userID := middleware.GetUserID(r.Context())
	var req struct {
		Username string `json:"username"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}

	req.Username = strings.TrimSpace(req.Username)
	if req.Username == "" {
		writeError(w, http.StatusBadRequest, "username is required")
		return
	}
	if len(req.Username) < 3 {
		writeError(w, http.StatusBadRequest, "username must be at least 3 characters")
		return
	}

	// Check if username is already taken by another user
	var existingID string
	err := h.db.QueryRow("SELECT id FROM users WHERE username = ? AND id != ?", req.Username, userID).Scan(&existingID)
	if err == nil {
		writeError(w, http.StatusConflict, "username is already taken")
		return
	}

	now := time.Now().UTC()
	_, err = h.db.Exec("UPDATE users SET username = ?, updated_at = ? WHERE id = ?", req.Username, now, userID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to update profile")
		return
	}

	h.db.LogAudit(userID, "profile_updated", "auth", "user", userID, "Username changed to "+req.Username)
	writeJSON(w, http.StatusOK, map[string]string{"message": "profile updated"})
}

func (h *AuthHandler) DeleteAccount(w http.ResponseWriter, r *http.Request) {
	userID := middleware.GetUserID(r.Context())

	// Delete all data including user account. Order: standalone/child tables
	// first, then parent tables. CASCADE FKs auto-delete: tool_integrity,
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
		"agent_roles",
		"audit_logs",
		"settings",
		"tools",
		"system_stats",
		"users",
	}
	for _, table := range tablesToDelete {
		h.db.Exec("DELETE FROM " + table)
	}

	// Clear all filesystem data
	for _, dir := range []string{"skills", "agents", "gateway", "context", "avatars"} {
		dirPath := filepath.Join(h.dataDir, dir)
		os.RemoveAll(dirPath)
	}

	http.SetCookie(w, &http.Cookie{
		Name:     "openpaw_token",
		Value:    "",
		Path:     "/",
		HttpOnly: true,
		MaxAge:   -1,
	})

	h.db.LogAudit(userID, "account_deleted", "auth", "user", userID, "Account and all data deleted")
	writeJSON(w, http.StatusOK, map[string]string{"message": "account deleted"})
}

func (h *AuthHandler) Me(w http.ResponseWriter, r *http.Request) {
	userID := middleware.GetUserID(r.Context())
	var user models.User
	err := h.db.QueryRow(
		"SELECT id, username, display_name, avatar_path, created_at, updated_at FROM users WHERE id = ?",
		userID,
	).Scan(&user.ID, &user.Username, &user.DisplayName, &user.AvatarPath, &user.CreatedAt, &user.UpdatedAt)
	if err != nil {
		writeError(w, http.StatusNotFound, "user not found")
		return
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{"user": user})
}

func (h *AuthHandler) UploadAvatar(w http.ResponseWriter, r *http.Request) {
	userID := middleware.GetUserID(r.Context())
	r.ParseMultipartForm(5 << 20)

	file, header, err := r.FormFile("avatar")
	if err != nil {
		writeError(w, http.StatusBadRequest, "avatar file required")
		return
	}
	defer file.Close()

	ct := header.Header.Get("Content-Type")
	var ext string
	switch {
	case strings.HasPrefix(ct, "image/png"):
		ext = ".png"
	case strings.HasPrefix(ct, "image/jpeg"):
		ext = ".jpg"
	case strings.HasPrefix(ct, "image/webp"):
		ext = ".webp"
	default:
		writeError(w, http.StatusBadRequest, "avatar must be PNG, JPEG, or WebP")
		return
	}

	// Validate file content with magic bytes
	if !validateImageMagicBytes(file, ext) {
		writeError(w, http.StatusBadRequest, "file content does not match declared type")
		return
	}

	uploadsDir := filepath.Join(h.dataDir, "avatars")
	os.MkdirAll(uploadsDir, 0755)

	filename := fmt.Sprintf("%s%s", uuid.New().String(), ext)
	destPath := filepath.Join(uploadsDir, filename)

	dest, err := os.Create(destPath)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to save avatar")
		return
	}
	defer dest.Close()

	if _, err := io.Copy(dest, file); err != nil {
		writeError(w, http.StatusInternalServerError, "failed to write avatar")
		return
	}

	avatarURL := "/api/v1/uploads/avatars/" + filename
	_, err = h.db.Exec("UPDATE users SET avatar_path = ?, updated_at = ? WHERE id = ?", avatarURL, time.Now().UTC(), userID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to update avatar")
		return
	}

	writeJSON(w, http.StatusOK, map[string]string{"avatar_path": avatarURL})
}

type SetupHandler struct {
	db        *database.DB
	auth      *auth.Service
	providers *llm.ProviderRouter
	dataDir   string
}

func NewSetupHandler(db *database.DB, authService *auth.Service, providers *llm.ProviderRouter, dataDir string) *SetupHandler {
	return &SetupHandler{db: db, auth: authService, providers: providers, dataDir: dataDir}
}

func (h *SetupHandler) Status(w http.ResponseWriter, r *http.Request) {
	hasAdmin, err := h.db.HasAdminUser()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to check setup status")
		return
	}
	// Surface the installed user's name so the login screen can pre-fill it —
	// handy on a self-hosted box to confirm which account is set up.
	var username string
	h.db.QueryRow("SELECT username FROM users ORDER BY created_at ASC LIMIT 1").Scan(&username)
	writeJSON(w, http.StatusOK, map[string]interface{}{
		"needs_setup": !hasAdmin,
		"username":    username,
	})
}

func (h *SetupHandler) Init(w http.ResponseWriter, r *http.Request) {
	hasAdmin, err := h.db.HasAdminUser()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to check setup status")
		return
	}
	if hasAdmin {
		writeError(w, http.StatusConflict, "admin user already exists")
		return
	}

	var req struct {
		Username     string   `json:"username"`
		Password     string   `json:"password"`
		DisplayName  string   `json:"display_name"`
		EnabledRoles []string `json:"enabled_roles"`
		Provider     string   `json:"provider"` // claude-code | codex | agy
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}

	if req.Username == "" || req.Password == "" {
		writeError(w, http.StatusBadRequest, "username and password required")
		return
	}
	if msg := validatePassword(req.Password); msg != "" {
		writeError(w, http.StatusBadRequest, msg)
		return
	}

	hash, err := h.auth.HashPassword(req.Password)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to hash password")
		return
	}

	id := generateID()
	displayName := req.DisplayName
	if displayName == "" {
		displayName = req.Username
	}
	now := time.Now().UTC()

	_, err = h.db.Exec(
		"INSERT INTO users (id, username, password_hash, display_name, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?)",
		id, req.Username, hash, displayName, now, now,
	)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to create admin user")
		return
	}

	// Select a subscription CLI provider if requested (alternative to an API key)
	if req.Provider != "" && h.providers != nil {
		if p := h.providers.Get(req.Provider); p != nil && p.IsConfigured() {
			h.providers.SetActive(req.Provider)
			h.db.Exec(
				"INSERT INTO settings (id, key, value) VALUES (?, 'llm_provider', ?) ON CONFLICT(key) DO UPDATE SET value = excluded.value",
				generateID(), req.Provider,
			)
		}
	}

	// Seed the starter staff
	agents.SeedPresetRoles(h.db, h.dataDir, req.EnabledRoles)

	token, err := h.auth.GenerateToken(id, req.Username)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to generate token")
		return
	}

	secure := r.TLS != nil || r.Header.Get("X-Forwarded-Proto") == "https"
	http.SetCookie(w, &http.Cookie{
		Name:     "openpaw_token",
		Value:    token,
		Path:     "/",
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
		Secure:   secure,
		MaxAge:   86400,
	})

	h.db.LogAudit(id, "setup_init", "auth", "user", id, "Admin user created during setup")

	middleware.SetCSRFCookie(w, r)

	writeJSON(w, http.StatusCreated, map[string]interface{}{
		"user": models.User{
			ID:          id,
			Username:    req.Username,
			DisplayName: displayName,
			AvatarPath:  "",
			CreatedAt:   now,
			UpdatedAt:   now,
		},
	})
}

func (h *SetupHandler) Personalize(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Name       string `json:"name"`
		AvatarPath string `json:"avatar_path"`
		Goal       string `json:"goal"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}

	name := strings.TrimSpace(req.Name)
	if name == "" {
		name = "Chief"
	}
	avatarPath := strings.TrimSpace(req.AvatarPath)
	if avatarPath == "" {
		avatarPath = "/avatars/avatar-4.webp"
	}

	// The chief of staff is the first agent by sort order.
	var slug string
	h.db.QueryRow("SELECT slug FROM agent_roles ORDER BY sort_order ASC LIMIT 1").Scan(&slug)
	if slug == "" {
		writeError(w, http.StatusNotFound, "no agents to personalize")
		return
	}
	if _, err := h.db.Exec(
		"UPDATE agent_roles SET name = ?, avatar_path = ?, updated_at = ? WHERE slug = ?",
		name, avatarPath, time.Now().UTC(), slug,
	); err != nil {
		writeError(w, http.StatusInternalServerError, "failed to update agent")
		return
	}

	dir := agents.AgentDir(h.dataDir, slug)
	os.MkdirAll(dir, 0755)
	goal := strings.TrimSpace(req.Goal)
	if goal != "" {
		os.WriteFile(filepath.Join(dir, agents.FileUser), []byte("## What I want from my staff\n\n"+goal+"\n"), 0644)
	}

	var provider llm.Provider
	if h.providers != nil {
		provider = h.providers.Utility()
	}
	if provider != nil {
		soulPrompt := fmt.Sprintf(
			"Write a short personality file (SOUL.md) for %q, the user's AI chief of staff who runs a small team of specialist agents. "+
				"Include an emoji, a one-word vibe, and 3-4 bullets about personality and speaking style. Under 15 lines of markdown.",
			name,
		)
		if goal != "" {
			soulPrompt += "\n\nThe user wants this from their staff: " + goal
		}
		ctx, cancel := context.WithTimeout(r.Context(), 45*time.Second)
		defer cancel()
		soul, _, err := provider.RunOneShot(ctx, provider.ResolveModel("haiku", llm.ModelHaiku), "You write concise AI personality profiles.", soulPrompt)
		if err == nil && strings.TrimSpace(soul) != "" {
			os.WriteFile(filepath.Join(dir, agents.FileSoul), []byte(strings.TrimSpace(soul)), 0644)
		}
	}

	writeJSON(w, http.StatusOK, map[string]string{"message": "personalization complete"})
}

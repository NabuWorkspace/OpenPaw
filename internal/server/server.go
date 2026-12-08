package server

import (
	"encoding/json"
	"io/fs"
	"net/http"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	chiMiddleware "github.com/go-chi/chi/v5/middleware"

	"github.com/openpaw/openpaw/internal/agents"
	"github.com/openpaw/openpaw/internal/auth"
	"github.com/openpaw/openpaw/internal/database"
	"github.com/openpaw/openpaw/internal/handlers"
	llm "github.com/openpaw/openpaw/internal/llm"
	"github.com/openpaw/openpaw/internal/mcp"
	mw "github.com/openpaw/openpaw/internal/middleware"
	"github.com/openpaw/openpaw/internal/scheduler"
	ws "github.com/openpaw/openpaw/internal/websocket"
)

type Server struct {
	Router       *chi.Mux
	DB           *database.DB
	Auth         *auth.Service
	Scheduler    *scheduler.Scheduler
	WSHub        *ws.Hub
	AgentManager *agents.Manager
	FrontendFS   fs.FS
}

type Config struct {
	DB          *database.DB
	Auth        *auth.Service
	Scheduler   *scheduler.Scheduler
	AgentMgr    *agents.Manager
	Providers   *llm.ProviderRouter
	MCPRegistry *mcp.Registry
	FrontendFS  fs.FS
	DataDir     string
	Port        int
}

func New(cfg Config) *Server {
	s := &Server{
		Router:       chi.NewRouter(),
		DB:           cfg.DB,
		Auth:         cfg.Auth,
		Scheduler:    cfg.Scheduler,
		WSHub:        ws.NewHub(cfg.Auth),
		AgentManager: cfg.AgentMgr,
		FrontendFS:   cfg.FrontendFS,
	}

	s.setupMiddleware()
	s.setupRoutes(cfg.DataDir, cfg.Providers, cfg.MCPRegistry, cfg.Port)
	s.setupFrontend(cfg.FrontendFS)

	return s
}

func (s *Server) setupMiddleware() {
	s.Router.Use(chiMiddleware.RealIP)
	s.Router.Use(mw.RequestID)
	s.Router.Use(mw.SecurityHeaders)
	s.Router.Use(mw.Logger)
	s.Router.Use(mw.CORS)
	s.Router.Use(chiMiddleware.Recoverer)
}

func (s *Server) setupRoutes(dataDir string, providers *llm.ProviderRouter, mcpRegistry *mcp.Registry, port int) {
	authHandler := handlers.NewAuthHandler(s.DB, s.Auth, dataDir)
	setupHandler := handlers.NewSetupHandler(s.DB, s.Auth, providers, dataDir)
	if s.Scheduler != nil {
		setupHandler.OnSeeded = s.Scheduler.LoadSchedules
	}
	schedulesHandler := handlers.NewSchedulesHandler(s.DB, s.Scheduler)
	automationHandler := handlers.NewAutomationHandler(s.DB)
	agentRolesHandler := handlers.NewAgentRolesHandler(s.DB, dataDir, s.FrontendFS, s.AgentManager)
	chatHandler := handlers.NewChatHandler(s.DB, s.AgentManager, dataDir)
	contextHandler := handlers.NewContextHandler(s.DB, dataDir)
	logsHandler := handlers.NewLogsHandler(s.DB)
	settingsHandler := handlers.NewSettingsHandler(s.DB, s.AgentManager, providers, dataDir, port)
	agentsHandler := handlers.NewAgentsHandler(s.DB, s.AgentManager)
	systemHandler := handlers.NewSystemHandler(s.DB, dataDir, providers, port)
	todoListsHandler := handlers.NewTodoListsHandler(s.DB, dataDir, s.AgentManager)
	workspacesHandler := handlers.NewWorkspacesHandler(s.DB, dataDir)
	handlers.EnsureDefaultWorkspaceDir(dataDir)

	updateBroadcast := func(msgType string, payload interface{}) {
		data, _ := json.Marshal(payload)
		s.WSHub.Broadcast(ws.Message{Type: msgType, Payload: data})
	}
	// Constructed after updateBroadcast so read/archive changes can tell open
	// clients to refresh their unread counts.
	notificationsHandler := handlers.NewNotificationsHandler(s.DB, updateBroadcast)

	s.Router.Route("/api/v1", func(r chi.Router) {
		// Public routes (no auth required)
		r.Route("/auth", func(r chi.Router) {
			r.With(mw.RateLimit(10, time.Minute)).Post("/login", authHandler.Login)
		})

		r.Route("/setup", func(r chi.Router) {
			r.With(mw.RateLimit(5, time.Minute)).Get("/status", setupHandler.Status)
			r.With(mw.RateLimit(5, time.Minute)).Post("/init", setupHandler.Init)
			r.With(mw.RateLimit(5, time.Minute)).Post("/agent-roles", func(w http.ResponseWriter, req *http.Request) {
				hasAdmin, err := s.DB.HasAdminUser()
				if err != nil || hasAdmin {
					http.Error(w, `{"error":"setup already complete"}`, http.StatusForbidden)
					return
				}
				agentRolesHandler.SeedPresets(w, req)
			})
			r.With(mw.Auth(s.Auth), mw.CSRFProtection, mw.RateLimit(5, time.Minute)).Post("/personalize", setupHandler.Personalize)
		})

		// Public design config (needed before login for UI theming)
		r.Get("/settings/design", settingsHandler.GetDesign)

		// Public prerequisites check (needed during setup)
		r.Get("/system/prerequisites", systemHandler.Prerequisites)

		// Public health check (used by Tauri sidecar polling)
		r.Get("/system/health", systemHandler.Health)

		// Public uploaded avatar serving
		r.Get("/uploads/avatars/{filename}", agentRolesHandler.ServeAvatar)

		// MCP bridge for CLI providers (auth = unguessable per-run token)
		if mcpRegistry != nil {
			r.HandleFunc("/mcp/{token}", mcpRegistry.Handler())
		}

		// WebSocket (auth handled internally)
		r.Get("/ws", s.WSHub.HandleWS)

		// Terminal WebSocket (auth handled internally)

		// Protected routes
		r.Group(func(r chi.Router) {
			r.Use(mw.Auth(s.Auth))
			r.Use(mw.CSRFProtection)

			// Auth
			r.Post("/auth/logout", authHandler.Logout)
			r.Post("/auth/change-password", authHandler.ChangePassword)
			r.Delete("/auth/account", authHandler.DeleteAccount)
			r.Get("/auth/me", authHandler.Me)
			r.Put("/auth/profile", authHandler.UpdateProfile)
			r.Post("/auth/avatar", authHandler.UploadAvatar)

			// Tools

			// Tool Library

			// Agent Library

			// Skill Library

			// Skills.sh (external skills directory)

			// Tool Import/Export/Integrity

			// Secrets

			// Schedules
			r.Route("/schedules", func(r chi.Router) {
				r.Get("/", schedulesHandler.List)
				r.Post("/", schedulesHandler.Create)
				r.Put("/{id}", schedulesHandler.Update)
				r.Delete("/{id}", schedulesHandler.Delete)
				r.Post("/{id}/run-now", schedulesHandler.RunNow)
				r.Post("/{id}/toggle", schedulesHandler.Toggle)
				r.Get("/{id}/executions", schedulesHandler.Executions)
			})

			// Background automation status (schedules in flight)
			r.Get("/automation/active", automationHandler.Active)

			// Dashboards

			// Agent Roles
			r.Route("/agent-roles", func(r chi.Router) {
				r.Get("/", agentRolesHandler.List)
				r.Post("/", agentRolesHandler.Create)
				r.Post("/upload-avatar", agentRolesHandler.UploadAvatar)
				// Task counts across all agents (before {slug} to avoid conflict)
				// Gateway file endpoints (before {slug} to avoid conflict)
				r.Get("/{slug}", agentRolesHandler.Get)
				r.Put("/{slug}", agentRolesHandler.Update)
				r.Put("/{slug}/toggle", agentRolesHandler.Toggle)
				r.Delete("/{slug}", agentRolesHandler.Delete)
				// Identity files
				r.Get("/{slug}/files", agentRolesHandler.GetFiles)
				r.Get("/{slug}/files/*", agentRolesHandler.GetFile)
				r.Put("/{slug}/files/*", agentRolesHandler.UpdateFile)
				r.Post("/{slug}/files/init", agentRolesHandler.InitFiles)
				r.Get("/{slug}/connections", agentRolesHandler.GetConnections)
				r.Put("/{slug}/connections", agentRolesHandler.UpdateConnections)
				// Agent tools
				// Agent skills
				// Agent tasks (Kanban board)
			})

			// Chat
			r.Route("/chat", func(r chi.Router) {
				r.Get("/active", chatHandler.ActiveThreads)
				r.Get("/room", chatHandler.GetRoom)
				r.Get("/threads", chatHandler.ListThreads)
				r.Get("/threads/active", chatHandler.ActiveThreadIds)
				r.Post("/threads", chatHandler.CreateThread)
				r.Put("/threads/{id}", chatHandler.UpdateThread)
				r.Delete("/threads/{id}", chatHandler.DeleteThread)
				r.Get("/threads/{id}/status", chatHandler.ThreadStatus)
				r.Get("/threads/{id}/stats", chatHandler.ThreadStats)
				r.Get("/threads/{id}/engine", chatHandler.GetThreadEngine)
				r.Put("/threads/{id}/engine", chatHandler.UpdateThreadEngine)
				r.Get("/threads/{id}/messages", chatHandler.GetMessages)
				r.Post("/threads/{id}/messages", chatHandler.SendMessage)
				r.Post("/threads/{id}/compact", chatHandler.CompactThread)
				r.Get("/threads/{id}/pin", chatHandler.GetPin)
				r.Post("/threads/{id}/pin", chatHandler.PinThread)
				r.Post("/threads/{id}/unpin", chatHandler.UnpinThread)
				r.Post("/threads/{id}/stop", chatHandler.StopThread)
				r.Get("/threads/{id}/members", chatHandler.ListThreadMembers)
				r.Delete("/threads/{id}/members/{slug}", chatHandler.RemoveThreadMember)
				r.Post("/messages/{messageId}/reactions", chatHandler.ToggleReaction)
				r.Get("/messages/{messageId}/thread", chatHandler.GetMessageThread)
				r.Post("/messages/{messageId}/thread", chatHandler.CreateMessageThread)
			})

			// Chat attachments
			r.Post("/chat/attachments", contextHandler.UploadChatAttachment)
			r.Post("/chat/pasted-images", contextHandler.UploadPastedImage)
			r.Get("/chat/attachments/{id}", contextHandler.ServeChatAttachment)
			r.Get("/local-image", contextHandler.ServeLocalImage)

			// Agents
			r.Route("/agents", func(r chi.Router) {
				r.Get("/", agentsHandler.List)
				r.Get("/{id}", agentsHandler.Get)
				r.Post("/{id}/stop", agentsHandler.Stop)
			})

			// Notifications
			r.Route("/notifications", func(r chi.Router) {
				r.Get("/", notificationsHandler.List)
				r.Get("/count", notificationsHandler.UnreadCount)
				r.Put("/{id}/read", notificationsHandler.MarkRead)
				r.Put("/{id}/unread", notificationsHandler.MarkUnread)
				r.Put("/{id}/restore", notificationsHandler.Restore)
				r.Post("/{id}/open-chat", notificationsHandler.OpenAsChat)
				r.Put("/read-all", notificationsHandler.MarkAllRead)
				r.Delete("/{id}", notificationsHandler.Dismiss)
				r.Delete("/", notificationsHandler.DismissAll)
			})

			// Backup

			// Projects

			// Todo Lists
			r.Route("/todo-lists", func(r chi.Router) {
				r.Get("/", todoListsHandler.ListLists)
				r.Get("/summary", todoListsHandler.Summary)
				r.Post("/", todoListsHandler.CreateList)
				r.Get("/{id}", todoListsHandler.GetList)
				r.Put("/{id}", todoListsHandler.UpdateList)
				r.Delete("/{id}", todoListsHandler.DeleteList)
				r.Get("/{id}/items", todoListsHandler.ListItems)
				r.Post("/{id}/items", todoListsHandler.CreateItem)
				// Stateless: rewrites a draft before the item exists.
				r.Post("/enhance", todoListsHandler.EnhanceItem)
				r.Put("/{id}/items/reorder", todoListsHandler.ReorderItems)
				r.Put("/{id}/items/{itemId}", todoListsHandler.UpdateItem)
				r.Put("/{id}/items/{itemId}/toggle", todoListsHandler.ToggleItem)
				r.Put("/{id}/items/{itemId}/progress", todoListsHandler.ToggleItemProgress)
				r.Delete("/{id}/items/{itemId}", todoListsHandler.DeleteItem)
			})

			// Workspaces
			r.Route("/workspaces", func(r chi.Router) {
				r.Get("/", workspacesHandler.List)
				r.Post("/", workspacesHandler.Create)
				r.Get("/active", workspacesHandler.GetActive)
				r.Put("/active", workspacesHandler.SetActive)
				r.Put("/{id}", workspacesHandler.Update)
				r.Patch("/{id}", workspacesHandler.Update)
				r.Delete("/{id}", workspacesHandler.Delete)
				r.Get("/{id}/files", workspacesHandler.ListFiles)
				r.Post("/{id}/reveal", workspacesHandler.RevealFiles)
				r.Post("/upload-image", workspacesHandler.UploadImage)
				r.Get("/{id}/browse", workspacesHandler.Browse)
				r.Get("/{id}/search", workspacesHandler.SearchFiles)
				r.Get("/{id}/file", workspacesHandler.ReadFile)
				r.Put("/{id}/file", workspacesHandler.WriteFile)
				r.Get("/{id}/directories", workspacesHandler.ListDirectories)
				r.Post("/{id}/directories", workspacesHandler.AddDirectory)
				r.Delete("/{id}/directories/{dirId}", workspacesHandler.RemoveDirectory)
			})

			// Logs
			r.Get("/logs", logsHandler.List)
			r.Get("/logs/stats", logsHandler.Stats)

			// System
			r.Get("/system/info", systemHandler.Info)
			r.Delete("/system/data", systemHandler.DeleteData)
			r.Get("/system/path-info", systemHandler.PathInfo)
			r.Post("/system/pick-folder", systemHandler.PickFolder)
			r.Post("/system/open-external", systemHandler.OpenExternal)

			// System Update

			// Settings
			r.Get("/settings", settingsHandler.Get)
			r.Put("/settings", settingsHandler.Update)
			r.Get("/settings/general", settingsHandler.GetGeneral)
			r.Put("/settings/general", settingsHandler.UpdateGeneral)
			r.Put("/settings/design", settingsHandler.UpdateDesign)
			r.Get("/settings/models", settingsHandler.GetModels)
			r.Put("/settings/models", settingsHandler.UpdateModels)
			r.Get("/settings/available-models", settingsHandler.AvailableModels)
			r.Get("/settings/llm-provider", settingsHandler.GetLLMProvider)
			r.Put("/settings/llm-provider", settingsHandler.UpdateLLMProvider)
			r.Get("/settings/hermes", settingsHandler.GetHermes)
			r.Put("/settings/hermes", settingsHandler.UpdateHermes)
			r.Get("/settings/reports", settingsHandler.GetReports)
			r.Put("/settings/reports", settingsHandler.UpdateReports)
			r.Get("/settings/hermes/discover", settingsHandler.DiscoverHermes)
			r.Post("/settings/hermes/connect", settingsHandler.ConnectHermes)
			r.Post("/hermes/approval", settingsHandler.ResolveHermesApproval)
		})
	})
}

func (s *Server) setupFrontend(frontendFS fs.FS) {
	// Gzip text assets: the main bundle is ~300KB raw, ~100KB gzipped, which
	// is the difference on a phone over Tailscale. API/WS are left alone.
	fileServer := chiMiddleware.Compress(5, "text/html", "text/css", "text/javascript",
		"application/javascript", "application/json", "image/svg+xml")(http.FileServer(http.FS(frontendFS)))

	// serveWithCache applies correct caching so updates are picked up reliably.
	// The SPA shell (index.html) must never be cached — otherwise desktop
	// WebViews (WKWebView) and browsers keep serving an old index.html that
	// references stale hashed asset filenames, making every update look like
	// "no changes". Content-hashed build assets, by contrast, are safe to cache
	// forever since their filename changes whenever their content changes.
	serveWithCache := func(w http.ResponseWriter, r *http.Request, isIndex bool) {
		switch {
		case isIndex:
			w.Header().Set("Cache-Control", "no-cache, no-store, must-revalidate")
			w.Header().Set("Pragma", "no-cache")
			w.Header().Set("Expires", "0")
		case strings.HasPrefix(r.URL.Path, "/assets/"):
			w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
		}
		fileServer.ServeHTTP(w, r)
	}

	s.Router.NotFound(func(w http.ResponseWriter, r *http.Request) {
		// If the request is for an API route, return 404
		if strings.HasPrefix(r.URL.Path, "/api/") {
			http.Error(w, `{"error":"not found"}`, http.StatusNotFound)
			return
		}

		// Try to serve the file directly
		path := r.URL.Path
		if path == "/" {
			path = "/index.html"
		}

		// Check if the file exists
		f, err := frontendFS.Open(strings.TrimPrefix(path, "/"))
		if err == nil {
			f.Close()
			serveWithCache(w, r, path == "/index.html")
			return
		}

		// SPA fallback: serve index.html for all other routes
		r.URL.Path = "/"
		serveWithCache(w, r, true)
	})
}

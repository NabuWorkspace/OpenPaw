package server

import (
	"encoding/json"
	"io/fs"
	"net/http"
	"path/filepath"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	chiMiddleware "github.com/go-chi/chi/v5/middleware"

	"github.com/openpaw/openpaw/internal/agents"
	"github.com/openpaw/openpaw/internal/auth"
	"github.com/openpaw/openpaw/internal/backup"
	"github.com/openpaw/openpaw/internal/database"
	"github.com/openpaw/openpaw/internal/dreaming"
	"github.com/openpaw/openpaw/internal/handlers"
	"github.com/openpaw/openpaw/internal/heartbeat"
	llm "github.com/openpaw/openpaw/internal/llm"
	"github.com/openpaw/openpaw/internal/mcp"
	"github.com/openpaw/openpaw/internal/media"
	"github.com/openpaw/openpaw/internal/memory"
	mw "github.com/openpaw/openpaw/internal/middleware"
	"github.com/openpaw/openpaw/internal/scheduler"
	"github.com/openpaw/openpaw/internal/secrets"
	"github.com/openpaw/openpaw/internal/terminal"
	"github.com/openpaw/openpaw/internal/toolmgr"
	ws "github.com/openpaw/openpaw/internal/websocket"
)

type Server struct {
	Router       *chi.Mux
	DB           *database.DB
	Auth         *auth.Service
	Secrets      *secrets.Manager
	Scheduler    *scheduler.Scheduler
	WSHub        *ws.Hub
	AgentManager *agents.Manager
	ToolMgr      *toolmgr.Manager
	HeartbeatMgr *heartbeat.Manager
	BackupMgr    *backup.Manager
	MemoryMgr    *memory.Manager
	DreamingMgr  *dreaming.Manager
	TerminalMgr  *terminal.Manager
	FrontendFS   fs.FS
}

type Config struct {
	DB            *database.DB
	Auth          *auth.Service
	Secrets       *secrets.Manager
	Scheduler     *scheduler.Scheduler
	AgentMgr      *agents.Manager
	ToolMgr       *toolmgr.Manager
	HeartbeatMgr  *heartbeat.Manager
	BackupMgr     *backup.Manager
	MemoryMgr     *memory.Manager
	DreamingMgr   *dreaming.Manager
	TerminalMgr   *terminal.Manager
	LLMClient     *llm.Client
	Providers     *llm.ProviderRouter
	MCPRegistry   *mcp.Registry
	MediaRegistry *media.Registry
	FrontendFS    fs.FS
	ToolsDir      string
	DataDir       string
	Port          int
}

func New(cfg Config) *Server {
	s := &Server{
		Router:       chi.NewRouter(),
		DB:           cfg.DB,
		Auth:         cfg.Auth,
		Secrets:      cfg.Secrets,
		Scheduler:    cfg.Scheduler,
		WSHub:        ws.NewHub(cfg.Auth),
		AgentManager: cfg.AgentMgr,
		ToolMgr:      cfg.ToolMgr,
		HeartbeatMgr: cfg.HeartbeatMgr,
		BackupMgr:    cfg.BackupMgr,
		MemoryMgr:    cfg.MemoryMgr,
		DreamingMgr:  cfg.DreamingMgr,
		TerminalMgr:  cfg.TerminalMgr,
		FrontendFS:   cfg.FrontendFS,
	}

	s.setupMiddleware()
	s.setupRoutes(cfg.ToolMgr, cfg.ToolsDir, cfg.DataDir, cfg.Secrets, cfg.LLMClient, cfg.Providers, cfg.MCPRegistry, cfg.MediaRegistry, cfg.Port)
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

func (s *Server) setupRoutes(toolMgr *toolmgr.Manager, toolsDir string, dataDir string, secretsMgr *secrets.Manager, llmClient *llm.Client, providers *llm.ProviderRouter, mcpRegistry *mcp.Registry, mediaRegistry *media.Registry, port int) {
	authHandler := handlers.NewAuthHandler(s.DB, s.Auth, dataDir)
	setupHandler := handlers.NewSetupHandler(s.DB, s.Auth, secretsMgr, llmClient, providers, dataDir)
	toolsHandler := handlers.NewToolsHandler(s.DB, s.AgentManager, toolMgr, toolsDir)
	secretsHandler := handlers.NewSecretsHandler(s.DB, s.Secrets, toolMgr)
	schedulesHandler := handlers.NewSchedulesHandler(s.DB, s.Scheduler)
	automationHandler := handlers.NewAutomationHandler(s.DB)
	dashboardsDir := filepath.Join(dataDir, "..", "dashboards")
	dashboardsHandler := handlers.NewDashboardsHandler(s.DB, toolMgr, dashboardsDir)
	agentRolesHandler := handlers.NewAgentRolesHandler(s.DB, dataDir, llmClient, s.FrontendFS, s.AgentManager)
	chatHandler := handlers.NewChatHandler(s.DB, s.AgentManager, toolsDir, dataDir)
	// Per-reply memory capture. Set on the handler rather than passed to the
	// constructor because the dreaming manager needs the agent manager, which
	// this handler is itself built from. Guarded because assigning a nil
	// *Manager would produce a non-nil interface holding nil, which every
	// `!= nil` check downstream would wave through and then panic on.
	if s.DreamingMgr != nil {
		chatHandler.Reflector = s.DreamingMgr
	}
	contextHandler := handlers.NewContextHandler(s.DB, dataDir)
	canvasHandler := handlers.NewCanvasHandler()
	skillsHandler := handlers.NewSkillsHandler(dataDir, s.DB)
	logsHandler := handlers.NewLogsHandler(s.DB)
	settingsHandler := handlers.NewSettingsHandler(s.DB, s.AgentManager, secretsMgr, llmClient, providers, dataDir, port)
	agentsHandler := handlers.NewAgentsHandler(s.DB, s.AgentManager)
	systemHandler := handlers.NewSystemHandler(s.DB, dataDir, llmClient, providers, port)
	heartbeatHandler := handlers.NewHeartbeatHandler(s.DB, s.HeartbeatMgr)
	backupHandler := handlers.NewBackupHandler(s.DB, s.BackupMgr)
	memoryHandler := handlers.NewMemoryHandler(s.MemoryMgr)
	dreamingHandler := handlers.NewDreamingHandler(s.DB, s.DreamingMgr)
	toolLibraryHandler := handlers.NewToolLibraryHandler(s.DB, toolMgr, toolsDir, secretsMgr)
	agentLibraryHandler := handlers.NewAgentLibraryHandler(s.DB, dataDir)
	skillLibraryHandler := handlers.NewSkillLibraryHandler(s.DB, dataDir)
	skillsShHandler := handlers.NewSkillsShHandler(s.DB, dataDir)
	projectsHandler := handlers.NewProjectsHandler(s.DB)
	agentTasksHandler := handlers.NewAgentTasksHandler(s.DB)
	todoListsHandler := handlers.NewTodoListsHandler(s.DB, dataDir, s.AgentManager)
	mediaHandler := handlers.NewMediaHandler(s.DB, dataDir)
	studioHandler := handlers.NewStudioHandler(s.DB, dataDir, mediaRegistry)
	backgroundsHandler := handlers.NewBackgroundsHandler(s.DB, dataDir, mediaRegistry, s.FrontendFS)
	workspacesHandler := handlers.NewWorkspacesHandler(s.DB, dataDir, llmClient)
	handlers.EnsureDefaultWorkspaceDir(dataDir)
	terminalHandler := handlers.NewTerminalHandler(s.DB, s.TerminalMgr, s.Auth, dataDir)

	// Back the agent-facing tmux tools. Wired here because the watcher has to
	// post into a chat thread (handlers) while the tools live in agents, which
	// handlers already imports.
	if s.AgentManager != nil {
		s.AgentManager.TmuxWatchFn = func(threadID, session string, intervalSeconds int) error {
			_, err := chatHandler.StartWatch(threadID, session, intervalSeconds)
			return err
		}
		s.AgentManager.TmuxUnwatchFn = chatHandler.StopWatch
		// Back request_build, so a specialist agent can hand a service or
		// dashboard to the builder itself rather than telling the user to go and
		// ask the gateway for it.
		s.AgentManager.BuildRequestFn = chatHandler.RequestBuild
	}
	updateBroadcast := func(msgType string, payload interface{}) {
		data, _ := json.Marshal(payload)
		s.WSHub.Broadcast(ws.Message{Type: msgType, Payload: data})
	}
	updateHandler := handlers.NewUpdateHandler(s.DB, dataDir, updateBroadcast)
	// Constructed after updateBroadcast so read/archive changes can tell open
	// clients to refresh their unread counts.
	notificationsHandler := handlers.NewNotificationsHandler(s.DB, updateBroadcast)
	databasesHandler := handlers.NewDatabasesHandler(s.DB, updateBroadcast)
	pixelLabHandler := handlers.NewPixelLabHandler(s.DB, secretsMgr, dataDir)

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

		// Public uploaded background serving
		r.Get("/uploads/backgrounds/{filename}", settingsHandler.ServeBackground)

		// Public generated background serving (used as a CSS background-image,
		// which sends no auth header)
		r.Get("/backgrounds/{id}/file", backgroundsHandler.ServeFile)

		// Public PixelLab sprite frame serving (rendered in <img> tags, like avatars)
		r.Get("/pixellab/sprites/{id}/*", pixelLabHandler.ServeFrame)

		// Public dashboard assets (served in sandboxed iframes that can't send auth cookies)
		r.Get("/dashboards/{id}/assets/*", dashboardsHandler.ServeAssets)

		// Public media file serving (so images can be displayed without auth issues)
		r.Get("/media/{id}/file", mediaHandler.ServeFile)

		// Public OpenClaw file serving — inline images an OpenClaw agent produced
		// (gated to image paths that appear in a stored chat message)
		r.Get("/openclaw/file", settingsHandler.ServeOpenClawFile)

		// MCP bridge for CLI providers (auth = unguessable per-run token)
		if mcpRegistry != nil {
			r.HandleFunc("/mcp/{token}", mcpRegistry.Handler())
		}

		// WebSocket (auth handled internally)
		r.Get("/ws", s.WSHub.HandleWS)

		// Terminal WebSocket (auth handled internally)
		r.Get("/terminal/ws/{sessionId}", terminalHandler.HandleWS)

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
			r.Route("/tools", func(r chi.Router) {
				r.Get("/", toolsHandler.List)
				r.Post("/", toolsHandler.Create)
				r.Get("/{id}", toolsHandler.Get)
				r.Put("/{id}", toolsHandler.Update)
				r.Delete("/{id}", toolsHandler.Delete)
				r.Post("/{id}/call", toolsHandler.Call)
				r.Post("/{id}/enable", toolsHandler.Enable)
				r.Post("/{id}/disable", toolsHandler.Disable)
				r.Post("/{id}/compile", toolsHandler.Compile)
				r.Post("/{id}/start", toolsHandler.Start)
				r.Post("/{id}/stop", toolsHandler.Stop)
				r.Post("/{id}/restart", toolsHandler.Restart)
				r.Get("/{id}/status", toolsHandler.Status)
				r.Get("/{id}/widget.js", toolsHandler.WidgetJS)
				r.Get("/{id}/proxy/*", toolsHandler.Proxy)
			})

			// Tool Library
			r.Route("/tool-library", func(r chi.Router) {
				r.Get("/", toolLibraryHandler.ListCatalog)
				r.Get("/{slug}", toolLibraryHandler.GetCatalogTool)
				r.Post("/{slug}/install", toolLibraryHandler.InstallCatalogTool)
			})

			// Agent Library
			r.Route("/agent-library", func(r chi.Router) {
				r.Get("/", agentLibraryHandler.ListCatalog)
				r.Get("/{slug}", agentLibraryHandler.GetCatalogAgent)
				r.Post("/{slug}/install", agentLibraryHandler.InstallCatalogAgent)
			})

			// Skill Library
			r.Route("/skill-library", func(r chi.Router) {
				r.Get("/", skillLibraryHandler.ListCatalog)
				r.Get("/{slug}", skillLibraryHandler.GetCatalogSkill)
				r.Post("/{slug}/install", skillLibraryHandler.InstallCatalogSkill)
			})

			// Skills.sh (external skills directory)
			r.Route("/skills-sh", func(r chi.Router) {
				r.Get("/", skillsShHandler.Search)
				r.Get("/detail", skillsShHandler.GetSkill)
				r.Post("/install", skillsShHandler.Install)
			})

			// Tool Import/Export/Integrity
			r.Get("/tools/{id}/export", toolLibraryHandler.ExportTool)
			r.Post("/tools/import", toolLibraryHandler.ImportTool)
			r.Get("/tools/{id}/integrity", toolLibraryHandler.GetIntegrity)

			// Secrets
			r.Route("/secrets", func(r chi.Router) {
				r.Get("/", secretsHandler.List)
				r.Post("/", secretsHandler.Create)
				r.Post("/check", secretsHandler.CheckNames)
				r.Post("/ensure", secretsHandler.EnsurePlaceholders)
				r.Delete("/{id}", secretsHandler.Delete)
				r.Post("/{id}/rotate", secretsHandler.Rotate)
				r.Post("/{id}/test", secretsHandler.Test)
				r.Post("/{id}/reveal", secretsHandler.Reveal)
			})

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

			// Background automation status (schedules + heartbeats in flight)
			r.Get("/automation/active", automationHandler.Active)

			// Dashboards
			r.Route("/dashboards", func(r chi.Router) {
				r.Get("/", dashboardsHandler.List)
				r.Post("/", dashboardsHandler.Create)
				r.Get("/{id}", dashboardsHandler.Get)
				r.Put("/{id}", dashboardsHandler.Update)
				r.Delete("/{id}", dashboardsHandler.Delete)
				r.Post("/{id}/refresh", dashboardsHandler.RefreshData)
				r.Get("/{id}/data/{widgetId}", dashboardsHandler.GetWidgetData)
				r.Post("/{id}/collect", dashboardsHandler.CollectData)
				// Per-dashboard key/value store (OpenPaw.storage in the dashboard SDK)
				r.Get("/{id}/storage", dashboardsHandler.ListStorage)
				r.Delete("/{id}/storage", dashboardsHandler.ClearStorage)
				r.Get("/{id}/storage/{key}", dashboardsHandler.GetStorageItem)
				r.Put("/{id}/storage/{key}", dashboardsHandler.SetStorageItem)
				r.Delete("/{id}/storage/{key}", dashboardsHandler.DeleteStorageItem)
			})

			// Agent Roles
			r.Route("/agent-roles", func(r chi.Router) {
				r.Get("/", agentRolesHandler.List)
				r.Post("/", agentRolesHandler.Create)
				r.Post("/upload-avatar", agentRolesHandler.UploadAvatar)
				r.Post("/describe-avatar", agentRolesHandler.DescribeAvatar)
				// Task counts across all agents (before {slug} to avoid conflict)
				r.Get("/task-counts", agentTasksHandler.AllCounts)
				// Gateway file endpoints (before {slug} to avoid conflict)
				r.Get("/gateway/files", agentRolesHandler.GetGatewayFiles)
				r.Get("/gateway/files/*", agentRolesHandler.GetGatewayFile)
				r.Put("/gateway/files/*", agentRolesHandler.UpdateGatewayFile)
				r.Get("/gateway/memory", agentRolesHandler.GetGatewayMemory)
				r.Get("/{slug}", agentRolesHandler.Get)
				r.Put("/{slug}", agentRolesHandler.Update)
				r.Put("/{slug}/toggle", agentRolesHandler.Toggle)
				r.Delete("/{slug}", agentRolesHandler.Delete)
				// Identity files
				r.Get("/{slug}/files", agentRolesHandler.GetFiles)
				r.Get("/{slug}/files/*", agentRolesHandler.GetFile)
				r.Put("/{slug}/files/*", agentRolesHandler.UpdateFile)
				r.Post("/{slug}/files/init", agentRolesHandler.InitFiles)
				r.Get("/{slug}/memory", agentRolesHandler.ListMemory)
				// Agent tools
				r.Get("/{slug}/tools", agentRolesHandler.ListTools)
				r.Post("/{slug}/tools/{toolId}/grant", agentRolesHandler.GrantToolAccess)
				r.Delete("/{slug}/tools/{toolId}/revoke", agentRolesHandler.RevokeToolAccess)
				// Agent skills
				r.Get("/{slug}/skills", skillsHandler.ListAgentSkills)
				r.Post("/{slug}/skills/add", skillsHandler.AddSkillToAgent)
				r.Put("/{slug}/skills/{name}", skillsHandler.UpdateAgentSkill)
				r.Delete("/{slug}/skills/{name}", skillsHandler.RemoveSkillFromAgent)
				r.Post("/{slug}/skills/{name}/publish", skillsHandler.PublishAgentSkill)
				r.Get("/{slug}/skills/{name}/files", skillsHandler.ListAgentSkillFiles)
				r.Get("/{slug}/skills/{name}/files/*", skillsHandler.GetAgentSkillFile)
				r.Put("/{slug}/skills/{name}/files/*", skillsHandler.PutAgentSkillFile)
				r.Delete("/{slug}/skills/{name}/files/*", skillsHandler.DeleteAgentSkillFile)
				// Agent tasks (Kanban board)
				r.Get("/{slug}/tasks/counts", agentTasksHandler.Counts)
				r.Put("/{slug}/tasks/reorder", agentTasksHandler.Reorder)
				r.Delete("/{slug}/tasks/clear-done", agentTasksHandler.ClearDone)
				r.Get("/{slug}/tasks", agentTasksHandler.List)
				r.Post("/{slug}/tasks", agentTasksHandler.Create)
				r.Put("/{slug}/tasks/{taskId}", agentTasksHandler.Update)
				r.Delete("/{slug}/tasks/{taskId}", agentTasksHandler.Delete)
			})

			// Agent Memories
			r.Get("/agent-roles/{slug}/memories", memoryHandler.ListMemories)
			r.Get("/agent-roles/{slug}/memories/stats", memoryHandler.GetStats)
			r.Delete("/agent-roles/{slug}/memories/{memoryId}", memoryHandler.DeleteMemory)

			// Gateway Memories
			r.Get("/gateway/memories", memoryHandler.ListGatewayMemories)
			r.Get("/gateway/memories/stats", memoryHandler.GetGatewayStats)

			// Tool ownership
			r.Put("/tools/{id}/owner", agentRolesHandler.UpdateToolOwner)

			// Global Skills
			r.Route("/skills", func(r chi.Router) {
				r.Get("/", skillsHandler.List)
				r.Post("/", skillsHandler.Create)
				r.Get("/{name}", skillsHandler.Get)
				r.Put("/{name}", skillsHandler.Update)
				r.Delete("/{name}", skillsHandler.Delete)
				// Bundled files (scripts/, references/, assets/). The wildcard
				// carries a nested path, so it must be the last segment.
				r.Get("/{name}/files", skillsHandler.ListFiles)
				r.Get("/{name}/files/*", skillsHandler.GetFile)
				r.Put("/{name}/files/*", skillsHandler.PutFile)
				r.Delete("/{name}/files/*", skillsHandler.DeleteFile)
			})

			// Chat
			r.Route("/chat", func(r chi.Router) {
				r.Get("/active", chatHandler.ActiveThreads)
				r.Get("/threads", chatHandler.ListThreads)
				r.Get("/threads/active", chatHandler.ActiveThreadIds)
				r.Post("/threads", chatHandler.CreateThread)
				r.Put("/threads/{id}", chatHandler.UpdateThread)
				r.Delete("/threads/{id}", chatHandler.DeleteThread)
				r.Get("/threads/{id}/status", chatHandler.ThreadStatus)
				r.Get("/threads/{id}/stats", chatHandler.ThreadStats)
				r.Get("/threads/{id}/messages", chatHandler.GetMessages)
				r.Post("/threads/{id}/messages", chatHandler.SendMessage)
				r.Post("/threads/{id}/compact", chatHandler.CompactThread)
				r.Get("/threads/{id}/pin", chatHandler.GetPin)
				r.Post("/threads/{id}/pin", chatHandler.PinThread)
				r.Post("/threads/{id}/unpin", chatHandler.UnpinThread)
				r.Get("/tmux", chatHandler.ListTmuxSessions)
				r.Delete("/tmux", chatHandler.KillTmuxSession)
				r.Get("/tmux/logs", chatHandler.GetTmuxLogs)
				r.Post("/tmux/send", chatHandler.SendTmuxInput)
				r.Post("/threads/{id}/tmux-watch", chatHandler.StartTmuxWatch)
				r.Delete("/threads/{id}/tmux-watch", chatHandler.StopTmuxWatch)
				r.Post("/threads/{id}/confirm", chatHandler.ConfirmWork)
				r.Post("/threads/{id}/reject", chatHandler.RejectWork)
				r.Post("/threads/{id}/stop", chatHandler.StopThread)
				r.Get("/threads/{id}/members", chatHandler.ListThreadMembers)
				r.Delete("/threads/{id}/members/{slug}", chatHandler.RemoveThreadMember)
				r.Post("/messages/{messageId}/reactions", chatHandler.ToggleReaction)
				r.Get("/messages/{messageId}/thread", chatHandler.GetMessageThread)
				r.Post("/messages/{messageId}/thread", chatHandler.CreateMessageThread)
			})

			// Chat canvas — serves local files into the preview iframe.
			r.Get("/canvas/fs/*", canvasHandler.ServeFile)
			// Whether a remote page will let itself be framed at all. Asked from
			// here because the browser cannot see a blocked frame's headers.
			r.Get("/canvas/probe", canvasHandler.Probe)

			// Context
			r.Route("/context", func(r chi.Router) {
				r.Get("/tree", contextHandler.GetTree)
				r.Post("/folders", contextHandler.CreateFolder)
				r.Put("/folders/{id}", contextHandler.UpdateFolder)
				r.Delete("/folders/{id}", contextHandler.DeleteFolder)
				r.Get("/files", contextHandler.ListFiles)
				r.Get("/files/{id}", contextHandler.GetFile)
				r.Get("/files/{id}/raw", contextHandler.ServeRaw)
				r.Post("/files", contextHandler.UploadFile)
				r.Put("/files/{id}", contextHandler.UpdateFile)
				r.Delete("/files/{id}", contextHandler.DeleteFile)
				r.Put("/files/{id}/move", contextHandler.MoveFile)
				r.Get("/about-you", contextHandler.GetAboutYou)
				r.Put("/about-you", contextHandler.UpdateAboutYou)
			})

			// Workspace databases
			r.Route("/databases", func(r chi.Router) {
				r.Get("/", databasesHandler.List)
				r.Post("/", databasesHandler.Create)
				r.Post("/import", databasesHandler.ImportCSV)
				r.Get("/{id}", databasesHandler.Get)
				r.Put("/{id}", databasesHandler.Update)
				r.Delete("/{id}", databasesHandler.Delete)
				r.Post("/{id}/tables", databasesHandler.CreateTable)
				r.Put("/tables/{tableId}", databasesHandler.UpdateTable)
				r.Delete("/tables/{tableId}", databasesHandler.DeleteTable)
				r.Get("/tables/{tableId}/export", databasesHandler.ExportTableCSV)
				r.Post("/tables/{tableId}/columns", databasesHandler.CreateColumn)
				r.Put("/columns/{columnId}", databasesHandler.UpdateColumn)
				r.Delete("/columns/{columnId}", databasesHandler.DeleteColumn)
				r.Get("/tables/{tableId}/rows", databasesHandler.ListRows)
				r.Get("/tables/{tableId}/query", databasesHandler.QueryRows)
				r.Post("/tables/{tableId}/rows", databasesHandler.CreateRow)
				r.Put("/rows/{rowId}", databasesHandler.UpdateRow)
				r.Delete("/rows/{rowId}", databasesHandler.DeleteRow)
			})

			// Chat attachments
			r.Post("/chat/attachments", contextHandler.UploadChatAttachment)
			r.Post("/chat/pasted-images", contextHandler.UploadPastedImage)
			r.Get("/chat/attachments/{id}", contextHandler.ServeChatAttachment)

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

			// Heartbeat
			r.Route("/dreaming", func(r chi.Router) {
				r.Get("/config", dreamingHandler.GetConfig)
				r.Put("/config", dreamingHandler.UpdateConfig)
				r.Get("/runs", dreamingHandler.ListRuns)
				r.Post("/run-now", dreamingHandler.RunNow)
			})

			r.Route("/heartbeat", func(r chi.Router) {
				r.Get("/config", heartbeatHandler.GetConfig)
				r.Put("/config", heartbeatHandler.UpdateConfig)
				r.Get("/history", heartbeatHandler.ListExecutions)
				r.Post("/run-now", heartbeatHandler.RunNow)
			})

			// Backup
			r.Route("/settings/backup", func(r chi.Router) {
				r.Get("/", backupHandler.GetConfig)
				r.Put("/", backupHandler.UpdateConfig)
				r.Post("/run", backupHandler.RunNow)
				r.Post("/test", backupHandler.TestConnection)
				r.Get("/history", backupHandler.ListHistory)
				r.Get("/detect-git", backupHandler.DetectGit)
			})

			// Projects
			r.Route("/projects", func(r chi.Router) {
				r.Get("/", projectsHandler.List)
				r.Post("/", projectsHandler.Create)
				r.Put("/{id}", projectsHandler.Update)
				r.Delete("/{id}", projectsHandler.Delete)
			})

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
				r.Post("/{id}/generate-image", workspacesHandler.GenerateImage)
				r.Post("/upload-image", workspacesHandler.UploadImage)
				r.Get("/{id}/browse", workspacesHandler.Browse)
				r.Get("/{id}/search", workspacesHandler.SearchFiles)
				r.Get("/{id}/file", workspacesHandler.ReadFile)
				r.Put("/{id}/file", workspacesHandler.WriteFile)
				r.Get("/{id}/directories", workspacesHandler.ListDirectories)
				r.Post("/{id}/directories", workspacesHandler.AddDirectory)
				r.Delete("/{id}/directories/{dirId}", workspacesHandler.RemoveDirectory)
			})

			// Terminal / Workbench
			r.Route("/terminal", func(r chi.Router) {
				r.Get("/sessions", terminalHandler.ListSessions)
				r.Get("/active", terminalHandler.ActiveSessions)
				r.Post("/sessions", terminalHandler.CreateSession)
				r.Get("/sessions/{id}", terminalHandler.GetSession)
				r.Put("/sessions/{id}", terminalHandler.UpdateSession)
				r.Delete("/sessions/{id}", terminalHandler.DeleteSession)
				r.Post("/upload", terminalHandler.UploadFile)
				r.Post("/resolve-path", terminalHandler.ResolvePath)
				r.Get("/workbenches", terminalHandler.ListWorkbenches)
				r.Post("/workbenches", terminalHandler.CreateWorkbench)
				r.Put("/workbenches/{id}", terminalHandler.UpdateWorkbench)
				r.Delete("/workbenches/{id}", terminalHandler.DeleteWorkbench)
				r.Put("/workbenches-reorder", terminalHandler.ReorderWorkbenches)
			})

			// Media Library
			r.Route("/media", func(r chi.Router) {
				r.Get("/", mediaHandler.List)
				r.Get("/search", mediaHandler.Search)
				r.Get("/{id}", mediaHandler.Get)
				r.Delete("/{id}", mediaHandler.Delete)
				r.Get("/{id}/file", mediaHandler.ServeFile)
			})

			// Studio — media generation (images, video, audio)
			r.Route("/studio", func(r chi.Router) {
				r.Get("/providers", studioHandler.Providers)
				r.Get("/models", studioHandler.Models)
				r.Post("/generate", studioHandler.Generate)
				r.Get("/media", studioHandler.ListMedia)
				r.Post("/media/{id}/move", studioHandler.MoveMedia)
				r.Get("/folders", studioHandler.ListFolders)
				r.Post("/folders", studioHandler.CreateFolder)
				r.Patch("/folders/{id}", studioHandler.RenameFolder)
				r.Delete("/folders/{id}", studioHandler.DeleteFolder)
				r.Get("/presets", studioHandler.ListPresets)
				r.Post("/presets", studioHandler.SavePreset)
				r.Delete("/presets/{id}", studioHandler.DeletePreset)
			})

			// AI-generated UI backgrounds (the file route is public, above)
			r.Route("/backgrounds", func(r chi.Router) {
				r.Get("/", backgroundsHandler.List)
				r.Post("/generate", backgroundsHandler.Generate)
				r.Delete("/{id}", backgroundsHandler.Delete)
			})

			// Logs
			r.Get("/logs", logsHandler.List)
			r.Get("/logs/stats", logsHandler.Stats)
			r.Get("/logs/tools/{id}", logsHandler.ToolLogs)

			// System
			r.Get("/system/info", systemHandler.Info)
			r.Get("/system/balance", systemHandler.Balance)
			r.Delete("/system/data", systemHandler.DeleteData)
			r.Get("/system/path-info", systemHandler.PathInfo)
			r.Post("/system/pick-folder", systemHandler.PickFolder)
			r.Post("/system/open-external", systemHandler.OpenExternal)

			// System Update
			r.Get("/system/update/check", updateHandler.CheckUpdate)
			r.Post("/system/update/apply", updateHandler.ApplyUpdate)

			// Settings
			r.Get("/settings", settingsHandler.Get)
			r.Put("/settings", settingsHandler.Update)
			r.Get("/settings/general", settingsHandler.GetGeneral)
			r.Put("/settings/general", settingsHandler.UpdateGeneral)
			r.Put("/settings/design", settingsHandler.UpdateDesign)
			r.Post("/settings/design/background", settingsHandler.UploadBackground)
			r.Delete("/settings/design/background", settingsHandler.DeleteBackground)
			r.Get("/settings/models", settingsHandler.GetModels)
			r.Put("/settings/models", settingsHandler.UpdateModels)
			r.Get("/settings/api-key", settingsHandler.GetAPIKey)
			r.Put("/settings/api-key", settingsHandler.UpdateAPIKey)
			r.Get("/settings/media-keys", settingsHandler.GetMediaKeys)
			r.Put("/settings/media-keys/{provider}", settingsHandler.UpdateMediaKey)
			r.Get("/settings/pixellab-api-key", pixelLabHandler.GetAPIKey)
			r.Put("/settings/pixellab-api-key", pixelLabHandler.UpdateAPIKey)
			r.Post("/pixellab/proxy", pixelLabHandler.Proxy)
			r.Get("/pixellab/characters", pixelLabHandler.ListCharacters)
			r.Post("/pixellab/characters", pixelLabHandler.CreateCharacter)
			r.Post("/pixellab/characters/{id}/animations", pixelLabHandler.AddAnimation)
			r.Put("/pixellab/characters/{id}", pixelLabHandler.UpdateCharacter)
			r.Delete("/pixellab/characters/{id}", pixelLabHandler.DeleteCharacter)
			r.Get("/settings/available-models", settingsHandler.AvailableModels)
			r.Get("/settings/llm-provider", settingsHandler.GetLLMProvider)
			r.Put("/settings/llm-provider", settingsHandler.UpdateLLMProvider)
			r.Get("/settings/openclaw", settingsHandler.GetOpenClaw)
			r.Post("/settings/openclaw/sync", settingsHandler.SyncOpenClaw)
			r.Delete("/settings/openclaw", settingsHandler.RemoveOpenClaw)
		})
	})
}

func (s *Server) setupFrontend(frontendFS fs.FS) {
	fileServer := http.FileServer(http.FS(frontendFS))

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

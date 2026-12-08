package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io/fs"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/openpaw/openpaw/internal/agents"
	"github.com/openpaw/openpaw/internal/auth"
	"github.com/openpaw/openpaw/internal/config"
	"github.com/openpaw/openpaw/internal/database"
	"github.com/openpaw/openpaw/internal/handlers"
	llm "github.com/openpaw/openpaw/internal/llm"
	"github.com/openpaw/openpaw/internal/logger"
	"github.com/openpaw/openpaw/internal/mcp"
	"github.com/openpaw/openpaw/internal/models"
	"github.com/openpaw/openpaw/internal/netutil"
	"github.com/openpaw/openpaw/internal/platform"
	"github.com/openpaw/openpaw/internal/providers"
	"github.com/openpaw/openpaw/internal/scheduler"
	"github.com/openpaw/openpaw/internal/server"
	ws "github.com/openpaw/openpaw/internal/websocket"
	"github.com/openpaw/openpaw/web"
)

var version = "dev"

func init() {
	if version == "dev" {
		if data, err := os.ReadFile("VERSION"); err == nil {
			if v := strings.TrimSpace(string(data)); v != "" {
				version = v
			}
		}
	}
}

func main() {
	// Handle --version / -v flag
	if len(os.Args) == 2 && (os.Args[1] == "--version" || os.Args[1] == "-v") {
		fmt.Println("openpaw " + version)
		os.Exit(0)
	}

	// `openpaw mcp-stdio <url>`: stdio relay so agy (stdio-only MCP) can reach
	// OpenPaw's tools. Spawned by the agy provider, never by a person.
	if len(os.Args) == 3 && os.Args[1] == "mcp-stdio" {
		if err := mcp.RunStdioRelay(os.Args[2], os.Stdin, os.Stdout); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		return
	}

	// Augment PATH so CLI providers (claude, codex, openclaw, …) are
	// discoverable when launched as a GUI/desktop app, which inherits only a
	// minimal PATH from launchd/Finder.
	platform.FixPath()

	logger.Banner()

	// Set version for API responses
	handlers.AppVersion = version

	cfg := config.Load()

	// Initialize database
	db, err := database.New(cfg.DataDir)
	if err != nil {
		logger.Fatal("Failed to initialize database: %v", err)
	}
	defer db.Close()

	// Resolve JWT secret: env var > database > generate and persist
	jwtSecret := cfg.JWTSecret
	if jwtSecret == "" {
		// Try loading from database
		var stored string
		err := db.QueryRow("SELECT value FROM settings WHERE key = 'jwt_secret'").Scan(&stored)
		if err == nil && stored != "" {
			jwtSecret = stored
		} else {
			key := make([]byte, 32)
			if _, err := rand.Read(key); err != nil {
				logger.Fatal("Failed to generate JWT secret: %v", err)
			}
			jwtSecret = hex.EncodeToString(key)
			// Persist to database so tokens survive restarts
			if _, err := db.Exec("INSERT INTO settings (id, key, value) VALUES (?, 'jwt_secret', ?) ON CONFLICT(key) DO UPDATE SET value = excluded.value",
				"jwt-secret-key", jwtSecret); err != nil {
				logger.Error("Failed to persist JWT secret: %v", err)
			}
			logger.Success("Generated and persisted JWT secret")
		}
	}

	// Read bind_address from DB if no env var override
	if os.Getenv("OPENPAW_BIND") == "" {
		var savedBind string
		db.QueryRow("SELECT value FROM settings WHERE key = 'bind_address'").Scan(&savedBind)
		if savedBind != "" {
			cfg.BindAddress = savedBind
		}
	}

	// Initialize services
	authService := auth.NewService(jwtSecret)
	// Build's daemon reads <dataDir>/api.token to manage the team from Build.
	if err := authService.LoadLocalToken(cfg.DataDir); err != nil {
		logger.Error("Local client token unavailable: %v", err)
	}
	authService.LocalUser = func() (string, string) {
		var id, name string
		db.QueryRow("SELECT id, username FROM users ORDER BY created_at LIMIT 1").Scan(&id, &name)
		return id, name
	}

	sched := scheduler.New(db)
	sched.Start()
	defer sched.Stop()

	// Extract embedded frontend FS
	frontendFS, err := fs.Sub(web.FrontendFS, "frontend/dist")
	if err != nil {
		logger.Fatal("Failed to load frontend assets: %v", err)
	}

	agents.SeedNewPresets(db, cfg.DataDir)

	// Migrate existing agents to identity file system
	if err := agents.MigrateExistingAgents(db, cfg.DataDir); err != nil {
		logger.Error("Agent identity migration failed: %v", err)
	}

	// Migrate IDENTITY.md → SOUL.md and remove deprecated TOOLS.md
	if err := agents.MigrateIdentityToSoul(cfg.DataDir); err != nil {
		logger.Error("Identity-to-soul migration failed: %v", err)
	}

	// Migrate AGENTS.md → RUNBOOK.md
	if err := agents.MigrateAgentsToRunbook(cfg.DataDir); err != nil {
		logger.Error("Agents-to-runbook migration failed: %v", err)
	}

	// Engines: local subscription CLIs only. OpenPaw's own tools (memory,
	// todos, delegation, inbox, Build) reach them over the MCP bridge.
	mcpRegistry := mcp.NewRegistry()
	mcpBaseURL := fmt.Sprintf("http://127.0.0.1:%d/api/v1/mcp/", cfg.Port)
	activeWorkspaceFilesDir := func() string {
		return filepath.Join(cfg.DataDir, "workspaces", db.ActiveWorkspaceID(), "files")
	}
	claudeProvider := providers.NewClaudeProvider(db, mcpRegistry)
	codexProvider := providers.NewCodexProvider(db, mcpRegistry)
	agyProvider := providers.NewAgyProvider(db, mcpRegistry)
	cliProviders := []interface {
		llm.Provider
		SetMCPBaseURL(string)
		SetWorkspaceDirFunc(func() string)
	}{claudeProvider, codexProvider, agyProvider}

	providerRouter := llm.NewProviderRouter()
	for _, p := range cliProviders {
		p.SetMCPBaseURL(mcpBaseURL)
		p.SetWorkspaceDirFunc(activeWorkspaceFilesDir)
		providerRouter.Register(p)
	}

	// Hermes: the user's remote agent server, reached over HTTP. It backs one
	// teammate; its address is a setting and its token lives in the Keychain.
	providerRouter.Register(providers.NewHermesProvider(func() string {
		var u string
		db.QueryRow("SELECT value FROM settings WHERE key = 'hermes_url'").Scan(&u)
		return u
	}))

	var savedProvider string
	db.QueryRow("SELECT value FROM settings WHERE key = 'llm_provider'").Scan(&savedProvider)
	if savedProvider != "" {
		if err := providerRouter.SetActive(savedProvider); err != nil {
			logger.Warn("Saved engine %q unknown — using %s", savedProvider, providerRouter.ActiveName())
		}
	}
	go agents.CheckProvider(providerRouter) // probes run each CLI's --version; keep them off the startup path

	// Create agent manager (broadcast will be wired after server creation)
	var wsHub *ws.Hub
	buildClient := agents.NewBuildClient()
	// Every new Inbox report, from a schedule or an agent, passes through
	// here; with "Send reports to Build" on, it also goes to Build's inbox.
	forwardReport := func(payload interface{}) {
		var id string
		switch p := payload.(type) {
		case *models.Notification:
			id = p.ID
		case map[string]string:
			id = p["id"]
		}
		if id == "" || !handlers.ReportsToBuild(db) {
			return
		}
		go func() {
			ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
			defer cancel()
			// ponytail: no retry queue; a failed send stays in OpenPaw's Inbox.
			if err := handlers.ForwardReportToBuild(ctx, db, buildClient, id); err != nil {
				logger.Warn("Couldn't send report to Build: %v", err)
			}
		}()
	}
	broadcastFn := func(msgType string, payload interface{}) {
		if msgType == "notification_created" {
			forwardReport(payload)
		}
		if wsHub == nil {
			return
		}
		data, err := json.Marshal(payload)
		if err != nil {
			return
		}
		wsHub.Broadcast(ws.Message{
			Type:    msgType,
			Payload: data,
		})
	}
	db.OnAudit = func(action, category string) {
		broadcastFn("audit_log_created", map[string]string{
			"action": action, "category": category,
		})
	}

	agentMgr := agents.NewManager(db, broadcastFn)
	agentMgr.Providers = providerRouter
	agentMgr.DataDir = cfg.DataDir
	agentMgr.FrontendFS = frontendFS
	agentMgr.Build = buildClient

	// Wire notification function (creates notification + broadcasts)
	notifyFn := func(in models.NotificationInput) {
		n, err := handlers.CreateNotification(db, in)
		if err != nil {
			logger.Error("Failed to create notification: %v", err)
			return
		}
		broadcastFn("notification_created", n)
	}
	agentMgr.NotifyFn = notifyFn

	agents.ArchiveLegacyKnowledge(db, cfg.DataDir)
	agents.FoldWorkspaces(db, cfg.DataDir)

	// Wire scheduler dependencies and load schedules
	sched.SetPromptSender(agentMgr)
	// ...and the other direction, so agents can create and change schedules
	// from inside a conversation rather than only run them.
	agentMgr.Scheduler = sched
	sched.SetNotifyFunc(notifyFn)
	sched.LoadSchedules()
	sched.StartDataRetention()

	// Load model settings from database. Models are stored per provider, so
	// this picks up whatever the ACTIVE provider was last set to — a Codex
	// model id would be meaningless to Claude Code and vice versa.
	var maxTurnsStr, agentTimeoutStr string
	db.QueryRow("SELECT value FROM settings WHERE key = 'max_turns'").Scan(&maxTurnsStr)
	db.QueryRow("SELECT value FROM settings WHERE key = 'agent_timeout_min'").Scan(&agentTimeoutStr)

	handlers.ApplyProviderModels(db, providerRouter, providerRouter.ActiveName(), func(gateway, builder string) {
		agentMgr.GatewayModel = gateway
		agentMgr.BuilderModel = builder
	})
	if maxTurnsStr != "" {
		if v, err := strconv.Atoi(maxTurnsStr); err == nil && v > 0 {
			agentMgr.MaxTurns = v
		}
	}
	if agentTimeoutStr != "" {
		if v, err := strconv.Atoi(agentTimeoutStr); err == nil && v > 0 {
			agentMgr.AgentTimeoutMin = v
		}
	}

	// Load auto-compact settings
	var autoCompactEnabled, autoCompactThreshold, contextLimitOverride string
	db.QueryRow("SELECT value FROM settings WHERE key = 'auto_compact_enabled'").Scan(&autoCompactEnabled)
	db.QueryRow("SELECT value FROM settings WHERE key = 'auto_compact_threshold'").Scan(&autoCompactThreshold)
	db.QueryRow("SELECT value FROM settings WHERE key = 'context_limit_override'").Scan(&contextLimitOverride)
	if autoCompactEnabled == "false" {
		agentMgr.AutoCompactEnabled = false
	}
	if autoCompactThreshold != "" {
		if v, err := strconv.Atoi(autoCompactThreshold); err == nil && v >= 50 && v <= 99 {
			agentMgr.AutoCompactThreshold = v
		}
	}
	if contextLimitOverride != "" {
		if v, err := strconv.Atoi(contextLimitOverride); err == nil && v >= 0 {
			agentMgr.ContextLimitOverride = v
		}
	}

	// Create server
	srv := server.New(server.Config{
		DB:          db,
		Auth:        authService,
		Scheduler:   sched,
		AgentMgr:    agentMgr,
		Providers:   providerRouter,
		MCPRegistry: mcpRegistry,
		FrontendFS:  frontendFS,
		DataDir:     cfg.DataDir,
		Port:        cfg.Port,
	})
	wsHub = srv.WSHub

	// Start WebSocket hub
	go srv.WSHub.Run()

	// Check if setup is needed
	hasAdmin, err := db.HasAdminUser()
	if err != nil {
		logger.Fatal("Failed to check admin user: %v", err)
	}
	if !hasAdmin {
		logger.Warn("No admin user found. Visit the app to complete setup.")
	}

	// Where to listen. Loopback is always served; remote_access decides whether
	// a tailnet (or all-interfaces) listener joins it. Done with explicit
	// listeners rather than a single bind address so "reachable from my phone"
	// does not have to mean "reachable from the coffee shop wifi".
	var remoteMode string
	db.QueryRow("SELECT value FROM settings WHERE key = 'remote_access'").Scan(&remoteMode)
	if env := os.Getenv("OPENPAW_REMOTE_ACCESS"); env != "" {
		remoteMode = env // the launchd plist pins "tailscale"
	}
	plan := netutil.PlanListeners(netutil.ParseRemoteAccess(remoteMode), os.Getenv("OPENPAW_BIND"), cfg.Port)
	if plan.Warning != "" {
		logger.Warn("%s", plan.Warning)
	}
	for _, a := range plan.Addrs {
		if !strings.HasPrefix(a, "127.0.0.1:") {
			logger.Warn("Listening on %s — reachable beyond this machine.", a)
		}
	}
	addr := plan.Addrs[0]

	// The CLI providers reach OpenPaw's tools over HTTP on this machine, so the
	// bridge URL has to name an address we actually bound. It defaults to
	// loopback, which is right in every normal case — but an explicit
	// OPENPAW_BIND to a specific interface binds ONLY that, and every tool call
	// from Claude Code / Codex would then fail to connect with nothing in the
	// UI to say why.
	if !hasLoopbackListener(plan.Addrs) {
		mcpBaseURL = fmt.Sprintf("http://%s/api/v1/mcp/", addr)
		for _, p := range cliProviders {
			p.SetMCPBaseURL(mcpBaseURL)
		}
		logger.Warn("Not listening on loopback — CLI engines will reach OpenPaw's tools at %s", mcpBaseURL)
	}

	httpServer := &http.Server{
		Handler:      srv.Router,
		ReadTimeout:  15 * time.Second,
		WriteTimeout: 0, // intentionally zero for SSE/WebSocket support
		IdleTimeout:  60 * time.Second,
	}

	listeners, err := netutil.Listen(plan)
	if err != nil {
		logger.Fatal("Failed to bind: %v", err)
	}

	// Graceful shutdown
	done := make(chan os.Signal, 1)
	signal.Notify(done, os.Interrupt, syscall.SIGINT, syscall.SIGTERM)

	go func() {
		url := fmt.Sprintf("http://localhost:%d", cfg.Port)
		logger.Listen(addr, url, cfg.Port)
		if os.Getenv("OPENPAW_OPEN") == "1" {
			platform.OpenBrowser(url)
		}
		// One goroutine per listener, all serving the same handler.
		for _, l := range listeners[1:] {
			go func(l net.Listener) {
				if err := httpServer.Serve(l); err != nil && err != http.ErrServerClosed {
					logger.Error("Server error on %s: %v", l.Addr(), err)
				}
			}(l)
		}
		if err := httpServer.Serve(listeners[0]); err != nil && err != http.ErrServerClosed {
			logger.Fatal("Server error: %v", err)
		}
	}()

	<-done
	logger.Shutdown("Shutting down server...")

	// Shut down agents
	agentMgr.Shutdown()

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	if err := httpServer.Shutdown(ctx); err != nil {
		logger.Fatal("Server shutdown failed: %v", err)
	}

	logger.Bye()
}

// hasLoopbackListener reports whether anything in the plan accepts a connection
// to 127.0.0.1. "0.0.0.0" does, which is why this is not a plain prefix check.
func hasLoopbackListener(addrs []string) bool {
	for _, a := range addrs {
		host, _, err := net.SplitHostPort(a)
		if err != nil {
			continue
		}
		if host == "127.0.0.1" || host == "localhost" || host == "0.0.0.0" || host == "" || host == "::" {
			return true
		}
	}
	return false
}

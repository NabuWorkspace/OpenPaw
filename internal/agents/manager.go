package agents

import (
	"context"
	"fmt"
	"io/fs"
	"sync"
	"time"

	"github.com/openpaw/openpaw/internal/database"
	llm "github.com/openpaw/openpaw/internal/llm"
	"github.com/openpaw/openpaw/internal/logger"
	"github.com/openpaw/openpaw/internal/models"
)

const maxConcurrentAgents = 5

type BroadcastFunc func(msgType string, payload interface{})

// StreamState tracks the live streaming output of an active agent for a thread.
type StreamState struct {
	mu        sync.Mutex   `json:"-"`
	Active    bool         `json:"active"`
	Text      string       `json:"text"`
	AgentSlug string       `json:"agent_slug"`
	Tools     []StreamTool `json:"tools"`
	// Approval is a command waiting on the user, so it survives a thread switch.
	Approval *llm.Approval `json:"approval,omitempty"`
}

type StreamTool struct {
	Name   string `json:"name"`
	ID     string `json:"id"`
	Done   bool   `json:"done"`
	Detail string `json:"detail,omitempty"`
}

type Manager struct {
	db        *database.DB
	DataDir   string
	agents    map[string]*runningAgent
	mu        sync.RWMutex
	broadcast BroadcastFunc
	Providers *llm.ProviderRouter
	// Build hands coding work to the Build app. Nil disables the build_* tools.
	Build                *BuildClient
	GatewayModel         string
	BuilderModel         string
	MaxTurns             int
	AgentTimeoutMin      int
	AutoCompactEnabled   bool
	AutoCompactThreshold int // percentage (0-100), default 85
	ContextLimitOverride int // 0 = use model default
	FrontendFS           fs.FS
	NotifyFn             func(models.NotificationInput)
	// Scheduler backs the schedule_* tools, so an agent can set up a recurring
	// routine itself instead of describing how the user could. Nil disables
	// them — a run with no scheduler wired in must not offer to schedule things
	// it cannot register.
	Scheduler       SchedulerControl
	streamStates    sync.Map // map[threadID]*StreamState
	activeSubAgents int32    // atomic counter for concurrent sub-agents
	liveSubAgents   sync.Map // map[subAgentID]LiveSubAgent
	taskSyncGuard   sync.Map // map[threadID]bool: a room task sync is running
	taskSyncAgain   sync.Map // map[threadID]bool: new messages arrived mid-sync
	bgMu            sync.Mutex
	bgRuns          map[string]map[string]context.CancelFunc // threadID → background delegation → cancel
}

type runningAgent struct {
	agent  models.Agent
	cancel func()
	doneCh chan struct{}
}

func NewManager(db *database.DB, broadcast BroadcastFunc) *Manager {
	return &Manager{
		db:                   db,
		agents:               make(map[string]*runningAgent),
		broadcast:            broadcast,
		GatewayModel:         llm.ModelSonnet,
		BuilderModel:         llm.ModelSonnet,
		MaxTurns:             300,
		AgentTimeoutMin:      60,
		AutoCompactEnabled:   true,
		AutoCompactThreshold: 85,
		ContextLimitOverride: 0,
	}
}

func (m *Manager) AgentTimeout() time.Duration {
	if m.AgentTimeoutMin <= 0 {
		return 60 * time.Minute
	}
	return time.Duration(m.AgentTimeoutMin) * time.Minute
}

func (m *Manager) Broadcast(msgType string, payload interface{}) {
	m.broadcast(msgType, payload)
}

// Provider returns the app-wide default engine (Claude Code, Codex, or
// Antigravity). Agent turns should prefer ProviderFor(agent's engine).
func (m *Manager) Provider() llm.Provider {
	if m.Providers != nil {
		return m.Providers.Active()
	}
	return nil
}

// UtilityProvider returns the engine for stateless helper calls (titles,
// summaries, compaction, memory capture). Never Antigravity — see
// llm.ProviderRouter.Utility.
func (m *Manager) UtilityProvider() llm.Provider {
	if m.Providers != nil {
		return m.Providers.Utility()
	}
	return nil
}

// ProviderFor returns an agent's configured engine when it is usable, otherwise
// the active app engine. It is safe for concurrent agents because selecting a
// provider here never mutates ProviderRouter.Active().
func (m *Manager) ProviderFor(name string) llm.Provider {
	if name != "" && m.Providers != nil {
		provider := m.Providers.Get(name)
		// The Hermes teammate is a different agent, not an engine choice:
		// answering as Claude in its place would be wrong, so its own error
		// ("Hermes isn't reachable") surfaces instead.
		if provider != nil && (provider.IsConfigured() || name == llm.ProviderHermes) {
			return provider
		}
		logger.Warn("agent engine %q is not available — running on the active engine instead", name)
	}
	return m.Provider()
}

// GatewayName returns the configured gateway name from the builder role, falling back to "Gateway".
func (m *Manager) GatewayName() string {
	var name string
	if err := m.db.QueryRow("SELECT name FROM agent_roles WHERE slug = 'builder'").Scan(&name); err == nil && name != "" {
		return name
	}
	return "Gateway"
}

// CheckProvider logs the default engine and whether its CLI is ready.
func CheckProvider(router *llm.ProviderRouter) {
	if router == nil || router.Active() == nil {
		logger.Warn("No agent CLI registered — install claude, codex, or agy")
		return
	}
	for _, name := range router.Names() {
		switch {
		case router.Get(name).IsConfigured():
			logger.Success("Engine %s ready", name)
		case name == llm.ProviderHermes:
			logger.Info("Hermes not connected")
		default:
			logger.Info("Engine %s not installed", name)
		}
	}
}

// ThreadMessage represents a message from the chat thread history.
type ThreadMessage struct {
	ID        string
	Role      string
	Content   string
	AgentSlug string
}

// GatewayRoutingHints provides context to the gateway for smarter routing decisions.
type GatewayRoutingHints struct {
	LastResponder string   // slug of agent who last responded in the thread
	MentionSlug   string   // slug if user @mentioned an agent in this message
	MentionSlugs  []string // all slugs if user @mentioned multiple agents
	ThreadMembers []string // slugs of all agents currently in the thread
}

func (m *Manager) updateAgentStatus(agentID, status, output, errMsg string) {
	now := time.Now().UTC()
	if status == "completed" || status == "failed" {
		m.db.Exec(
			"UPDATE agents SET status = ?, output = ?, error = ?, completed_at = ?, updated_at = ? WHERE id = ?",
			status, output, errMsg, now, now, agentID,
		)
	} else {
		m.db.Exec(
			"UPDATE agents SET status = ?, output = ?, error = ?, updated_at = ? WHERE id = ?",
			status, output, errMsg, now, agentID,
		)
	}
}

func (m *Manager) StopAgent(agentID string) error {
	m.mu.Lock()
	ra, exists := m.agents[agentID]
	if !exists {
		m.mu.Unlock()
		return fmt.Errorf("agent not found or not running")
	}
	delete(m.agents, agentID)
	m.mu.Unlock()

	ra.cancel()
	<-ra.doneCh

	m.updateAgentStatus(agentID, "stopped", "", "stopped by user")

	logger.Warn("Stopped agent %s", agentID)
	return nil
}

func (m *Manager) ListActiveAgents() []models.Agent {
	m.mu.RLock()
	defer m.mu.RUnlock()

	result := make([]models.Agent, 0, len(m.agents))
	for _, ra := range m.agents {
		result = append(result, ra.agent)
	}
	return result
}

func (m *Manager) ListAllAgents() ([]models.Agent, error) {
	rows, err := m.db.Query(
		`SELECT id, type, status, model, work_order_id, pid, working_dir, output, error, started_at, completed_at, created_at, updated_at
		 FROM agents ORDER BY created_at DESC LIMIT 50`,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var agents []models.Agent
	for rows.Next() {
		var a models.Agent
		if err := rows.Scan(&a.ID, &a.Type, &a.Status, &a.Model, &a.WorkOrderID,
			&a.PID, &a.WorkingDir, &a.Output, &a.Error, &a.StartedAt, &a.CompletedAt,
			&a.CreatedAt, &a.UpdatedAt); err != nil {
			return nil, err
		}
		agents = append(agents, a)
	}
	return agents, nil
}

func (m *Manager) GetAgent(agentID string) (*models.Agent, error) {
	var a models.Agent
	err := m.db.QueryRow(
		`SELECT id, type, status, model, work_order_id, pid, working_dir, output, error, started_at, completed_at, created_at, updated_at
		 FROM agents WHERE id = ?`, agentID,
	).Scan(&a.ID, &a.Type, &a.Status, &a.Model, &a.WorkOrderID,
		&a.PID, &a.WorkingDir, &a.Output, &a.Error, &a.StartedAt, &a.CompletedAt,
		&a.CreatedAt, &a.UpdatedAt)
	if err != nil {
		return nil, err
	}
	return &a, nil
}

func (m *Manager) Shutdown() {
	m.mu.Lock()
	agentsCopy := make(map[string]*runningAgent)
	for k, v := range m.agents {
		agentsCopy[k] = v
	}
	m.agents = make(map[string]*runningAgent)
	m.mu.Unlock()

	for id, ra := range agentsCopy {
		ra.cancel()
		<-ra.doneCh
		m.updateAgentStatus(id, "stopped", "", "server shutdown")
		logger.Info("Stopped agent %s during shutdown", id)
	}
}

// GetStreamState returns a snapshot of the current streaming state for a thread, or nil if not streaming.
func (m *Manager) GetStreamState(threadID string) *StreamState {
	v, ok := m.streamStates.Load(threadID)
	if !ok {
		return nil
	}
	state := v.(*StreamState)
	state.mu.Lock()
	snapshot := &StreamState{
		Active:    state.Active,
		Text:      state.Text,
		AgentSlug: state.AgentSlug,
		Tools:     make([]StreamTool, len(state.Tools)),
		Approval:  state.Approval,
	}
	copy(snapshot.Tools, state.Tools)
	state.mu.Unlock()
	return snapshot
}

// UpdateStreamText appends text to the streaming state for a thread.
func (m *Manager) UpdateStreamText(threadID, agentSlug, text string) {
	v, _ := m.streamStates.LoadOrStore(threadID, &StreamState{Active: true, AgentSlug: agentSlug})
	state := v.(*StreamState)
	state.mu.Lock()
	state.Text += text
	state.AgentSlug = agentSlug
	state.Active = true
	state.mu.Unlock()
}

// UpdateStreamTool updates or adds a tool in the streaming state for a thread.
func (m *Manager) UpdateStreamTool(threadID string, tool StreamTool) {
	v, _ := m.streamStates.LoadOrStore(threadID, &StreamState{Active: true})
	state := v.(*StreamState)
	state.mu.Lock()
	for i, t := range state.Tools {
		if t.ID == tool.ID {
			state.Tools[i] = tool
			state.mu.Unlock()
			return
		}
	}
	state.Tools = append(state.Tools, tool)
	state.mu.Unlock()
}

// SetStreamApproval records (open=true) or clears the command waiting on the user.
func (m *Manager) SetStreamApproval(threadID string, a *llm.Approval, open bool) {
	v, _ := m.streamStates.LoadOrStore(threadID, &StreamState{Active: true})
	state := v.(*StreamState)
	state.mu.Lock()
	if open {
		state.Approval = a
	} else {
		state.Approval = nil
	}
	state.mu.Unlock()
}

// ClearStreamState removes the streaming state for a thread.
func (m *Manager) ClearStreamState(threadID string) {
	m.streamStates.Delete(threadID)
}

package agents

import (
	"context"

	"github.com/google/uuid"
)

// LiveSubAgent is a teammate still working, so a client that reconnects can
// show it again.
type LiveSubAgent struct {
	ThreadID   string `json:"-"`
	SubAgentID string `json:"subagent_id"`
	AgentSlug  string `json:"agent_slug"`
	AgentName  string `json:"agent_name"`
}

// LiveSubAgents lists the teammates working in a thread right now.
func (m *Manager) LiveSubAgents(threadID string) []LiveSubAgent {
	out := []LiveSubAgent{}
	m.liveSubAgents.Range(func(_, v interface{}) bool {
		if s := v.(LiveSubAgent); s.ThreadID == threadID {
			out = append(out, s)
		}
		return true
	})
	return out
}

func (m *Manager) addBackground(threadID string, cancel context.CancelFunc) string {
	id := uuid.New().String()
	m.bgMu.Lock()
	defer m.bgMu.Unlock()
	if m.bgRuns == nil {
		m.bgRuns = map[string]map[string]context.CancelFunc{}
	}
	if m.bgRuns[threadID] == nil {
		m.bgRuns[threadID] = map[string]context.CancelFunc{}
	}
	m.bgRuns[threadID][id] = cancel
	return id
}

func (m *Manager) removeBackground(threadID, id string) {
	m.bgMu.Lock()
	defer m.bgMu.Unlock()
	if cancel, ok := m.bgRuns[threadID][id]; ok {
		cancel()
		delete(m.bgRuns[threadID], id)
		if len(m.bgRuns[threadID]) == 0 {
			delete(m.bgRuns, threadID)
		}
	}
}

// StopBackground cancels every teammate still working in the background on a
// thread. Reports whether anything was running.
func (m *Manager) StopBackground(threadID string) bool {
	m.bgMu.Lock()
	runs := m.bgRuns[threadID]
	delete(m.bgRuns, threadID)
	m.bgMu.Unlock()
	for _, cancel := range runs {
		cancel()
	}
	return len(runs) > 0
}

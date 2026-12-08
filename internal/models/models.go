package models

import (
	"encoding/json"
	"time"
)

type User struct {
	ID           string    `json:"id"`
	Username     string    `json:"username"`
	PasswordHash string    `json:"-"`
	DisplayName  string    `json:"display_name"`
	AvatarPath   string    `json:"avatar_path"`
	CreatedAt    time.Time `json:"created_at"`
	UpdatedAt    time.Time `json:"updated_at"`
}

type Tool struct {
	ID             string     `json:"id"`
	Name           string     `json:"name"`
	Description    string     `json:"description"`
	Type           string     `json:"type"`
	Config         string     `json:"config"`
	Enabled        bool       `json:"enabled"`
	Status         string     `json:"status"`
	Port           int        `json:"port"`
	PID            int        `json:"pid"`
	Capabilities   string     `json:"capabilities"`
	OwnerAgentSlug string     `json:"owner_agent_slug"`
	LibrarySlug    string     `json:"library_slug"`
	LibraryVersion string     `json:"library_version"`
	SourceHash     string     `json:"source_hash"`
	BinaryHash     string     `json:"binary_hash"`
	Folder         string     `json:"folder"`
	WorkspaceID    *string    `json:"workspace_id,omitempty"`
	CreatedAt      time.Time  `json:"created_at"`
	UpdatedAt      time.Time  `json:"updated_at"`
	DeletedAt      *time.Time `json:"deleted_at,omitempty"`
}

type ToolIntegrity struct {
	ID         string    `json:"id"`
	ToolID     string    `json:"tool_id"`
	Filename   string    `json:"filename"`
	FileHash   string    `json:"file_hash"`
	FileSize   int64     `json:"file_size"`
	RecordedAt time.Time `json:"recorded_at"`
}

type Secret struct {
	ID             string    `json:"id"`
	Name           string    `json:"name"`
	EncryptedValue string    `json:"-"`
	Description    string    `json:"description"`
	CreatedAt      time.Time `json:"created_at"`
	UpdatedAt      time.Time `json:"updated_at"`
}

type Schedule struct {
	ID            string  `json:"id"`
	Name          string  `json:"name"`
	Description   string  `json:"description"`
	CronExpr      string  `json:"cron_expr"`
	ToolID        string  `json:"tool_id"`
	Action        string  `json:"action"`
	Payload       string  `json:"payload"`
	Enabled       bool    `json:"enabled"`
	Type          string  `json:"type"`
	AgentRoleSlug string  `json:"agent_role_slug"`
	PromptContent string  `json:"prompt_content"`
	ThreadID      string  `json:"thread_id"`
	DashboardID   string  `json:"dashboard_id"`
	WidgetID      string  `json:"widget_id"`
	WorkspaceID   *string `json:"workspace_id,omitempty"`
	// Provider pins the engine this routine runs on ("" = whatever is active).
	Provider  string     `json:"provider"`
	LastRunAt *time.Time `json:"last_run_at,omitempty"`
	NextRunAt *time.Time `json:"next_run_at,omitempty"`
	CreatedAt time.Time  `json:"created_at"`
	UpdatedAt time.Time  `json:"updated_at"`
}

type ScheduleExecution struct {
	ID         string     `json:"id"`
	ScheduleID string     `json:"schedule_id"`
	Status     string     `json:"status"`
	Output     string     `json:"output"`
	Error      string     `json:"error"`
	StartedAt  time.Time  `json:"started_at"`
	FinishedAt *time.Time `json:"finished_at,omitempty"`
}

type Dashboard struct {
	ID             string    `json:"id"`
	Name           string    `json:"name"`
	Description    string    `json:"description"`
	Layout         string    `json:"layout"`
	Widgets        string    `json:"widgets"`
	DashboardType  string    `json:"dashboard_type"`
	OwnerAgentSlug string    `json:"owner_agent_slug"`
	BgImage        string    `json:"bg_image"`
	CreatedAt      time.Time `json:"created_at"`
	UpdatedAt      time.Time `json:"updated_at"`
}

type DashboardDataPoint struct {
	ID          string    `json:"id"`
	DashboardID string    `json:"dashboard_id"`
	WidgetID    string    `json:"widget_id"`
	ToolID      string    `json:"tool_id"`
	Endpoint    string    `json:"endpoint"`
	Data        string    `json:"data"`
	CollectedAt time.Time `json:"collected_at"`
}

type AgentToolAccess struct {
	ID            string    `json:"id"`
	AgentRoleSlug string    `json:"agent_role_slug"`
	ToolID        string    `json:"tool_id"`
	GrantedAt     time.Time `json:"granted_at"`
}

type AuditLog struct {
	ID        string    `json:"id"`
	UserID    string    `json:"user_id"`
	Username  string    `json:"username"`
	Action    string    `json:"action"`
	Category  string    `json:"category"`
	Target    string    `json:"target"`
	TargetID  string    `json:"target_id"`
	Details   string    `json:"details"`
	CreatedAt time.Time `json:"created_at"`
}

type ChatThread struct {
	ID             string    `json:"id"`
	Title          string    `json:"title"`
	ParentThreadID string    `json:"parent_thread_id,omitempty"`
	RootMessageID  string    `json:"root_message_id,omitempty"`
	TotalCostUSD   float64   `json:"total_cost_usd"`
	Pinned         bool      `json:"pinned"`
	IsRoom         bool      `json:"is_room"`
	PinSummary     string    `json:"pin_summary,omitempty"`
	CreatedAt      time.Time `json:"created_at"`
	UpdatedAt      time.Time `json:"updated_at"`
}

type ChatMessage struct {
	ID            string          `json:"id"`
	ThreadID      string          `json:"thread_id"`
	Role          string          `json:"role"`
	Content       string          `json:"content"`
	AgentRoleSlug string          `json:"agent_role_slug"`
	CostUSD       float64         `json:"cost_usd"`
	InputTokens   int             `json:"input_tokens"`
	OutputTokens  int             `json:"output_tokens"`
	WidgetData    *string         `json:"widget_data,omitempty"`
	ImageURL      *string         `json:"image_url,omitempty"`
	ToolCalls     json.RawMessage `json:"tool_calls,omitempty"`
	Reactions     []Reaction      `json:"reactions,omitempty"`
	// Focused message threads are separate context windows anchored to a message.
	// These fields let the transcript show the Slack-style reply affordance
	// without loading every child thread.
	ThreadReplyCount int    `json:"thread_reply_count,omitempty"`
	ChildThreadID    string `json:"child_thread_id,omitempty"`
	// Stopped marks a reply the user interrupted mid-stream. The content is
	// whatever had been written by then, not a complete answer.
	Stopped   bool      `json:"stopped,omitempty"`
	CreatedAt time.Time `json:"created_at"`
}

type Reaction struct {
	Emoji  string `json:"emoji"`
	Source string `json:"source"`
	Count  int    `json:"count"`
}

type Settings struct {
	ID    string `json:"id"`
	Key   string `json:"key"`
	Value string `json:"value"`
}

type Agent struct {
	ID          string     `json:"id"`
	Type        string     `json:"type"`
	Status      string     `json:"status"`
	Model       string     `json:"model"`
	WorkOrderID string     `json:"work_order_id"`
	PID         int        `json:"pid"`
	WorkingDir  string     `json:"working_dir"`
	Output      string     `json:"output"`
	Error       string     `json:"error,omitempty"`
	StartedAt   *time.Time `json:"started_at,omitempty"`
	CompletedAt *time.Time `json:"completed_at,omitempty"`
	CreatedAt   time.Time  `json:"created_at"`
	UpdatedAt   time.Time  `json:"updated_at"`
}

type AgentRole struct {
	ID           string `json:"id"`
	Slug         string `json:"slug"`
	Name         string `json:"name"`
	Description  string `json:"description"`
	SystemPrompt string `json:"system_prompt"`
	Model        string `json:"model"`
	// Provider pins this agent to an inference engine. Blank inherits the
	// app-wide active provider for backwards compatibility.
	Provider            string    `json:"provider"`
	AvatarPath          string    `json:"avatar_path"`
	AvatarDescription   string    `json:"avatar_description"`
	Enabled             bool      `json:"enabled"`
	SortOrder           int       `json:"sort_order"`
	IsPreset            bool      `json:"is_preset"`
	IdentityInitialized bool      `json:"identity_initialized"`
	LibrarySlug         string    `json:"library_slug"`
	LibraryVersion      string    `json:"library_version"`
	Folder              string    `json:"folder"`
	WorkspaceID         *string   `json:"workspace_id,omitempty"`
	CreatedAt           time.Time `json:"created_at"`
	UpdatedAt           time.Time `json:"updated_at"`
}

type Notification struct {
	ID    string `json:"id"`
	Title string `json:"title"`
	// Body is a short preview — it is what the bell dropdown and OS push
	// notifications show.
	Body string `json:"body"`
	// Detail is the agent's full report in markdown, rendered by the Inbox.
	Detail string `json:"detail"`
	// Prompt is the instruction that produced the report, kept so the report can
	// be opened as a chat later without depending on the schedule still existing.
	Prompt          string `json:"prompt"`
	WorkspaceID     string `json:"workspace_id"`
	Priority        string `json:"priority"`
	SourceAgentSlug string `json:"source_agent_slug"`
	SourceType      string `json:"source_type"`
	// SourceID identifies the run that produced this — a schedule_executions id
	// for scheduled reports.
	SourceID string `json:"source_id"`
	// Link is set only when the report already lives somewhere (a thread the
	// schedule is pinned to). Threadless reports leave it empty and the Inbox
	// offers "Open as chat" instead.
	Link      string    `json:"link"`
	Read      bool      `json:"read"`
	Dismissed bool      `json:"dismissed"`
	CreatedAt time.Time `json:"created_at"`
}

// NotificationInput is the payload for creating a notification. It is a struct
// rather than a positional argument list because nine strings in a row is an
// easy place to silently transpose two fields.
type NotificationInput struct {
	Title           string
	Body            string
	Detail          string
	Prompt          string
	WorkspaceID     string
	Priority        string
	SourceAgentSlug string
	SourceType      string
	SourceID        string
	Link            string
}

type ThreadMember struct {
	ThreadID      string    `json:"thread_id"`
	AgentRoleSlug string    `json:"agent_role_slug"`
	Name          string    `json:"name"`
	Description   string    `json:"description"`
	AvatarPath    string    `json:"avatar_path"`
	JoinedAt      time.Time `json:"joined_at"`
}

type WorkOrder struct {
	ID           string    `json:"id"`
	Type         string    `json:"type"`
	Status       string    `json:"status"`
	Title        string    `json:"title"`
	Description  string    `json:"description"`
	Requirements string    `json:"requirements"`
	TargetDir    string    `json:"target_dir"`
	ToolID       string    `json:"tool_id"`
	ThreadID     string    `json:"thread_id"`
	AgentID      string    `json:"agent_id"`
	Result       string    `json:"result"`
	CreatedBy    string    `json:"created_by"`
	CreatedAt    time.Time `json:"created_at"`
	UpdatedAt    time.Time `json:"updated_at"`
}

type ContextFolder struct {
	ID        string    `json:"id"`
	ParentID  *string   `json:"parent_id,omitempty"`
	Name      string    `json:"name"`
	SortOrder int       `json:"sort_order"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

type ContextFile struct {
	ID         string    `json:"id"`
	FolderID   *string   `json:"folder_id,omitempty"`
	Name       string    `json:"name"`
	Filename   string    `json:"filename"`
	MimeType   string    `json:"mime_type"`
	SizeBytes  int64     `json:"size_bytes"`
	IsAboutYou bool      `json:"is_about_you"`
	CreatedAt  time.Time `json:"created_at"`
	UpdatedAt  time.Time `json:"updated_at"`
}

type Workspace struct {
	ID        string    `json:"id"`
	Name      string    `json:"name"`
	ImageURL  string    `json:"image_url"`
	SortOrder int       `json:"sort_order"`
	IsDefault bool      `json:"is_default"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

type ChatAttachment struct {
	ID           string    `json:"id"`
	MessageID    string    `json:"message_id"`
	Filename     string    `json:"filename"`
	OriginalName string    `json:"original_name"`
	MimeType     string    `json:"mime_type"`
	SizeBytes    int64     `json:"size_bytes"`
	CreatedAt    time.Time `json:"created_at"`
}

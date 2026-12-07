// API types

export interface User {
  id: string;
  username: string;
  avatar_path: string;
  created_at: string;
}

export interface ChatThread {
  id: string;
  title: string;
  /** Present only for a Slack-style focused thread opened from a message. */
  parent_thread_id?: string;
  root_message_id?: string;
  agent: string;
  total_cost_usd: number;
  /** Pinned threads are archived: read-only, with a long-form summary. */
  pinned?: boolean;
  pin_summary?: string;
  /** An agent has read this chat for memory during a dream. */
  dreamed?: boolean;
  dreamed_at?: string;
  created_at: string;
  updated_at: string;
  message_count: number;
}

export interface ThreadPin {
  pinned: boolean;
  pin_summary: string;
  pinned_at?: string;
}

export interface Reaction {
  emoji: string;
  source: string;
  count: number;
}

export interface ChatMessage {
  id: string;
  thread_id: string;
  role: 'user' | 'assistant' | 'system';
  content: string;
  agent_role_slug: string;
  cost_usd: number;
  input_tokens: number;
  output_tokens: number;
  widget_data?: string;
  image_url?: string;
  tool_calls?: ToolCallResult[];
  reactions?: Reaction[];
  /** Number of messages in the focused child thread anchored here. */
  thread_reply_count?: number;
  child_thread_id?: string;
  /** The user interrupted this reply mid-stream — content is partial. */
  stopped?: boolean;
  created_at: string;
}

export interface ThreadMember {
  thread_id: string;
  agent_role_slug: string;
  name: string;
  description: string;
  avatar_path: string;
  joined_at: string;
}

export interface ThreadStats {
  total_cost_usd: number;
  total_input_tokens: number;
  total_output_tokens: number;
  message_count: number;
  context_used_tokens: number;
  context_limit_tokens: number;
  auto_compact_enabled: boolean;
  auto_compact_threshold: number;
}

export interface AgentRole {
  id: string;
  slug: string;
  name: string;
  description: string;
  system_prompt: string;
  model: string;
  /** Blank inherits the app-wide provider; otherwise this agent is pinned. */
  provider: string;
  avatar_path: string;
  avatar_description: string;
  enabled: boolean;
  sort_order: number;
  is_preset: boolean;
  identity_initialized: boolean;
  heartbeat_enabled: boolean;
  /** Heartbeat overrides. 0 = inherit the global heartbeat setting. */
  heartbeat_interval_sec: number;
  heartbeat_max_turns: number;
  heartbeat_timeout_sec: number;
  library_slug: string;
  library_version: string;
  folder: string;
  workspace_id?: string | null;
  created_at: string;
  updated_at: string;
}

export interface MemoryFile {
  name: string;
  size: number;
  updated_at: string;
}

export interface MemoryItem {
  id: string;
  content: string;
  summary: string;
  category: string;
  importance: number;
  source: string;
  tags: string;
  access_count: number;
  archived: boolean;
  created_at: string;
  updated_at: string;
}

export interface ToolCallResult {
  tool_name: string;
  endpoint?: string;
  detail?: string;
  timestamp?: string;
  input?: Record<string, unknown>;
  output?: string;
  status: 'success' | 'error' | 'running';
}

export interface Schedule {
  id: string;
  name: string;
  description: string;
  cron_expr: string;
  agent_role_slug: string;
  prompt_content: string;
  thread_id: string;
  /** Engine this routine is pinned to. '' = whatever engine is active. */
  provider: string;
  enabled: boolean;
  last_run_at: string | null;
  next_run_at: string | null;
  created_at: string;
  updated_at: string;
}

export interface ScheduleExecution {
  id: string;
  schedule_id: string;
  /** 'missed' = the run was due while OpenPaw wasn't running. */
  status: 'success' | 'error' | 'running' | 'missed';
  output: string;
  error: string;
  started_at: string;
  finished_at: string | null;
}

export interface LogStats {
  total_cost_usd: number;
  total_tokens: number;
  total_activity: number;
}

export interface LogEntry {
  id: string;
  user_id: string;
  username: string;
  action: string;
  category: string;
  target: string;
  target_id: string;
  details: string;
  created_at: string;
}

// Streaming types (from Go StreamEvent)
export interface StreamEvent {
  type: 'text_delta' | 'tool_start' | 'tool_delta' | 'tool_end' | 'turn_complete' | 'result' | 'error' | 'init';
  text?: string;
  tool_name?: string;
  tool_id?: string;
  tool_input?: Record<string, unknown>;
  tool_output?: string;
  total_cost_usd?: number;
  usage?: { input_tokens?: number; output_tokens?: number; cache_read_input_tokens?: number; cache_creation_input_tokens?: number };
  result?: string;
  error?: string;
  session_id?: string;
  num_turns?: number;
}

// WebSocket message wrapper
export interface WSMessage {
  type: string;
  payload: {
    agent_id?: string;
    work_order_id?: string;
    thread_id?: string;
    event?: StreamEvent;
    status?: string;
    output?: string;
    [key: string]: unknown;
  };
}

export interface DesignConfig {
  surface_0: string;
  surface_1: string;
  surface_2: string;
  surface_3: string;
  border_0: string;
  border_1: string;
  text_0: string;
  text_1: string;
  text_2: string;
  text_3: string;
  accent: string;
  accent_hover: string;
  accent_muted: string;
  accent_text: string;
  accent_btn_text: string;
  danger: string;
  danger_hover: string;
  font_family: string;
  font_scale: string;
  bg_image: string;
}

// Context types
export interface ContextFolder {
  id: string;
  parent_id?: string;
  name: string;
  sort_order: number;
  created_at: string;
  updated_at: string;
}

export interface ContextFile {
  id: string;
  folder_id?: string;
  name: string;
  filename: string;
  mime_type: string;
  size_bytes: number;
  is_about_you: boolean;
  created_at: string;
  updated_at: string;
}

export interface ContextTreeNode extends ContextFolder {
  children: ContextTreeNode[];
  files: ContextFile[];
}

export interface ContextTree {
  folders: ContextTreeNode[];
  files: ContextFile[];
}

export interface ChatAttachment {
  id: string;
  message_id: string;
  filename: string;
  original_name: string;
  mime_type: string;
  size_bytes: number;
  created_at: string;
}

// Notification types
export interface AppNotification {
  id: string;
  title: string;
  /** Short preview shown in the bell dropdown and inbox list. */
  body: string;
  /** The agent's full report, in markdown — rendered by the Inbox reading pane. */
  detail: string;
  /** The instruction that produced the report, shown as the quoted request. */
  prompt: string;
  workspace_id: string;
  priority: 'low' | 'normal' | 'high';
  source_agent_slug: string;
  source_type: string;
  source_id: string;
  /** Set once the report has a chat thread; empty until "Open as chat" is used. */
  link: string;
  read: boolean;
  dismissed: boolean;
  created_at: string;
}

export interface HeartbeatExecution {
  id: string;
  agent_role_slug: string;
  status: 'running' | 'completed' | 'failed' | 'skipped';
  actions_taken: string;
  output: string;
  error: string;
  cost_usd: number;
  input_tokens: number;
  output_tokens: number;
  started_at: string;
  finished_at: string | null;
}

export interface HeartbeatConfig {
  heartbeat_enabled: string;
  heartbeat_interval_sec: string;
  heartbeat_timezone: string;
  heartbeat_active_start: string;
  heartbeat_active_end: string;
}

/** Dreaming: scheduled memory consolidation. Values are strings because the
    settings table stores everything as text, matching HeartbeatConfig. */
export interface DreamingConfig {
  dreaming_enabled: string;
  dreaming_cron: string;
  dreaming_max_threads: string;
  dreaming_review_limit: string;
  dreaming_reflex_enabled: string;
  /** Read-only, server-computed. Empty when dreaming is disabled. */
  dreaming_next_run: string;
  dreaming_running: string;
}

export interface DreamRun {
  id: string;
  agent_role_slug: string;
  agent_name: string;
  status: string;
  threads_scanned: number;
  facts_found: number;
  memories_added: number;
  memories_updated: number;
  memories_pruned: number;
  summary: string;
  error: string;
  started_at: string;
  finished_at?: string;
}

export interface HeartbeatExecutionPage {
  items: HeartbeatExecution[];
  total: number;
}

export interface SubAgentTask {
  subagent_id: string;
  agent_slug: string;
  agent_name: string;
  task_summary: string;
  status: 'started' | 'completed' | 'failed';
  result_preview?: string;
  cost_usd?: number;
  streaming_text?: string;
  /** The teammate's reply as posted in the thread, once saved. */
  message_id?: string;
}

export interface TodoList {
  id: string;
  name: string;
  description: string;
  color: string;
  sort_order: number;
  total_items: number;
  completed_items: number;
  created_at: string;
  updated_at: string;
}

/** Material attached to a task. `path` is a real on-disk path the agent opens. */
export interface TodoAttachment {
  kind: 'image' | 'file' | 'directory' | 'media';
  path: string;
  name: string;
  /** Write-only: a context-file or media id the server resolves into `path`. */
  ref?: string;
}

export interface TodoItem {
  id: string;
  list_id: string;
  title: string;
  notes: string;
  attachments: TodoAttachment[];
  completed: boolean;
  /** Claimed by someone and underway — "work on the next task" skips these. */
  in_progress: boolean;
  started_at: string | null;
  started_by_agent_slug: string | null;
  sort_order: number;
  due_date: string | null;
  last_actor_agent_slug: string | null;
  last_actor_agent_name: string | null;
  last_actor_avatar: string | null;
  last_actor_note: string;
  created_at: string;
  updated_at: string;
  completed_at: string | null;
}

export interface Workspace {
  id: string;
  name: string;
  image_url?: string;
  sort_order: number;
  is_default: boolean;
  created_at?: string;
  updated_at?: string;
}

export interface WorkspaceFileNode {
  name: string;
  path: string;
  is_dir: boolean;
  size: number;
  children?: WorkspaceFileNode[];
}

/** A single file's contents, for the in-app quick editor. */
export interface WorkspaceFileContent {
  path: string;
  name: string;
  content: string;
  size: number;
  modified_at: string;
}

export interface WorkspaceFilesResponse {
  workspace_id: string;
  files: WorkspaceFileNode[];
}

export interface WorkspaceDirectory {
  id: string;
  path: string;
  label: string;
  missing?: boolean;
  files: WorkspaceFileNode[];
}

export interface WorkspaceSearchResult {
  name: string;
  path: string;
  absolute_path: string;
  dir_id: string;
  source: string;
  is_dir: boolean;
  size: number;
}

/** An image pasted into the chat composer and stored on disk. */
export interface PastedImage {
  id: string;
  name: string;
  /** Absolute path on disk — this is what the agent is given. */
  path: string;
  /** Served URL, valid once the path appears in a saved chat message. */
  url: string;
  mime_type: string;
  size_bytes: number;
}

// --- Studio ---


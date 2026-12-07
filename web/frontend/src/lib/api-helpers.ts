import { api, getCSRFToken, ApiError } from './api';
import type {
  ContextTree,
  ContextFile,
  ContextFolder,
  ChatAttachment,
  PastedImage,
  MemoryFile,
  MemoryItem,
  ThreadMember,
  AppNotification,
  HeartbeatConfig,
  DreamingConfig,
  DreamRun,
  HeartbeatExecutionPage,
  TodoList,
  TodoItem,
  TodoAttachment,
  Workspace,
  WorkspaceFileNode,
  WorkspaceFileContent,
  WorkspaceFilesResponse,
  WorkspaceDirectory,
  WorkspaceSearchResult,
  ThreadPin,
} from './types';

const BASE_URL = '/api/v1';

// Context API helpers
export const contextApi = {
  tree: () => api.get<ContextTree>('/context/tree'),
  listFiles: () => api.get<ContextFile[]>('/context/files'),
  getFile: (id: string) => api.get<{ file: ContextFile; content?: string }>(`/context/files/${id}`),
  updateFile: (id: string, data: { name?: string; content?: string }) => api.put(`/context/files/${id}`, data),
  deleteFile: (id: string) => api.delete(`/context/files/${id}`),
  moveFile: (id: string, folderId: string | null) => api.put(`/context/files/${id}/move`, { folder_id: folderId }),
  createFolder: (name: string, parentId?: string) => api.post<ContextFolder>('/context/folders', { name, parent_id: parentId }),
  updateFolder: (id: string, data: { name?: string; parent_id?: string }) => api.put(`/context/folders/${id}`, data),
  deleteFolder: (id: string) => api.delete(`/context/folders/${id}`),
  getAboutYou: () => api.get<{ content: string }>('/context/about-you'),
  updateAboutYou: (content: string) => api.put<{ status: string }>('/context/about-you', { content }),
  uploadFile: async (file: File, folderId?: string): Promise<ContextFile> => {
    const formData = new FormData();
    formData.append('file', file);
    if (folderId) formData.append('folder_id', folderId);
    const headers: Record<string, string> = {};
    const csrf = getCSRFToken();
    if (csrf) headers['X-CSRF-Token'] = csrf;
    const res = await fetch(`${BASE_URL}/context/files`, {
      method: 'POST',
      headers,
      body: formData,
      credentials: 'same-origin',
    });
    if (!res.ok) {
      const body = await res.text();
      let message = `Upload failed: ${res.status}`;
      try { const json = JSON.parse(body); message = json.error || message; } catch (e) { console.warn('contextApi.uploadFile: failed to parse error response:', e); }
      throw new ApiError(res.status, message);
    }
    return res.json();
  },
  uploadChatAttachment: async (file: File, messageId: string): Promise<ChatAttachment> => {
    const formData = new FormData();
    formData.append('file', file);
    formData.append('message_id', messageId);
    const headers: Record<string, string> = {};
    const csrf = getCSRFToken();
    if (csrf) headers['X-CSRF-Token'] = csrf;
    const res = await fetch(`${BASE_URL}/chat/attachments`, {
      method: 'POST',
      headers,
      body: formData,
      credentials: 'same-origin',
    });
    if (!res.ok) {
      const body = await res.text();
      let message = `Upload failed: ${res.status}`;
      try { const json = JSON.parse(body); message = json.error || message; } catch (e) { console.warn('contextApi.uploadChatAttachment: failed to parse error response:', e); }
      throw new ApiError(res.status, message);
    }
    return res.json();
  },
  /**
   * Stores an image pasted into the composer and returns its path on disk.
   * The path is what agents get: Claude Code and Codex read files from disk,
   * so a path works for every provider where a vision payload would not.
   */
  uploadPastedImage: async (file: File): Promise<PastedImage> => {
    const formData = new FormData();
    formData.append('file', file);
    const headers: Record<string, string> = {};
    const csrf = getCSRFToken();
    if (csrf) headers['X-CSRF-Token'] = csrf;
    const res = await fetch(`${BASE_URL}/chat/pasted-images`, {
      method: 'POST',
      headers,
      body: formData,
      credentials: 'same-origin',
    });
    if (!res.ok) {
      const body = await res.text();
      let message = `Upload failed: ${res.status}`;
      try { const json = JSON.parse(body); message = json.error || message; } catch { /* keep the status message */ }
      throw new ApiError(res.status, message);
    }
    return res.json();
  },
  rawFileUrl: (id: string) => `${BASE_URL}/context/files/${id}/raw`,
  attachmentUrl: (id: string) => `${BASE_URL}/chat/attachments/${id}`,
};

// Agent identity file helpers
export const agentFiles = {
  getAll: (slug: string) => api.get<Record<string, string>>(`/agent-roles/${slug}/files`),
  get: (slug: string, filename: string) => api.get<{ filename: string; content: string }>(`/agent-roles/${slug}/files/${filename}`),
  update: (slug: string, filename: string, content: string) => api.put<{ filename: string; status: string }>(`/agent-roles/${slug}/files/${filename}`, { content }),
  init: (slug: string) => api.post<{ status: string }>(`/agent-roles/${slug}/files/init`),
  listMemory: (slug: string) => api.get<MemoryFile[]>(`/agent-roles/${slug}/memory`),
};

// Agent SQLite memory helpers
export const agentMemories = {
  list: (slug: string, category?: string) => {
    const params = category ? `?category=${encodeURIComponent(category)}` : '';
    return api.get<MemoryItem[]>(`/agent-roles/${slug}/memories${params}`);
  },
  stats: (slug: string) => api.get<{ total_active: number; total_archived: number; categories: Record<string, number> }>(`/agent-roles/${slug}/memories/stats`),
  delete: (slug: string, memoryId: string) => api.delete(`/agent-roles/${slug}/memories/${memoryId}`),
};

// Thread members helpers
export const threadMembers = {
  list: (threadId: string) => api.get<ThreadMember[]>(`/chat/threads/${threadId}/members`),
  remove: (threadId: string, slug: string) => api.delete(`/chat/threads/${threadId}/members/${slug}`),
};

// Notification API helpers
export const notificationsApi = {
  list: (opts?: { unread?: boolean; archived?: boolean; sourceType?: string; limit?: number }) => {
    const q = new URLSearchParams();
    if (opts?.unread) q.set('unread', 'true');
    if (opts?.archived) q.set('archived', 'true');
    if (opts?.sourceType) q.set('source_type', opts.sourceType);
    if (opts?.limit) q.set('limit', String(opts.limit));
    const qs = q.toString();
    return api.get<AppNotification[]>(`/notifications${qs ? `?${qs}` : ''}`);
  },
  unreadCount: () => api.get<{ count: number }>('/notifications/count'),
  markRead: (id: string) => api.put(`/notifications/${id}/read`),
  markUnread: (id: string) => api.put(`/notifications/${id}/unread`),
  markAllRead: () => api.put('/notifications/read-all'),
  /** Archives (hides from the inbox) rather than deleting the record. */
  dismiss: (id: string) => api.delete(`/notifications/${id}`),
  dismissAll: () => api.delete('/notifications'),
  restore: (id: string) => api.put(`/notifications/${id}/restore`),
  /** Creates a chat thread from the report so the conversation can continue. */
  openAsChat: (id: string) => api.post<{ thread_id: string }>(`/notifications/${id}/open-chat`, {}),
};

// Todo Lists API helpers
export const todoApi = {
  list: () => api.get<TodoList[]>('/todo-lists'),
  summary: () => api.get<{ id: string; name: string; color: string; total_items: number; completed_items: number }[]>('/todo-lists/summary'),
  get: (id: string) => api.get<{ list: TodoList; items: TodoItem[] }>(`/todo-lists/${id}`),
  create: (data: { name: string; description?: string; color?: string }) =>
    api.post<TodoList>('/todo-lists', data),
  update: (id: string, data: { name?: string; description?: string; color?: string; sort_order?: number }) =>
    api.put<TodoList>(`/todo-lists/${id}`, data),
  delete: (id: string) => api.delete(`/todo-lists/${id}`),
  listItems: (id: string, completed?: boolean) => {
    const params = completed !== undefined ? `?completed=${completed}` : '';
    return api.get<TodoItem[]>(`/todo-lists/${id}/items${params}`);
  },
  createItem: (listId: string, data: { title: string; notes?: string; due_date?: string; attachments?: TodoAttachment[] }) =>
    api.post<TodoItem>(`/todo-lists/${listId}/items`, data),
  updateItem: (listId: string, itemId: string, data: { title?: string; notes?: string; due_date?: string; attachments?: TodoAttachment[] }) =>
    api.put<TodoItem>(`/todo-lists/${listId}/items/${itemId}`, data),
  toggleItem: (listId: string, itemId: string, body?: { agent_slug?: string; agent_note?: string }) =>
    api.put<TodoItem>(`/todo-lists/${listId}/items/${itemId}/toggle`, body || {}),
  toggleItemProgress: (listId: string, itemId: string, body?: { agent_slug?: string; agent_note?: string }) =>
    api.put<TodoItem>(`/todo-lists/${listId}/items/${itemId}/progress`, body || {}),
  deleteItem: (listId: string, itemId: string) =>
    api.delete(`/todo-lists/${listId}/items/${itemId}`),
  reorderItems: (listId: string, items: { id: string; sort_order: number }[]) =>
    api.put<{ status: string }>(`/todo-lists/${listId}/items/reorder`, { items }),
};

// Heartbeat API helpers
export const heartbeatApi = {
  getConfig: () => api.get<HeartbeatConfig>('/heartbeat/config'),
  updateConfig: (cfg: Partial<HeartbeatConfig>) => api.put<HeartbeatConfig>('/heartbeat/config', cfg),
  listExecutions: (params?: { limit?: number; offset?: number; q?: string; status?: string; agent?: string }) => {
    const p = new URLSearchParams();
    if (params?.limit) p.set('limit', String(params.limit));
    if (params?.offset) p.set('offset', String(params.offset));
    if (params?.q) p.set('q', params.q);
    if (params?.status) p.set('status', params.status);
    if (params?.agent) p.set('agent', params.agent);
    const qs = p.toString();
    return api.get<HeartbeatExecutionPage>(`/heartbeat/history${qs ? '?' + qs : ''}`);
  },
  runNow: () => api.post<{ status: string }>('/heartbeat/run-now'),
};

// Dreaming API helpers — scheduled memory consolidation. Config values are
// strings on the wire (the settings table is text-only), so callers send
// 'true'/'false' rather than booleans.
export const dreamingApi = {
  getConfig: () => api.get<DreamingConfig>('/dreaming/config'),
  updateConfig: (cfg: Partial<DreamingConfig>) => api.put<DreamingConfig>('/dreaming/config', cfg),
  listRuns: (params?: { limit?: number; agent?: string }) => {
    const p = new URLSearchParams();
    if (params?.limit) p.set('limit', String(params.limit));
    if (params?.agent) p.set('agent', params.agent);
    const qs = p.toString();
    return api.get<DreamRun[]>(`/dreaming/runs${qs ? '?' + qs : ''}`);
  },
  runNow: () => api.post<{ status: string }>('/dreaming/run-now'),
};

// Workspaces API helpers — the active workspace scopes chats/dashboards/context
// server-side, so the client just switches the active one and refetches.
export const workspaces = {
  list: () => api.get<Workspace[]>('/workspaces'),
  create: (name: string) => api.post<Workspace>('/workspaces', { name }),
  rename: (id: string, name: string) => api.put<Workspace>(`/workspaces/${id}`, { name }),
  setImage: (id: string, image_url: string) => api.put<Workspace>(`/workspaces/${id}`, { image_url }),
  remove: (id: string) => api.delete(`/workspaces/${id}`),
  getActive: () => api.get<Workspace>('/workspaces/active'),
  setActive: (id: string) => api.put<Workspace>('/workspaces/active', { workspace_id: id }),
  listFiles: (id: string) => api.get<WorkspaceFilesResponse>(`/workspaces/${id}/files`),
  browse: (id: string, dir: string, path: string) =>
    api.get<{ path: string; files: WorkspaceFileNode[] }>(
      `/workspaces/${id}/browse?dir=${encodeURIComponent(dir)}&path=${encodeURIComponent(path)}`,
    ),
  search: (id: string, query: string, limit = 100) =>
    api.get<WorkspaceSearchResult[]>(
      `/workspaces/${id}/search?q=${encodeURIComponent(query)}&limit=${limit}`,
    ),
  readFile: (id: string, dir: string, path: string) =>
    api.get<WorkspaceFileContent>(
      `/workspaces/${id}/file?dir=${encodeURIComponent(dir)}&path=${encodeURIComponent(path)}`,
    ),
  writeFile: (id: string, dir: string, path: string, content: string) =>
    api.put<{ status: string; size: number; modified_at: string }>(
      `/workspaces/${id}/file`,
      { dir, path, content },
    ),
  reveal: (id: string) => api.post<{ path: string }>(`/workspaces/${id}/reveal`, {}),
  listDirectories: (id: string) => api.get<WorkspaceDirectory[]>(`/workspaces/${id}/directories`),
  addDirectory: (id: string, path: string) =>
    api.post<WorkspaceDirectory>(`/workspaces/${id}/directories`, { path }),
  removeDirectory: (id: string, dirId: string) =>
    api.delete(`/workspaces/${id}/directories/${dirId}`),
  uploadImage: async (file: File): Promise<{ image_url: string }> => {
    const formData = new FormData();
    formData.append('image', file);
    const headers: Record<string, string> = {};
    const csrf = getCSRFToken();
    if (csrf) headers['X-CSRF-Token'] = csrf;
    const res = await fetch(`${BASE_URL}/workspaces/upload-image`, {
      method: 'POST',
      headers,
      body: formData,
      credentials: 'same-origin',
    });
    if (!res.ok) {
      const body = await res.text();
      let message = `Upload failed: ${res.status}`;
      try { const json = JSON.parse(body); message = json.error || message; } catch (e) { void e; }
      throw new ApiError(res.status, message);
    }
    return res.json();
  },
};

// Pinned (archived) chat helpers
export const threadPins = {
  get: (threadId: string) => api.get<ThreadPin>(`/chat/threads/${threadId}/pin`),
  pin: (threadId: string) => api.post<{ status: string; pin_summary: string }>(`/chat/threads/${threadId}/pin`),
  unpin: (threadId: string) => api.post<{ status: string }>(`/chat/threads/${threadId}/unpin`),
};


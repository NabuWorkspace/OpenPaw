const BASE_URL = '/api/v1';

export class ApiError extends Error {
  status: number;
  constructor(status: number, message: string) {
    super(message);
    this.name = 'ApiError';
    this.status = status;
  }
}

export function getCSRFToken(): string | null {
  const match = document.cookie.match(/(?:^|;\s*)openpaw_csrf=([^;]*)/);
  return match ? decodeURIComponent(match[1]) : null;
}

interface RequestExtras {
  /** Skip the global 401 -> /login redirect. For optional, non-blocking reads
      that must never bounce a visitor off a public page (e.g. the docs). */
  noAuthRedirect?: boolean;
}

async function request<T>(path: string, options: RequestInit = {}, extras: RequestExtras = {}): Promise<T> {
  const headers: Record<string, string> = {
    'Content-Type': 'application/json',
    ...(options.headers as Record<string, string> || {}),
  };

  // Add CSRF token for state-changing requests
  const method = (options.method || 'GET').toUpperCase();
  if (method !== 'GET' && method !== 'HEAD') {
    const csrf = getCSRFToken();
    if (csrf) {
      headers['X-CSRF-Token'] = csrf;
    }
  }

  const res = await fetch(`${BASE_URL}${path}`, {
    ...options,
    headers,
    credentials: 'same-origin',
  });

  if (res.status === 401) {
    const currentPath = window.location.pathname;
    if (!extras.noAuthRedirect && currentPath !== '/login' && currentPath !== '/setup') {
      window.location.href = '/login';
    }
    throw new ApiError(401, 'Unauthorized');
  }

  if (res.status === 409 && res.headers.get('X-Setup-Required') === 'true') {
    window.location.href = '/setup';
    throw new ApiError(409, 'Setup required');
  }

  if (!res.ok) {
    const body = await res.text();
    let message = `Request failed: ${res.status}`;
    try {
      const json = JSON.parse(body);
      message = json.error || json.message || message;
    } catch (e) {
      console.warn('request: failed to parse error response JSON:', e);
      if (body) message = body;
    }
    throw new ApiError(res.status, message);
  }

  if (res.status === 204) return undefined as T;

  return res.json();
}

// Components that mount together often ask for the same thing at once
// (notifications, workspaces, provider...). Share one in-flight GET per path
// so a page load doesn't queue duplicates behind the browser's connection
// limit. Each caller gets its own copy, so in-place sorts can't leak across.
const inflight = new Map<string, Promise<unknown>>();

function sharedGet<T>(path: string): Promise<T> {
  let p = inflight.get(path);
  if (!p) {
    p = request<unknown>(path).finally(() => inflight.delete(path));
    inflight.set(path, p);
  }
  return p.then(data => (data === undefined ? data : structuredClone(data)) as T);
}

export const api = {
  get: <T>(path: string) => sharedGet<T>(path),
  /** A GET that never joins an in-flight request: use when the data just changed
      (e.g. a reload triggered by a "message saved" event). */
  getFresh: <T>(path: string) => request<T>(path),
  getQuiet: <T>(path: string) => request<T>(path, {}, { noAuthRedirect: true }),
  post: <T>(path: string, body?: unknown) =>
    request<T>(path, { method: 'POST', body: body ? JSON.stringify(body) : undefined }),
  put: <T>(path: string, body?: unknown) =>
    request<T>(path, { method: 'PUT', body: body ? JSON.stringify(body) : undefined }),
  patch: <T>(path: string, body?: unknown) =>
    request<T>(path, { method: 'PATCH', body: body ? JSON.stringify(body) : undefined }),
  delete: <T>(path: string) => request<T>(path, { method: 'DELETE' }),
};

// Re-export types and helpers for backwards compatibility
export * from './types';
export { contextApi, agentFiles, agentMemories, threadMembers, notificationsApi, heartbeatApi, dreamingApi } from './api-helpers';

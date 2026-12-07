import { useState, useEffect, useCallback, useRef } from 'react';
import {
  FileText,
  RefreshCw,
  Clock,
  DollarSign,
  Zap,
  Activity,
} from 'lucide-react';
import { Toggle } from '../components/Toggle';
import { Header } from '../components/Header';
import { Button } from '../components/Button';
import { Card } from '../components/Card';
import { EmptyState } from '../components/EmptyState';
import { DataTable } from '../components/DataTable';
import { Pagination } from '../components/Pagination';
import { Select } from '../components/Input';
import { api, type LogEntry, type LogStats, type WSMessage } from '../lib/api';
import { SearchBar } from '../components/SearchBar';
import { useWebSocket } from '../lib/useWebSocket';

const CATEGORIES = [
  { value: '', label: 'All Categories' },
  { value: 'auth', label: 'Auth' },
  { value: 'chat', label: 'Chat' },
  { value: 'agent', label: 'Agent' },
  { value: 'tool_call', label: 'Tool Calls' },
  { value: 'schedule', label: 'Schedules' },
  { value: 'heartbeat', label: 'Heartbeat' },
  { value: 'dreaming', label: 'Dreaming' },
  { value: 'todo', label: 'Tasks' },
  { value: 'context', label: 'Context' },
  { value: 'workspace', label: 'Workspaces' },
  { value: 'settings', label: 'Settings' },
  { value: 'system', label: 'System' },
];

const ACTION_TYPES = [
  { value: '', label: 'All Actions' },
  { value: 'login', label: 'Login' },
  { value: 'logout', label: 'Logout' },
  { value: 'login_failed', label: 'Login failed' },
  { value: 'password_changed', label: 'Password changed' },
  { value: 'profile_updated', label: 'Profile updated' },
  { value: 'account_deleted', label: 'Account deleted' },
  { value: 'setup_init', label: 'Setup init' },
  { value: 'user_message_sent', label: 'User message sent' },
  { value: 'chat_thread_created', label: 'Chat thread created' },
  { value: 'chat_thread_deleted', label: 'Chat thread deleted' },
  { value: 'chat_thread_compacted', label: 'Chat thread compacted' },
  { value: 'chat_thread_stopped', label: 'Chat thread stopped' },
  { value: 'chat_thread_pinned', label: 'Chat thread pinned' },
  { value: 'chat_thread_unpinned', label: 'Chat thread unpinned' },
  { value: 'chat_message_thread_created', label: 'Chat message thread created' },
  { value: 'agent_message_thread_created', label: 'Agent message thread created' },
  { value: 'thread_member_joined', label: 'Thread member joined' },
  { value: 'thread_member_removed', label: 'Thread member removed' },
  { value: 'agent_response', label: 'Agent response' },
  { value: 'agent_tool_call', label: 'Agent tool call' },
  { value: 'agent_stopped', label: 'Agent stopped' },
  { value: 'agent_identity_file_written', label: 'Agent identity file written' },
  { value: 'agent_self_settings_updated', label: 'Agent self settings updated' },
  { value: 'inbox_post_created', label: 'Inbox post created' },
  { value: 'build_dispatch', label: 'Build dispatch' },
  { value: 'schedule_created', label: 'Schedule created' },
  { value: 'schedule_updated', label: 'Schedule updated' },
  { value: 'schedule_deleted', label: 'Schedule deleted' },
  { value: 'schedule_run_now', label: 'Schedule run now' },
  { value: 'heartbeat_executed', label: 'Heartbeat executed' },
  { value: 'heartbeat_run_now', label: 'Heartbeat run now' },
  { value: 'heartbeat_config_updated', label: 'Heartbeat config updated' },
  { value: 'dreaming_run_now', label: 'Dreaming run now' },
  { value: 'dreaming_config_updated', label: 'Dreaming config updated' },
  { value: 'todo_list_created', label: 'Todo list created' },
  { value: 'todo_list_updated', label: 'Todo list updated' },
  { value: 'todo_list_deleted', label: 'Todo list deleted' },
  { value: 'todo_item_created', label: 'Todo item created' },
  { value: 'todo_item_updated', label: 'Todo item updated' },
  { value: 'todo_item_completed', label: 'Todo item completed' },
  { value: 'todo_item_started', label: 'Todo item started' },
  { value: 'todo_item_uncompleted', label: 'Todo item uncompleted' },
  { value: 'todo_item_deleted', label: 'Todo item deleted' },
  { value: 'todo_item_enhanced', label: 'Todo item enhanced' },
  { value: 'context_folder_created', label: 'Context folder created' },
  { value: 'context_folder_deleted', label: 'Context folder deleted' },
  { value: 'context_file_uploaded', label: 'Context file uploaded' },
  { value: 'context_file_deleted', label: 'Context file deleted' },
  { value: 'context_document_created', label: 'Context document created' },
  { value: 'context_document_updated', label: 'Context document updated' },
  { value: 'context_document_deleted', label: 'Context document deleted' },
  { value: 'about_you_updated', label: 'About you updated' },
  { value: 'workspace_created', label: 'Workspace created' },
  { value: 'workspace_updated', label: 'Workspace updated' },
  { value: 'workspace_deleted', label: 'Workspace deleted' },
  { value: 'workspace_activated', label: 'Workspace activated' },
  { value: 'settings_updated', label: 'Settings updated' },
  { value: 'general_settings_updated', label: 'General settings updated' },
  { value: 'design_config_updated', label: 'Design config updated' },
  { value: 'model_settings_updated', label: 'Model settings updated' },
  { value: 'llm_provider_updated', label: 'Llm provider updated' },
  { value: 'data_deleted', label: 'Data deleted' },
];

const categoryColorMap: Record<string, string> = {
  auth: 'text-violet-400 bg-violet-500/10',
  chat: 'text-blue-400 bg-blue-500/10',
  agent: 'text-emerald-400 bg-emerald-500/10',
  tool_call: 'text-amber-400 bg-amber-500/10',
  schedule: 'text-cyan-400 bg-cyan-500/10',
  heartbeat: 'text-pink-400 bg-pink-500/10',
  dreaming: 'text-indigo-400 bg-indigo-500/10',
  todo: 'text-orange-400 bg-orange-500/10',
  context: 'text-teal-400 bg-teal-500/10',
  workspace: 'text-sky-400 bg-sky-500/10',
  settings: 'text-rose-300 bg-rose-400/10',
  system: 'text-gray-400 bg-gray-500/10',
};

// Actions take their category's colour, with deletions and failures in red.
function actionColor(entry: LogEntry): string {
  if (/_(deleted|failed)$/.test(entry.action)) return 'text-red-400 bg-red-500/10';
  return categoryColorMap[entry.category] || 'text-gray-400 bg-gray-500/10';
}

const PAGE_SIZE = 50;

function formatCost(value: number): string {
  if (value === 0) return '$0.00';
  if (value < 0.01) return `$${value.toFixed(4)}`;
  return `$${value.toFixed(2)}`;
}

function formatNumber(value: number): string {
  return value.toLocaleString();
}

export function Logs() {
  const [logs, setLogs] = useState<LogEntry[]>([]);
  const [total, setTotal] = useState(0);
  const [page, setPage] = useState(0);
  const [loading, setLoading] = useState(true);
  const [search, setSearch] = useState('');
  const [categoryFilter, setCategoryFilter] = useState('');
  const [actionFilter, setActionFilter] = useState('');
  const [autoRefresh, setAutoRefresh] = useState(false);
  const [stats, setStats] = useState<LogStats | null>(null);

  const totalPages = Math.max(1, Math.ceil(total / PAGE_SIZE));

  const loadStats = useCallback(async () => {
    try {
      const data = await api.get<LogStats>('/logs/stats');
      setStats(data);
    } catch (e) { console.warn('loadLogStats failed:', e); }
  }, []);

  const loadLogs = useCallback(async () => {
    try {
      const params = new URLSearchParams();
      if (categoryFilter) params.set('category', categoryFilter);
      if (actionFilter) params.set('action', actionFilter);
      params.set('limit', String(PAGE_SIZE));
      params.set('offset', String(page * PAGE_SIZE));
      const data = await api.get<{ logs: LogEntry[]; total: number }>(`/logs?${params.toString()}`);
      setLogs(data.logs || []);
      setTotal(data.total || 0);
    } catch (e) {
      console.warn('loadLogs failed:', e);
      setLogs([]);
      setTotal(0);
    } finally {
      setLoading(false);
    }
  }, [categoryFilter, actionFilter, page]);

  useEffect(() => {
    setPage(0);
  }, [categoryFilter, actionFilter, search]);

  useEffect(() => {
    loadLogs();
    loadStats();
  }, [loadLogs, loadStats]);

  const wsDebounceRef = useRef<number | null>(null);

  const handleWsMessage = useCallback((msg: WSMessage) => {
    if (!autoRefresh) return;
    if (msg.type === 'audit_log_created') {
      if (wsDebounceRef.current) clearTimeout(wsDebounceRef.current);
      wsDebounceRef.current = window.setTimeout(() => {
        loadLogs();
        loadStats();
      }, 1_000);
    }
  }, [autoRefresh, loadLogs, loadStats]);

  const { connected: wsConnected } = useWebSocket({ onMessage: handleWsMessage, enabled: autoRefresh });

  // Fallback: poll every 10s when auto-refresh is on but WS is disconnected
  useEffect(() => {
    if (!autoRefresh || wsConnected) return;
    const interval = setInterval(loadLogs, 10_000);
    return () => clearInterval(interval);
  }, [autoRefresh, wsConnected, loadLogs]);

  // Clean up debounce timer
  useEffect(() => {
    return () => { if (wsDebounceRef.current) clearTimeout(wsDebounceRef.current); };
  }, []);

  const filtered = logs.filter(l => {
    if (search) {
      const q = search.toLowerCase();
      if (!l.username.toLowerCase().includes(q) && !l.target.toLowerCase().includes(q) && !l.details.toLowerCase().includes(q)) {
        return false;
      }
    }
    return true;
  });

  return (
    <div className="flex flex-col h-full">
      <Header
        title="Activity Log"
        actions={
          <div className="flex items-center gap-2">
            <span className="text-xs font-medium text-text-2">Auto-refresh</span>
            <Toggle enabled={autoRefresh} onChange={setAutoRefresh} label="Auto-refresh logs" />
          </div>
        }
      />

      <div className="flex-1 overflow-y-auto p-4 md:p-6">
        {stats && (
          <div className="flex gap-3 mb-4 md:mb-6 overflow-x-auto md:grid md:grid-cols-3">
            <Card className="shrink-0 min-w-[140px] flex-1">
              <div className="flex items-center gap-3">
                <div className="p-2 rounded-lg bg-emerald-500/10 shrink-0">
                  <DollarSign className="w-4 h-4 text-emerald-400" />
                </div>
                <div className="min-w-0">
                  <p className="text-xs text-text-3 whitespace-nowrap">Est. Cost</p>
                  <p className="text-lg font-semibold text-text-0 truncate">{formatCost(stats.total_cost_usd)}</p>
                </div>
              </div>
            </Card>
            <Card className="shrink-0 min-w-[140px] flex-1">
              <div className="flex items-center gap-3">
                <div className="p-2 rounded-lg bg-amber-500/10 shrink-0">
                  <Zap className="w-4 h-4 text-amber-400" />
                </div>
                <div className="min-w-0">
                  <p className="text-xs text-text-3 whitespace-nowrap">Tokens</p>
                  <p className="text-lg font-semibold text-text-0 truncate">{formatNumber(stats.total_tokens)}</p>
                </div>
              </div>
            </Card>
            <Card className="shrink-0 min-w-[140px] flex-1">
              <div className="flex items-center gap-3">
                <div className="p-2 rounded-lg bg-blue-500/10 shrink-0">
                  <Activity className="w-4 h-4 text-blue-400" />
                </div>
                <div className="min-w-0">
                  <p className="text-xs text-text-3 whitespace-nowrap">Activity</p>
                  <p className="text-lg font-semibold text-text-0 truncate">{formatNumber(stats.total_activity)}</p>
                </div>
              </div>
            </Card>
          </div>
        )}

        <div className="flex flex-col sm:flex-row items-stretch sm:items-center gap-2 sm:gap-3 mb-4 md:mb-6">
          <SearchBar value={search} onChange={setSearch} placeholder="Search logs..." className="flex-1 sm:max-w-sm" />
          <div className="flex gap-2">
            <div className="flex-1 sm:flex-none">
              <Select
                value={categoryFilter}
                onChange={e => setCategoryFilter(e.target.value)}
                options={CATEGORIES}
              />
            </div>
            <div className="flex-1 sm:flex-none">
              <Select
                value={actionFilter}
                onChange={e => setActionFilter(e.target.value)}
                options={ACTION_TYPES}
              />
            </div>
            <Button variant="secondary" size="sm" onClick={loadLogs} icon={<RefreshCw className="w-4 h-4" />}>
              <span className="hidden sm:inline">Refresh</span>
            </Button>
          </div>
        </div>

        <Pagination page={page} totalPages={totalPages} total={total} onPageChange={setPage} />

        <Card padding={false}>
          {loading ? (
            <div className="flex items-center justify-center py-16">
              <div className="w-8 h-8 border-2 border-accent-primary border-t-transparent rounded-full animate-spin" />
            </div>
          ) : (
            <DataTable
              columns={[
                {
                  key: 'category',
                  header: 'Category',
                  hideOnMobile: true,
                  render: (l: LogEntry) => {
                    const color = categoryColorMap[l.category] || 'text-gray-400 bg-gray-500/10';
                    return (
                      <span className={`inline-flex px-2 py-0.5 rounded-full text-xs font-medium ${color}`}>
                        {l.category}
                      </span>
                    );
                  },
                },
                {
                  key: 'action',
                  header: 'Action',
                  render: (l: LogEntry) => {
                    const color = actionColor(l);
                    return (
                      <div>
                        <span className={`inline-flex px-2 py-0.5 rounded-full text-xs font-medium ${color}`}>
                          {l.action}
                        </span>
                        <p className="text-xs text-text-3 mt-1 md:hidden">{l.username} &middot; {new Date(l.created_at).toLocaleString([], { month: 'short', day: 'numeric', hour: '2-digit', minute: '2-digit' })}</p>
                      </div>
                    );
                  },
                },
                {
                  key: 'username',
                  header: 'User',
                  hideOnMobile: true,
                  render: (l: LogEntry) => (
                    <span className="text-sm font-medium text-text-1">{l.username}</span>
                  ),
                },
                {
                  key: 'target',
                  header: 'Target',
                  render: (l: LogEntry) => (
                    <span className="text-sm text-text-1 truncate max-w-[120px] md:max-w-xs block">{l.target}</span>
                  ),
                },
                {
                  key: 'created_at',
                  header: 'Timestamp',
                  hideOnMobile: true,
                  render: (l: LogEntry) => (
                    <span className="text-sm text-text-1 flex items-center gap-1.5 whitespace-nowrap">
                      <Clock className="w-3.5 h-3.5 text-text-3" />
                      {new Date(l.created_at).toLocaleString()}
                    </span>
                  ),
                },
                {
                  key: 'details',
                  header: 'Details',
                  hideOnMobile: true,
                  render: (l: LogEntry) => (
                    <span className="text-sm text-text-2 truncate max-w-xs block">{l.details}</span>
                  ),
                },
              ]}
              data={filtered}
              keyExtractor={l => l.id}
              emptyState={
                <EmptyState
                  icon={<FileText className="w-8 h-8" />}
                  title="No activity yet"
                  description="Activity will appear here as you interact with OpenPaw."
                />
              }
            />
          )}
        </Card>
      </div>
    </div>
  );
}

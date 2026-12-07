import type { AgentRole, StreamEvent } from './api';

/**
 * Legacy slugs from the old gateway era ('builder', 'gateway', 'pounce') and
 * unattributed system replies. They all resolve to one identity: the legacy
 * 'builder' row when an older database still has it, otherwise no role.
 */
const GATEWAY_SLUGS = ['', 'builder', 'gateway', 'pounce'];

/**
 * Resolves a message's agent slug to the role whose name and avatar it should
 * wear. Legacy aliases collapse onto one identity.
 */
export function resolveMessageRole(roles: AgentRole[], slug?: string | null): AgentRole | null {
  const s = slug ?? '';
  if (!GATEWAY_SLUGS.includes(s)) return roles.find(r => r.slug === s) ?? null;
  return roles.find(r => r.slug === 'builder') ?? null;
}

export function timeAgo(dateStr: string): string {
  const now = Date.now();
  const then = new Date(dateStr).getTime();
  const seconds = Math.floor((now - then) / 1000);
  if (seconds < 60) return 'just now';
  const minutes = Math.floor(seconds / 60);
  if (minutes < 60) return `${minutes}m ago`;
  const hours = Math.floor(minutes / 60);
  if (hours < 24) return `${hours}h ago`;
  const days = Math.floor(hours / 24);
  if (days < 7) return `${days}d ago`;
  if (days < 30) return `${Math.floor(days / 7)}w ago`;
  return new Date(dateStr).toLocaleDateString();
}

export function cleanToolColons(text: string, hasTools: boolean): string {
  if (!hasTools || !text) return text;
  return text.replace(/:(\s*\n\n)/g, '.$1').replace(/:\s*$/, '.');
}

export function getToolDetail(toolName: string, input: Record<string, unknown>): string {
  // MCP tools arrive prefixed ("mcp__openpaw__delegate_task").
  switch (toolName.split('__').pop()) {
    case 'Read':
    case 'Write':
    case 'Edit':
      return (input.file_path as string) || '';
    case 'Bash':
      return ((input.command as string) || '').slice(0, 80);
    case 'Grep':
    case 'Glob':
      return (input.pattern as string) || '';
    case 'WebFetch':
      return (input.url as string) || '';
    case 'WebSearch':
      return (input.query as string) || '';
    case 'delegate_task': {
      const tasks = (input.tasks as { agent_slug?: string }[]) || [];
      return tasks.map(t => t.agent_slug).filter(Boolean).join(', ');
    }
    default:
      return '';
  }
}

const FRIENDLY_TOOL_NAMES: Record<string, string> = {
  delegate_task: 'Bringing in the team',
  build_dispatch: 'Sent to Build',
  build_sessions: 'Checked Build',
  notify_phone: 'Pinged your phone',
};

export function toolDisplayName(toolName: string, endpoint?: string): string {
  let name = toolName;
  if (toolName === 'call_tool' && endpoint) {
    name = endpoint.split('/').filter(Boolean).pop() || endpoint;
  }
  // Strip MCP-style prefixes, e.g. "mcp__openpaw__react_to_message" -> "react_to_message"
  const parts = name.split('__').filter(Boolean);
  if (parts.length) name = parts[parts.length - 1];
  if (FRIENDLY_TOOL_NAMES[name]) return FRIENDLY_TOOL_NAMES[name];
  // Humanize: separators to spaces, sentence case
  name = name.replace(/[_-]+/g, ' ').trim();
  if (!name) return toolName;
  return name.charAt(0).toUpperCase() + name.slice(1);
}

export function toolGroupKey(t: { name: string; endpoint?: string } | { tool_name: string; endpoint?: string }): string {
  const name = 'tool_name' in t ? t.tool_name : t.name;
  if (name === 'call_tool' && t.endpoint) return `call_tool:${t.endpoint}`;
  return name;
}

export interface StreamingTool {
  name: string;
  id: string;
  done: boolean;
  detail?: string;
  endpoint?: string;
}

export interface CostInfo {
  total_cost_usd: number;
  usage?: StreamEvent['usage'];
  num_turns?: number;
}

interface ToolGroup<T> {
  name: string;
  items: T[];
}

export function groupBy<T>(items: T[], keyFn: (item: T) => string): ToolGroup<T>[] {
  const map = new Map<string, T[]>();
  for (const item of items) {
    const key = keyFn(item);
    const arr = map.get(key);
    if (arr) arr.push(item);
    else map.set(key, [item]);
  }
  return Array.from(map, ([name, items]) => ({ name, items }));
}

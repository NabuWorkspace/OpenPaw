import { useEffect, useState } from 'react';
import { api } from './api';

// Engines are local CLIs only. Order here is the order shown everywhere.
export const ENGINES = ['claude-code', 'codex', 'agy'] as const;

const LABELS: Record<string, string> = {
  'claude-code': 'Claude Code',
  codex: 'Codex',
  agy: 'Antigravity',
  hermes: 'Hermes',
};

/** Engines an agent can pin: the CLIs, plus Hermes once it is connected. */
export function agentEngines(info: EngineInfo | null, current = ''): string[] {
  const list: string[] = [...ENGINES];
  if (current === 'hermes' || engineReady(info?.providers?.hermes)) list.push('hermes');
  return list;
}

export function engineLabel(name: string): string {
  return LABELS[name] ?? name;
}

// Context window for CLI engines.
export const CLI_CONTEXT_LIMIT = 1_000_000;

export interface EngineStatus {
  available?: boolean;
  configured?: boolean;
}

export interface EngineInfo {
  active: string;
  providers: Record<string, EngineStatus>;
}

export function engineReady(s: EngineStatus | undefined): boolean {
  return Boolean(s?.available ?? s?.configured);
}

export function fetchEngineInfo(): Promise<EngineInfo> {
  return api.get<EngineInfo>('/settings/llm-provider');
}

/** Label of the app's default engine, or "" until loaded. */
export function useActiveEngineLabel(): string {
  const [label, setLabel] = useState('');
  useEffect(() => {
    fetchEngineInfo().then(d => setLabel(engineLabel(d.active))).catch(() => {});
  }, []);
  return label;
}

export interface EngineModel {
  id: string;
  name: string;
}

/** Known models for one engine ("" = the app default engine). Suggestions only. */
export function useEngineModels(provider: string): EngineModel[] {
  const [models, setModels] = useState<EngineModel[]>([]);
  useEffect(() => {
    const q = provider ? `?provider=${encodeURIComponent(provider)}` : '';
    api.get<EngineModel[]>(`/settings/available-models${q}`)
      .then(list => setModels(Array.isArray(list) ? list : []))
      .catch(() => setModels([]));
  }, [provider]);
  return models;
}

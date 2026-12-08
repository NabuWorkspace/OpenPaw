import { useEffect, useSyncExternalStore } from 'react';
import { api } from '../lib/api';
import { APP_NAV_ITEMS } from '../lib/app-navigation';

// One shared value so every nav surface flips together when Settings changes it.
let current = false;
let loaded: Promise<void> | null = null;
const listeners = new Set<() => void>();

function set(on: boolean) {
  current = on;
  listeners.forEach(fn => fn());
}

function load() {
  loaded ??= api
    .get<{ to_build: boolean }>('/settings/reports')
    .then(d => set(!!d.to_build))
    .catch(() => { loaded = null; });
  return loaded;
}

/** Whether reports go to Build's inbox instead of OpenPaw's own. */
export function useReportsToBuild() {
  useEffect(() => { load(); }, []);
  return useSyncExternalStore(subscribe, () => current);
}

function subscribe(fn: () => void) {
  listeners.add(fn);
  return () => { listeners.delete(fn); };
}

/** Saves the setting. Throws when Build can't be reached so the caller can say so. */
export async function saveReportsToBuild(toBuild: boolean) {
  const d = await api.put<{ to_build: boolean; sent: number }>('/settings/reports', { to_build: toBuild });
  set(!!d.to_build);
  return d.sent;
}

/** App nav without the Inbox when reports go to Build. */
export function useNavItems() {
  const toBuild = useReportsToBuild();
  return toBuild ? APP_NAV_ITEMS.filter(item => item.id !== 'inbox') : APP_NAV_ITEMS;
}

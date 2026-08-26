/**
 * useActiveChats
 *
 * Which chats are working right now, across every workspace. The backend is the
 * source of truth (it holds the per-thread cancel funcs), so this polls
 * /chat/active rather than trying to infer it from websocket traffic — a
 * listener that missed a 'done' event would leave a spinner running forever.
 *
 * One poll is shared by every caller. Two components each running their own
 * timer would double the request rate and, worse, show the same fact a second
 * or two apart — the sidebar still spinning while the dock has already dropped
 * the chat. Subscribers are counted, so polling starts with the first consumer
 * and stops with the last.
 */

import { useSyncExternalStore } from 'react';
import { api } from '../lib/api';

export interface ActiveChat {
  thread_id: string;
  title: string;
  workspace_id?: string;
  agent_slug?: string;
  streaming: boolean;
}

// Faster while something is running, slower when idle: an idle app should not
// be asking every two seconds forever.
const ACTIVE_INTERVAL_MS = 2000;
const IDLE_INTERVAL_MS = 4000;

let chats: ActiveChat[] = [];
const subscribers = new Set<() => void>();
let timer: ReturnType<typeof setTimeout> | undefined;

function publish(next: ActiveChat[]) {
  // The snapshot has to keep the same identity when nothing has changed, which
  // is the common case on every single poll: useSyncExternalStore compares by
  // reference, so a fresh array each time would re-render the sidebar and the
  // dock twice a second forever.
  if (next.length === chats.length && next.every((c, i) => c.thread_id === chats[i].thread_id && c.streaming === chats[i].streaming)) {
    return;
  }
  chats = next;
  subscribers.forEach(fn => fn());
}

async function poll() {
  try {
    const data = await api.get<ActiveChat[]>('/chat/active');
    publish(Array.isArray(data) ? data : []);
  } catch {
    // A failed request is not evidence that nothing is running — most likely
    // the app is briefly offline — so the last known state stands rather than
    // flickering everything off and back on.
  }
  if (subscribers.size > 0) {
    timer = setTimeout(poll, chats.length > 0 ? ACTIVE_INTERVAL_MS : IDLE_INTERVAL_MS);
  }
}

function subscribe(onChange: () => void): () => void {
  subscribers.add(onChange);
  // The first consumer starts the poll; the last one to leave stops it.
  if (subscribers.size === 1) void poll();

  return () => {
    subscribers.delete(onChange);
    if (subscribers.size === 0) {
      clearTimeout(timer);
      timer = undefined;
    }
  };
}

export function useActiveChats(): ActiveChat[] {
  return useSyncExternalStore(subscribe, () => chats);
}

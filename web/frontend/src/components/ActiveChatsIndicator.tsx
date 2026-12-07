/**
 * ActiveChatsIndicator
 *
 * A global floating sticky that lists every chat currently thinking/working
 * — across all workspaces — so you can see and jump to active chats from any
 * screen. Polls the backend (source of truth = per-thread cancel funcs) and
 * hides itself when nothing is active. Mounted once in Layout.
 */

import { useState } from 'react';
import { useLocation } from 'react-router';
import { Loader2, Square } from 'lucide-react';
import { api } from '../lib/api';
import { jumpToWorkspace } from '../lib/jumpToWorkspace';
import { useDockCount } from '../contexts/activityDock';
import { useActiveChats } from '../hooks/useActiveChats';

export function ActiveChatsIndicator() {
  // Shared with the sidebar's spinner, so the two cannot disagree about what
  // is still running — and so only one poll goes out for both.
  const active = useActiveChats();
  // Stopping a chat hides its row immediately rather than waiting for the next
  // poll to confirm what the user just asked for.
  const [stopped, setStopped] = useState<string[]>([]);
  // The chat you're looking at already shows its own progress; listing it here
  // too just covers the composer.
  const { pathname } = useLocation();
  const viewing = pathname.startsWith('/chat') ? localStorage.getItem('openpaw_active_thread') : null;
  const chats = active.filter(c => !stopped.includes(c.thread_id) && c.thread_id !== viewing);

  useDockCount('chats', chats.length);

  if (chats.length === 0) return null;

  return (
    <div className="w-64 max-w-[calc(100vw-1.5rem)]">
      <div className="pointer-events-auto rounded-xl border border-border-1 bg-surface-1/95 backdrop-blur-md shadow-xl shadow-black/20 overflow-hidden">
        <div className="px-3 py-2 border-b border-border-0 flex items-center gap-2">
          <Loader2 className="w-3.5 h-3.5 text-accent-primary animate-spin flex-shrink-0" aria-hidden="true" />
          <span className="text-xs font-semibold text-text-1">
            {chats.length} chat{chats.length > 1 ? 's' : ''} working
          </span>
        </div>
        <div className="max-h-56 overflow-y-auto">
          {chats.map((c) => (
            <div
              key={c.thread_id}
              className="group w-full flex items-center gap-2 px-3 py-2 hover:bg-surface-2 transition-colors"
            >
              <button
                onClick={() => jumpToWorkspace(c.workspace_id, `/chat/${c.thread_id}`)}
                className="flex items-center gap-2 flex-1 min-w-0 text-left cursor-pointer"
                title={`Open "${c.title}"`}
              >
                <span className="w-1.5 h-1.5 rounded-full bg-accent-primary animate-pulse flex-shrink-0" aria-hidden="true" />
                <span className="flex-1 min-w-0 text-xs text-text-1 truncate">{c.title}</span>
              </button>
              <button
                onClick={() => {
                  api.post(`/chat/threads/${c.thread_id}/stop`).catch(() => {});
                  setStopped((prev) => [...prev, c.thread_id]);
                }}
                className="p-1 rounded flex-shrink-0 text-text-3 hover:text-danger hover:bg-danger/10 transition-colors cursor-pointer"
                title="Stop this chat"
                aria-label="Stop chat"
              >
                <Square className="w-3 h-3 fill-current" aria-hidden="true" />
              </button>
            </div>
          ))}
        </div>
      </div>
    </div>
  );
}

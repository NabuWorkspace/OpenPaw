import { useEffect, useRef, useState, type ReactNode } from 'react';
import { useNavigate } from 'react-router';
import { AtSign, History, Settings2, Users } from 'lucide-react';
import type { AgentRole, ChatThread } from '../../lib/api';
import { timeAgo } from '../../lib/chatUtils';

/** Popover shell: closes on Escape and on a click outside. */
function Popover({ label, trigger, children, className = '' }: {
  label: string;
  trigger: (open: boolean, toggle: () => void) => ReactNode;
  children: (close: () => void) => ReactNode;
  className?: string;
}) {
  const [open, setOpen] = useState(false);
  const ref = useRef<HTMLDivElement>(null);
  useEffect(() => {
    if (!open) return;
    const onDown = (e: MouseEvent) => { if (!ref.current?.contains(e.target as Node)) setOpen(false); };
    const onKey = (e: KeyboardEvent) => { if (e.key === 'Escape') setOpen(false); };
    document.addEventListener('mousedown', onDown);
    document.addEventListener('keydown', onKey);
    return () => { document.removeEventListener('mousedown', onDown); document.removeEventListener('keydown', onKey); };
  }, [open]);
  return (
    <div ref={ref} className="relative">
      {trigger(open, () => setOpen(o => !o))}
      {open && (
        <div
          role="dialog"
          aria-label={label}
          className={`fixed inset-x-2 top-16 z-50 overflow-hidden rounded-2xl border border-border-1 bg-surface-1 shadow-2xl shadow-black/40 sm:absolute sm:inset-x-auto sm:right-0 sm:top-full sm:mt-2 ${className}`}
        >
          {children(() => setOpen(false))}
        </div>
      )}
    </div>
  );
}

// Faces shown in the header; phones keep room for the title.
const PHONE_FACES = 3;

function Face({ role, size = 'h-8 w-8' }: { role: AgentRole; size?: string }) {
  return role.avatar_path
    ? <img src={role.avatar_path} alt="" className={`${size} rounded-full object-cover bg-surface-2`} />
    : <span className={`${size} flex items-center justify-center rounded-full bg-surface-3 text-xs font-bold text-text-1`}>{role.name.charAt(0)}</span>;
}

/**
 * Everyone in the room, as a stacked avatar group. Opening it lists the team:
 * pick someone to @mention them, or jump to their settings.
 */
export function TeamAvatars({ roles, activeSlug, onMention }: {
  roles: AgentRole[];
  activeSlug: string | null;
  onMention: (role: AgentRole) => void;
}) {
  const navigate = useNavigate();
  if (roles.length === 0) return null;
  const shown = roles.slice(0, 5);
  const extra = roles.length - shown.length;
  return (
    <Popover
      label="Team"
      className="sm:w-80"
      trigger={(open, toggle) => (
        <button
          type="button"
          onClick={toggle}
          aria-expanded={open}
          aria-label={`Team: ${roles.length} agents`}
          className="flex items-center rounded-full p-1 pr-2 transition-colors hover:bg-surface-2 cursor-pointer"
        >
          <span className="flex -space-x-2">
            {shown.map((role, i) => (
              <span key={role.slug} className={`relative rounded-full ring-2 ring-surface-0 ${i >= PHONE_FACES ? 'hidden sm:block' : ''}`} title={role.name}>
                <Face role={role} />
                {activeSlug === role.slug && (
                  <span className="absolute -bottom-0.5 -right-0.5 h-3 w-3 rounded-full bg-emerald-400 ring-2 ring-surface-0 motion-safe:animate-pulse" />
                )}
              </span>
            ))}
          </span>
          {roles.length > PHONE_FACES && (
            <span className="ml-1.5 text-xs font-semibold text-text-2 tabular-nums sm:hidden">+{roles.length - PHONE_FACES}</span>
          )}
          {extra > 0 && <span className="ml-1.5 hidden text-xs font-semibold text-text-2 tabular-nums sm:inline">+{extra}</span>}
        </button>
      )}
    >
      {close => (
        <>
          <div className="flex items-center gap-2 border-b border-border-0 px-4 py-3">
            <Users className="h-4 w-4 text-text-2" aria-hidden="true" />
            <p className="flex-1 text-sm font-semibold text-text-0">Team</p>
            <span className="text-xs text-text-2 tabular-nums">{roles.length}</span>
          </div>
          <ul className="max-h-[60vh] overflow-y-auto p-1.5">
            {roles.map(role => (
              <li key={role.slug} className="group flex items-center gap-1 rounded-xl hover:bg-surface-2">
                <button
                  type="button"
                  onClick={() => { onMention(role); close(); }}
                  className="flex min-w-0 flex-1 items-center gap-3 px-2.5 py-2 text-left cursor-pointer"
                >
                  <span className="relative flex-shrink-0">
                    <Face role={role} size="h-9 w-9" />
                    {activeSlug === role.slug && (
                      <span className="absolute -bottom-0.5 -right-0.5 h-3 w-3 rounded-full bg-emerald-400 ring-2 ring-surface-1" />
                    )}
                  </span>
                  <span className="min-w-0 flex-1">
                    <span className="block truncate text-sm font-medium text-text-0">{role.name}</span>
                    <span className="block truncate text-xs text-text-2">
                      {activeSlug === role.slug ? 'Working now' : role.description || `@${role.slug}`}
                    </span>
                  </span>
                  <AtSign className="h-4 w-4 flex-shrink-0 text-text-3 group-hover:text-accent-text" aria-hidden="true" />
                </button>
                <button
                  type="button"
                  onClick={() => { close(); navigate(`/agents/${role.slug}`); }}
                  aria-label={`Edit ${role.name}`}
                  title={`Edit ${role.name}`}
                  className="mr-1.5 rounded-lg p-2 text-text-3 hover:bg-surface-3 hover:text-text-0 cursor-pointer"
                >
                  <Settings2 className="h-4 w-4" aria-hidden="true" />
                </button>
              </li>
            ))}
          </ul>
          <div className="border-t border-border-0 p-1.5">
            <button
              type="button"
              onClick={() => { close(); navigate('/agents'); }}
              className="w-full rounded-xl px-3 py-2.5 text-left text-sm font-medium text-text-1 hover:bg-surface-2 cursor-pointer"
            >
              Manage the team
            </button>
          </div>
        </>
      )}
    </Popover>
  );
}

/** Chats from before the team room, still readable and still answerable. */
export function PastChats({ threads, activeId, onOpen }: {
  threads: ChatThread[];
  activeId: string | null;
  onOpen: (id: string) => void;
}) {
  if (threads.length === 0) return null;
  return (
    <Popover
      label="Past chats"
      className="sm:w-80"
      trigger={(open, toggle) => (
        <button
          type="button"
          onClick={toggle}
          aria-expanded={open}
          aria-label="Past chats"
          title="Past chats"
          className="rounded-lg p-2 text-text-2 transition-colors hover:bg-surface-2 hover:text-text-0 cursor-pointer"
        >
          <History className="h-[18px] w-[18px]" aria-hidden="true" />
        </button>
      )}
    >
      {close => (
        <>
          <p className="border-b border-border-0 px-4 py-3 text-sm font-semibold text-text-0">Past chats</p>
          <ul className="max-h-[60vh] overflow-y-auto p-1.5">
            {threads.map(t => (
              <li key={t.id}>
                <button
                  type="button"
                  onClick={() => { onOpen(t.id); close(); }}
                  aria-current={t.id === activeId ? 'true' : undefined}
                  className={`w-full rounded-xl px-3 py-2 text-left cursor-pointer ${t.id === activeId ? 'bg-accent-primary text-white' : 'hover:bg-surface-2'}`}
                >
                  <span className={`block truncate text-sm font-medium ${t.id === activeId ? '' : 'text-text-0'}`}>{t.title}</span>
                  <span className={`block text-xs ${t.id === activeId ? 'text-white/80' : 'text-text-2'}`}>{timeAgo(t.updated_at)}</span>
                </button>
              </li>
            ))}
          </ul>
        </>
      )}
    </Popover>
  );
}

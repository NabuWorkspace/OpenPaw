import { useEffect, useRef, useState } from 'react';
import { Minimize2 } from 'lucide-react';

/**
 * How full this chat's context window is: a small ring and a percentage on
 * the composer's top edge. Click for the numbers and a Compact button.
 */
export function ContextRing({ used, limit, compacting, onCompact }: {
  used: number;
  limit: number;
  compacting: boolean;
  onCompact: () => void;
}) {
  const [open, setOpen] = useState(false);
  const ref = useRef<HTMLDivElement>(null);
  const pct = limit > 0 ? Math.min(100, (used / limit) * 100) : 0;
  const r = 6;
  const c = 2 * Math.PI * r;
  const color = pct >= 85 ? 'var(--op-danger)' : pct >= 68 ? '#fbbf24' : used > 0 ? 'var(--op-accent)' : 'currentColor';
  const label = compacting ? 'Compacting…' : used > 0 && pct < 1 ? '<1%' : `${Math.round(pct)}%`;

  useEffect(() => {
    if (!open) return;
    const onDown = (e: MouseEvent) => { if (ref.current && !ref.current.contains(e.target as Node)) setOpen(false); };
    const onKey = (e: KeyboardEvent) => { if (e.key === 'Escape') setOpen(false); };
    document.addEventListener('mousedown', onDown);
    document.addEventListener('keydown', onKey);
    return () => { document.removeEventListener('mousedown', onDown); document.removeEventListener('keydown', onKey); };
  }, [open]);

  const fmt = (n: number) => n >= 1_000_000 ? `${(n / 1_000_000).toFixed(1)}M` : n >= 1000 ? `${Math.round(n / 1000)}k` : `${n}`;

  return (
    <div className="relative" ref={ref}>
      <button
        type="button"
        onClick={() => setOpen(o => !o)}
        aria-expanded={open}
        aria-label={`Context used: ${label}`}
        className="op-edge-pill inline-flex h-7 items-center gap-1.5 rounded-full px-2.5 font-mono text-[11px] font-medium tabular-nums cursor-pointer"
      >
        <svg width="16" height="16" viewBox="0 0 16 16" className={`-rotate-90 ${compacting ? 'animate-pulse' : ''}`} aria-hidden="true">
          <circle cx="8" cy="8" r={r} fill="none" stroke="currentColor" strokeOpacity="0.18" strokeWidth="2" />
          <circle
            cx="8" cy="8" r={r} fill="none" stroke={color} strokeWidth="2" strokeLinecap="round"
            strokeDasharray={c} strokeDashoffset={c * (1 - pct / 100)}
            className="transition-all duration-300"
          />
        </svg>
        {label}
      </button>
      {open && (
        <div role="dialog" aria-label="Context" className="absolute bottom-full right-0 z-50 mb-2 w-64 rounded-2xl border border-white/[0.12] bg-surface-1 p-3 shadow-2xl shadow-black/50">
          <p className="text-sm font-medium text-text-0">Context</p>
          <p className="mt-0.5 text-xs text-text-2">{fmt(used)} of {fmt(limit)} tokens in this chat</p>
          <div className="mt-2.5 h-1.5 overflow-hidden rounded-full bg-white/[0.08]">
            <div className="h-full rounded-full transition-all" style={{ width: `${pct}%`, background: color }} />
          </div>
          <p className="mt-2.5 text-xs leading-5 text-text-3">Compacting summarises older messages so the chat can keep going.</p>
          <button
            type="button"
            onClick={() => { setOpen(false); onCompact(); }}
            disabled={compacting || used === 0}
            className="mt-2.5 inline-flex h-9 w-full items-center justify-center gap-1.5 rounded-xl border border-white/[0.1] bg-white/[0.06] text-sm font-medium text-text-1 transition-colors hover:bg-white/[0.1] cursor-pointer disabled:cursor-not-allowed disabled:opacity-40"
          >
            <Minimize2 className="h-3.5 w-3.5" aria-hidden="true" />
            Compact chat
          </button>
        </div>
      )}
    </div>
  );
}

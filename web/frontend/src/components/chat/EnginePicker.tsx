import { useEffect, useRef, useState } from 'react';
import { Check, ChevronDown, Cpu } from 'lucide-react';
import { api } from '../../lib/api';
import { ENGINES, engineLabel, engineReady, fetchEngineInfo, useEngineModels, type EngineInfo } from '../../lib/provider';
import { useToast } from '../Toast';

interface ThreadEngine {
  engine: string;
  model: string;
}

/**
 * The composer's engine and model pill. The choice belongs to this chat:
 * "Auto" lets each agent answer with its own engine.
 */
export function EnginePicker({ threadId }: { threadId: string }) {
  const { toast } = useToast();
  const [current, setCurrent] = useState<ThreadEngine>({ engine: '', model: '' });
  const [info, setInfo] = useState<EngineInfo | null>(null);
  const [open, setOpen] = useState(false);
  const [browse, setBrowse] = useState('');
  const ref = useRef<HTMLDivElement>(null);
  const triggerRef = useRef<HTMLButtonElement>(null);
  const models = useEngineModels(open ? browse : current.engine || 'claude-code');

  useEffect(() => {
    let live = true;
    api.get<ThreadEngine>(`/chat/threads/${threadId}/engine`)
      .then(d => { if (live) setCurrent({ engine: d.engine || '', model: d.model || '' }); })
      .catch(() => {});
    return () => { live = false; };
  }, [threadId]);

  useEffect(() => {
    if (!open) return;
    fetchEngineInfo().then(setInfo).catch(() => {});
    const onDown = (e: MouseEvent) => {
      if (ref.current && !ref.current.contains(e.target as Node)) setOpen(false);
    };
    const onKey = (e: KeyboardEvent) => {
      if (e.key === 'Escape') { setOpen(false); triggerRef.current?.focus(); }
    };
    document.addEventListener('mousedown', onDown);
    document.addEventListener('keydown', onKey);
    return () => {
      document.removeEventListener('mousedown', onDown);
      document.removeEventListener('keydown', onKey);
    };
  }, [open]);

  const choose = async (next: ThreadEngine) => {
    const prev = current;
    setCurrent(next);
    setOpen(false);
    try {
      await api.put(`/chat/threads/${threadId}/engine`, next);
    } catch (err) {
      setCurrent(prev);
      toast('error', err instanceof Error ? err.message : "Couldn't change the engine");
    }
  };

  const modelName = (id: string) => models.find(m => m.id === id)?.name || id;
  const label = current.engine
    ? `${engineLabel(current.engine)}${current.model ? ` · ${modelName(current.model)}` : ''}`
    : 'Auto';

  const toggle = () => {
    setBrowse(current.engine || 'claude-code');
    setOpen(o => !o);
  };

  return (
    <div className="relative" ref={ref}>
      <button
        ref={triggerRef}
        type="button"
        onClick={toggle}
        aria-haspopup="dialog"
        aria-expanded={open}
        title="Engine and model for this chat"
        className={`inline-flex h-8 max-w-[220px] items-center gap-1.5 rounded-xl border px-2.5 text-[12.5px] font-medium transition-colors cursor-pointer ${
          open
            ? 'border-white/[0.2] bg-white/[0.11] text-text-0'
            : 'border-white/[0.085] bg-white/[0.045] text-text-1 hover:border-white/[0.16] hover:bg-white/[0.08]'
        }`}
      >
        <Cpu className="h-3.5 w-3.5 flex-shrink-0 text-text-2" aria-hidden="true" />
        <span className="truncate">{label}</span>
        <ChevronDown className={`h-3.5 w-3.5 flex-shrink-0 text-text-3 transition-transform ${open ? 'rotate-180' : ''}`} aria-hidden="true" />
      </button>

      {open && (
        <div
          role="dialog"
          aria-label="Engine and model"
          className="fixed inset-x-2 bottom-24 z-50 flex max-h-[min(70vh,440px)] overflow-hidden rounded-2xl border border-white/[0.12] bg-surface-1 shadow-2xl shadow-black/50 sm:absolute sm:inset-x-auto sm:bottom-full sm:left-0 sm:mb-2.5 sm:w-[460px]"
        >
          <div className="flex w-40 flex-shrink-0 flex-col gap-0.5 border-r border-white/[0.07] bg-surface-0/60 p-1.5">
            <EngineRow
              label="Auto"
              hint="Each agent's own"
              active={!current.engine}
              selected={false}
              onClick={() => choose({ engine: '', model: '' })}
            />
            {ENGINES.map(name => {
              const ready = info ? engineReady(info.providers?.[name]) : true;
              return (
                <EngineRow
                  key={name}
                  label={engineLabel(name)}
                  hint={ready ? undefined : 'Not set up'}
                  disabled={!ready}
                  active={current.engine === name}
                  selected={browse === name}
                  onClick={() => setBrowse(name)}
                />
              );
            })}
          </div>
          <div className="flex min-w-0 flex-1 flex-col overflow-y-auto p-1.5">
            <p className="px-2.5 pb-1 pt-1.5 text-xs font-medium text-text-2">{engineLabel(browse)} models</p>
            <ModelRow
              label="Engine default"
              active={current.engine === browse && !current.model}
              onClick={() => choose({ engine: browse, model: '' })}
            />
            {models.map(m => (
              <ModelRow
                key={m.id}
                label={m.name || m.id}
                sub={m.name && m.name !== m.id ? m.id : undefined}
                active={current.engine === browse && current.model === m.id}
                onClick={() => choose({ engine: browse, model: m.id })}
              />
            ))}
            <p className="mt-auto px-2.5 pb-1 pt-3 text-[11px] leading-4 text-text-3">
              Applies to this chat only. Hermes always answers as itself.
            </p>
          </div>
        </div>
      )}
    </div>
  );
}

function EngineRow({ label, hint, active, selected, disabled, onClick }: {
  label: string;
  hint?: string;
  active: boolean;
  selected: boolean;
  disabled?: boolean;
  onClick: () => void;
}) {
  return (
    <button
      type="button"
      onClick={onClick}
      disabled={disabled}
      aria-pressed={selected || active}
      className={`flex w-full flex-col items-start rounded-xl px-2.5 py-2 text-left transition-colors cursor-pointer disabled:cursor-not-allowed disabled:opacity-40 ${
        selected ? 'bg-white/[0.1] text-text-0' : 'text-text-1 hover:bg-white/[0.06]'
      }`}
    >
      <span className="flex w-full items-center gap-1.5 text-[13px] font-medium">
        <span className="flex-1 truncate">{label}</span>
        {active && <Check className="h-3.5 w-3.5 flex-shrink-0 text-accent-primary" aria-label="In use" />}
      </span>
      {hint && <span className="text-[11px] text-text-3">{hint}</span>}
    </button>
  );
}

function ModelRow({ label, sub, active, onClick }: { label: string; sub?: string; active: boolean; onClick: () => void }) {
  return (
    <button
      type="button"
      onClick={onClick}
      aria-pressed={active}
      className={`flex w-full items-center gap-2 rounded-xl px-2.5 py-2 text-left transition-colors cursor-pointer ${
        active ? 'bg-accent-muted text-accent-text' : 'text-text-1 hover:bg-white/[0.06]'
      }`}
    >
      <span className="min-w-0 flex-1">
        <span className="block truncate text-[13px] font-medium">{label}</span>
        {sub && <span className="block truncate font-mono text-[11px] text-text-3">{sub}</span>}
      </span>
      {active && <Check className="h-3.5 w-3.5 flex-shrink-0" aria-hidden="true" />}
    </button>
  );
}

/**
 * ProviderSwitcher — pick the app's default engine from the composer.
 *
 * Engines are local CLIs (Claude Code, Codex, Antigravity). Each keeps its own
 * model choice, so switching here also swaps the models. Engines that aren't
 * installed or logged in stay listed but disabled.
 */

import { useCallback, useEffect, useRef, useState } from 'react';
import { Check, ChevronDown, Cpu, Loader2 } from 'lucide-react';
import { api } from '../../lib/api';
import { useToast } from '../Toast';
import { ENGINES, engineLabel as labelFor, engineReady, fetchEngineInfo, type EngineInfo } from '../../lib/provider';

export function ProviderSwitcher({ onChanged }: { onChanged?: () => void }) {
  const { toast } = useToast();
  const [info, setInfo] = useState<EngineInfo | null>(null);
  const [open, setOpen] = useState(false);
  const [switching, setSwitching] = useState<string | null>(null);
  const ref = useRef<HTMLDivElement>(null);

  const load = useCallback(async () => {
    try {
      const data = await fetchEngineInfo();
      setInfo(data);
    } catch {
      /* leave the control hidden rather than showing a broken state */
    }
  }, []);

  useEffect(() => {
    load();
  }, [load]);

  useEffect(() => {
    function onClick(e: MouseEvent) {
      if (ref.current && !ref.current.contains(e.target as Node)) setOpen(false);
    }
    document.addEventListener('mousedown', onClick);
    return () => document.removeEventListener('mousedown', onClick);
  }, []);

  const switchTo = async (name: string) => {
    if (!info || name === info.active) {
      setOpen(false);
      return;
    }
    setSwitching(name);
    try {
      await api.put('/settings/llm-provider', { provider: name });
      await load();
      setOpen(false);
      toast('success', `Switched to ${labelFor(name)}`);
      onChanged?.();
    } catch (err) {
      toast('error', err instanceof Error ? err.message : 'Could not switch provider');
    } finally {
      setSwitching(null);
    }
  };

  if (!info) return null;

  const names = ENGINES.filter(n => n in (info.providers ?? {}));

  return (
    <div ref={ref} className="relative">
      <button
        onClick={() => setOpen(o => !o)}
        aria-haspopup="menu"
        aria-expanded={open}
        title="Change the engine answering this chat"
        className="flex items-center gap-1.5 px-2 py-1 rounded-lg text-[11px] font-medium text-text-3 hover:text-text-1 hover:bg-surface-2 transition-colors cursor-pointer max-w-[190px]"
      >
        <Cpu className="w-3.5 h-3.5 flex-shrink-0" aria-hidden="true" />
        <span className="truncate">{labelFor(info.active)}</span>
        <ChevronDown className="w-3 h-3 flex-shrink-0" aria-hidden="true" />
      </button>

      {open && (
        <div
          role="menu"
          className="absolute bottom-full left-0 mb-1.5 w-64 rounded-xl border border-border-0 bg-surface-1 shadow-2xl py-1 z-50"
        >
          <p className="px-3 py-1 text-[10px] font-semibold uppercase tracking-wider text-text-3">
            Engine
          </p>
          {names.map(name => {
            const usable = engineReady(info.providers[name]);
            const active = name === info.active;
            return (
              <button
                key={name}
                role="menuitem"
                disabled={!usable || switching !== null}
                onClick={() => switchTo(name)}
                title={usable ? undefined : `${labelFor(name)} is not installed or not logged in`}
                className={`w-full flex items-center gap-2 px-3 py-2 text-left transition-colors ${
                  usable
                    ? 'cursor-pointer hover:bg-surface-2'
                    : 'opacity-40 cursor-not-allowed'
                }`}
              >
                <span className="w-3.5 flex-shrink-0">
                  {switching === name ? (
                    <Loader2 className="w-3.5 h-3.5 animate-spin text-accent-text" />
                  ) : active ? (
                    <Check className="w-3.5 h-3.5 text-accent-text" />
                  ) : null}
                </span>
                <span className="min-w-0 flex-1">
                  <span
                    className={`block text-sm truncate ${active ? 'text-accent-text' : 'text-text-1'}`}
                  >
                    {labelFor(name)}
                  </span>
                  {!usable && (
                    <span className="block text-[11px] text-text-3 truncate">not available</span>
                  )}
                </span>
              </button>
            );
          })}
          <div className="border-t border-border-0 mt-1 pt-1">
            <p className="px-3 py-1 text-[10px] text-text-3 leading-relaxed">
              Each engine keeps its own model. Change them in Settings → Engines.
            </p>
          </div>
        </div>
      )}
    </div>
  );
}

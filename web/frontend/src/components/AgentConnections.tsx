import { useEffect, useState } from 'react';
import { Check, Plug, Plus } from 'lucide-react';
import { Card } from './Card';
import { useToast } from './Toast';
import { api } from '../lib/api';

interface Connections {
  available: { name: string; transport: string }[];
  selected: string[];
  engine_manages_own: boolean;
}

/**
 * Which of the user's own MCP servers (Brain, shipd, farmwork...) this agent
 * can use. Definitions come from ~/.claude.json at run time; OpenPaw never
 * stores their secrets. Saves on each toggle.
 */
export function AgentConnections({ slug }: { slug: string }) {
  const { toast } = useToast();
  const [data, setData] = useState<Connections | null>(null);

  useEffect(() => {
    api.get<Connections>(`/agent-roles/${slug}/connections`).then(setData).catch(() => setData(null));
  }, [slug]);

  if (!data) return null;

  const toggle = async (name: string) => {
    const selected = data.selected.includes(name)
      ? data.selected.filter(n => n !== name)
      : [...data.selected, name];
    setData({ ...data, selected });
    try {
      await api.put(`/agent-roles/${slug}/connections`, { selected });
    } catch {
      setData(data);
      toast('error', 'Could not save connections');
    }
  };

  return (
    <Card>
      <div className="flex items-center gap-2">
        <Plug className="w-4 h-4 text-accent-primary" aria-hidden="true" />
        <h3 className="text-sm font-semibold text-text-0">Connections</h3>
      </div>
      <p className="text-xs text-text-2 mt-1 leading-relaxed">
        Tools from your Claude Code setup this agent can use, like your Brain. Logins stay in your own config.
      </p>
      {data.engine_manages_own ? (
        <p className="mt-3 text-xs text-text-2">Antigravity loads its own MCP servers, so this agent already has everything set up in agy.</p>
      ) : data.available.length === 0 ? (
        <p className="mt-3 text-xs text-text-2">No MCP servers found in ~/.claude.json.</p>
      ) : (
        <div className="mt-3 flex flex-wrap gap-1.5">
          {data.available.map(s => {
            const on = data.selected.includes(s.name);
            return (
              <button
                key={s.name}
                type="button"
                onClick={() => toggle(s.name)}
                aria-pressed={on}
                className={`inline-flex items-center gap-1.5 h-8 px-3 rounded-full text-xs font-medium border transition-colors cursor-pointer ${
                  on
                    ? 'bg-accent-muted text-text-0 border-accent-primary/50'
                    : 'bg-surface-2 text-text-2 border-border-1 hover:text-text-1 hover:border-text-3'
                }`}
              >
                {on ? <Check className="w-3.5 h-3.5 text-accent-text" aria-hidden="true" /> : <Plus className="w-3.5 h-3.5" aria-hidden="true" />}
                {s.name}
              </button>
            );
          })}
        </div>
      )}
    </Card>
  );
}

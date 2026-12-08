import { useEffect, useState, type FormEvent } from 'react';
import { Link } from 'react-router';
import { Card } from '../Card';
import { Button } from '../Button';
import { Input } from '../Input';
import { api } from '../../lib/api';
import { useToast } from '../Toast';

interface HermesStatus {
  available: boolean;
  url: string;
  has_token: boolean;
  reachable: boolean;
}

function statusLine(s: HermesStatus | null): { text: string; ok: boolean } {
  if (!s || !s.url) return { text: 'Not set up', ok: false };
  if (!s.reachable) return { text: "Can't reach that address", ok: false };
  if (!s.has_token) return { text: 'Needs its API token', ok: false };
  return { text: 'Connected', ok: true };
}

/** Connects the user's Hermes agent server as a teammate. */
export function HermesCard() {
  const { toast } = useToast();
  const [status, setStatus] = useState<HermesStatus | null>(null);
  const [url, setUrl] = useState('');
  const [token, setToken] = useState('');
  const [saving, setSaving] = useState(false);

  useEffect(() => {
    api.get<HermesStatus>('/settings/hermes')
      .then((s) => { setStatus(s); setUrl(s.url || ''); })
      .catch(() => {});
  }, []);

  const save = async (e: FormEvent) => {
    e.preventDefault();
    setSaving(true);
    try {
      const s = await api.put<HermesStatus>('/settings/hermes', { url, token });
      setStatus(s);
      setToken('');
      toast(s.available ? 'success' : 'error', s.available ? 'Hermes is connected' : statusLine(s).text);
    } catch (err) {
      toast('error', err instanceof Error ? err.message : "Couldn't save Hermes");
    } finally {
      setSaving(false);
    }
  };

  const line = statusLine(status);
  return (
    <Card>
      <div className="flex items-start justify-between gap-3 mb-1">
        <h3 className="text-sm font-semibold text-text-1">Hermes</h3>
        <span
          className={`inline-flex items-center px-2 py-0.5 rounded-full text-[11px] font-medium ${
            line.ok ? 'bg-green-500/10 text-green-400' : 'bg-surface-3 text-text-2'
          }`}
        >
          {line.text}
        </span>
      </div>
      <p className="text-xs text-text-3 mb-4">
        Chat with your Hermes agent as a teammate. Chief can hand it work too.
      </p>
      <form noValidate onSubmit={save} className="space-y-3">
        <Input
          label="Address"
          name="hermes-url"
          type="url"
          inputMode="url"
          autoComplete="off"
          spellCheck={false}
          value={url}
          onChange={(e) => setUrl(e.target.value)}
          placeholder="http://enki:8377"
        />
        <div className="space-y-1.5">
          <Input
            label="API token"
            name="hermes-token"
            type="password"
            autoComplete="off"
            value={token}
            onChange={(e) => setToken(e.target.value)}
            placeholder={status?.has_token ? 'Saved. Paste a new one to replace it' : ''}
          />
          <p className="text-[11px] text-text-3">
            The API_SERVER_KEY from Hermes. Kept in your Mac's Keychain, not in OpenPaw.
          </p>
        </div>
        <div className="flex items-center justify-between gap-3 pt-1">
          {status?.available ? (
            <Link to="/agents/hermes" className="text-xs font-medium text-accent-text hover:underline">
              Open the Hermes teammate
            </Link>
          ) : <span />}
          <Button type="submit" loading={saving} disabled={!url.trim()}>
            {status?.url ? 'Save' : 'Connect'}
          </Button>
        </div>
      </form>
    </Card>
  );
}

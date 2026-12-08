import { useState } from 'react';
import { ShieldAlert } from 'lucide-react';
import { Button } from '../Button';
import { api } from '../../lib/api';
import { useToast } from '../Toast';

export interface PendingApproval {
  id: string;
  command: string;
  description?: string;
}

/** Hermes paused on a risky command and is waiting for the user's answer. */
export function ApprovalCard({ approval, agentName, onDone }: {
  approval: PendingApproval;
  agentName: string;
  onDone: () => void;
}) {
  const { toast } = useToast();
  const [busy, setBusy] = useState<'once' | 'deny' | null>(null);

  const answer = async (choice: 'once' | 'deny') => {
    setBusy(choice);
    try {
      await api.post('/hermes/approval', { run_id: approval.id, choice });
      onDone();
    } catch (err) {
      toast('error', err instanceof Error ? err.message : "Couldn't send your answer");
      setBusy(null);
    }
  };

  return (
    <div role="group" aria-label={`${agentName} needs your approval`} className="ml-11 max-w-2xl rounded-xl border border-amber-500/40 bg-surface-1 p-4">
      <div className="flex items-start gap-2.5">
        <ShieldAlert className="mt-0.5 h-4 w-4 flex-shrink-0 text-amber-500" aria-hidden="true" />
        <div className="min-w-0 flex-1">
          <p className="text-sm font-medium text-text-1">{agentName} wants to run this</p>
          {approval.description && <p className="mt-0.5 text-xs text-text-2">{approval.description}</p>}
          <pre className="mt-2 max-h-40 overflow-auto whitespace-pre-wrap break-all rounded-lg bg-surface-2 px-3 py-2 font-mono text-xs text-text-1">{approval.command}</pre>
          <div className="mt-3 flex flex-wrap gap-2">
            <Button size="sm" onClick={() => answer('once')} loading={busy === 'once'} disabled={busy !== null}>Allow</Button>
            <Button size="sm" variant="secondary" onClick={() => answer('deny')} loading={busy === 'deny'} disabled={busy !== null}>Deny</Button>
          </div>
        </div>
      </div>
    </div>
  );
}

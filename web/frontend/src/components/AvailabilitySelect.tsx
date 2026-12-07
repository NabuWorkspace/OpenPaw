import { useEffect, useState } from 'react';
import { workspaces } from '../lib/api-helpers';
import type { Workspace } from '../lib/types';

interface AvailabilitySelectProps {
  /** null/undefined/'' all mean "All workspaces" (global). */
  value: string | null | undefined;
  /** Receives null when "All workspaces" is selected. */
  onChange: (value: string | null) => void;
  className?: string;
  label?: string;
}

/**
 * Labeled dropdown for scoping an agent/service/skill to a single workspace,
 * or leaving it available in every workspace ("All workspaces").
 */
export function AvailabilitySelect({ value, onChange, className, label = 'Availability' }: AvailabilitySelectProps) {
  const [workspaceList, setWorkspaceList] = useState<Workspace[]>([]);

  useEffect(() => {
    workspaces.list().then(setWorkspaceList).catch((e) => { console.warn('load workspaces failed:', e); });
  }, []);

  return (
    <div className={className}>
      <label htmlFor="agent-availability" className="block text-sm font-medium text-text-1 mb-1.5">
        {label}
      </label>
      <select
        value={value || ''}
        onChange={(e) => onChange(e.target.value || null)}
        id="agent-availability" className="op-field block w-full rounded-lg border border-border-1 bg-surface-2 text-text-0 pl-3.5 pr-9 text-sm focus:ring-0 cursor-pointer"
      >
        <option value="">All workspaces</option>
        {workspaceList.map((w) => (
          <option key={w.id} value={w.id}>{w.name}</option>
        ))}
      </select>
    </div>
  );
}

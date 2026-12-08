import { ChevronLeft, ChevronRight } from 'lucide-react';

/**
 * A collapsed pane: a slim strip with a chevron and its name written
 * vertically. The whole strip is the expand button.
 *
 * `side` is the edge the pane sits on; the chevron points inward, the way the
 * pane will open.
 */
export function CollapsedRail({ label, side, onExpand, className = '' }: {
  label: string;
  side: 'left' | 'right';
  onExpand: () => void;
  className?: string;
}) {
  const Icon = side === 'left' ? ChevronRight : ChevronLeft;
  return (
    <button
      type="button"
      onClick={onExpand}
      aria-label={`Expand ${label}`}
      title={`Expand ${label}`}
      className={`group flex w-10 flex-shrink-0 flex-col items-center gap-2 bg-surface-1 py-3 text-text-3 transition-colors hover:bg-surface-2 hover:text-text-1 cursor-pointer focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-inset focus-visible:ring-accent-primary ${className}`}
    >
      <span className="rounded p-1.5 group-hover:bg-surface-3">
        <Icon className="h-4 w-4" aria-hidden="true" />
      </span>
      <span className="max-h-64 truncate text-xs font-semibold text-text-2 [writing-mode:vertical-rl] rotate-180 select-none group-hover:text-text-1">
        {label}
      </span>
    </button>
  );
}

/** The matching collapse chevron for an open pane. Desktop only, like the rails. */
export function CollapseButton({ label, side, onCollapse, className = '' }: {
  label: string;
  side: 'left' | 'right';
  onCollapse: () => void;
  className?: string;
}) {
  const Icon = side === 'left' ? ChevronLeft : ChevronRight;
  return (
    <button
      type="button"
      onClick={onCollapse}
      aria-label={`Collapse ${label}`}
      title={`Collapse ${label}`}
      className={`hidden md:inline-flex flex-shrink-0 items-center justify-center rounded p-1.5 text-text-3 transition-colors hover:bg-surface-2 hover:text-text-1 cursor-pointer ${className}`}
    >
      <Icon className="h-4 w-4" aria-hidden="true" />
    </button>
  );
}

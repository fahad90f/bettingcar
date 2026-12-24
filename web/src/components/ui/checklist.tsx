import { Check, TriangleAlert } from 'lucide-react';
import type { ComponentPropsWithoutRef, ReactNode } from 'react';
import { cn } from '@/lib/cn';
import { Icon } from './icon';

/** An ordered list of `<ChecklistItem>`s, such as the handover checklist. */
export function Checklist({ className, ...props }: ComponentPropsWithoutRef<'ol'>) {
  return <ol className={cn('flex flex-col', className)} {...props} />;
}

export type ChecklistState = 'done' | 'current' | 'pending' | 'blocked';

const stateWords: Record<ChecklistState, string> = {
  done: 'Done',
  current: 'In progress',
  pending: 'Not started',
  blocked: 'Needs attention',
};

function StateMarker({ state }: { state: ChecklistState }) {
  return (
    <span
      aria-hidden="true"
      className={cn(
        'relative z-10 grid size-6 shrink-0 place-items-center rounded-full border',
        state === 'done' && 'border-green bg-green text-on-inverse',
        state === 'current' && 'border-green bg-surface',
        state === 'pending' && 'border-control bg-surface',
        state === 'blocked' && 'border-amber-border bg-amber-tint text-amber',
      )}
    >
      {state === 'done' && <Icon icon={Check} size="sm" />}
      {state === 'current' && <span className="size-2 rounded-full bg-green" />}
      {state === 'blocked' && <Icon icon={TriangleAlert} size="sm" />}
    </span>
  );
}

export interface ChecklistItemProps {
  state: ChecklistState;
  title: ReactNode;
  /** Replaces the default word for the state ("Done", "In progress" ...). */
  stateLabel?: string;
  /** Who is responsible and when it happened: "Buyer · Thu 24 Dec 2026, 18:00 PKT". */
  meta?: ReactNode;
  /** What needs to happen, or what was recorded. */
  children?: ReactNode;
  /** A button or link for the step, shown only when there is something to do. */
  action?: ReactNode;
  className?: string;
}

/**
 * One step of a checklist with its state in words. A fine line joins the markers
 * so the order reads at a glance.
 */
export function ChecklistItem({
  state,
  title,
  stateLabel,
  meta,
  children,
  action,
  className,
}: ChecklistItemProps) {
  return (
    <li className={cn('group relative flex gap-4 pb-6 last:pb-0', className)}>
      <span
        aria-hidden="true"
        className="absolute top-6 bottom-0 left-3 w-px -translate-x-1/2 bg-mineral group-last:hidden"
      />
      <StateMarker state={state} />
      <div className="min-w-0 flex-1">
        <div className="flex items-baseline justify-between gap-x-4">
          <p
            className={cn(
              'text-body font-medium',
              state === 'pending' ? 'text-graphite' : 'text-ink',
            )}
          >
            {title}
          </p>
          <p
            className={cn(
              'max-w-1/2 shrink-0 text-right text-small font-medium',
              state === 'blocked'
                ? 'text-amber'
                : state === 'pending'
                  ? 'text-graphite'
                  : 'text-green',
            )}
          >
            {stateLabel ?? stateWords[state]}
          </p>
        </div>
        {meta && <p className="mt-0.5 text-small text-graphite">{meta}</p>}
        {children && <div className="mt-2 text-small text-ink">{children}</div>}
        {action && <div className="mt-3">{action}</div>}
      </div>
    </li>
  );
}

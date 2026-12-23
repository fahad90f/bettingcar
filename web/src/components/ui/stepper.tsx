import NextLink from 'next/link';
import { Check } from 'lucide-react';
import { cn } from '@/lib/cn';
import { Icon } from './icon';

export interface Step {
  id: string;
  label: string;
  /** Where the step lives. Completed steps with an href are links back to it. */
  href?: string;
}

export interface StepperProps {
  /** Names the flow: "Listing a vehicle". */
  label: string;
  steps: readonly Step[];
  /** Index of the step being worked on. Earlier steps are complete. */
  currentIndex: number;
  className?: string;
}

type StepState = 'complete' | 'current' | 'upcoming';

const stateWords: Record<StepState, string> = {
  complete: 'Completed',
  current: 'Current step',
  upcoming: 'Not started',
};

function Marker({ state, number }: { state: StepState; number: number }) {
  return (
    <span
      aria-hidden="true"
      className={cn(
        'grid size-6 shrink-0 place-items-center rounded-full border text-micro font-semibold tabular',
        state === 'complete' && 'border-green bg-green text-on-inverse',
        state === 'current' && 'border-green bg-surface text-green',
        state === 'upcoming' && 'border-control bg-surface text-graphite',
      )}
    >
      {state === 'complete' ? <Icon icon={Check} size="sm" /> : number}
    </span>
  );
}

/**
 * Progress through a multi-step flow. From 768px every step is shown in a row; on
 * phones the current step is named with its position, above a row of segments.
 */
export function Stepper({ label, steps, currentIndex, className }: StepperProps) {
  const current = steps[Math.min(Math.max(currentIndex, 0), steps.length - 1)];
  const stateOf = (index: number): StepState =>
    index < currentIndex ? 'complete' : index === currentIndex ? 'current' : 'upcoming';

  return (
    <nav aria-label={label} className={className}>
      <p aria-hidden="true" className="text-small text-graphite md:hidden">
        <span className="tabular">
          Step {Math.min(currentIndex + 1, steps.length)} of {steps.length}
        </span>
        {current && <span className="font-medium text-ink"> · {current.label}</span>}
      </p>
      <div aria-hidden="true" className="mt-2 flex gap-1 md:hidden">
        {steps.map((step, index) => (
          <span
            key={step.id}
            className={cn(
              'h-1 flex-1 rounded-full',
              index <= currentIndex ? 'bg-green' : 'bg-mineral',
            )}
          />
        ))}
      </div>

      <ol className="max-md:sr-only md:flex md:items-center md:gap-3">
        {steps.map((step, index) => {
          const state = stateOf(index);
          const content = (
            <>
              <Marker state={state} number={index + 1} />
              <span
                className={cn(
                  'text-small',
                  state === 'upcoming' ? 'text-graphite' : 'font-medium text-ink',
                )}
              >
                <span className="sr-only">{stateWords[state]}:</span> {step.label}
              </span>
            </>
          );
          return (
            <li
              key={step.id}
              aria-current={state === 'current' ? 'step' : undefined}
              className="flex min-w-0 items-center gap-3 md:flex-1 md:last:flex-none"
            >
              {state === 'complete' && step.href ? (
                <NextLink
                  href={step.href}
                  className="flex shrink-0 items-center gap-2 rounded-sm hover:underline hover:underline-offset-[0.2em]"
                >
                  {content}
                </NextLink>
              ) : (
                <span className="flex shrink-0 items-center gap-2">{content}</span>
              )}
              {index < steps.length - 1 && (
                <span
                  aria-hidden="true"
                  className={cn(
                    'h-px min-w-4 flex-1',
                    state === 'complete' ? 'bg-green' : 'bg-mineral',
                  )}
                />
              )}
            </li>
          );
        })}
      </ol>
    </nav>
  );
}

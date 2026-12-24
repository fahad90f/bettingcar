import { LinkButton } from '@/components/ui/link';
import { cn } from '@/lib/cn';
import type { NextStep } from './bid-view.logic';

export interface BidBlockersProps {
  /** "Before you can bid" */
  heading: string;
  steps: readonly NextStep[];
  className?: string;
}

/**
 * What stands between the caller and a bid: each reason in words, with the one place
 * to resolve it. A reason nobody can resolve (the caller is the seller) has no link.
 */
export function BidBlockers({ heading, steps, className }: BidBlockersProps) {
  if (steps.length === 0) return null;
  const firstAction = steps.findIndex((step) => step.action !== null);
  return (
    <div className={className}>
      <h3 className="text-body font-semibold text-ink">{heading}</h3>
      <ul
        className={cn(
          'mt-2 divide-y divide-mineral',
          steps.length > 1 && 'border-y border-mineral',
        )}
      >
        {steps.map((step, index) => (
          <li key={step.code} className={cn(steps.length > 1 ? 'py-3' : 'pt-1')}>
            <p className="text-body text-ink">{step.message}</p>
            {step.detail && <p className="mt-0.5 text-small text-graphite">{step.detail}</p>}
            {step.action && (
              <LinkButton
                href={step.action.href}
                variant={index === firstAction ? 'primary' : 'secondary'}
                className="mt-3"
              >
                {step.action.label}
              </LinkButton>
            )}
          </li>
        ))}
      </ul>
    </div>
  );
}

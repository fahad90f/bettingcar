import { cn } from '@/lib/cn';
import { findingNumber } from './condition-index.logic';

const sizes = {
  /** In the list of findings. */
  sm: 'size-7 text-micro',
  /** On a photograph. */
  md: 'size-8 text-small',
  /** The marker of the finding being looked at. */
  lg: 'size-10 text-body',
} as const;

export interface FindingBadgeProps {
  seq: number;
  /** The finding being looked at: drawn inverted, so the state is not a matter of colour alone. */
  active?: boolean;
  size?: keyof typeof sizes;
  className?: string;
}

/**
 * The number of a finding, as it appears both on a photograph and in the list beside
 * it: ink on a light edge, or the reverse for the finding being looked at. Still;
 * nothing about a marker moves.
 */
export function FindingBadge({ seq, active = false, size = 'md', className }: FindingBadgeProps) {
  return (
    <span
      className={cn(
        'grid shrink-0 place-items-center rounded-full border-2 font-semibold tabular transition-colors duration-fast',
        active ? 'border-inverse bg-surface text-ink' : 'border-surface bg-inverse text-on-inverse',
        sizes[size],
        className,
      )}
    >
      {findingNumber(seq)}
    </span>
  );
}

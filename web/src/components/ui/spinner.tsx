import { cn } from '@/lib/cn';

interface SpinnerProps {
  /** Diameter in pixels. */
  size?: 16 | 20 | 24;
  className?: string;
}

/**
 * A quiet progress ring. Decorative: the element that owns it announces the busy
 * state. With reduced motion it is a still arc.
 */
export function Spinner({ size = 16, className }: SpinnerProps) {
  return (
    <svg
      aria-hidden="true"
      viewBox="0 0 24 24"
      width={size}
      height={size}
      fill="none"
      className={cn('animate-spin', className)}
    >
      <circle cx="12" cy="12" r="9" stroke="currentColor" strokeWidth="2" opacity="0.25" />
      <path d="M21 12a9 9 0 0 0-9-9" stroke="currentColor" strokeWidth="2" strokeLinecap="round" />
    </svg>
  );
}

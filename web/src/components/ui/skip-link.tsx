import { cn } from '@/lib/cn';

interface SkipLinkProps {
  /** The id of the main landmark. */
  targetId?: string;
  children?: string;
  className?: string;
}

/** The first focusable element on every page: jumps past the header to the content. */
export function SkipLink({
  targetId = 'main',
  children = 'Skip to main content',
  className,
}: SkipLinkProps) {
  return (
    <a
      href={`#${targetId}`}
      className={cn(
        'sr-only z-skip-link rounded-md bg-green px-4 py-3 text-small font-medium text-on-inverse',
        'focus-visible:not-sr-only focus-visible:fixed focus-visible:top-3 focus-visible:left-3',
        className,
      )}
    >
      {children}
    </a>
  );
}

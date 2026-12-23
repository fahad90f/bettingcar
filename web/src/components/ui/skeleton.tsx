import type { ReactNode } from 'react';
import { cn } from '@/lib/cn';

/**
 * A still, tinted block that holds the place of content being loaded. Size it with
 * classes: `<Skeleton className="h-6 w-40" />`. No shimmer: nothing on the page moves
 * while it waits.
 */
export function Skeleton({ className }: { className?: string }) {
  return <span aria-hidden="true" className={cn('block rounded-sm bg-mineral/60', className)} />;
}

/** Placeholder lines of text; the last one is shorter. */
export function SkeletonText({ lines = 3, className }: { lines?: number; className?: string }) {
  return (
    <span aria-hidden="true" className={cn('flex flex-col gap-2', className)}>
      {Array.from({ length: lines }, (_, index) => (
        <Skeleton key={index} className={cn('h-4', index === lines - 1 ? 'w-3/5' : 'w-full')} />
      ))}
    </span>
  );
}

/**
 * Wraps skeletons and tells assistive technology what is loading. Use it as the
 * body of a route's `loading.tsx` or a Suspense fallback.
 */
export function LoadingRegion({
  label,
  className,
  children,
}: {
  /** "Loading live auctions" */
  label: string;
  className?: string;
  children: ReactNode;
}) {
  return (
    <div role="status" className={className}>
      <span className="sr-only">{label}</span>
      {children}
    </div>
  );
}

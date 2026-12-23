import { cn } from '@/lib/cn';

/** The box shared by floating layers anchored to a trigger: popover, menu, select. */
export const floatingClasses = cn(
  'z-popover rounded-md border border-mineral bg-surface text-ink shadow-overlay outline-none',
  'data-[state=closed]:animate-pop-out data-[state=open]:animate-pop-in',
);

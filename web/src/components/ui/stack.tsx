import type { ComponentPropsWithoutRef, ElementType } from 'react';
import { cn } from '@/lib/cn';

type Gap = 0 | 1 | 2 | 3 | 4 | 5 | 6 | 8 | 10 | 12 | 16;

const gaps: Record<Gap, string> = {
  0: 'gap-0',
  1: 'gap-1',
  2: 'gap-2',
  3: 'gap-3',
  4: 'gap-4',
  5: 'gap-5',
  6: 'gap-6',
  8: 'gap-8',
  10: 'gap-10',
  12: 'gap-12',
  16: 'gap-16',
};

const alignments = {
  start: 'items-start',
  center: 'items-center',
  end: 'items-end',
  baseline: 'items-baseline',
  stretch: 'items-stretch',
} as const;

const justifications = {
  start: 'justify-start',
  center: 'justify-center',
  end: 'justify-end',
  between: 'justify-between',
} as const;

type StackProps<T extends ElementType> = {
  as?: T;
  /** `column` (default) stacks vertically; `row` lays out in a line. */
  direction?: 'column' | 'row';
  /** Gap in 4px steps: 4 is 16px. */
  gap?: Gap;
  align?: keyof typeof alignments;
  justify?: keyof typeof justifications;
  /** Let a row wrap onto further lines. */
  wrap?: boolean;
} & Omit<ComponentPropsWithoutRef<T>, 'as'>;

/** Flex layout with a gap from the spacing scale. */
export function Stack<T extends ElementType = 'div'>({
  as,
  direction = 'column',
  gap = 4,
  align,
  justify,
  wrap = false,
  className,
  ...props
}: StackProps<T>) {
  const Component: ElementType = as ?? 'div';
  return (
    <Component
      className={cn(
        'flex min-w-0',
        direction === 'column' ? 'flex-col' : 'flex-row',
        gaps[gap],
        align && alignments[align],
        justify && justifications[justify],
        wrap && 'flex-wrap',
        className,
      )}
      {...props}
    />
  );
}

import type { ComponentPropsWithoutRef, ElementType } from 'react';
import { cn } from '@/lib/cn';

type Span = 1 | 2 | 3 | 4 | 5 | 6 | 7 | 8 | 9 | 10 | 11 | 12;

type GridProps<T extends ElementType> = {
  as?: T;
  /** Vertical gap between rows; the column gap is always the gutter. */
  rowGap?: 'none' | 'gutter' | 'section';
} & Omit<ComponentPropsWithoutRef<T>, 'as'>;

const rowGaps = { none: 'gap-y-0', gutter: 'gap-y-gutter', section: 'gap-y-section' } as const;

/** The 12-column page grid. Children are `<Col>`s. */
export function Grid<T extends ElementType = 'div'>({
  as,
  rowGap = 'gutter',
  className,
  ...props
}: GridProps<T>) {
  const Component: ElementType = as ?? 'div';
  return (
    <Component
      className={cn('grid grid-cols-12 gap-x-gutter', rowGaps[rowGap], className)}
      {...props}
    />
  );
}

type ColProps<T extends ElementType> = {
  as?: T;
  /** Columns spanned on phones. Defaults to the full width. */
  span?: Span;
  /** Columns spanned from 640px, 768px, 1024px and 1280px. */
  sm?: Span;
  md?: Span;
  lg?: Span;
  xl?: Span;
  /** First column line from 768px and 1024px, to offset or indent a column. */
  mdStart?: Span;
  lgStart?: Span;
} & Omit<ComponentPropsWithoutRef<T>, 'as'>;

/**
 * A grid cell: `<Col span={12} md={6} lg={4}>`.
 *
 * The class names are assembled here, so styles/utilities.css lists them for the
 * Tailwind compiler; a new breakpoint prop needs a matching entry there.
 */
export function Col<T extends ElementType = 'div'>({
  as,
  span = 12,
  sm,
  md,
  lg,
  xl,
  mdStart,
  lgStart,
  className,
  ...props
}: ColProps<T>) {
  const Component: ElementType = as ?? 'div';
  return (
    <Component
      className={cn(
        'min-w-0',
        `col-span-${span}`,
        sm && `sm:col-span-${sm}`,
        md && `md:col-span-${md}`,
        lg && `lg:col-span-${lg}`,
        xl && `xl:col-span-${xl}`,
        mdStart && `md:col-start-${mdStart}`,
        lgStart && `lg:col-start-${lgStart}`,
        className,
      )}
      {...props}
    />
  );
}

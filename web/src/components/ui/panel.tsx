import type { ComponentPropsWithoutRef, ElementType } from 'react';
import { cn } from '@/lib/cn';

const paddings = { none: '', sm: 'p-4', md: 'p-5 sm:p-6', lg: 'p-6 sm:p-8' } as const;

const tones = {
  /** White surface with a fine edge: the default container for grouped content. */
  surface: 'border border-mineral bg-surface',
  /** Tinted, borderless: asides and secondary information. */
  sunken: 'bg-sunken',
  /** Dark surface with light text; sets the light focus ring for its contents. */
  inverse: 'bg-inverse text-on-inverse',
} as const;

type PanelProps<T extends ElementType> = {
  as?: T;
  tone?: keyof typeof tones;
  padding?: keyof typeof paddings;
} & Omit<ComponentPropsWithoutRef<T>, 'as'>;

/**
 * A flat, bordered surface. Use it to group related content, not to wrap every item
 * in a list: a page of identical cards is what the grid and rules are for.
 */
export function Panel<T extends ElementType = 'div'>({
  as,
  tone = 'surface',
  padding = 'md',
  className,
  ...props
}: PanelProps<T>) {
  const Component: ElementType = as ?? 'div';
  return (
    <Component
      data-surface={tone === 'inverse' ? 'inverse' : undefined}
      className={cn('rounded-lg', tones[tone], paddings[padding], className)}
      {...props}
    />
  );
}

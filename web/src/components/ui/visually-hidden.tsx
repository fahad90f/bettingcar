import type { ComponentPropsWithoutRef, ElementType } from 'react';
import { cn } from '@/lib/cn';

type VisuallyHiddenProps<T extends ElementType> = { as?: T } & Omit<
  ComponentPropsWithoutRef<T>,
  'as'
>;

/** Content for screen readers only: it takes no space and cannot be seen. */
export function VisuallyHidden<T extends ElementType = 'span'>({
  as,
  className,
  ...props
}: VisuallyHiddenProps<T>) {
  const Component: ElementType = as ?? 'span';
  return <Component className={cn('sr-only', className)} {...props} />;
}

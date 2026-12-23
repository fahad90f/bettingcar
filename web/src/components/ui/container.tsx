import type { ComponentPropsWithoutRef, ElementType } from 'react';
import { cn } from '@/lib/cn';

const sizes = {
  /** 1360px: catalogue, lot pages, anything photographic. */
  page: 'max-w-[calc(var(--container-page)+2*var(--spacing-margin))]',
  /** 1040px: account, selling and staff pages. */
  content: 'max-w-[calc(var(--container-content)+2*var(--spacing-margin))]',
  /** 720px: help, legal and other long-form text. */
  reading: 'max-w-[calc(var(--container-reading)+2*var(--spacing-margin))]',
  /** 480px: sign-in and other single-column forms. */
  form: 'max-w-[calc(var(--container-form)+2*var(--spacing-margin))]',
} as const;

export type ContainerSize = keyof typeof sizes;

type ContainerProps<T extends ElementType> = {
  as?: T;
  size?: ContainerSize;
} & Omit<ComponentPropsWithoutRef<T>, 'as'>;

/**
 * Centres content and applies the page margin. Every page section sits in one;
 * never set horizontal page padding by hand.
 */
export function Container<T extends ElementType = 'div'>({
  as,
  size = 'page',
  className,
  ...props
}: ContainerProps<T>) {
  const Component: ElementType = as ?? 'div';
  return (
    <Component className={cn('mx-auto w-full px-margin', sizes[size], className)} {...props} />
  );
}

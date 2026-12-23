import type { ComponentPropsWithoutRef } from 'react';
import { cn } from '@/lib/cn';

/**
 * Long-form text: help articles, legal documents, staff guidance. Styles plain
 * HTML (headings, paragraphs, lists, tables, quotes) without any classes on it.
 */
export function Prose({ className, ...props }: ComponentPropsWithoutRef<'div'>) {
  return <div className={cn('prose', className)} {...props} />;
}

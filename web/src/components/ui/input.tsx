'use client';

import type { ComponentPropsWithoutRef, ReactNode, Ref } from 'react';
import { cn } from '@/lib/cn';
import { useFieldControl } from './field';

/** The box shared by Input, Textarea and the Select trigger. */
export const controlClasses = cn(
  'w-full rounded-md border border-control bg-surface text-body text-ink',
  'transition-colors duration-fast hover:border-ink',
  'aria-invalid:border-red-border',
  'disabled:cursor-not-allowed disabled:border-mineral disabled:bg-sunken disabled:text-disabled',
);

export interface InputProps extends Omit<ComponentPropsWithoutRef<'input'>, 'prefix'> {
  /** Fixed text or an icon inside the box, before the value: a currency code, a search icon. */
  leading?: ReactNode;
  /** Fixed text or an icon after the value: a unit such as "km". */
  trailing?: ReactNode;
  ref?: Ref<HTMLInputElement>;
}

/** A single-line text input. Inside a `<Field>` it picks up its label, hint and error. */
export function Input({ leading, trailing, className, type = 'text', ...rest }: InputProps) {
  const props = useFieldControl(rest);

  if (!leading && !trailing) {
    return (
      <input
        type={type}
        className={cn(controlClasses, 'h-10 px-3 pointer-coarse:h-11', className)}
        {...props}
      />
    );
  }

  return (
    <div
      className={cn(
        controlClasses,
        'flex h-10 items-center gap-2 px-3 pointer-coarse:h-11',
        // The wrapper carries the edge and the focus ring; the input inside is bare.
        'has-[input:focus-visible]:outline-2 has-[input:focus-visible]:outline-offset-2 has-[input:focus-visible]:outline-(--ring-color)',
        'has-[input[aria-invalid=true]]:border-red-border',
        'has-[input:disabled]:cursor-not-allowed has-[input:disabled]:border-mineral has-[input:disabled]:bg-sunken',
        className,
      )}
    >
      {leading && <span className="shrink-0 text-small text-graphite select-none">{leading}</span>}
      <input
        type={type}
        className="h-full min-w-0 flex-1 bg-transparent text-body text-ink outline-none disabled:cursor-not-allowed disabled:text-disabled"
        {...props}
      />
      {trailing && (
        <span className="shrink-0 text-small text-graphite select-none">{trailing}</span>
      )}
    </div>
  );
}

export interface TextareaProps extends ComponentPropsWithoutRef<'textarea'> {
  ref?: Ref<HTMLTextAreaElement>;
}

/** A multi-line text input that the user can resize vertically. */
export function Textarea({ className, rows = 4, ...rest }: TextareaProps) {
  const props = useFieldControl(rest);
  return (
    <textarea
      rows={rows}
      className={cn(controlClasses, 'min-h-24 resize-y px-3 py-2', className)}
      {...props}
    />
  );
}

'use client';

import {
  useEffect,
  useRef,
  type ComponentPropsWithoutRef,
  type MouseEvent,
  type ReactNode,
  type Ref,
} from 'react';
import { cn } from '@/lib/cn';
import { announce } from './announcer';
import { buttonClasses, type ButtonStyleOptions } from './button-styles';
import { Spinner } from './spinner';

export type { ButtonSize, ButtonStyleOptions, ButtonVariant } from './button-styles';

export interface ButtonProps extends ComponentPropsWithoutRef<'button'>, ButtonStyleOptions {
  /**
   * Shows a progress ring in place of the label. The button keeps its width, stays
   * focusable, ignores clicks and reports itself as busy.
   */
  loading?: boolean;
  /** Announced to screen readers when loading starts: "Placing your bid". */
  loadingLabel?: string;
  /** An `<Icon>` before or after the label. */
  iconStart?: ReactNode;
  iconEnd?: ReactNode;
  ref?: Ref<HTMLButtonElement>;
}

export function Button({
  variant,
  size,
  fullWidth,
  loading = false,
  loadingLabel = 'Working, please wait',
  iconStart,
  iconEnd,
  type = 'button',
  className,
  children,
  onClick,
  ...props
}: ButtonProps) {
  // Speak when work starts, not when a button happens to be rendered already busy.
  const wasLoading = useRef(loading);
  useEffect(() => {
    if (loading && !wasLoading.current) announce(loadingLabel);
    wasLoading.current = loading;
  }, [loading, loadingLabel]);

  const handleClick = (event: MouseEvent<HTMLButtonElement>) => {
    if (loading) {
      event.preventDefault();
      return;
    }
    onClick?.(event);
  };

  return (
    <button
      type={type}
      aria-busy={loading || undefined}
      aria-disabled={loading || undefined}
      data-loading={loading || undefined}
      className={cn(
        buttonClasses({ variant, size, fullWidth }),
        loading && 'cursor-progress',
        className,
      )}
      onClick={handleClick}
      {...props}
    >
      {/* The label stays in the layout, and in the accessible name, while hidden. */}
      <span className={cn('contents', loading && '[&>*]:opacity-0')}>
        {iconStart}
        <span>{children}</span>
        {iconEnd}
      </span>
      {loading && (
        <span className="absolute inset-0 grid place-items-center">
          <Spinner size={size === 'sm' ? 16 : 20} />
        </span>
      )}
    </button>
  );
}

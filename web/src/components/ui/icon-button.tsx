import type { ComponentPropsWithoutRef, ReactNode, Ref } from 'react';
import { cn } from '@/lib/cn';

const variants = {
  quiet: 'text-ink hover:bg-sunken active:bg-mineral',
  secondary:
    'border border-control bg-surface text-ink hover:border-ink hover:bg-sunken active:bg-mineral',
  /** On dark surfaces and over photographs. */
  inverse: 'bg-inverse text-on-inverse hover:bg-inverse-rule',
} as const;

const sizes = {
  /** 32px visual, 44px hit area. */
  sm: 'size-8 touch-target',
  /** 40px, 44px on touch screens. */
  md: 'size-10 pointer-coarse:size-11',
} as const;

export interface IconButtonProps extends Omit<ComponentPropsWithoutRef<'button'>, 'aria-label'> {
  /** What the button does, in words. Required: an icon alone has no name. */
  label: string;
  /** An `<Icon>`. */
  children: ReactNode;
  variant?: keyof typeof variants;
  size?: keyof typeof sizes;
  ref?: Ref<HTMLButtonElement>;
}

/** A square button that shows only an icon and is named by `label`. */
export function IconButton({
  label,
  variant = 'quiet',
  size = 'md',
  type = 'button',
  className,
  children,
  ...props
}: IconButtonProps) {
  return (
    <button
      type={type}
      aria-label={label}
      title={label}
      className={cn(
        'inline-grid shrink-0 place-items-center rounded-md transition-colors duration-fast',
        'disabled:cursor-not-allowed disabled:opacity-50',
        variants[variant],
        sizes[size],
        className,
      )}
      {...props}
    >
      {children}
    </button>
  );
}

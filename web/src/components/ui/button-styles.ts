import { cn } from '@/lib/cn';

const variants = {
  /** The one main action of a view. */
  primary: 'bg-green text-on-inverse hover:bg-green-hover active:bg-green-active',
  /** Everything else that needs a button. */
  secondary:
    'border border-control bg-surface text-ink hover:border-ink hover:bg-sunken active:bg-mineral',
  /** Low-emphasis actions inside dense interfaces. */
  quiet: 'text-green hover:bg-green-tint active:bg-green-tint',
  /** Destructive actions, after a confirmation. */
  danger: 'bg-red text-white hover:bg-red-hover active:bg-red-hover',
} as const;

const sizes = {
  /** 32px: tables and toolbars. */
  sm: 'h-8 gap-1.5 px-3 text-small',
  /** 40px, 44px on touch screens. */
  md: 'h-10 gap-2 px-4 text-small pointer-coarse:h-11',
  /** 48px: the primary action of a page or dialog. */
  lg: 'h-12 gap-2 px-6 text-body',
} as const;

export type ButtonVariant = keyof typeof variants;
export type ButtonSize = keyof typeof sizes;

export interface ButtonStyleOptions {
  variant?: ButtonVariant;
  size?: ButtonSize;
  fullWidth?: boolean;
}

/** Class names shared by `<Button>` and `<LinkButton>`. */
export function buttonClasses({ variant = 'primary', size = 'md', fullWidth }: ButtonStyleOptions) {
  return cn(
    'relative inline-flex shrink-0 items-center justify-center rounded-md font-medium whitespace-nowrap',
    'transition-colors duration-fast select-none',
    'disabled:cursor-not-allowed disabled:opacity-50',
    variants[variant],
    sizes[size],
    fullWidth && 'w-full',
  );
}

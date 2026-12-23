import type { ComponentPropsWithoutRef, ElementType } from 'react';
import { cn } from '@/lib/cn';

const headingSizes = {
  /** Feature titles: one per page at most. 32px on phones to 56px. */
  display: 'font-serif text-display font-normal',
  /** Page titles. 28px to 40px. */
  'title-1': 'font-serif text-title-1 font-normal',
  /** Section titles. 22px to 28px. */
  'title-2': 'font-serif text-title-2 font-medium',
  /** Card and panel titles. 20px. */
  'title-3': 'font-serif text-title-3 font-semibold',
  /** Interface headings inside forms, tables and panels. 16px. */
  heading: 'font-sans text-body font-semibold',
  /** Group labels. 14px. */
  subheading: 'font-sans text-small font-semibold',
} as const;

export type HeadingSize = keyof typeof headingSizes;

const defaultSizes: Record<1 | 2 | 3 | 4, HeadingSize> = {
  1: 'title-1',
  2: 'title-2',
  3: 'title-3',
  4: 'heading',
};

interface HeadingProps extends ComponentPropsWithoutRef<'h2'> {
  /** The heading level in the document outline. Independent of how large it looks. */
  level: 1 | 2 | 3 | 4;
  /** Visual size; defaults to the natural size for the level. */
  size?: HeadingSize;
}

/** A heading whose outline level and visual size are chosen separately. */
export function Heading({ level, size, className, ...props }: HeadingProps) {
  const Component = `h${level}` as const;
  return (
    <Component
      className={cn('text-ink', headingSizes[size ?? defaultSizes[level]], className)}
      {...props}
    />
  );
}

const textSizes = {
  /** Introductions under a title. 18px. */
  lead: 'text-lead',
  /** Running text. 16px. */
  body: 'text-body',
  /** Labels and supporting detail. 14px. */
  small: 'text-small',
  /** Captions and footnotes. 12px; never for running text. */
  micro: 'text-micro',
} as const;

const textTones = {
  default: 'text-ink',
  muted: 'text-graphite',
  green: 'text-green',
  attention: 'text-amber',
  error: 'text-red',
  inverse: 'text-on-inverse',
  'inverse-muted': 'text-on-inverse-muted',
  inherit: '',
} as const;

type TextProps<T extends ElementType> = {
  as?: T;
  size?: keyof typeof textSizes;
  tone?: keyof typeof textTones;
  weight?: 'regular' | 'medium' | 'semibold';
  /** Fixed-width digits, for money, times and counts. */
  tabular?: boolean;
} & Omit<ComponentPropsWithoutRef<T>, 'as'>;

const weights = {
  regular: 'font-normal',
  medium: 'font-medium',
  semibold: 'font-semibold',
} as const;

/** Body text from the type scale. Renders a paragraph unless `as` says otherwise. */
export function Text<T extends ElementType = 'p'>({
  as,
  size = 'body',
  tone = 'default',
  weight,
  tabular = false,
  className,
  ...props
}: TextProps<T>) {
  const Component: ElementType = as ?? 'p';
  return (
    <Component
      className={cn(
        textSizes[size],
        textTones[tone],
        weight && weights[weight],
        tabular && 'tabular',
        className,
      )}
      {...props}
    />
  );
}

/** Small uppercase label above a title or a group: "Lot 024", "Specification". */
export function Eyebrow({ className, ...props }: ComponentPropsWithoutRef<'p'>) {
  return <p className={cn('eyebrow text-graphite', className)} {...props} />;
}

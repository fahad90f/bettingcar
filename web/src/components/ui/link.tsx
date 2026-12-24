import NextLink from 'next/link';
import { ArrowUpRight } from 'lucide-react';
import type { ComponentPropsWithoutRef, ReactNode } from 'react';
import { cn } from '@/lib/cn';
import { buttonClasses, type ButtonStyleOptions } from './button-styles';
import { Icon } from './icon';

type NextLinkProps = ComponentPropsWithoutRef<typeof NextLink>;

const newTab = { target: '_blank', rel: 'noopener noreferrer' } as const;

function NewTabHint() {
  // The space is inside, or the underline of the link would run on under it.
  return <span className="sr-only">{' (opens in a new tab)'}</span>;
}

export interface LinkButtonProps extends NextLinkProps, ButtonStyleOptions {
  iconStart?: ReactNode;
  iconEnd?: ReactNode;
  /** Open in a new tab, for links that leave the site. */
  external?: boolean;
}

/** A navigation link that looks like a button. Use `<Button>` for actions. */
export function LinkButton({
  variant,
  size,
  fullWidth,
  iconStart,
  iconEnd,
  external = false,
  className,
  children,
  ...props
}: LinkButtonProps) {
  return (
    <NextLink
      className={cn(buttonClasses({ variant, size, fullWidth }), className)}
      {...(external ? newTab : {})}
      {...props}
    >
      {iconStart}
      <span>{children}</span>
      {iconEnd}
      {external && <NewTabHint />}
    </NextLink>
  );
}

const textLinkVariants = {
  /** Underlined; the default wherever a link sits inside text. */
  inline:
    'text-green underline decoration-1 underline-offset-[0.2em] hover:text-green-hover hover:decoration-2',
  /** No underline until hover; only in navigation and link lists, where position says "link". */
  quiet: 'text-ink hover:text-green hover:underline hover:underline-offset-[0.2em]',
  /** For dark surfaces. */
  inverse: 'text-on-inverse underline decoration-1 underline-offset-[0.2em] hover:decoration-2',
} as const;

export interface TextLinkProps extends NextLinkProps {
  variant?: keyof typeof textLinkVariants;
  /** Open in a new tab and show the outbound arrow. */
  external?: boolean;
}

/** A text link. Internal navigation is prefetched; external links say they open a new tab. */
export function TextLink({
  variant = 'inline',
  external = false,
  className,
  children,
  ...props
}: TextLinkProps) {
  return (
    <NextLink
      className={cn(
        'rounded-sm transition-colors duration-fast',
        textLinkVariants[variant],
        className,
      )}
      {...(external ? newTab : {})}
      {...props}
    >
      {children}
      {external && (
        <>
          <Icon icon={ArrowUpRight} size="sm" className="ml-0.5 inline align-[-0.125em]" />
          <NewTabHint />
        </>
      )}
    </NextLink>
  );
}

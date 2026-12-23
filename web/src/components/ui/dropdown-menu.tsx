'use client';

import NextLink from 'next/link';
import { DropdownMenu as MenuPrimitive } from 'radix-ui';
import type { ComponentPropsWithoutRef } from 'react';
import { cn } from '@/lib/cn';
import { floatingClasses } from './floating';

/**
 * A menu of actions behind a button. Not modal: the rest of the page stays in the
 * accessibility tree and keeps scrolling, and a click outside both closes the menu
 * and lands where it was aimed.
 */
export function DropdownMenu({
  modal = false,
  ...props
}: ComponentPropsWithoutRef<typeof MenuPrimitive.Root>) {
  return <MenuPrimitive.Root modal={modal} {...props} />;
}

export const DropdownMenuTrigger = MenuPrimitive.Trigger;

export function DropdownMenuContent({
  className,
  align = 'end',
  sideOffset = 8,
  collisionPadding = 12,
  ...props
}: ComponentPropsWithoutRef<typeof MenuPrimitive.Content>) {
  return (
    <MenuPrimitive.Portal>
      <MenuPrimitive.Content
        align={align}
        sideOffset={sideOffset}
        collisionPadding={collisionPadding}
        className={cn(floatingClasses, 'min-w-48 p-1', className)}
        {...props}
      />
    </MenuPrimitive.Portal>
  );
}

const menuItemClasses = cn(
  'flex min-h-9 w-full cursor-pointer items-center gap-2 rounded-sm px-3 py-1.5 text-small text-ink select-none',
  'pointer-coarse:min-h-11',
  // Keyboard focus keeps the global ring, drawn inside so the menu edge does not clip it.
  'focus-visible:-outline-offset-2 data-highlighted:bg-sunken',
  'data-disabled:cursor-not-allowed data-disabled:text-disabled',
);

export interface DropdownMenuItemProps extends ComponentPropsWithoutRef<typeof MenuPrimitive.Item> {
  /** Renders the item as a link to this path instead of a button. */
  href?: string;
  /** Red text, for the destructive entry of a menu. */
  destructive?: boolean;
}

export function DropdownMenuItem({
  href,
  destructive = false,
  className,
  children,
  ...props
}: DropdownMenuItemProps) {
  const classes = cn(menuItemClasses, destructive && 'text-red', className);
  if (href) {
    return (
      <MenuPrimitive.Item asChild className={classes} {...props}>
        <NextLink href={href}>{children}</NextLink>
      </MenuPrimitive.Item>
    );
  }
  return (
    <MenuPrimitive.Item className={classes} {...props}>
      {children}
    </MenuPrimitive.Item>
  );
}

export function DropdownMenuLabel({
  className,
  ...props
}: ComponentPropsWithoutRef<typeof MenuPrimitive.Label>) {
  return (
    <MenuPrimitive.Label
      className={cn('px-3 pt-2 pb-1 text-small text-graphite', className)}
      {...props}
    />
  );
}

export function DropdownMenuSeparator({
  className,
  ...props
}: ComponentPropsWithoutRef<typeof MenuPrimitive.Separator>) {
  return <MenuPrimitive.Separator className={cn('my-1 h-px bg-mineral', className)} {...props} />;
}

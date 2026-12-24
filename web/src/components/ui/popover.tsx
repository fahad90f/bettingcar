'use client';

import { Popover as PopoverPrimitive } from 'radix-ui';
import type { ComponentPropsWithoutRef } from 'react';
import { cn } from '@/lib/cn';
import { floatingClasses } from './floating';

export const Popover = PopoverPrimitive.Root;
export const PopoverTrigger = PopoverPrimitive.Trigger;
export const PopoverClose = PopoverPrimitive.Close;

/** Free-form content next to its trigger. Not modal: the page stays usable. */
export function PopoverContent({
  className,
  align = 'start',
  sideOffset = 8,
  collisionPadding = 12,
  ...props
}: ComponentPropsWithoutRef<typeof PopoverPrimitive.Content>) {
  return (
    <PopoverPrimitive.Portal>
      <PopoverPrimitive.Content
        align={align}
        sideOffset={sideOffset}
        collisionPadding={collisionPadding}
        className={cn(floatingClasses, 'w-72 max-w-[calc(100vw-1.5rem)] p-4 text-small', className)}
        {...props}
      />
    </PopoverPrimitive.Portal>
  );
}

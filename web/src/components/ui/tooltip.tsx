'use client';

import { Tooltip as TooltipPrimitive } from 'radix-ui';
import type { ComponentPropsWithoutRef, ReactNode } from 'react';

/** Mounted once by the root layout; every `<Tooltip>` needs it above. */
export const TooltipProvider = TooltipPrimitive.Provider;

export interface TooltipProps {
  /** Short plain text. Never the only place a piece of information lives. */
  content: ReactNode;
  /** The element being described; it must be focusable. */
  children: ReactNode;
  side?: ComponentPropsWithoutRef<typeof TooltipPrimitive.Content>['side'];
}

/** A hint shown on hover and on keyboard focus. */
export function Tooltip({ content, children, side = 'top' }: TooltipProps) {
  return (
    <TooltipPrimitive.Root>
      <TooltipPrimitive.Trigger asChild>{children}</TooltipPrimitive.Trigger>
      <TooltipPrimitive.Portal>
        <TooltipPrimitive.Content
          side={side}
          sideOffset={6}
          collisionPadding={8}
          className="z-tooltip max-w-64 rounded-sm bg-inverse px-2.5 py-1.5 text-small text-on-inverse data-[state=closed]:animate-fade-out data-[state=delayed-open]:animate-fade-in"
        >
          {content}
        </TooltipPrimitive.Content>
      </TooltipPrimitive.Portal>
    </TooltipPrimitive.Root>
  );
}

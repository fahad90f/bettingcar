'use client';

import { X } from 'lucide-react';
import { Dialog as DialogPrimitive } from 'radix-ui';
import type { ComponentPropsWithoutRef, CSSProperties, ReactNode } from 'react';
import { cn } from '@/lib/cn';
import { Icon } from './icon';
import { IconButton } from './icon-button';

export const Sheet = DialogPrimitive.Root;
export const SheetTrigger = DialogPrimitive.Trigger;
export const SheetClose = DialogPrimitive.Close;

export interface SheetContentProps extends Omit<
  ComponentPropsWithoutRef<typeof DialogPrimitive.Content>,
  'title'
> {
  /** Names the sheet; always visible. */
  title: ReactNode;
  description?: ReactNode;
  /** Edge the panel slides from on wide screens. Phones always get a bottom sheet. */
  side?: 'right' | 'left';
  closeLabel?: string;
}

/**
 * A panel for filters and navigation: a bottom sheet on phones, a side panel from
 * 768px. Modal, with the same focus handling as Dialog. Use `<DialogBody>` and
 * `<DialogFooter>` for its contents.
 */
export function SheetContent({
  title,
  description,
  side = 'right',
  closeLabel = 'Close',
  className,
  style,
  children,
  ...props
}: SheetContentProps) {
  const offset = { '--sheet-offset': side === 'right' ? '100%' : '-100%' } as CSSProperties;
  return (
    <DialogPrimitive.Portal>
      <DialogPrimitive.Overlay className="fixed inset-0 z-overlay bg-scrim data-[state=closed]:animate-fade-out data-[state=open]:animate-fade-in" />
      <DialogPrimitive.Content
        className={cn(
          'fixed inset-x-0 bottom-0 z-dialog flex max-h-[85dvh] flex-col rounded-t-lg bg-surface text-ink shadow-overlay outline-none',
          'data-[state=closed]:animate-rise-out data-[state=open]:animate-rise-in',
          'md:inset-y-0 md:max-h-none md:w-[26rem] md:max-w-[calc(100vw-3rem)] md:rounded-none',
          'md:data-[state=closed]:animate-slide-out md:data-[state=open]:animate-slide-in',
          side === 'right' ? 'md:right-0 md:left-auto' : 'md:right-auto md:left-0',
          className,
        )}
        style={{ ...offset, ...style }}
        {...(description ? {} : { 'aria-describedby': undefined })}
        {...props}
      >
        <header className="flex items-start justify-between gap-4 border-b border-mineral px-5 py-4 sm:px-6">
          <div className="min-w-0">
            <DialogPrimitive.Title className="font-sans text-body font-semibold text-ink">
              {title}
            </DialogPrimitive.Title>
            {description && (
              <DialogPrimitive.Description className="mt-1 text-small text-graphite">
                {description}
              </DialogPrimitive.Description>
            )}
          </div>
          <DialogPrimitive.Close asChild>
            <IconButton label={closeLabel} size="sm" className="-my-1 -mr-1">
              <Icon icon={X} />
            </IconButton>
          </DialogPrimitive.Close>
        </header>
        {children}
      </DialogPrimitive.Content>
    </DialogPrimitive.Portal>
  );
}

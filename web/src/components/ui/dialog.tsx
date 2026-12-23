'use client';

import { X } from 'lucide-react';
import { AlertDialog as AlertDialogPrimitive, Dialog as DialogPrimitive } from 'radix-ui';
import type { ComponentPropsWithoutRef, ReactNode } from 'react';
import { cn } from '@/lib/cn';
import { Icon } from './icon';
import { IconButton } from './icon-button';

/*
 * Dialog and AlertDialog share one shell: a dimmed page, a centred panel with a
 * title, a body that scrolls when it is long, and a footer that stays in view.
 * Focus is trapped inside while open and returns to the trigger on close.
 */

const overlayClasses = cn(
  'fixed inset-0 z-overlay bg-scrim',
  'data-[state=closed]:animate-fade-out data-[state=open]:animate-fade-in',
);

const widths = { sm: 'max-w-md', md: 'max-w-xl', lg: 'max-w-3xl' } as const;

export type DialogSize = keyof typeof widths;

const panelClasses = (size: DialogSize) =>
  cn(
    'fixed top-1/2 left-1/2 z-dialog flex max-h-[calc(100dvh-2rem)] w-[calc(100vw-2rem)] -translate-x-1/2 -translate-y-1/2 flex-col',
    'rounded-lg bg-surface text-ink shadow-overlay outline-none',
    'data-[state=closed]:animate-pop-out data-[state=open]:animate-pop-in',
    widths[size],
  );

const titleClasses = 'font-serif text-title-3 font-semibold text-ink';
const descriptionClasses = 'mt-1 text-small text-graphite';

export const Dialog = DialogPrimitive.Root;
export const DialogTrigger = DialogPrimitive.Trigger;
export const DialogClose = DialogPrimitive.Close;

export interface DialogContentProps extends Omit<
  ComponentPropsWithoutRef<typeof DialogPrimitive.Content>,
  'title'
> {
  /** Names the dialog; always visible. */
  title: ReactNode;
  /** One or two sentences under the title, announced with it. */
  description?: ReactNode;
  size?: DialogSize;
  /** Label of the close button. */
  closeLabel?: string;
  /**
   * Leave out the close button, for the moments when the dialog cannot be dismissed
   * (an irreversible request is in flight). Prevent Escape with `onEscapeKeyDown` too.
   */
  hideClose?: boolean;
}

/** The dialog panel. Put a `<DialogBody>` and, for actions, a `<DialogFooter>` inside. */
export function DialogContent({
  title,
  description,
  size = 'md',
  closeLabel = 'Close',
  hideClose = false,
  className,
  children,
  ...props
}: DialogContentProps) {
  return (
    <DialogPrimitive.Portal>
      <DialogPrimitive.Overlay className={overlayClasses} />
      <DialogPrimitive.Content
        className={cn(panelClasses(size), className)}
        {...(description ? {} : { 'aria-describedby': undefined })}
        {...props}
      >
        <header className="flex items-start justify-between gap-4 px-5 pt-5 pb-4 sm:px-6">
          <div className="min-w-0">
            <DialogPrimitive.Title className={titleClasses}>{title}</DialogPrimitive.Title>
            {description && (
              <DialogPrimitive.Description className={descriptionClasses}>
                {description}
              </DialogPrimitive.Description>
            )}
          </div>
          {!hideClose && (
            <DialogPrimitive.Close asChild>
              <IconButton label={closeLabel} size="sm" className="-mt-1 -mr-1">
                <Icon icon={X} />
              </IconButton>
            </DialogPrimitive.Close>
          )}
        </header>
        {children}
      </DialogPrimitive.Content>
    </DialogPrimitive.Portal>
  );
}

/** The scrolling region of a dialog or sheet. */
export function DialogBody({ className, ...props }: ComponentPropsWithoutRef<'div'>) {
  return (
    <div
      className={cn(
        'min-h-0 flex-1 overflow-y-auto overscroll-contain px-5 pb-5 sm:px-6',
        className,
      )}
      {...props}
    />
  );
}

/**
 * Actions, pinned to the bottom edge. Put the main action last: on phones the buttons
 * stack with the main action on top, on wider screens they sit right-aligned.
 */
export function DialogFooter({ className, ...props }: ComponentPropsWithoutRef<'div'>) {
  return (
    <footer
      className={cn(
        'flex flex-col-reverse gap-3 border-t border-mineral px-5 py-4 sm:flex-row sm:justify-end sm:px-6',
        className,
      )}
      {...props}
    />
  );
}

export const AlertDialog = AlertDialogPrimitive.Root;
export const AlertDialogTrigger = AlertDialogPrimitive.Trigger;
/** Wraps the button that confirms. Use `asChild` with a `<Button>`. */
export const AlertDialogAction = AlertDialogPrimitive.Action;
/** Wraps the button that backs out; it receives focus when the dialog opens. */
export const AlertDialogCancel = AlertDialogPrimitive.Cancel;

export interface AlertDialogContentProps extends Omit<
  ComponentPropsWithoutRef<typeof AlertDialogPrimitive.Content>,
  'title'
> {
  /** The question being asked: "Withdraw this listing?" */
  title: ReactNode;
  /** What will happen, in plain words. Required: the user is deciding on this text. */
  description: ReactNode;
  size?: DialogSize;
}

/**
 * A confirmation that interrupts: it cannot be dismissed by clicking outside, and
 * the choice is made with an `<AlertDialogCancel>` and an `<AlertDialogAction>`
 * inside a `<DialogFooter>`.
 */
export function AlertDialogContent({
  title,
  description,
  size = 'sm',
  className,
  children,
  ...props
}: AlertDialogContentProps) {
  return (
    <AlertDialogPrimitive.Portal>
      <AlertDialogPrimitive.Overlay className={overlayClasses} />
      <AlertDialogPrimitive.Content className={cn(panelClasses(size), className)} {...props}>
        <header className="px-5 pt-5 pb-5 sm:px-6">
          <AlertDialogPrimitive.Title className={titleClasses}>{title}</AlertDialogPrimitive.Title>
          <AlertDialogPrimitive.Description className={cn(descriptionClasses, 'text-body')}>
            {description}
          </AlertDialogPrimitive.Description>
        </header>
        {children}
      </AlertDialogPrimitive.Content>
    </AlertDialogPrimitive.Portal>
  );
}

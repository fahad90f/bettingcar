'use client';

import { X } from 'lucide-react';
import { Toast as ToastPrimitive } from 'radix-ui';
import { useSyncExternalStore, type ReactNode } from 'react';
import { cn } from '@/lib/cn';
import { Icon } from './icon';
import { IconButton } from './icon-button';
import { StatusLabel, type StatusTone } from './status-label';

/*
 * Brief confirmations ("Added to your watchlist"). Call `toast()` from any client
 * code; <ToastRegion>, mounted once by the root layout, shows and announces it.
 *
 * Toasts are polite: they wait for the screen reader to finish. Do not use one for
 * an error the user must act on or for anything about money; put those in the page
 * with <Notice> or <FormErrorSummary>.
 */

export interface ToastOptions {
  title: string;
  description?: ReactNode;
  /** Sets the marker and its word. Default "success". */
  tone?: 'success' | 'info' | 'attention';
  /** Milliseconds on screen. Default 6000. */
  duration?: number;
}

interface ToastEntry extends ToastOptions {
  id: number;
}

const tones: Record<NonNullable<ToastOptions['tone']>, { tone: StatusTone; word: string }> = {
  success: { tone: 'positive', word: 'Done' },
  info: { tone: 'neutral', word: 'Note' },
  attention: { tone: 'attention', word: 'Attention' },
};

let entries: readonly ToastEntry[] = [];
let nextId = 1;
const listeners = new Set<() => void>();
const noToasts: readonly ToastEntry[] = [];

function publish(next: readonly ToastEntry[]): void {
  entries = next;
  for (const listener of listeners) listener();
}

function subscribe(listener: () => void): () => void {
  listeners.add(listener);
  return () => listeners.delete(listener);
}

/** Shows a toast. Returns a function that dismisses it early. */
export function toast(options: ToastOptions): () => void {
  const id = nextId++;
  publish([...entries, { ...options, id }]);
  return () => dismiss(id);
}

function dismiss(id: number): void {
  publish(entries.filter((entry) => entry.id !== id));
}

export interface ToastRegionProps {
  /** Announced when focus moves to the region (F8). */
  label?: string;
}

/** The live region that renders toasts. Mount exactly once, in the root layout. */
export function ToastRegion({ label = 'Notifications' }: ToastRegionProps) {
  const toasts = useSyncExternalStore(
    subscribe,
    () => entries,
    () => noToasts,
  );

  return (
    <ToastPrimitive.Provider label={label} duration={6000} swipeDirection="right">
      {toasts.map(({ id, title, description, tone = 'success', duration }) => (
        <ToastPrimitive.Root
          key={id}
          type="background"
          duration={duration}
          onOpenChange={(open) => {
            if (!open) dismiss(id);
          }}
          className={cn(
            'flex items-start gap-3 rounded-md border border-mineral bg-surface p-4 text-ink shadow-overlay',
            'data-[state=closed]:animate-fade-out data-[state=open]:animate-pop-in',
            'data-[swipe=move]:translate-x-(--radix-toast-swipe-move-x)',
          )}
        >
          <div className="min-w-0 flex-1">
            <StatusLabel tone={tones[tone].tone} className="text-graphite">
              {tones[tone].word}
            </StatusLabel>
            <ToastPrimitive.Title className="mt-1 text-small font-semibold">
              {title}
            </ToastPrimitive.Title>
            {description && (
              <ToastPrimitive.Description className="mt-0.5 text-small text-graphite">
                {description}
              </ToastPrimitive.Description>
            )}
          </div>
          <ToastPrimitive.Close asChild>
            <IconButton label="Dismiss" size="sm" className="-mt-1 -mr-1">
              <Icon icon={X} size="sm" />
            </IconButton>
          </ToastPrimitive.Close>
        </ToastPrimitive.Root>
      ))}
      <ToastPrimitive.Viewport className="fixed right-0 bottom-0 z-toast flex w-full max-w-md flex-col gap-2 p-4 outline-none sm:p-6" />
    </ToastPrimitive.Provider>
  );
}

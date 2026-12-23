import { CircleAlert, CircleCheck, Info, TriangleAlert, type LucideIcon } from 'lucide-react';
import type { ReactNode } from 'react';
import { cn } from '@/lib/cn';
import { Icon } from './icon';

interface ToneStyle {
  box: string;
  icon: string;
  glyph: LucideIcon;
  /** Read out before the title so the tone does not depend on colour or the icon. */
  word: string;
}

const tones: Record<'info' | 'success' | 'attention' | 'error', ToneStyle> = {
  info: { box: 'border-mineral bg-sunken', icon: 'text-graphite', glyph: Info, word: 'Note' },
  success: {
    box: 'border-green-border bg-green-tint',
    icon: 'text-green',
    glyph: CircleCheck,
    word: 'Success',
  },
  attention: {
    box: 'border-amber-border bg-amber-tint',
    icon: 'text-amber',
    glyph: TriangleAlert,
    word: 'Attention',
  },
  error: {
    box: 'border-red-border bg-red-tint',
    icon: 'text-red',
    glyph: CircleAlert,
    word: 'Error',
  },
};

export interface NoticeProps {
  tone?: keyof typeof tones;
  title?: ReactNode;
  children?: ReactNode;
  /** Buttons or links that resolve the notice, shown under the text. */
  actions?: ReactNode;
  /**
   * Announce the notice when it appears after the page has loaded: "polite" for
   * outcomes, "assertive" for errors that block the user. Leave unset for notices
   * that are part of the page from the start.
   */
  live?: 'polite' | 'assertive';
  className?: string;
}

/** An inline message. Amber is for attention, red for errors; both come with words. */
export function Notice({ tone = 'info', title, children, actions, live, className }: NoticeProps) {
  const style = tones[tone];
  return (
    <div
      role={live === 'assertive' ? 'alert' : live === 'polite' ? 'status' : undefined}
      className={cn('flex gap-3 rounded-md border p-4 text-ink', style.box, className)}
    >
      <Icon icon={style.glyph} className={cn('mt-0.5', style.icon)} />
      <div className="min-w-0 flex-1 text-small">
        <span className="sr-only">{style.word}:</span>{' '}
        {title && <p className="text-body font-semibold">{title}</p>}
        {children && <div className={cn(title && 'mt-1')}>{children}</div>}
        {actions && <div className="mt-3 flex flex-wrap gap-3">{actions}</div>}
      </div>
    </div>
  );
}

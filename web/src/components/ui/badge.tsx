import type { ComponentPropsWithoutRef } from 'react';
import { cn } from '@/lib/cn';

const tones = {
  neutral: 'bg-sunken text-ink',
  outline: 'border border-control text-ink',
  green: 'bg-green-tint text-green',
  amber: 'bg-amber-tint text-amber',
  red: 'bg-red-tint text-red',
  inverse: 'bg-inverse text-on-inverse',
} as const;

export interface BadgeProps extends ComponentPropsWithoutRef<'span'> {
  tone?: keyof typeof tones;
}

/** A short label attached to something else: "No reserve", "Demo", "New". */
export function Badge({ tone = 'neutral', className, ...props }: BadgeProps) {
  return (
    <span
      className={cn(
        'inline-flex h-6 items-center rounded-sm px-2 text-micro font-semibold whitespace-nowrap',
        tones[tone],
        className,
      )}
      {...props}
    />
  );
}

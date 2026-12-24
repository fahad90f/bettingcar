import type { LucideIcon } from 'lucide-react';
import { cn } from '@/lib/cn';

const sizes = { sm: 16, md: 20, lg: 24, xl: 32 } as const;

export type IconSize = keyof typeof sizes;

interface IconProps {
  /** A lucide icon component: `import { Gavel } from 'lucide-react'`. */
  icon: LucideIcon;
  /** 16, 20 (default), 24 or 32 pixels. */
  size?: IconSize;
  /** Makes the icon meaningful to assistive technology. Omit when text beside it says the same. */
  label?: string;
  className?: string;
}

/**
 * The only way icons are drawn: lucide outlines at a 1.5px stroke, in four sizes.
 * The stroke stays 1.5px at every size so icons match the interface's fine rules.
 */
export function Icon({ icon: Glyph, size = 'md', label, className }: IconProps) {
  return (
    <Glyph
      size={sizes[size]}
      strokeWidth={1.5}
      absoluteStrokeWidth
      className={cn('shrink-0', className)}
      {...(label ? { role: 'img', 'aria-label': label } : { 'aria-hidden': true })}
    />
  );
}

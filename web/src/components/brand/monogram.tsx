import { brand } from '@/config/market';
import { cn } from '@/lib/cn';
import { brandArtwork } from './brand-paths';

const { mark } = brandArtwork;

export interface MonogramProps {
  /** Height in pixels; the width follows the artwork. Default 24. */
  size?: number;
  /**
   * `plain` draws the leaf in the current text colour. `tile` sets it in the page
   * colour on a deep green square, as in the app icon.
   */
  variant?: 'plain' | 'tile';
  /** Decorative by default. Pass true when the monogram stands alone as the brand name. */
  labelled?: boolean;
  className?: string;
}

/**
 * The brand symbol on its own: favicons, tight spaces, the photograph fallback.
 * Below 40px the veins are left out so the shape stays open.
 */
export function Monogram({
  size = 24,
  variant = 'plain',
  labelled = false,
  className,
}: MonogramProps) {
  const accessibility = labelled
    ? ({ role: 'img', 'aria-label': brand.name } as const)
    : ({ 'aria-hidden': true } as const);

  if (variant === 'tile') {
    const symbolHeight = 0.68 * 64;
    const scale = symbolHeight / mark.height;
    const x = (64 - mark.width * scale) / 2;
    const y = (64 - symbolHeight) / 2;
    return (
      <svg
        viewBox="0 0 64 64"
        width={size}
        height={size}
        className={cn('shrink-0', className)}
        {...accessibility}
      >
        <rect width="64" height="64" rx="14" className="fill-green" />
        <svg x={x} y={y} width={mark.width * scale} height={symbolHeight} viewBox={mark.viewBox}>
          <path d={size >= 56 ? mark.detailed : mark.simple} className="fill-page" />
        </svg>
      </svg>
    );
  }

  return (
    <svg
      viewBox={mark.viewBox}
      width={(mark.width / mark.height) * size}
      height={size}
      fill="currentColor"
      className={cn('shrink-0', className)}
      {...accessibility}
    >
      <path d={size >= 40 ? mark.detailed : mark.simple} />
    </svg>
  );
}

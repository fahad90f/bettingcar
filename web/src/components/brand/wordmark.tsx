import { cn } from '@/lib/cn';
import { brandArtwork } from './brand-paths';

const { mark, compact, full } = brandArtwork;

const tones = {
  /** Green leaf, ink lettering: for light surfaces. */
  default: { mark: 'fill-green', name: 'fill-ink', detail: 'fill-graphite', rule: 'fill-control' },
  /** Everything in the light text colour: for dark surfaces. */
  inverse: {
    mark: 'fill-on-inverse',
    name: 'fill-on-inverse',
    detail: 'fill-on-inverse-muted',
    rule: 'fill-on-inverse-muted',
  },
  /** One colour, inherited from the surrounding text: for print and special cases. */
  mono: {
    mark: 'fill-current',
    name: 'fill-current',
    detail: 'fill-current',
    rule: 'fill-current',
  },
} as const;

export interface WordmarkProps {
  /** Height in pixels, including the leaf's stem. Minimum 24; default 28. */
  height?: number;
  /**
   * `compact` is the leaf and the short name. `full` adds the descriptor on the same
   * line and needs a height of 28px or more to stay legible.
   */
  variant?: 'compact' | 'full';
  tone?: keyof typeof tones;
  /**
   * Give the lockup the baseline of its lettering instead of its bottom edge, so that
   * in a baseline-aligned row the name sits on the same line as the text beside it.
   * The leaf's stem then hangs below the box, like a descender.
   */
  alignBaseline?: boolean;
  className?: string;
}

/**
 * The brand wordmark. The lettering is vector outlines generated from the brand
 * name in config/market.json (`pnpm brand:generate`), so it never depends on a font
 * having loaded. Screen readers hear the full brand name.
 */
export function Wordmark({
  height = 28,
  variant = 'compact',
  tone = 'default',
  alignBaseline = false,
  className,
}: WordmarkProps) {
  const art = variant === 'full' ? full : compact;
  const fill = tones[tone];
  // The cap height is about 72% of the lockup height; below ~28px of leaf the veins close up.
  const leaf = height >= 40 ? mark.detailed : mark.simple;
  const artwork = (
    <svg
      role="img"
      aria-label={brandArtwork.label}
      viewBox={art.viewBox}
      width={Math.round((art.width / art.height) * height * 100) / 100}
      height={height}
      className={alignBaseline ? 'inline align-baseline' : cn('shrink-0', className)}
      // An inline image sits with its bottom margin edge on the baseline; pulling
      // that edge up by the stem's depth puts the lettering on the line instead.
      style={alignBaseline ? { marginBottom: -descentOf(art, height) } : undefined}
    >
      <path d={leaf} transform={art.markTransform} className={fill.mark} />
      <path d={art.name.d} transform={art.name.transform} className={fill.name} />
      {variant === 'full' && (
        <>
          <rect {...full.rule} className={fill.rule} />
          <path
            d={full.descriptor.d}
            transform={full.descriptor.transform}
            className={fill.detail}
          />
        </>
      )}
    </svg>
  );

  if (!alignBaseline) return artwork;
  // A line box with no text of its own: its baseline is the artwork's.
  return (
    <span className={cn('inline-block shrink-0 text-[0px] leading-none', className)}>
      {artwork}
    </span>
  );
}

function descentOf(art: { baseline: number; height: number }, height: number): number {
  return Math.round((1 - art.baseline / art.height) * height * 100) / 100;
}

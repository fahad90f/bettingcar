import type { Schema } from '@/lib/api/types';

export type MediaSource = Schema<'MediaSource'>;

/** The fields of the API's MediaImage that <VehicleImage> draws from. */
export type VehicleImageData = Pick<
  Schema<'MediaImage'>,
  'alt' | 'placeholder_color' | 'is_illustrative' | 'credit' | 'sources'
>;

/**
 * Chooses the rendition for a requested width: the narrowest one that is at least
 * that wide, or the widest available. `sources` need not be sorted.
 */
export function pickSource(
  sources: readonly MediaSource[],
  width: number,
): MediaSource | undefined {
  let best: MediaSource | undefined;
  let widest: MediaSource | undefined;
  for (const source of sources) {
    if (!widest || source.width > widest.width) widest = source;
    if (source.width >= width && (!best || source.width < best.width)) best = source;
  }
  return best ?? widest;
}

const HEX_COLOUR = /^#[0-9a-f]{6}$/i;

/** The placeholder colour if it is a plain hex value; nothing else may reach a style. */
export function safePlaceholderColor(value: string | null | undefined): string | undefined {
  return value && HEX_COLOUR.test(value) ? value : undefined;
}

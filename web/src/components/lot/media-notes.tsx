import { TextLink } from '@/components/ui/link';
import type { Schema } from '@/lib/api/types';
import { cn } from '@/lib/cn';

/** Said wherever a demo image is shown large: what it is, and what it is not. */
export const ILLUSTRATIVE_NOTE =
  'Illustrative demo image. It shows a similar vehicle and is not evidence of the condition of this one.';

/** Only web addresses become links; anything else in the data stays plain text. */
function webAddress(value: string | null): string | null {
  if (!value) return null;
  try {
    const url = new URL(value);
    return url.protocol === 'https:' || url.protocol === 'http:' ? url.href : null;
  } catch {
    return null;
  }
}

export interface MediaNotesProps {
  image: Pick<Schema<'MediaImage'>, 'is_illustrative' | 'credit'>;
  /** `inverse` for the dark surface of the full-screen view. */
  surface?: 'page' | 'inverse';
  className?: string;
}

/**
 * The small print under an image: that it is illustrative, when it is, and who made
 * it under which licence. Renders nothing for a seller's own photograph.
 */
export function MediaNotes({ image, surface = 'page', className }: MediaNotesProps) {
  const { credit } = image;
  if (!image.is_illustrative && !credit) return null;
  const source = webAddress(credit?.source_url ?? null);

  return (
    <p
      className={cn(
        'text-small',
        surface === 'inverse' ? 'text-on-inverse-muted' : 'text-graphite',
        className,
      )}
    >
      {image.is_illustrative && <span data-illustrative-note>{ILLUSTRATIVE_NOTE} </span>}
      {credit && (
        <span>
          {image.is_illustrative ? 'Illustration' : 'Photograph'}: {credit.author}. {credit.license}
          .
          {source && (
            <>
              {' '}
              <TextLink
                href={source}
                external
                variant={surface === 'inverse' ? 'inverse' : 'inline'}
              >
                Source
              </TextLink>
            </>
          )}
        </span>
      )}
    </p>
  );
}

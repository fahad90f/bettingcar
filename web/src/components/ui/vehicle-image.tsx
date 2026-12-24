'use client';

import Image, { type ImageLoader } from 'next/image';
import { useState } from 'react';
import { Monogram } from '@/components/brand/monogram';
import { cn } from '@/lib/cn';
import { pickSource, safePlaceholderColor, type VehicleImageData } from './vehicle-image.logic';

const ratios = {
  '3:2': 'aspect-3/2',
  '4:3': 'aspect-4/3',
  '16:9': 'aspect-video',
  '1:1': 'aspect-square',
  /** No ratio of its own: the frame fills a container that the caller has sized. */
  container: 'size-full',
} as const;

export type VehicleImageRatio = keyof typeof ratios;

const fits = {
  /** Fills the frame and crops what does not fit: cards and thumbnails. */
  cover: 'object-cover',
  /** Shows the whole picture inside the frame: wherever it is being inspected. */
  contain: 'object-contain',
} as const;

export type VehicleImageFit = keyof typeof fits;

export interface VehicleImageProps {
  /** A MediaImage from the API. null or undefined shows the fallback. */
  image: VehicleImageData | null | undefined;
  /**
   * The box the photograph is drawn in. It is reserved before the image loads.
   * Default 3:2; `container` fills a parent that has a size of its own.
   */
  ratio?: VehicleImageRatio;
  /**
   * `cover` (default) crops the photograph to the frame. `contain` never crops, for
   * galleries and anywhere else the picture is evidence.
   */
  fit?: VehicleImageFit;
  /**
   * How wide the image is drawn at each viewport width, as for the HTML `sizes`
   * attribute. The default suits a catalogue card; pass the real layout so that
   * browsers download the right rendition.
   */
  sizes?: string;
  /** For the one image that is the main content above the fold: loads it eagerly, at high priority. */
  priority?: boolean;
  /** Overrides the image's own text alternative. "" hides a purely decorative repeat. */
  alt?: string;
  /**
   * Where a demo image says that it is one: over its `bottom` (default) or `top` left
   * corner. `beside` draws nothing on the picture and is only for a frame whose
   * caller prints the same label next to it, in view whenever the picture is: a row
   * of thumbnails under a statement that covers all of them.
   */
  illustrativeLabel?: IllustrativeLabelPlacement;
  /** Print the photographer and licence under the image when the image carries a credit. */
  showCredit?: boolean;
  /** Square corners, for images that run to the edge of their container. */
  square?: boolean;
  className?: string;
}

const DEFAULT_SIZES = '(min-width: 1280px) 30vw, (min-width: 768px) 45vw, 100vw';

function Fallback() {
  return (
    <div
      role="img"
      aria-label="Photograph not available"
      className="absolute inset-0 grid place-items-center bg-sunken text-graphite"
    >
      <div className="flex flex-col items-center gap-3 px-4 text-center">
        <Monogram size={28} className="text-control" />
        <p aria-hidden="true" className="hidden text-small @[11rem]:block">
          Photograph not available
        </p>
      </div>
    </div>
  );
}

const labelCorners = {
  /** The default: over the lower left corner. */
  bottom: 'bottom-2 left-2',
  /** For a picture shown whole whose lower edge carries a caption of its own. */
  top: 'top-2 left-2',
} as const;

export type IllustrativeLabelPlacement = keyof typeof labelCorners | 'beside';

/**
 * Says that the picture is not of the car on sale. The wording shortens with the
 * frame, down to one word on a thumbnail; the full phrase is always what is read out.
 */
function IllustrativeLabel({ corner }: { corner: keyof typeof labelCorners }) {
  return (
    <p
      className={cn(
        'absolute rounded-sm bg-inverse px-2 py-1 text-micro font-medium text-on-inverse',
        labelCorners[corner],
      )}
    >
      <span className="@max-[9rem]:sr-only">Illustrative</span>{' '}
      <span className="@max-[15rem]:sr-only">demo image</span>
      <span aria-hidden="true" className="hidden @max-[9rem]:inline">
        Demo
      </span>
    </p>
  );
}

/**
 * A vehicle photograph. The frame has a fixed aspect ratio and shows the image's
 * placeholder colour until it arrives, so nothing shifts. A missing or broken image
 * becomes a quiet panel that says so. Demo imagery is always labelled.
 */
export function VehicleImage({
  image,
  ratio = '3:2',
  fit = 'cover',
  sizes = DEFAULT_SIZES,
  priority = false,
  alt,
  illustrativeLabel = 'bottom',
  showCredit = false,
  square = false,
  className,
}: VehicleImageProps) {
  const [failedSrc, setFailedSrc] = useState<string | null>(null);

  const sources = image?.sources ?? [];
  const largest = pickSource(sources, Number.POSITIVE_INFINITY);
  const usable = image && largest && failedSrc !== largest.url;
  // The loader chooses among the API's renditions by width and ignores `src`, which
  // is therefore only a stable name for the picture.
  const loader: ImageLoader = ({ width }) => pickSource(sources, width)?.url ?? '';

  const frame = (
    <div
      className={cn(
        '@container relative overflow-hidden bg-sunken',
        ratios[ratio],
        !square && 'rounded-lg',
        !showCredit && className,
      )}
      style={
        // A picture shown whole may leave part of the frame bare, which stays neutral.
        usable && fit === 'cover'
          ? { backgroundColor: safePlaceholderColor(image.placeholder_color) }
          : undefined
      }
    >
      {usable ? (
        <>
          {/* The intrinsic size of the largest rendition is stated on the element; the
              frame, not the image, decides how large it is drawn. */}
          <Image
            src={`rendition:${largest.url}`}
            loader={loader}
            alt={alt ?? image.alt}
            width={largest.width}
            height={largest.height}
            sizes={sizes}
            loading={priority ? 'eager' : 'lazy'}
            fetchPriority={priority ? 'high' : undefined}
            className={cn('absolute inset-0 size-full', fits[fit])}
            onError={() => setFailedSrc(largest.url)}
          />
          {image.is_illustrative && illustrativeLabel !== 'beside' && (
            <IllustrativeLabel corner={illustrativeLabel} />
          )}
        </>
      ) : (
        <Fallback />
      )}
    </div>
  );

  if (!showCredit) return frame;

  const credit = usable ? image.credit : null;
  return (
    <figure className={className}>
      {frame}
      {credit && (
        <figcaption className="mt-2 text-micro text-graphite">
          Photograph: {credit.author}, {credit.license}
        </figcaption>
      )}
    </figure>
  );
}

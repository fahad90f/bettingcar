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
} as const;

export type VehicleImageRatio = keyof typeof ratios;

export interface VehicleImageProps {
  /** A MediaImage from the API. null or undefined shows the fallback. */
  image: VehicleImageData | null | undefined;
  /** The box the photograph is cropped into. It is reserved before the image loads. Default 3:2. */
  ratio?: VehicleImageRatio;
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

/**
 * Says that the picture is not of the car on sale. The wording shortens with the
 * frame, down to one word on a thumbnail; the full phrase is always what is read out.
 */
function IllustrativeLabel() {
  return (
    <p className="absolute bottom-2 left-2 rounded-sm bg-inverse px-2 py-1 text-micro font-medium text-on-inverse">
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
  sizes = DEFAULT_SIZES,
  priority = false,
  alt,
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
        usable ? { backgroundColor: safePlaceholderColor(image.placeholder_color) } : undefined
      }
    >
      {usable ? (
        <>
          <Image
            src={`rendition:${largest.url}`}
            loader={loader}
            alt={alt ?? image.alt}
            fill
            sizes={sizes}
            loading={priority ? 'eager' : 'lazy'}
            fetchPriority={priority ? 'high' : undefined}
            className="object-cover"
            onError={() => setFailedSrc(largest.url)}
          />
          {image.is_illustrative && <IllustrativeLabel />}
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

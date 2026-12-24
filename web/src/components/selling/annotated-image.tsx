'use client';

import type { ComponentPropsWithoutRef, ReactNode, Ref } from 'react';
import type { MediaAsset } from '@/components/uploads/upload';
import { VehicleImage } from '@/components/ui/vehicle-image';
import { cn } from '@/lib/cn';

/**
 * A photograph shown whole, in a frame of exactly its own shape, so that a position in
 * the frame is the same position in the picture. What is drawn on it goes inside.
 */
export function AnnotatedImage({
  asset,
  sizes,
  className,
  children,
  ref,
  ...props
}: {
  asset: MediaAsset;
  sizes: string;
  children?: ReactNode;
  ref?: Ref<HTMLDivElement>;
} & ComponentPropsWithoutRef<'div'>) {
  const width = asset.preview?.width ?? asset.width ?? 4;
  const height = asset.preview?.height ?? asset.height ?? 3;
  return (
    <div
      ref={ref}
      // The shape of this photograph, known only now.
      style={{ aspectRatio: `${width} / ${height}` }}
      className={cn('relative w-full overflow-hidden rounded-lg select-none', className)}
      {...props}
    >
      <VehicleImage
        image={asset.preview}
        ratio="container"
        fit="contain"
        square
        sizes={sizes}
        className="pointer-events-none"
      />
      {children}
    </div>
  );
}

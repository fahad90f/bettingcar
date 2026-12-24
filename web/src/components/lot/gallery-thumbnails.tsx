'use client';

import { useEffect, useRef, type KeyboardEvent } from 'react';
import { VehicleImage } from '@/components/ui/vehicle-image';
import { cn } from '@/lib/cn';
import {
  revealHorizontally,
  thumbnailKeyTarget,
  thumbnailName,
  type GalleryItem,
} from './lot-gallery.logic';

export interface GalleryThumbnailsProps {
  /** Names the row: "Exterior photographs". */
  label: string;
  /** The images of one group. */
  items: readonly GalleryItem[];
  /** Position in the whole set of the image on show, which may be in another group. */
  selectedIndex: number;
  /** Number of images in the whole set, for "3 of 19". */
  total: number;
  onSelect: (index: number) => void;
  /**
   * True when the gallery says, beside this row, that every image is illustrative.
   * The thumbnails then leave the label off; otherwise each demo image carries its own.
   */
  illustrativeStatedBeside?: boolean;
  className?: string;
}

/**
 * One group's thumbnails as a single-choice list. It is one stop in the tab order:
 * the left and right arrows, Home and End move along it, and moving selects. The row
 * scrolls sideways to keep the selection in view and never scrolls the page.
 */
export function GalleryThumbnails({
  label,
  items,
  selectedIndex,
  total,
  onSelect,
  illustrativeStatedBeside = false,
  className,
}: GalleryThumbnailsProps) {
  const listRef = useRef<HTMLDivElement>(null);
  const selectedPosition = items.findIndex((item) => item.index === selectedIndex);
  // With the selection elsewhere, the first thumbnail is where the tab key lands.
  const tabStop = Math.max(selectedPosition, 0);

  const option = (position: number) => {
    const element = listRef.current?.children[position];
    return element instanceof HTMLElement ? element : null;
  };

  useEffect(() => {
    const list = listRef.current;
    const selected = list?.children[selectedPosition];
    if (list && selected instanceof HTMLElement) revealHorizontally(list, selected);
  }, [selectedPosition]);

  const handleKeyDown = (event: KeyboardEvent<HTMLDivElement>, position: number) => {
    if (event.key === 'Enter' || event.key === ' ') {
      event.preventDefault();
      onSelect(items[position]!.index);
      return;
    }
    const target = thumbnailKeyTarget(event.key, position, items.length);
    if (target === null) return;
    // Home and End would otherwise send the page to its top or bottom.
    event.preventDefault();
    onSelect(items[target]!.index);
    option(target)?.focus({ preventScroll: true });
  };

  return (
    <div
      ref={listRef}
      role="listbox"
      aria-label={label}
      aria-orientation="horizontal"
      className={cn(
        'relative flex [scrollbar-width:thin] gap-2 overflow-x-auto overscroll-x-contain p-1',
        className,
      )}
    >
      {items.map((item, position) => {
        const selected = position === selectedPosition;
        return (
          <div
            key={item.image.id}
            role="option"
            aria-selected={selected}
            aria-label={thumbnailName(item, total)}
            tabIndex={position === tabStop ? 0 : -1}
            onClick={() => onSelect(item.index)}
            onKeyDown={(event) => handleKeyDown(event, position)}
            className={cn(
              'w-24 shrink-0 cursor-pointer rounded-md border-2 p-0.5 transition-colors duration-fast sm:w-28',
              selected ? 'border-ink' : 'border-transparent hover:border-control',
            )}
          >
            <VehicleImage
              image={item.image}
              ratio="4:3"
              sizes="112px"
              illustrativeLabel={illustrativeStatedBeside ? 'beside' : 'bottom'}
              className="rounded-sm"
            />
          </div>
        );
      })}
    </div>
  );
}

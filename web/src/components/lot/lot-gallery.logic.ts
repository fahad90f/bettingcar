import type { VehicleImageRatio } from '@/components/ui/vehicle-image';
import type { Schema } from '@/lib/api/types';

export type MediaImage = Schema<'MediaImage'>;
export type MediaCategory = Schema<'MediaCategory'>;

/** One image of the gallery with its place in the whole set and in its group. */
export interface GalleryItem {
  image: MediaImage;
  category: MediaCategory;
  /** Position in the whole set, from 0. */
  index: number;
  /** Position within its group, from 0. */
  position: number;
}

export interface GalleryGroup {
  category: MediaCategory;
  label: string;
  /** The group's images, in display order. Never empty. */
  items: readonly GalleryItem[];
}

export interface GalleryModel {
  /** Every image, group after group: the order the gallery steps through. */
  items: readonly GalleryItem[];
  /** The groups that have images. A group without any is left out. */
  groups: readonly GalleryGroup[];
  /** Where the gallery opens: the cover, or the first image. */
  initialIndex: number;
}

/** Flattens the API's grouped media into one numbered sequence. */
export function galleryModel(media: Schema<'LotMedia'>): GalleryModel {
  const items: GalleryItem[] = [];
  const groups: GalleryGroup[] = [];
  for (const group of media.groups) {
    if (group.images.length === 0) continue;
    const members = group.images.map((image, position) => ({
      image,
      category: group.category,
      index: items.length + position,
      position,
    }));
    items.push(...members);
    groups.push({ category: group.category, label: group.label, items: members });
  }
  const cover = media.cover ? items.findIndex((item) => item.image.id === media.cover?.id) : -1;
  return { items, groups, initialIndex: Math.max(cover, 0) };
}

/** "3 of 19": a position within the whole set, counted from one. */
export function positionLabel(index: number, total: number): string {
  return `${index + 1} of ${total}`;
}

/** Keeps a position inside the set. Stepping past either end stays at that end. */
export function clampIndex(index: number, total: number): number {
  return Math.min(Math.max(index, 0), Math.max(total - 1, 0));
}

/**
 * Where a key moves the selection within a row of `count` thumbnails: the arrows
 * step, Home and End jump to the ends. Null for a key the row does not handle, which
 * includes the vertical arrows: they keep scrolling the page.
 */
export function thumbnailKeyTarget(key: string, position: number, count: number): number | null {
  switch (key) {
    case 'ArrowRight':
      return clampIndex(position + 1, count);
    case 'ArrowLeft':
      return clampIndex(position - 1, count);
    case 'Home':
      return 0;
    case 'End':
      return clampIndex(count - 1, count);
    default:
      return null;
  }
}

/** The slide a horizontally scrolled track is showing most of. */
export function nearestSlide(scrollLeft: number, slideWidth: number, count: number): number {
  if (slideWidth <= 0) return 0;
  return clampIndex(Math.round(scrollLeft / slideWidth), count);
}

/**
 * The frame every slide shares, chosen from the opening image so that the gallery
 * has one height from first paint: 3:2 for a camera's native shape, 4:3 otherwise.
 * An image of another shape is shown whole inside it.
 */
export function frameRatio(image: Pick<MediaImage, 'width' | 'height'>): VehicleImageRatio {
  return image.width / image.height >= 1.42 ? '3:2' : '4:3';
}

/**
 * Scrolls `child` into view inside its horizontally scrolling `container`, and only
 * there: unlike `scrollIntoView`, it never moves the page.
 */
export function revealHorizontally(container: HTMLElement, child: HTMLElement, margin = 8): void {
  const view = container.getBoundingClientRect();
  const box = child.getBoundingClientRect();
  if (box.left < view.left + margin) {
    container.scrollLeft -= view.left + margin - box.left;
  } else if (box.right > view.right - margin) {
    container.scrollLeft += box.right - (view.right - margin);
  }
}

/** The words an assistive technology hears for an image in a list of thumbnails. */
export function thumbnailName(item: GalleryItem, total: number): string {
  const subject = item.image.caption ?? item.image.alt;
  const demo = item.image.is_illustrative ? ' Illustrative demo image.' : '';
  return `Photograph ${positionLabel(item.index, total)}: ${subject}.${demo}`;
}

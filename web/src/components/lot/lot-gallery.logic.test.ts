import { describe, expect, it } from 'vitest';
import type { Schema } from '@/lib/api/types';
import { lot024 } from '@/test/fixtures/lot-024';
import {
  clampIndex,
  frameRatio,
  galleryModel,
  nearestSlide,
  positionLabel,
  revealHorizontally,
  thumbnailKeyTarget,
  thumbnailName,
} from './lot-gallery.logic';

const { media } = lot024;

describe('galleryModel', () => {
  it('numbers every image once, group after group', () => {
    const model = galleryModel(media);
    expect(model.items).toHaveLength(19);
    expect(model.items.map((item) => item.index)).toEqual([...Array(19).keys()]);
    expect(model.groups.map((group) => [group.label, group.items.length])).toEqual([
      ['Exterior', 5],
      ['Interior', 5],
      ['Mechanical', 2],
      ['Documents', 1],
      ['Faults', 6],
    ]);
    expect(model.groups[1]?.items[0]).toMatchObject({ index: 5, position: 0 });
  });

  it('leaves out a group that has no images', () => {
    const withEmpty: Schema<'LotMedia'> = {
      ...media,
      groups: [{ category: 'documents', label: 'Documents', images: [] }, ...media.groups],
    };
    expect(galleryModel(withEmpty).groups.map((group) => group.label)).toEqual([
      'Exterior',
      'Interior',
      'Mechanical',
      'Documents',
      'Faults',
    ]);
  });

  it('opens on the cover wherever it sits, and on the first image without one', () => {
    expect(galleryModel(media).initialIndex).toBe(0);
    const interior = media.groups[1]!.images[2]!;
    expect(galleryModel({ ...media, cover: interior }).initialIndex).toBe(7);
    expect(galleryModel({ ...media, cover: null }).initialIndex).toBe(0);
  });

  it('is empty for a lot without photographs', () => {
    expect(galleryModel({ cover: null, groups: [], total: 0 })).toEqual({
      items: [],
      groups: [],
      initialIndex: 0,
    });
  });
});

describe('positions', () => {
  it('counts from one', () => {
    expect(positionLabel(2, 19)).toBe('3 of 19');
  });

  it('stays inside the set', () => {
    expect(clampIndex(-1, 19)).toBe(0);
    expect(clampIndex(19, 19)).toBe(18);
    expect(clampIndex(7, 19)).toBe(7);
    expect(clampIndex(3, 0)).toBe(0);
  });

  it('finds the slide a scrolled track is showing', () => {
    expect(nearestSlide(0, 800, 19)).toBe(0);
    expect(nearestSlide(390, 800, 19)).toBe(0);
    expect(nearestSlide(410, 800, 19)).toBe(1);
    expect(nearestSlide(99_999, 800, 19)).toBe(18);
    expect(nearestSlide(500, 0, 19)).toBe(0);
  });
});

describe('thumbnailKeyTarget', () => {
  it('steps with the arrows and stops at either end', () => {
    expect(thumbnailKeyTarget('ArrowRight', 0, 5)).toBe(1);
    expect(thumbnailKeyTarget('ArrowRight', 4, 5)).toBe(4);
    expect(thumbnailKeyTarget('ArrowLeft', 2, 5)).toBe(1);
    expect(thumbnailKeyTarget('ArrowLeft', 0, 5)).toBe(0);
  });

  it('jumps to the ends with Home and End', () => {
    expect(thumbnailKeyTarget('Home', 3, 5)).toBe(0);
    expect(thumbnailKeyTarget('End', 1, 5)).toBe(4);
  });

  it('leaves the keys that scroll the page alone', () => {
    for (const key of ['ArrowDown', 'ArrowUp', 'PageDown', 'PageUp', ' ', 'Tab', 'a']) {
      expect(thumbnailKeyTarget(key, 2, 5)).toBeNull();
    }
  });
});

describe('frameRatio', () => {
  it('uses 4:3 for a plate and 3:2 for a wider photograph', () => {
    expect(frameRatio({ width: 1600, height: 1200 })).toBe('4:3');
    expect(frameRatio({ width: 1920, height: 1280 })).toBe('3:2');
    expect(frameRatio({ width: 1200, height: 1600 })).toBe('4:3');
  });
});

describe('thumbnailName', () => {
  it('says the position, the caption and that the image is a demo image', () => {
    const [first] = galleryModel(media).items;
    expect(thumbnailName(first!, 19)).toBe(
      'Photograph 1 of 19: Left side (illustration). Illustrative demo image.',
    );
  });

  it('falls back to the text alternative and says nothing about demo for a real photograph', () => {
    const [first] = galleryModel(media).items;
    const real = { ...first!, image: { ...first!.image, caption: null, is_illustrative: false } };
    expect(thumbnailName(real, 19)).toBe(`Photograph 1 of 19: ${first!.image.alt}.`);
  });
});

describe('revealHorizontally', () => {
  const box = (left: number, right: number) =>
    ({ left, right, top: 0, bottom: 60, width: right - left, height: 60 }) as DOMRect;

  function row(childLeft: number, childRight: number) {
    const container = document.createElement('div');
    const child = document.createElement('div');
    container.append(child);
    container.getBoundingClientRect = () => box(100, 500);
    child.getBoundingClientRect = () => box(childLeft, childRight);
    container.scrollLeft = 200;
    return { container, child };
  }

  it('scrolls the row just far enough to show a thumbnail cut off on the right', () => {
    const { container, child } = row(460, 560);
    revealHorizontally(container, child);
    expect(container.scrollLeft).toBe(200 + (560 - 492));
  });

  it('scrolls back for a thumbnail cut off on the left', () => {
    const { container, child } = row(40, 140);
    revealHorizontally(container, child);
    expect(container.scrollLeft).toBe(200 - (108 - 40));
  });

  it('does nothing when the thumbnail is already in view', () => {
    const { container, child } = row(200, 300);
    revealHorizontally(container, child);
    expect(container.scrollLeft).toBe(200);
  });
});

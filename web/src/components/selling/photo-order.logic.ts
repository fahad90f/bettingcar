/*
 * The order of extra photographs. The gallery shows each category by itself, so a
 * photograph only moves among those of its own category.
 */
import type { MediaAsset } from '@/components/uploads/upload';
import type { Schema } from '@/lib/api/types';

export type MediaCategory = Schema<'MediaCategory'>;

export const mediaCategories = [
  { id: 'exterior', label: 'Outside' },
  { id: 'interior', label: 'Inside' },
  { id: 'mechanical', label: 'Mechanical' },
  { id: 'faults', label: 'Faults' },
  { id: 'documents', label: 'Papers that buyers may see' },
] as const satisfies readonly { id: MediaCategory; label: string }[];

export const categoryLabels: Record<string, string> = Object.fromEntries(
  mediaCategories.map((category) => [category.id, category.label]),
);

type Inputs = Readonly<Record<string, unknown>>;

/** The extra photographs by category and in order, with changes that are not saved yet. */
export function photoGroups(
  assets: readonly MediaAsset[],
  inputs: Inputs,
): { id: MediaCategory; label: string; assets: MediaAsset[] }[] {
  const typed = <T>(asset: MediaAsset, field: 'category' | 'sort_order', stored: T): T =>
    (inputs[`asset.${asset.id}.${field}`] as T | undefined) ?? stored;
  return mediaCategories
    .map((category) => ({
      ...category,
      assets: assets
        .filter((asset) => typed(asset, 'category', asset.category) === category.id)
        // Sorting keeps the order of equals, so photographs never moved stay as they came.
        .sort(
          (a, b) => typed(a, 'sort_order', a.sort_order) - typed(b, 'sort_order', b.sort_order),
        ),
    }))
    .filter((category) => category.assets.length > 0);
}

/** The new position of every photograph of a group after one of them has been moved. */
export function moved(
  assets: readonly MediaAsset[],
  from: number,
  to: number,
): { id: string; sort_order: number }[] {
  const order = [...assets];
  const [asset] = order.splice(from, 1);
  if (!asset || to < 0 || to > order.length) return [];
  order.splice(to, 0, asset);
  return order.map((entry, position) => ({ id: entry.id, sort_order: position }));
}

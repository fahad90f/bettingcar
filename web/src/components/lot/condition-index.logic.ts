import type { Schema } from '@/lib/api/types';
import { formatCount } from '@/lib/format';

export type ConditionFinding = Schema<'ConditionFinding'>;
type MediaImage = Schema<'MediaImage'>;

/** "03": the number of a finding as it is printed, in the list and on its marker. */
export function findingNumber(seq: number): string {
  return String(seq).padStart(2, '0');
}

/** "03 · Left rear door · Paint scratch" */
export function findingTitle(finding: Pick<ConditionFinding, 'seq' | 'area' | 'finding'>): string {
  return `${findingNumber(finding.seq)} · ${finding.area} · ${finding.finding}`;
}

/** "finding-03": the fragment, and the id of the anchor, that selects a finding. */
export function findingAnchor(seq: number): string {
  return `finding-${findingNumber(seq)}`;
}

/** "#finding-03" */
export function findingHash(seq: number): string {
  return `#${findingAnchor(seq)}`;
}

/** The finding a fragment names: 3 for "#finding-03" or "#finding-3", otherwise null. */
export function parseFindingHash(hash: string): number | null {
  const match = /^#?finding-(\d{1,4})$/.exec(hash);
  if (!match) return null;
  const seq = Number(match[1]);
  return seq >= 1 ? seq : null;
}

export function findBySeq(
  findings: readonly ConditionFinding[],
  seq: number | null,
): ConditionFinding | null {
  if (seq === null) return null;
  return findings.find((finding) => finding.seq === seq) ?? null;
}

/**
 * The finding before or after `seq`, going round at either end: after the last comes
 * the first. With nothing selected, "next" is the first and "previous" the last.
 */
export function neighbour(
  findings: readonly ConditionFinding[],
  seq: number | null,
  direction: 1 | -1,
): ConditionFinding | null {
  const count = findings.length;
  if (count === 0) return null;
  const position = findings.findIndex((finding) => finding.seq === seq);
  if (position < 0) return findings[direction === 1 ? 0 : count - 1] ?? null;
  return findings[(position + direction + count) % count] ?? null;
}

export interface PlacedMarker {
  finding: ConditionFinding;
  /** Fractions of the image's width and height, from its top left corner. */
  x: number;
  y: number;
}

/** A wider photograph and the findings that are marked on it. */
export interface ReferenceView {
  image: MediaImage;
  markers: readonly PlacedMarker[];
}

/** The distinct wider photographs of a lot's findings, in the order the index meets them. */
export function referenceViews(findings: readonly ConditionFinding[]): ReferenceView[] {
  const views = new Map<string, { image: MediaImage; markers: PlacedMarker[] }>();
  for (const finding of findings) {
    if (!finding.context) continue;
    let view = views.get(finding.context.id);
    if (!view) {
      view = { image: finding.context, markers: [] };
      views.set(finding.context.id, view);
    }
    if (finding.marker) view.markers.push({ finding, x: finding.marker.x, y: finding.marker.y });
  }
  return [...views.values()];
}

/**
 * The wider photograph to show: the one a finding is located on or, with none
 * selected (or one that has no wider photograph), the one that carries the most
 * markers. Null when no finding has a wider photograph at all.
 */
export function referenceFor(
  views: readonly ReferenceView[],
  finding: ConditionFinding | null,
): ReferenceView | null {
  const own = finding?.context
    ? views.find((view) => view.image.id === finding.context?.id)
    : undefined;
  if (own) return own;
  let fullest: ReferenceView | null = null;
  for (const view of views) {
    if (!fullest || view.markers.length > fullest.markers.length) fullest = view;
  }
  return fullest;
}

export interface FindingsSummary {
  total: number;
  /** Observed by a third-party inspector. */
  inspected: number;
  /** Stated by the seller and not checked. */
  stated: number;
  /** Without a close-up. */
  unphotographed: number;
}

export function summariseFindings(findings: readonly ConditionFinding[]): FindingsSummary {
  const summary = { total: findings.length, inspected: 0, stated: 0, unphotographed: 0 };
  for (const finding of findings) {
    if (finding.source === 'independent_inspection') summary.inspected += 1;
    else summary.stated += 1;
    if (!finding.closeup) summary.unphotographed += 1;
  }
  return summary;
}

/**
 * The index in one or two sentences: how many findings, who observed them, and
 * whether any of them comes without a photograph.
 */
export function describeFindings(summary: FindingsSummary): string {
  const count = formatCount(summary.total, 'finding');
  let sources: string;
  if (summary.inspected > 0 && summary.stated > 0) {
    sources = `${count}: ${summary.inspected} from the independent inspection and ${summary.stated} stated by the seller.`;
  } else if (summary.inspected > 0) {
    sources = `${count}, ${summary.total === 1 ? 'from' : 'all from'} the independent inspection.`;
  } else {
    sources = `${count}, ${summary.total === 1 ? 'stated' : 'all stated'} by the seller. No inspector has examined ${summary.total === 1 ? 'it' : 'them'}.`;
  }
  const photographs =
    summary.unphotographed === 0
      ? summary.total === 1
        ? 'It has a close-up.'
        : 'Each has a close-up.'
      : summary.unphotographed === summary.total
        ? summary.total === 1
          ? 'It has no photograph.'
          : 'None has a photograph.'
        : `${summary.unphotographed} ${summary.unphotographed === 1 ? 'has' : 'have'} no photograph.`;
  return `${sources} ${photographs}`;
}

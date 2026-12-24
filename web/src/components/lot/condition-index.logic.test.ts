import { describe, expect, it } from 'vitest';
import { lot024 } from '@/test/fixtures/lot-024';
import {
  describeFindings,
  findBySeq,
  findingAnchor,
  findingHash,
  findingNumber,
  findingTitle,
  neighbour,
  parseFindingHash,
  referenceFor,
  referenceViews,
  summariseFindings,
  type ConditionFinding,
} from './condition-index.logic';

const { findings } = lot024.condition;
const finding = (seq: number) => findBySeq(findings, seq)!;

describe('numbers and titles', () => {
  it('prints a finding as the brief does', () => {
    expect(findingNumber(3)).toBe('03');
    expect(findingNumber(12)).toBe('12');
    expect(findingTitle(finding(3))).toBe('03 · Left rear door · Paint scratch');
  });
});

describe('the fragment', () => {
  it('round-trips through the address', () => {
    expect(findingAnchor(3)).toBe('finding-03');
    expect(findingHash(3)).toBe('#finding-03');
    for (const { seq } of findings) expect(parseFindingHash(findingHash(seq))).toBe(seq);
    expect(parseFindingHash(findingHash(112))).toBe(112);
  });

  it('accepts a number written without its leading zero', () => {
    expect(parseFindingHash('#finding-3')).toBe(3);
    expect(parseFindingHash('finding-03')).toBe(3);
  });

  it.each([
    '',
    '#',
    '#specification',
    '#finding-',
    '#finding-0',
    '#finding-x3',
    '#finding-03-wide',
    '#finding-3.5',
    '#a-finding-03',
  ])('ignores %j', (hash) => {
    expect(parseFindingHash(hash)).toBeNull();
  });

  it('finds nothing for a number that is not in the index', () => {
    expect(findBySeq(findings, 99)).toBeNull();
    expect(findBySeq(findings, null)).toBeNull();
  });
});

describe('neighbour', () => {
  it('steps forwards and backwards', () => {
    expect(neighbour(findings, 3, 1)?.seq).toBe(4);
    expect(neighbour(findings, 3, -1)?.seq).toBe(2);
  });

  it('goes round at both ends', () => {
    expect(neighbour(findings, 7, 1)?.seq).toBe(1);
    expect(neighbour(findings, 1, -1)?.seq).toBe(7);
  });

  it('starts at the first, or the last, when nothing is selected', () => {
    expect(neighbour(findings, null, 1)?.seq).toBe(1);
    expect(neighbour(findings, null, -1)?.seq).toBe(7);
    expect(neighbour(findings, 99, 1)?.seq).toBe(1);
  });

  it('follows the order of the list, not the arithmetic of the numbers', () => {
    const gapped = [finding(2), finding(5), finding(6)];
    expect(neighbour(gapped, 2, 1)?.seq).toBe(5);
    expect(neighbour(gapped, 6, 1)?.seq).toBe(2);
    expect(neighbour(gapped, 2, -1)?.seq).toBe(6);
  });

  it('has nowhere to go in an empty index, and stays put in an index of one', () => {
    expect(neighbour([], null, 1)).toBeNull();
    expect(neighbour([finding(4)], 4, 1)?.seq).toBe(4);
  });
});

describe('reference views', () => {
  const views = referenceViews(findings);

  it('collects each wider photograph once, with the findings marked on it', () => {
    expect(views.map((view) => view.markers.map((marker) => marker.finding.seq))).toEqual([
      [1, 2],
      [3],
      [4],
      [5],
      [6],
      [7],
    ]);
    expect(views[1]?.image.id).toBe(finding(3).context?.id);
    expect(views[1]?.markers[0]).toMatchObject({ x: 0.6001, y: 0.5101 });
  });

  it('shows the photograph a finding is located on', () => {
    expect(referenceFor(views, finding(3))?.image.id).toBe(finding(3).context?.id);
    expect(referenceFor(views, finding(7))?.image.id).toBe(finding(7).context?.id);
  });

  it('opens on the photograph that carries the most markers', () => {
    expect(referenceFor(views, null)?.markers.map((marker) => marker.finding.seq)).toEqual([1, 2]);
  });

  it('falls back to that photograph for a finding with none of its own', () => {
    const adrift: ConditionFinding = { ...finding(7), context: null, marker: null };
    expect(referenceFor(views, adrift)?.markers).toHaveLength(2);
  });

  it('keeps a photograph whose finding has no marker, without placing one', () => {
    const unmarked: ConditionFinding = { ...finding(3), marker: null };
    const [view] = referenceViews([unmarked]);
    expect(view?.image.id).toBe(finding(3).context?.id);
    expect(view?.markers).toEqual([]);
  });

  it('has no view when no finding has a wider photograph', () => {
    const bare = findings.map((entry) => ({ ...entry, context: null, marker: null }));
    expect(referenceViews(bare)).toEqual([]);
    expect(referenceFor([], finding(3))).toBeNull();
  });
});

describe('the summary', () => {
  it('counts the sources and the findings without a photograph', () => {
    expect(summariseFindings(findings)).toEqual({
      total: 7,
      inspected: 4,
      stated: 3,
      unphotographed: 1,
    });
  });

  it('is put into words', () => {
    expect(describeFindings(summariseFindings(findings))).toBe(
      '7 findings: 4 from the independent inspection and 3 stated by the seller. 1 has no photograph.',
    );
  });

  it('says when nobody but the seller has reported anything', () => {
    const stated = findings.map((entry) => ({ ...entry, source: 'seller_statement' as const }));
    expect(describeFindings(summariseFindings(stated))).toBe(
      '7 findings, all stated by the seller. No inspector has examined them. 1 has no photograph.',
    );
  });

  it('reads correctly for one finding and for none photographed', () => {
    expect(describeFindings(summariseFindings([finding(3)]))).toBe(
      '1 finding, from the independent inspection. It has a close-up.',
    );
    const bare = findings.map((entry) => ({ ...entry, closeup: null }));
    expect(describeFindings(summariseFindings(bare))).toMatch(/None has a photograph\.$/);
  });
});

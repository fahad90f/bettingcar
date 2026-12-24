'use client';

import { ArrowLeft, ChevronLeft, ChevronRight, ImageOff } from 'lucide-react';
import { useMemo, useRef, useState, type MouseEvent, type ReactNode } from 'react';
import { flushSync } from 'react-dom';
import { Button } from '@/components/ui/button';
import { Icon } from '@/components/ui/icon';
import { IconButton } from '@/components/ui/icon-button';
import { Eyebrow, Heading, Text } from '@/components/ui/typography';
import { VehicleImage } from '@/components/ui/vehicle-image';
import type { Schema } from '@/lib/api/types';
import { cn } from '@/lib/cn';
import { formatCount } from '@/lib/format';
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
  type ReferenceView,
} from './condition-index.logic';
import { FindingBadge } from './finding-badge';
import { NO_PHOTOGRAPH, severityLabels } from './labels';
import { replaceLocationHash, useLocationHash } from './location-hash';
import { MediaNotes } from './media-notes';
import { SourceLabel, type SourceKind } from './source-label';

/** Five of the eight content columns from 1280px, all eight from 1024px, the page below. */
const VIEWER_SIZES = '(min-width: 1280px) 40vw, (min-width: 1024px) 62vw, 100vw';

/** Every picture is shown whole inside one 4:3 frame, so the page never moves. */
const FRAME_RATIO = 4 / 3;

const sourceExplanations: Record<Schema<'FindingSource'>, string> = {
  seller_statement: 'What the seller told us about the car. Nobody has checked it.',
  independent_inspection:
    'Seen by a third-party inspector. The inspection summary says when, and what was examined.',
};

/**
 * "Left rear door · Paint scratch". The dot never starts a line: it is kept with the
 * last word of the area, and the finding may wrap after it.
 */
function AreaAndFinding({ finding }: { finding: Pick<ConditionFinding, 'area' | 'finding'> }) {
  const lastWord = finding.area.lastIndexOf(' ') + 1;
  return (
    <>
      {finding.area.slice(0, lastWord)}
      <span className="whitespace-nowrap">{finding.area.slice(lastWord)} ·</span> {finding.finding}
    </>
  );
}

function isPlainClick(event: MouseEvent): boolean {
  return event.button === 0 && !event.metaKey && !event.ctrlKey && !event.shiftKey && !event.altKey;
}

/** A picture shown whole in the frame; `children` are laid over it in its own coordinates. */
function Picture({ image, children }: { image: Schema<'MediaImage'>; children?: ReactNode }) {
  return (
    <div
      className={cn('relative', image.width / image.height >= FRAME_RATIO ? 'w-full' : 'h-full')}
      style={{ aspectRatio: `${image.width} / ${image.height}` }}
    >
      <VehicleImage
        image={image}
        ratio="container"
        fit="contain"
        square
        illustrativeLabel="top"
        sizes={VIEWER_SIZES}
      />
      {children}
    </div>
  );
}

function Tile({ title, children }: { title: string; children: ReactNode }) {
  return (
    <div className="flex size-full flex-col items-center justify-center gap-3 rounded-lg border border-dashed border-control px-6 text-center">
      <Icon icon={ImageOff} size="lg" className="text-graphite" />
      <p className="font-serif text-title-3 font-semibold text-ink">{title}</p>
      <p className="max-w-sm text-small text-graphite">{children}</p>
    </div>
  );
}

function FindingFacts({ finding }: { finding: ConditionFinding }) {
  return (
    // The spaces between the facts are text only: a flex row does not draw them.
    <span className="flex flex-wrap items-center gap-x-3 gap-y-1.5">
      <span className="text-small text-graphite">{severityLabels[finding.severity]}</span>{' '}
      <SourceLabel kind={finding.source} />{' '}
      {!finding.closeup && (
        <span className="inline-flex items-center gap-1.5 text-small font-medium text-ink">
          <Icon icon={ImageOff} size="sm" className="text-graphite" />
          {NO_PHOTOGRAPH}
        </span>
      )}
    </span>
  );
}

export interface ConditionIndexProps {
  /** The lot's findings, ordered by `seq`. */
  findings: readonly ConditionFinding[];
  className?: string;
}

/**
 * The Condition index: a wider photograph with a numbered marker for each finding
 * located on it and, beside it, the numbered list of every finding.
 *
 * Choosing a finding, in the list or on the photograph, shows that finding's own
 * close-up and puts "#finding-03" in the address, so the view can be linked and
 * survives a reload. "Back to wider view" returns to the photograph the finding is
 * located on, with its marker picked out. A finding without a close-up says "No
 * photograph provided" and shows no other picture in its place; one without a marker
 * is still in the list.
 */
export function ConditionIndex({ findings, className }: ConditionIndexProps) {
  const views = useMemo(() => referenceViews(findings), [findings]);
  const viewerRef = useRef<HTMLDivElement>(null);
  const frameRef = useRef<HTMLDivElement>(null);

  // The finding the address names is shown as a close-up.
  const selected = findBySeq(findings, parseFindingHash(useLocationHash()));
  // The finding last looked at stays picked out on the wider view.
  const [recentSeq, setRecentSeq] = useState<number | null>(null);
  if (selected && selected.seq !== recentSeq) setRecentSeq(selected.seq);
  const highlighted = selected ?? findBySeq(findings, recentSeq);
  const view: ReferenceView | null = selected ? null : referenceFor(views, highlighted);

  if (findings.length === 0) {
    return (
      <Text tone="muted" className={className}>
        No findings have been recorded for this lot. That means nothing was reported, not that the
        car was examined and found to be without faults.
      </Text>
    );
  }

  const summary = summariseFindings(findings);
  const position = highlighted ? findings.indexOf(highlighted) + 1 : 0;
  const sourcesPresent = (['independent_inspection', 'seller_statement'] as const).filter(
    (source) => findings.some((finding) => finding.source === source),
  );

  const showViewer = () => {
    // The viewer takes focus, as the target of an in-page link does. Where the list
    // sits below it, the picture is brought into view; where the picture is already
    // on screen, the page does not move.
    viewerRef.current?.focus({ preventScroll: true });
    frameRef.current?.scrollIntoView?.({ block: 'nearest' });
  };

  const select = (seq: number) => {
    replaceLocationHash(findingHash(seq));
    showViewer();
  };

  const follow = (event: MouseEvent<HTMLAnchorElement>, seq: number) => {
    // A modified click keeps its meaning: the link opens in a new tab or window.
    if (!isPlainClick(event)) return;
    event.preventDefault();
    select(seq);
  };

  const back = () => {
    const seq = selected?.seq;
    flushSync(() => replaceLocationHash(''));
    const viewer = viewerRef.current;
    const marker = viewer?.querySelector<HTMLElement>(`[data-marker="${seq}"]`);
    (marker ?? viewer)?.focus({ preventScroll: true });
  };

  const step = (direction: 1 | -1) => {
    const next = neighbour(findings, highlighted?.seq ?? null, direction);
    if (!next) return;
    if (selected) replaceLocationHash(findingHash(next.seq));
    else setRecentSeq(next.seq);
  };

  const shownImage = selected ? selected.closeup : (view?.image ?? null);
  const unmarked = highlighted && !selected && !(highlighted.context && highlighted.marker);

  return (
    <div className={className}>
      <Text className="max-w-2xl">{describeFindings(summary)}</Text>

      <div className="mt-6 grid grid-cols-1 gap-x-gutter gap-y-8 xl:grid-cols-8">
        <div
          ref={viewerRef}
          role="group"
          tabIndex={-1}
          aria-label={
            selected
              ? `Close-up of finding ${findingTitle(selected)}`
              : `Wider view${highlighted ? `, finding ${findingNumber(highlighted.seq)} picked out` : ''}`
          }
          data-view={selected ? 'closeup' : 'wide'}
          className="relative min-w-0 scroll-mt-6 rounded-lg xl:col-span-5"
        >
          {/* Where "#finding-03" lands before the page is interactive: on the viewer. */}
          {findings.map((finding) => (
            <span
              key={finding.seq}
              id={findingAnchor(finding.seq)}
              className="absolute top-0 scroll-mt-6"
            />
          ))}

          <div
            ref={frameRef}
            className="grid aspect-4/3 scroll-mt-6 place-items-center overflow-hidden rounded-lg bg-sunken"
          >
            {selected && !selected.closeup && (
              <Tile title={NO_PHOTOGRAPH}>
                {selected.source === 'seller_statement' ? 'The seller' : 'The inspector'} recorded
                this finding without a photograph. No other picture is shown in its place.
              </Tile>
            )}
            {!selected && !view && (
              <Tile title="No wider view">
                None of the findings is located on a photograph of the car.
              </Tile>
            )}
            {selected?.closeup && <Picture image={selected.closeup} />}
            {view && (
              <Picture image={view.image}>
                {view.markers.map(({ finding, x, y }) => {
                  const active = finding.seq === highlighted?.seq;
                  return (
                    <a
                      key={finding.seq}
                      href={findingHash(finding.seq)}
                      data-marker={finding.seq}
                      aria-current={active ? 'true' : undefined}
                      aria-label={`Finding ${findingTitle(finding)}. ${
                        finding.closeup ? 'Show the close-up.' : `${NO_PHOTOGRAPH}.`
                      }`}
                      onClick={(event) => follow(event, finding.seq)}
                      // The link is the 44px target; the number inside draws the ring.
                      className="group absolute grid size-11 -translate-x-1/2 -translate-y-1/2 place-items-center rounded-full outline-none"
                      style={{ left: `${x * 100}%`, top: `${y * 100}%` }}
                    >
                      <FindingBadge
                        seq={finding.seq}
                        active={active}
                        size={active ? 'lg' : 'md'}
                        className={cn(
                          'group-hover:border-inverse group-hover:bg-surface group-hover:text-ink',
                          'group-focus-visible:border-inverse group-focus-visible:bg-surface group-focus-visible:text-ink',
                          'group-focus-visible:outline-2 group-focus-visible:outline-offset-2 group-focus-visible:outline-(--ring-color)',
                        )}
                      />
                    </a>
                  );
                })}
              </Picture>
            )}
          </div>

          <div className="mt-3 flex flex-wrap items-center justify-between gap-x-4 gap-y-3">
            {selected ? (
              <Button variant="secondary" iconStart={<Icon icon={ArrowLeft} />} onClick={back}>
                Back to wider view
              </Button>
            ) : (
              <Eyebrow>Wider view</Eyebrow>
            )}
            <div className="flex items-center gap-1">
              <IconButton label="Previous finding" variant="secondary" onClick={() => step(-1)}>
                <Icon icon={ChevronLeft} />
              </IconButton>
              <p className="min-w-20 text-center text-small text-ink tabular">
                {highlighted ? (
                  <>
                    <span className="sr-only">Finding </span>
                    {position} of {summary.total}
                  </>
                ) : (
                  formatCount(summary.total, 'finding')
                )}
              </p>
              <IconButton label="Next finding" variant="secondary" onClick={() => step(1)}>
                <Icon icon={ChevronRight} />
              </IconButton>
            </div>
          </div>

          <div aria-live="polite" aria-atomic="true" className="mt-5">
            {highlighted ? (
              <>
                <Eyebrow>Finding {findingNumber(highlighted.seq)}</Eyebrow>
                <Heading level={3} className="mt-2">
                  <AreaAndFinding finding={highlighted} />
                </Heading>
                <div className="mt-3">
                  <FindingFacts finding={highlighted} />
                </div>
                <Text className="mt-3" tone={highlighted.description ? 'default' : 'muted'}>
                  {highlighted.description ?? 'No further description was recorded.'}
                </Text>
                {unmarked && (
                  <Text size="small" tone="muted" className="mt-2">
                    This finding is not marked on a photograph.
                  </Text>
                )}
              </>
            ) : (
              <Text tone="muted">
                {view
                  ? 'Choose a number, on the photograph or in the list, to see its close-up and what was recorded.'
                  : 'Choose a number in the list to read what was recorded.'}
              </Text>
            )}
          </div>

          {shownImage && (
            <div className="mt-4 border-t border-mineral pt-3">
              {shownImage.caption && (
                <p className="text-small text-ink">
                  {selected ? 'Close-up' : 'Wider view'}: {shownImage.caption}
                </p>
              )}
              <MediaNotes image={shownImage} className="mt-1" />
            </div>
          )}
        </div>

        <ol
          aria-label="Findings"
          className="min-w-0 self-start border-t border-mineral xl:col-span-3"
        >
          {findings.map((finding) => {
            const active = finding.seq === highlighted?.seq;
            return (
              <li key={finding.seq} className="border-b border-mineral">
                <a
                  href={findingHash(finding.seq)}
                  aria-current={active ? 'true' : undefined}
                  onClick={(event) => follow(event, finding.seq)}
                  className={cn(
                    'group -mx-2 flex gap-3 rounded-md px-2 py-3 transition-colors duration-fast hover:bg-sunken focus-visible:-outline-offset-2',
                    active && 'bg-sunken',
                  )}
                >
                  {/*
                    The entry reads "03 · Left rear door · Paint scratch", then its
                    severity and source. The spaces and the first separator are text that
                    the flex layout does not draw.
                  */}
                  <FindingBadge seq={finding.seq} active={active} size="sm" />{' '}
                  <span className="sr-only">·</span>{' '}
                  <span className="min-w-0 flex-1">
                    <span className="block text-body font-medium text-ink group-hover:text-green">
                      <AreaAndFinding finding={finding} />
                    </span>{' '}
                    <span className="mt-1.5 block">
                      <FindingFacts finding={finding} />
                    </span>
                  </span>
                </a>
              </li>
            );
          })}
        </ol>
      </div>

      {/* The key to the source labels, said once for the whole index. */}
      <dl className="mt-8 flex max-w-2xl flex-col gap-2 border-t border-mineral pt-5">
        {sourcesPresent.map((source) => (
          <div key={source} className="flex flex-wrap items-baseline gap-x-3 gap-y-1">
            <dt>
              <SourceLabel kind={source satisfies SourceKind} />
            </dt>
            <dd className="min-w-0 flex-1 basis-64 text-small text-graphite">
              {sourceExplanations[source]}
            </dd>
          </div>
        ))}
      </dl>
    </div>
  );
}

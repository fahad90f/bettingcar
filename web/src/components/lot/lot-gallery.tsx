'use client';

import { ChevronLeft, ChevronRight, ImageOff, Maximize2 } from 'lucide-react';
import {
  useEffect,
  useId,
  useLayoutEffect,
  useMemo,
  useRef,
  useState,
  type KeyboardEvent,
  type MouseEvent,
} from 'react';
import { Badge } from '@/components/ui/badge';
import { Button } from '@/components/ui/button';
import { EmptyState } from '@/components/ui/empty-state';
import { Icon } from '@/components/ui/icon';
import { IconButton } from '@/components/ui/icon-button';
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@/components/ui/tabs';
import { VehicleImage } from '@/components/ui/vehicle-image';
import type { Schema } from '@/lib/api/types';
import { cn } from '@/lib/cn';
import { formatCount } from '@/lib/format';
import { GalleryThumbnails } from './gallery-thumbnails';
import { GalleryZoom } from './gallery-zoom';
import {
  clampIndex,
  frameRatio,
  galleryModel,
  nearestSlide,
  positionLabel,
  type GalleryModel,
} from './lot-gallery.logic';
import { MediaNotes } from './media-notes';

/** The main image spans eight of twelve columns from 1024px and the full width below. */
const MAIN_SIZES = '(min-width: 1536px) 900px, (min-width: 1024px) 62vw, 100vw';

const pagerButton = 'aria-disabled:cursor-not-allowed aria-disabled:opacity-40';

/** Longer than any smooth scroll between two neighbouring photographs. */
const HEADING_TIMEOUT_MS = 800;

export interface LotGalleryProps {
  media: Schema<'LotMedia'>;
  /** The vehicle's name, for the gallery's accessible names: "2022 Honda Civic RS". */
  title: string;
  className?: string;
}

/**
 * The photographs of a lot: one large image, its caption and credit, the position in
 * the whole set, the groups with their counts and a row of thumbnails.
 *
 * The large image is a native scroll-snap track, so it is swiped on a touch screen
 * and stepped with the buttons or the arrow keys elsewhere. Nothing is drawn over a
 * photograph except the label that marks a demo image. A lot without photographs
 * says so instead.
 */
export function LotGallery({ media, title, className }: LotGalleryProps) {
  const model = useMemo(() => galleryModel(media), [media]);

  if (model.items.length === 0) {
    return (
      <section aria-label="Photographs" className={className}>
        <EmptyState
          icon={<Icon icon={ImageOff} size="lg" />}
          title="No photographs"
          headingLevel={2}
        >
          This lot was published without photographs. Nothing on this page shows the vehicle, so
          read the Condition index and the seller&rsquo;s statement closely, and ask to view the car
          before you bid.
        </EmptyState>
      </section>
    );
  }

  return <Gallery model={model} title={title} className={className} />;
}

function Gallery({
  model,
  title,
  className,
}: {
  model: GalleryModel;
  title: string;
  className: string | undefined;
}) {
  const { items, groups } = model;
  const total = items.length;
  const hintId = useId();

  const [index, setIndex] = useState(model.initialIndex);
  const [zoomOpen, setZoomOpen] = useState(false);

  const trackRef = useRef<HTMLDivElement>(null);
  const fullScreenRef = useRef<HTMLButtonElement>(null);
  const focusAfterZoom = useRef<HTMLElement | null>(null);
  // The slide a scroll started here is heading for. Until it arrives, positions the
  // track passes on the way are not taken for the user's own choice.
  const heading = useRef<number | null>(null);
  const headingTimer = useRef<number | undefined>(undefined);

  const current = items[clampIndex(index, total)]!;
  const ratio = frameRatio(items[model.initialIndex]!.image);
  const groupLabels = Object.fromEntries(groups.map((group) => [group.category, group.label]));
  // Said once beside the thumbnails when it is true of every image.
  const allIllustrative = items.every((item) => item.image.is_illustrative);

  // The cover is normally first. If it is not, the track opens on it.
  useLayoutEffect(() => {
    const track = trackRef.current;
    if (track && model.initialIndex > 0) {
      track.scrollTo?.({ left: model.initialIndex * track.clientWidth, behavior: 'instant' });
    }
  }, [model.initialIndex]);

  useEffect(() => () => window.clearTimeout(headingTimer.current), []);

  const goTo = (target: number) => {
    const next = clampIndex(target, total);
    if (next === index) return;
    setIndex(next);
    const track = trackRef.current;
    if (!track) return;
    heading.current = next;
    // Where the browser reports no end of scrolling, the heading lapses by itself.
    window.clearTimeout(headingTimer.current);
    headingTimer.current = window.setTimeout(() => {
      heading.current = null;
    }, HEADING_TIMEOUT_MS);
    // A neighbour slides in; a jump across several photographs is immediate, so the
    // ones in between are neither shown nor fetched. "auto" follows the track's own
    // scroll-behavior, which reduced motion turns off.
    track.scrollTo?.({
      left: next * track.clientWidth,
      behavior: Math.abs(next - index) === 1 ? 'auto' : 'instant',
    });
  };

  const syncFromScroll = () => {
    const track = trackRef.current;
    if (!track) return;
    const shown = nearestSlide(track.scrollLeft, track.clientWidth, total);
    if (heading.current !== null) {
      if (shown === heading.current) heading.current = null;
      return;
    }
    setIndex(shown);
  };

  const handleScrollEnd = () => {
    heading.current = null;
    syncFromScroll();
  };

  const handleTrackKeyDown = (event: KeyboardEvent<HTMLDivElement>) => {
    if (event.key === 'ArrowLeft') {
      event.preventDefault();
      goTo(index - 1);
    } else if (event.key === 'ArrowRight') {
      event.preventDefault();
      goTo(index + 1);
    }
  };

  const openZoom = (from: HTMLElement | null) => {
    focusAfterZoom.current = from ?? fullScreenRef.current;
    setZoomOpen(true);
  };

  const handleTrackClick = (event: MouseEvent<HTMLDivElement>) => {
    // Opened with the pointer: afterwards the track itself takes focus back.
    openZoom(event.currentTarget);
  };

  return (
    <section aria-label="Photographs" className={className}>
      <p id={hintId} className="sr-only">
        Use the left and right arrow keys to move between photographs.
      </p>
      {/*
        The track is focusable so that it can be scrolled from the keyboard. Clicking a
        photograph is a pointer shortcut for the "Full screen" button below it.
      */}
      {/* eslint-disable-next-line jsx-a11y/no-noninteractive-element-interactions */}
      <div
        ref={trackRef}
        role="group"
        aria-roledescription="carousel"
        aria-label={`Photographs of ${title}`}
        aria-describedby={hintId}
        // eslint-disable-next-line jsx-a11y/no-noninteractive-tabindex
        tabIndex={0}
        onKeyDown={handleTrackKeyDown}
        onClick={handleTrackClick}
        onScroll={syncFromScroll}
        onScrollEnd={handleScrollEnd}
        className={cn(
          // Positioned, so that nothing inside can escape the clipping and widen the page.
          'relative flex cursor-zoom-in snap-x snap-mandatory overflow-x-auto overscroll-x-contain scroll-smooth rounded-lg bg-sunken',
          '[scrollbar-width:none] [&::-webkit-scrollbar]:hidden',
        )}
      >
        {items.map((item) => {
          const shown = item.index === index;
          return (
            <div
              key={item.image.id}
              role="group"
              aria-roledescription="slide"
              aria-label={positionLabel(item.index, total)}
              aria-hidden={shown ? undefined : true}
              inert={!shown}
              className="w-full shrink-0 snap-center snap-always"
            >
              <VehicleImage
                image={item.image}
                ratio={ratio}
                fit="contain"
                square
                illustrativeLabel="top"
                priority={item.index === model.initialIndex}
                sizes={MAIN_SIZES}
              />
            </div>
          );
        })}
      </div>

      <div className="mt-3 flex flex-wrap items-start justify-between gap-x-6 gap-y-3">
        <div aria-live="polite" aria-atomic="true" className="min-w-0 flex-1 basis-72">
          <p className="text-body text-ink">
            <span className="sr-only">Photograph {positionLabel(index, total)}. </span>
            {current.image.caption}
          </p>
          <MediaNotes image={current.image} className="mt-1" />
        </div>
        {/* The pager stays in one piece; on the narrowest screens the button wraps under it. */}
        <div className="flex flex-wrap items-center gap-x-3 gap-y-2">
          <div className="flex items-center gap-1">
            <IconButton
              label="Previous photograph"
              variant="secondary"
              aria-disabled={index === 0 || undefined}
              onClick={() => goTo(index - 1)}
              className={pagerButton}
            >
              <Icon icon={ChevronLeft} />
            </IconButton>
            <p aria-hidden="true" className="min-w-16 text-center text-small text-ink tabular">
              {positionLabel(index, total)}
            </p>
            <IconButton
              label="Next photograph"
              variant="secondary"
              aria-disabled={index === total - 1 || undefined}
              onClick={() => goTo(index + 1)}
              className={pagerButton}
            >
              <Icon icon={ChevronRight} />
            </IconButton>
          </div>
          <Button
            ref={fullScreenRef}
            variant="secondary"
            iconStart={<Icon icon={Maximize2} />}
            onClick={(event) => openZoom(event.currentTarget)}
          >
            Full screen
          </Button>
        </div>
      </div>

      <Tabs
        value={current.category}
        onValueChange={(category) => {
          const group = groups.find((candidate) => candidate.category === category);
          if (group) goTo(group.items[0]!.index);
        }}
        className="mt-5"
      >
        {/* Positioned: the hidden count in each tab must scroll, and be clipped, with it. */}
        <TabsList aria-label="Groups of photographs" className="relative">
          {groups.map((group) => (
            <TabsTrigger key={group.category} value={group.category}>
              {group.label}
              <span aria-hidden="true" className="ml-1.5 text-graphite tabular">
                {group.items.length}
              </span>
              <span className="sr-only">, {formatCount(group.items.length, 'photograph')}</span>
            </TabsTrigger>
          ))}
        </TabsList>
        {groups.map((group) => (
          // The row of thumbnails inside is the panel's stop in the tab order.
          <TabsContent key={group.category} value={group.category} tabIndex={-1} className="pt-3">
            <GalleryThumbnails
              label={`${group.label} photographs`}
              items={group.items}
              selectedIndex={index}
              total={total}
              onSelect={goTo}
              illustrativeStatedBeside={allIllustrative}
            />
          </TabsContent>
        ))}
      </Tabs>
      {allIllustrative && (
        <p
          data-illustrative-statement
          className="mt-2 flex flex-wrap items-center gap-x-3 gap-y-1 text-small text-graphite"
        >
          <Badge tone="inverse">Illustrative demo images</Badge>
          {total === 1
            ? 'The image of this lot is an illustration, not a photograph of the car.'
            : `All ${total} images of this lot are illustrations, not photographs of the car.`}
        </p>
      )}

      <GalleryZoom
        open={zoomOpen}
        onOpenChange={setZoomOpen}
        items={items}
        index={index}
        onIndexChange={goTo}
        title={title}
        groupLabels={groupLabels}
        restoreFocusTo={focusAfterZoom}
      />
    </section>
  );
}

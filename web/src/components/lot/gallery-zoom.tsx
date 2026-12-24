'use client';

import { ChevronLeft, ChevronRight, Scan, X } from 'lucide-react';
import { Dialog as DialogPrimitive } from 'radix-ui';
import {
  useEffect,
  useLayoutEffect,
  useRef,
  useState,
  type KeyboardEvent,
  type MouseEvent,
  type PointerEvent,
  type RefObject,
} from 'react';
import { Icon } from '@/components/ui/icon';
import { IconButton } from '@/components/ui/icon-button';
import { VehicleImage } from '@/components/ui/vehicle-image';
import { cn } from '@/lib/cn';
import { clampIndex, positionLabel, type GalleryItem, type MediaImage } from './lot-gallery.logic';
import { MediaNotes } from './media-notes';

/** How far one press of an arrow key moves a photograph shown at actual size. */
const PAN_STEP = 96;
/** A press that travels further than this is a drag, not a click. */
const DRAG_THRESHOLD = 4;

interface Point {
  x: number;
  y: number;
}

/** Where a click landed on a picture drawn whole inside `box`, as fractions of the picture. */
function pointOnImage(event: MouseEvent, box: DOMRect, image: MediaImage): Point {
  const scale = Math.min(box.width / image.width, box.height / image.height);
  const width = image.width * scale;
  const height = image.height * scale;
  if (width <= 0 || height <= 0) return { x: 0.5, y: 0.5 };
  const left = box.left + (box.width - width) / 2;
  const top = box.top + (box.height - height) / 2;
  const fraction = (value: number) => Math.min(Math.max(value, 0), 1);
  return {
    x: fraction((event.clientX - left) / width),
    y: fraction((event.clientY - top) / height),
  };
}

const pagerButton = 'aria-disabled:cursor-not-allowed aria-disabled:opacity-40';

interface ZoomContentProps {
  items: readonly GalleryItem[];
  index: number;
  onIndexChange: (index: number) => void;
  title: string;
  groupLabel: string;
  restoreFocusTo: RefObject<HTMLElement | null>;
}

function ZoomContent({
  items,
  index,
  onIndexChange,
  title,
  groupLabel,
  restoreFocusTo,
}: ZoomContentProps) {
  const item = items[clampIndex(index, items.length)]!;
  const { image } = item;

  const contentRef = useRef<HTMLDivElement>(null);
  const viewportRef = useRef<HTMLDivElement>(null);
  const fitBoxRef = useRef<HTMLDivElement>(null);
  const drag = useRef<{ id: number; x: number; y: number; left: number; top: number } | null>(null);
  const dragged = useRef(false);

  // Actual size belongs to one image: moving to another returns to the fitted view.
  const [zoom, setZoom] = useState<{ id: string; point: Point } | null>(null);
  const actual = zoom?.id === image.id;
  const point = actual ? zoom.point : null;

  // The space the picture has. Unknown until measured, when zooming is assumed useful.
  const [space, setSpace] = useState<{ width: number; height: number } | null>(null);
  useEffect(() => {
    const viewport = viewportRef.current;
    if (!viewport || typeof ResizeObserver === 'undefined') return;
    const observer = new ResizeObserver(([entry]) => {
      if (entry) setSpace({ width: entry.contentRect.width, height: entry.contentRect.height });
    });
    observer.observe(viewport);
    return () => observer.disconnect();
  }, []);
  const canZoom = space === null || image.width > space.width || image.height > space.height;

  // Open at actual size on the point that was chosen, or on the middle.
  useLayoutEffect(() => {
    const viewport = viewportRef.current;
    if (!viewport || !point) return;
    viewport.scrollLeft = point.x * image.width - viewport.clientWidth / 2;
    viewport.scrollTop = point.y * image.height - viewport.clientHeight / 2;
  }, [point, image.width, image.height]);

  const first = index <= 0;
  const last = index >= items.length - 1;
  const step = (delta: number) => {
    const next = clampIndex(index + delta, items.length);
    if (next !== index) onIndexChange(next);
  };

  const toggle = (at: Point = { x: 0.5, y: 0.5 }) => {
    if (actual) setZoom(null);
    else if (canZoom) setZoom({ id: image.id, point: at });
  };

  const handleKeyDown = (event: KeyboardEvent<HTMLDivElement>) => {
    const viewport = viewportRef.current;
    if (actual && viewport) {
      const moves: Record<string, [number, number]> = {
        ArrowLeft: [-PAN_STEP, 0],
        ArrowRight: [PAN_STEP, 0],
        ArrowUp: [0, -PAN_STEP],
        ArrowDown: [0, PAN_STEP],
      };
      const move = moves[event.key];
      if (!move) return;
      event.preventDefault();
      viewport.scrollLeft += move[0];
      viewport.scrollTop += move[1];
      return;
    }
    if (event.key === 'ArrowLeft') {
      event.preventDefault();
      step(-1);
    } else if (event.key === 'ArrowRight') {
      event.preventDefault();
      step(1);
    }
  };

  // A mouse drags the picture; touch and trackpads pan it by scrolling, natively.
  const handlePointerDown = (event: PointerEvent<HTMLDivElement>) => {
    if (!actual || event.pointerType !== 'mouse' || event.button !== 0) return;
    const viewport = event.currentTarget;
    drag.current = {
      id: event.pointerId,
      x: event.clientX,
      y: event.clientY,
      left: viewport.scrollLeft,
      top: viewport.scrollTop,
    };
    dragged.current = false;
    viewport.setPointerCapture?.(event.pointerId);
  };
  const handlePointerMove = (event: PointerEvent<HTMLDivElement>) => {
    const start = drag.current;
    if (!start || start.id !== event.pointerId) return;
    const dx = event.clientX - start.x;
    const dy = event.clientY - start.y;
    if (Math.abs(dx) + Math.abs(dy) > DRAG_THRESHOLD) dragged.current = true;
    event.currentTarget.scrollLeft = start.left - dx;
    event.currentTarget.scrollTop = start.top - dy;
  };
  const handlePointerEnd = () => {
    drag.current = null;
  };

  const handleClick = (event: MouseEvent<HTMLDivElement>) => {
    if (dragged.current) {
      dragged.current = false;
      return;
    }
    const box = fitBoxRef.current?.getBoundingClientRect();
    toggle(box ? pointOnImage(event, box, image) : undefined);
  };

  return (
    <DialogPrimitive.Content
      ref={contentRef}
      data-surface="inverse"
      aria-describedby={undefined}
      onKeyDown={handleKeyDown}
      onOpenAutoFocus={(event) => {
        // Focus the dialog itself: its title is announced and the arrow keys work at once.
        event.preventDefault();
        contentRef.current?.focus();
      }}
      onCloseAutoFocus={(event) => {
        event.preventDefault();
        restoreFocusTo.current?.focus({ preventScroll: true });
      }}
      className={cn(
        'fixed inset-0 z-dialog flex flex-col bg-inverse text-on-inverse outline-none',
        'data-[state=closed]:animate-fade-out data-[state=open]:animate-fade-in',
      )}
    >
      <header className="flex items-center gap-2 px-4 py-2 sm:px-6">
        <div className="min-w-0 flex-1">
          <DialogPrimitive.Title className="truncate text-small font-semibold">
            Photographs of {title}
          </DialogPrimitive.Title>
          <p className="truncate text-small text-on-inverse-muted">{groupLabel}</p>
        </div>
        <button
          type="button"
          aria-pressed={actual || !canZoom}
          aria-disabled={!canZoom || undefined}
          onClick={() => toggle()}
          className={cn(
            'inline-flex h-10 shrink-0 items-center gap-2 rounded-md px-3 text-small font-medium pointer-coarse:h-11',
            'transition-colors duration-fast hover:bg-inverse-rule',
            'aria-pressed:bg-on-inverse aria-pressed:text-ink',
            'aria-disabled:cursor-not-allowed aria-disabled:opacity-60',
          )}
        >
          <Icon icon={Scan} />
          Actual size
        </button>
        <DialogPrimitive.Close asChild>
          <IconButton label="Close full screen" variant="inverse">
            <Icon icon={X} />
          </IconButton>
        </DialogPrimitive.Close>
      </header>

      {/*
        The picture area is one stop in the tab order so that it can be scrolled from
        the keyboard. A click is a shortcut for the "Actual size" button above.
      */}
      {/* eslint-disable-next-line jsx-a11y/no-noninteractive-element-interactions, jsx-a11y/click-events-have-key-events */}
      <div
        ref={viewportRef}
        role="group"
        aria-label={
          actual
            ? 'Photograph at actual size. Drag, scroll or use the arrow keys to move around it.'
            : 'Photograph fitted to the screen'
        }
        // eslint-disable-next-line jsx-a11y/no-noninteractive-tabindex
        tabIndex={0}
        data-zoom={actual ? 'actual' : 'fit'}
        onClick={handleClick}
        // A press that moves would otherwise start the browser's own drag of the image.
        onDragStart={(event) => event.preventDefault()}
        onPointerDown={handlePointerDown}
        onPointerMove={handlePointerMove}
        onPointerUp={handlePointerEnd}
        onPointerCancel={handlePointerEnd}
        className={cn(
          // A size container, so that the fitted picture can be sized from this space.
          '[container-type:size] relative flex min-h-0 flex-1 overflow-auto overscroll-contain focus-visible:-outline-offset-2',
          actual ? 'cursor-grab select-none active:cursor-grabbing' : canZoom && 'cursor-zoom-in',
        )}
      >
        {actual ? (
          // Auto margins centre a picture smaller than the space and vanish when it
          // is larger, so that every edge can still be reached by scrolling.
          <div className="m-auto shrink-0" style={{ width: image.width, height: image.height }}>
            <VehicleImage
              image={image}
              ratio="container"
              fit="contain"
              square
              illustrativeLabel="top"
              priority
              sizes={`${image.width}px`}
              className="bg-transparent"
            />
          </div>
        ) : (
          // The largest box of the picture's own shape that fits the space, and never
          // larger than the picture: the frame and the picture are then the same box.
          <div
            ref={fitBoxRef}
            className="m-auto shrink-0"
            style={{
              width: `min(100cqw, calc(100cqh * ${image.width} / ${image.height}), ${image.width}px)`,
              aspectRatio: `${image.width} / ${image.height}`,
            }}
          >
            <VehicleImage
              image={image}
              ratio="container"
              fit="contain"
              square
              illustrativeLabel="top"
              priority
              sizes="100vw"
              className="bg-transparent"
            />
          </div>
        )}
      </div>

      <footer className="flex flex-wrap items-end justify-between gap-x-6 gap-y-2 px-4 py-3 sm:px-6">
        <div aria-live="polite" aria-atomic="true" className="max-w-3xl min-w-0 flex-1 basis-64">
          <p className="text-body">
            <span className="sr-only">Photograph {positionLabel(index, items.length)}. </span>
            {image.caption ?? <span className="sr-only">{image.alt}</span>}
          </p>
          <MediaNotes image={image} surface="inverse" className="mt-1" />
        </div>
        <div className="flex shrink-0 items-center gap-1">
          <IconButton
            label="Previous photograph"
            variant="inverse"
            aria-disabled={first || undefined}
            onClick={() => step(-1)}
            className={pagerButton}
          >
            <Icon icon={ChevronLeft} />
          </IconButton>
          <p aria-hidden="true" className="min-w-16 text-center text-small tabular">
            {positionLabel(index, items.length)}
          </p>
          <IconButton
            label="Next photograph"
            variant="inverse"
            aria-disabled={last || undefined}
            onClick={() => step(1)}
            className={pagerButton}
          >
            <Icon icon={ChevronRight} />
          </IconButton>
        </div>
      </footer>
    </DialogPrimitive.Content>
  );
}

export interface GalleryZoomProps extends Omit<ZoomContentProps, 'groupLabel'> {
  open: boolean;
  onOpenChange: (open: boolean) => void;
  /** The name of each group, for the line under the title. */
  groupLabels: Readonly<Record<string, string>>;
}

/**
 * The gallery full screen, on a dark surface. A photograph is fitted to the screen
 * or shown at actual size, where it is moved by dragging, by scrolling or with the
 * arrow keys. Escape and the close button leave; focus returns to `restoreFocusTo`.
 */
export function GalleryZoom({ open, onOpenChange, groupLabels, ...content }: GalleryZoomProps) {
  const item = content.items[clampIndex(content.index, content.items.length)];
  return (
    <DialogPrimitive.Root open={open} onOpenChange={onOpenChange}>
      <DialogPrimitive.Portal>
        {/* The overlay also locks the page behind from scrolling. */}
        <DialogPrimitive.Overlay className="fixed inset-0 z-overlay bg-inverse data-[state=closed]:animate-fade-out data-[state=open]:animate-fade-in" />
        {item && <ZoomContent {...content} groupLabel={groupLabels[item.category] ?? ''} />}
      </DialogPrimitive.Portal>
    </DialogPrimitive.Root>
  );
}

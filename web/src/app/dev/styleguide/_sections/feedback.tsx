import { SearchX } from 'lucide-react';
import { Badge } from '@/components/ui/badge';
import { Button } from '@/components/ui/button';
import { EmptyState } from '@/components/ui/empty-state';
import { Icon } from '@/components/ui/icon';
import { LinkButton, TextLink } from '@/components/ui/link';
import { Notice } from '@/components/ui/notice';
import { Skeleton, SkeletonText } from '@/components/ui/skeleton';
import { StatusLabel } from '@/components/ui/status-label';
import { Chapter, Row, Specimen } from './frame';
import {
  AlertDialogDemo,
  DialogDemo,
  DropdownMenuDemo,
  PopoverDemo,
  SheetDemo,
  ToastDemo,
  TooltipDemo,
} from './overlay-demos';

export function FeedbackChapter() {
  return (
    <Chapter
      id="feedback"
      title="Status and messages"
      lead="A status is always a word; colour only reinforces it. Amber means attention, red means an error, and neither is used for decoration."
    >
      <Specimen title="Status labels">
        <Row className="gap-x-8">
          <StatusLabel tone="positive">Live</StatusLabel>
          <StatusLabel tone="positive">Reserve met</StatusLabel>
          <StatusLabel tone="attention">Awaiting payment</StatusLabel>
          <StatusLabel tone="critical">Payment overdue</StatusLabel>
          <StatusLabel tone="neutral">Scheduled</StatusLabel>
          <StatusLabel tone="inactive">Closed</StatusLabel>
        </Row>
      </Specimen>

      <Specimen title="Badges">
        <Row>
          <Badge>Dealer</Badge>
          <Badge tone="outline">No reserve</Badge>
          <Badge tone="green">Inspected</Badge>
          <Badge tone="amber">Changes requested</Badge>
          <Badge tone="red">Rejected</Badge>
          <Badge tone="inverse">Demo</Badge>
        </Row>
      </Specimen>

      <Specimen title="Notices" className="grid grid-cols-1 gap-4 lg:grid-cols-2">
        <Notice title="Bidding opens on Thursday">
          You can add this lot to your watchlist and we will remind you an hour before.
        </Notice>
        <Notice tone="success" title="Your bidder profile is approved">
          You can now bid on any live auction.
        </Notice>
        <Notice
          tone="attention"
          title="Confirm your phone number to bid"
          actions={
            <LinkButton href="#feedback" size="sm" variant="secondary">
              Verify phone
            </LinkButton>
          }
        >
          We send a code by text message. It takes about a minute.
        </Notice>
        <Notice tone="error" title="Your bid was not placed">
          Another bid arrived first, so the minimum has changed.{' '}
          <TextLink href="#feedback">Review the new minimum</TextLink>.
        </Notice>
      </Specimen>

      <Specimen
        title="Toasts"
        note="Polite confirmations only. Errors and anything about money belong in the page."
      >
        <ToastDemo />
      </Specimen>

      <Specimen
        title="Overlays"
        note="Focus is trapped while open and returns to the trigger on close. Escape closes."
      >
        <Row>
          <DialogDemo />
          <AlertDialogDemo />
          <SheetDemo />
          <PopoverDemo />
          <TooltipDemo />
        </Row>
        <div className="mt-4">
          <DropdownMenuDemo />
        </div>
      </Specimen>

      <Specimen title="Empty state">
        <EmptyState
          icon={<Icon icon={SearchX} size="lg" />}
          title="No lots match these filters"
          headingLevel={3}
          action={<Button variant="secondary">Clear filters</Button>}
        >
          Try a wider price range or another city. New lots are published most weekdays.
        </EmptyState>
      </Specimen>

      <Specimen
        title="Loading"
        note="Still, tinted blocks in the shape of what is coming. Nothing moves."
      >
        <div className="grid max-w-3xl grid-cols-1 gap-gutter sm:grid-cols-2">
          <div>
            <Skeleton className="aspect-3/2 w-full rounded-lg" />
            <Skeleton className="mt-4 h-3 w-24" />
            <Skeleton className="mt-3 h-6 w-3/4" />
            <SkeletonText lines={2} className="mt-4" />
          </div>
          <div>
            <Skeleton className="h-8 w-2/3" />
            <SkeletonText lines={5} className="mt-6" />
          </div>
        </div>
        <p className="mt-6 max-w-2xl text-small text-graphite">
          Pages are sent complete, so placeholders appear only where a page streams a slow part of
          itself. While a link&rsquo;s destination is being prepared, a fine line advances once
          along the top edge of the window, and only if the wait passes 200ms.
        </p>
      </Specimen>
    </Chapter>
  );
}

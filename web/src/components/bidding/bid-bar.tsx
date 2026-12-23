'use client';

import type { ReactNode } from 'react';
import { Button } from '@/components/ui/button';
import { Countdown } from '@/components/ui/countdown';
import { DateTime } from '@/components/ui/date-time';
import { LinkButton } from '@/components/ui/link';
import { Money } from '@/components/ui/money';
import { StatusLabel } from '@/components/ui/status-label';
import { cn } from '@/lib/cn';
import { isAwaitingOutcome } from './bid-flow.logic';
import {
  actionableBlockers,
  connectionWords,
  countdownLabel,
  nextSteps,
  priceHeadline,
  signInStep,
  standingWords,
  type StatusWords,
} from './bid-view.logic';
import { useBidding } from './bidding-provider';

export interface BidBarProps {
  /** Classes for the bar, for example to show it at widths where it is normally hidden. */
  className?: string;
}

/**
 * The bidding bar for small screens: the price, the time and one action, pinned to
 * the bottom edge of the window while the page it sits in is on screen. "Review bid"
 * opens the same flow as the panel, starting with the amount.
 *
 * It is `position: sticky`, not fixed: it occupies its own place at the end of its
 * container, so at the end of the page nothing lies underneath it, and it keeps clear
 * of the home indicator. Render it as the last element of the page's content, inside
 * `<BiddingProvider>`. Hidden from the lg breakpoint, where the panel takes over.
 */
export function BidBar({ className }: BidBarProps) {
  const { auction, phase, live, standing, mode, flow, returnTo, renderedAt } = useBidding();

  const price = priceHeadline(auction, phase);
  const connection = connectionWords(live.connection);
  const personal = standingWords(auction, phase, standing);
  const pending = isAwaitingOutcome(flow.state.step) && !flow.state.open;

  // One status at most: the caller's own position first, then the state of the auction.
  let status: StatusWords | null = null;
  if (connection?.tone === 'attention') status = connection;
  else if (personal) status = personal;
  else if (phase === 'live' && auction.extended) {
    status = { tone: 'attention', label: 'Auction extended' };
  } else if (phase === 'confirming') status = { tone: 'neutral', label: 'Confirming result' };
  else if (mode.kind === 'outcome') {
    status =
      mode.outcome.result === 'sold'
        ? { tone: 'inactive', label: 'Sold' }
        : mode.outcome.result === 'cancelled'
          ? { tone: 'inactive', label: 'Cancelled' }
          : { tone: 'inactive', label: 'Not sold' };
  } else if (connection) status = connection;

  let timing: ReactNode = null;
  if (phase === 'live') {
    timing = (
      <span className="whitespace-nowrap">
        <Countdown
          endsAt={auction.ends_at}
          {...(renderedAt === undefined ? {} : { now: renderedAt })}
          label={countdownLabel(auction)}
        />{' '}
        left
      </span>
    );
  } else if (phase === 'upcoming') {
    timing = (
      <span>
        Opens <DateTime value={auction.starts_at} hideWeekday />
      </span>
    );
  }

  let action: ReactNode = null;
  if (pending) {
    action = <Button onClick={flow.reopen}>Check your bid</Button>;
  } else if (mode.kind === 'entry') {
    action = <Button onClick={flow.openEntry}>Review bid</Button>;
  } else if (mode.kind === 'blocked' || mode.kind === 'upcoming') {
    const steps = standing.signedIn
      ? nextSteps(actionableBlockers(standing.blockers), returnTo)
      : [signInStep(returnTo)];
    const first = steps.find((step) => step.action !== null);
    if (first?.action) {
      action = (
        <LinkButton
          href={first.action.href}
          variant={mode.kind === 'blocked' ? 'primary' : 'secondary'}
        >
          {first.action.label}
        </LinkButton>
      );
    }
  }

  return (
    <section
      aria-label="Bid on this lot"
      tabIndex={-1}
      data-bid-focus-return=""
      className={cn(
        'sticky bottom-0 z-sticky border-t border-control bg-surface lg:hidden',
        // The page margin at the sides; at the bottom, clear of the home indicator.
        'px-margin pt-3 pb-[calc(0.75rem+env(safe-area-inset-bottom))]',
        className,
      )}
    >
      <div className="flex flex-wrap items-center gap-x-4 gap-y-2">
        {/* Wide enough for a status in words; narrower than that, the action wraps below. */}
        <div className="min-w-40 flex-1">
          <p className="flex flex-wrap items-baseline gap-x-2">
            <span className="text-small text-graphite">{price.label}</span>
            <Money
              value={price.amount}
              fallback={price.fallback}
              className="text-body font-semibold text-ink"
            />
          </p>
          <p className="mt-0.5 flex flex-wrap items-center gap-x-3 gap-y-0.5 text-small text-graphite tabular">
            {status && <StatusLabel tone={status.tone}>{status.label}</StatusLabel>}
            {timing}
          </p>
        </div>
        {action && <div className="ml-auto shrink-0">{action}</div>}
      </div>
    </section>
  );
}

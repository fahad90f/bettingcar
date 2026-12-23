'use client';

import { useId, useSyncExternalStore, type ReactNode } from 'react';
import { Button } from '@/components/ui/button';
import { Countdown } from '@/components/ui/countdown';
import { DateTime } from '@/components/ui/date-time';
import { LinkButton } from '@/components/ui/link';
import { Money } from '@/components/ui/money';
import { Notice } from '@/components/ui/notice';
import { Panel } from '@/components/ui/panel';
import { SkeletonText } from '@/components/ui/skeleton';
import { StatusLabel } from '@/components/ui/status-label';
import { serverNow, subscribeToSeconds } from '@/lib/clock';
import { cn } from '@/lib/cn';
import { formatDuration, formatLot, formatMoney } from '@/lib/format';
import { routes } from '@/lib/routes';
import { serverTimeAt, type AuctionOutcome } from './auction-live.logic';
import { BidAmountForm } from './bid-amount-form';
import { BidBlockers } from './bid-blockers';
import { isAwaitingOutcome } from './bid-flow.logic';
import {
  actionableBlockers,
  bidCountWords,
  connectionWords,
  countdownLabel,
  extensionRule,
  hasSeconds,
  minimumNote,
  nextSteps,
  phaseWords,
  priceHeadline,
  reserveWords,
  signInStep,
  standingWords,
} from './bid-view.logic';
import { useBidding } from './bidding-provider';
import { LiveCosts } from './live-costs';

export interface BidPanelProps {
  /**
   * Where the amount is entered. `responsive` (the default, for a lot page that also
   * renders `<BidBar>`) shows the entry form from the lg breakpoint and leaves it to
   * the bar below that. `always` shows it at every width.
   */
  entry?: 'responsive' | 'always';
  /**
   * Keep the panel in view while the page scrolls, from the lg breakpoint. On a short
   * window the panel scrolls within itself rather than hiding its lower half.
   */
  sticky?: boolean;
  className?: string;
}

const section = 'border-t border-mineral px-5 py-4 sm:px-6';

/** The time remaining in words, for assistive technology. It changes without being announced. */
function useTimeLeftLabel(deadline: string, fallback: string, renderedAt: number | undefined) {
  const seconds = useSyncExternalStore(
    subscribeToSeconds,
    () => Math.ceil((Date.parse(deadline) - serverNow()) / 1000),
    () => (renderedAt === undefined ? null : Math.ceil((Date.parse(deadline) - renderedAt) / 1000)),
  );
  if (seconds === null || seconds <= 0) return fallback;
  return `${formatDuration(seconds * 1000)} left. ${fallback}`;
}

function TimeBlock() {
  const { auction, phase, renderedAt } = useBidding();
  const upcoming = phase === 'upcoming';
  const label = useTimeLeftLabel(
    upcoming ? auction.starts_at : auction.ends_at,
    upcoming ? 'Bidding has not opened' : countdownLabel(auction),
    renderedAt,
  );
  const closing = <DateTime value={auction.ends_at} seconds={hasSeconds(auction.ends_at)} />;

  if (phase === 'live' || phase === 'upcoming') {
    return (
      <div className={section}>
        <p className="text-small text-graphite">{upcoming ? 'Opens in' : 'Time left'}</p>
        <Countdown
          endsAt={upcoming ? auction.starts_at : auction.ends_at}
          {...(renderedAt === undefined ? {} : { now: renderedAt })}
          label={label}
          className="mt-0.5 text-title-2 font-semibold text-ink"
        />
        {upcoming && (
          <p className="mt-1 text-small text-graphite">
            Opens <DateTime value={auction.starts_at} />
          </p>
        )}
        <p className="mt-1 text-small text-graphite">Closes {closing}</p>
        {auction.extended && !upcoming && (
          <div className="mt-3 flex flex-wrap items-baseline gap-x-3 gap-y-1">
            <StatusLabel tone="attention">Auction extended</StatusLabel>
            <span className="text-small text-graphite">
              It was due to close at <DateTime value={auction.scheduled_ends_at} format="time" />.
            </span>
          </div>
        )}
      </div>
    );
  }

  if (phase === 'confirming') {
    return (
      <div className={section}>
        <p className="text-small text-graphite">Bidding ended</p>
        <p className="mt-0.5 text-body font-semibold text-ink">{closing}</p>
        <p className="mt-2 text-small text-graphite">
          The auction is confirming the result. This usually takes a few seconds, and nothing shown
          here is final until it has.
        </p>
      </div>
    );
  }

  return (
    <div className={section}>
      <p className="text-small text-graphite">{phase === 'cancelled' ? 'Cancelled' : 'Closed'}</p>
      <p className="mt-0.5 text-body font-semibold text-ink">
        <DateTime value={auction.closed_at ?? auction.ends_at} />
      </p>
    </div>
  );
}

/** The result in one sentence. A final offer is called an offer. */
function outcomeSentence(outcome: AuctionOutcome): string {
  switch (outcome.result) {
    case 'sold':
      return `This lot sold for ${formatMoney(outcome.salePrice)}${outcome.winnerAlias ? ` to ${outcome.winnerAlias}` : ''}.`;
    case 'unsold_reserve_not_met':
      return outcome.finalOffer
        ? `This lot was not sold. The highest offer, ${formatMoney(outcome.finalOffer)}, did not meet the reserve.`
        : 'This lot was not sold. The reserve was not met.';
    case 'unsold_no_bids':
      return 'This lot was not sold. No bids were placed.';
    case 'cancelled':
      return outcome.finalOffer
        ? `This auction was cancelled. The highest offer before that, ${formatMoney(outcome.finalOffer)}, is not a sale.`
        : 'This auction was cancelled.';
  }
}

function Detail({ label, note, children }: { label: string; note?: string; children: ReactNode }) {
  return (
    <div className="flex items-baseline justify-between gap-4">
      <dt className="text-graphite">
        {label}
        {note && <span className="block text-small">{note}</span>}
      </dt>
      <dd className="shrink-0 text-right text-ink">{children}</dd>
    </div>
  );
}

/**
 * The bidding panel of a lot page: the live facts, the caller's own position, and
 * what they can do about it. It places no bid: its form leads to the review dialog.
 *
 * Render it inside `<BiddingProvider>`. On a lot page it is the sticky side column
 * from the lg breakpoint (`sticky`), together with `<BidBar>` for narrower screens.
 */
export function BidPanel({ entry = 'responsive', sticky = false, className }: BidPanelProps) {
  const { lot, auction, phase, live, standing, mode, flow, estimate, returnTo } = useBidding();
  const headingId = useId();

  const phaseLabel = phaseWords(phase, auction);
  const price = priceHeadline(auction, phase);
  const reserve = reserveWords(auction.reserve_status, auction.bid_count);
  const connection = connectionWords(
    live.connection,
    live.lastContactAt === null ? null : serverTimeAt(live, live.lastContactAt),
  );
  const personal = standingWords(auction, phase, standing);
  const pending = isAwaitingOutcome(flow.state.step) && !flow.state.open;
  const biddingOpen = phase === 'live' || phase === 'upcoming';

  const steps = standing.signedIn
    ? nextSteps(actionableBlockers(standing.blockers), returnTo)
    : [signInStep(returnTo)];

  let action: ReactNode = null;
  let actionOnlyWide = false;
  if (pending) {
    action = (
      <Notice
        tone="attention"
        title="We could not confirm your last bid"
        actions={
          <>
            <Button size="sm" onClick={flow.checkAgain}>
              Check again
            </Button>
            <Button size="sm" variant="secondary" onClick={flow.reopen}>
              Details
            </Button>
          </>
        }
      >
        Its answer never arrived. No other bid can be made from this page until we know what
        happened to it.
      </Notice>
    );
  } else {
    switch (mode.kind) {
      case 'entry':
        action = <BidAmountForm />;
        actionOnlyWide = entry === 'responsive';
        break;
      case 'leading':
        action = <LiveCosts estimate={estimate} bidLabel="Your bid" heading="Cost if you win" />;
        break;
      case 'blocked':
        action = (
          <>
            <BidBlockers
              heading={standing.signedIn ? 'Before you can bid' : 'To bid on this lot'}
              steps={steps}
            />
            <LiveCosts
              estimate={estimate}
              bidLabel="Minimum bid"
              heading="Cost if you win at the minimum"
              className="mt-6"
            />
          </>
        );
        break;
      case 'upcoming':
        action = (
          <>
            {(!standing.signedIn || steps.length > 0) && (
              <BidBlockers
                heading="To be ready when bidding opens"
                steps={steps}
                className="mb-6"
              />
            )}
            <LiveCosts
              estimate={estimate}
              bidLabel="Opening bid"
              heading="Cost if you win at the opening bid"
            />
          </>
        );
        break;
      case 'loading':
        action = (
          <div role="status">
            <span className="sr-only">Checking whether you can bid</span>
            <SkeletonText lines={3} />
          </div>
        );
        break;
      case 'outcome':
        action = mode.won ? (
          <LinkButton href={routes.accountWins}>Go to your wins</LinkButton>
        ) : (
          <p className="text-body text-ink">{outcomeSentence(mode.outcome)}</p>
        );
        break;
      case 'confirming':
        break;
    }
  }

  return (
    <Panel
      as="section"
      padding="none"
      aria-labelledby={headingId}
      tabIndex={-1}
      data-bid-focus-return=""
      className={cn(
        sticky &&
          'lg:sticky lg:top-header lg:max-h-[calc(100dvh-var(--spacing-header)-1.5rem)] lg:overflow-y-auto',
        className,
      )}
    >
      <h2 id={headingId} className="sr-only">
        Bidding on {formatLot(lot.lot_number)}
      </h2>

      {connection && (
        <div
          role="status"
          className={cn(
            'flex flex-wrap items-baseline gap-x-3 gap-y-1 rounded-t-lg border-b px-5 py-3 sm:px-6',
            connection.tone === 'attention'
              ? 'border-amber-border bg-amber-tint'
              : 'border-mineral bg-sunken',
          )}
        >
          <StatusLabel tone={connection.tone}>{connection.label}</StatusLabel>
          <span className="text-small text-ink">{connection.detail}</span>
        </div>
      )}

      <div className="px-5 pt-5 pb-4 sm:px-6 sm:pt-6">
        <div className="flex items-center justify-between gap-3">
          <StatusLabel tone={phaseLabel.tone}>{phaseLabel.label}</StatusLabel>
          <span className="text-small text-graphite tabular">{formatLot(lot.lot_number)}</span>
        </div>
        <p className="mt-4 text-small text-graphite">{price.label}</p>
        <Money
          value={price.amount}
          fallback={price.fallback}
          className="mt-0.5 block text-title-1 font-semibold text-ink"
        />
        <div className="mt-2 flex flex-wrap items-center gap-x-4 gap-y-1">
          <StatusLabel tone={reserve.tone}>{reserve.label}</StatusLabel>
          <span className="text-small text-graphite tabular">{bidCountWords(auction)}</span>
        </div>
      </div>

      <TimeBlock />

      {personal && (
        <div className={section}>
          <StatusLabel tone={personal.tone} className="text-body font-semibold">
            {personal.label}
          </StatusLabel>
          <p className="mt-1 text-small text-graphite">{personal.detail}</p>
        </div>
      )}

      {action && (
        <div className={cn(section, 'py-5', actionOnlyWide && 'max-lg:hidden')}>{action}</div>
      )}

      <div className={cn(section, 'text-small')}>
        <dl className="flex flex-col gap-2">
          <Detail label="Opening bid">
            <Money value={auction.opening_bid} />
          </Detail>
          {biddingOpen && (
            <Detail label="Next minimum" note={minimumNote(auction)}>
              <Money value={auction.min_next_bid} />
            </Detail>
          )}
        </dl>
        {biddingOpen && <p className="mt-3 text-graphite">{extensionRule(auction)}</p>}
      </div>
    </Panel>
  );
}

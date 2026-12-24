import NextLink from 'next/link';
import { fuelTypeLabels, transmissionLabels } from '@/components/lot/labels';
import { VehicleTitle } from '@/components/lot/vehicle-title';
import { DateTime } from '@/components/ui/date-time';
import { Money } from '@/components/ui/money';
import { StatusLabel, type StatusTone } from '@/components/ui/status-label';
import { VehicleImage } from '@/components/ui/vehicle-image';
import { cn } from '@/lib/cn';
import { formatCount, formatDistance, formatLot, lotPath } from '@/lib/format';
import { lotStatus, lotTiming, priceLabel, reserveNote, type LotCardData } from './lot-facts.logic';
import { LotTimingValue } from './lot-timing';
import { WatchButton } from './watch-button';

export interface LotCardProps {
  lot: LotCardData;
  /** `requestTime()`, for the first paint of the countdown. */
  now: number;
  /** The page being shown, for signing in to save a lot. */
  returnTo: string;
  /** Load the photograph eagerly: the first row only. */
  priority?: boolean;
  headingLevel?: 2 | 3;
  /** Where the person stands on this lot; shown in place of its status. */
  standing?: { tone: StatusTone; label: string };
  className?: string;
}

/**
 * One lot in a grid: the photograph, then what it is, then the price beside the time.
 * The whole card leads to the lot; the save control sits above that link.
 */
export function LotCard({
  lot,
  now,
  returnTo,
  priority = false,
  headingLevel = 3,
  standing,
  className,
}: LotCardProps) {
  const Heading = headingLevel === 2 ? 'h2' : 'h3';
  const status = standing ?? lotStatus(lot);
  const timing = lotTiming(lot);
  const reserve = reserveNote(lot);

  return (
    <article className={cn('group relative flex flex-col', className)}>
      <div className="relative">
        <VehicleImage
          image={lot.cover}
          ratio="4:3"
          sizes="(min-width: 1024px) 30vw, (min-width: 640px) 45vw, 100vw"
          priority={priority}
          alt={lot.cover ? undefined : ''}
          illustrativeLabel="top"
        />
        <WatchButton
          auctionId={lot.auction_id}
          title={lot.title}
          watching={lot.watching}
          returnTo={returnTo}
          className="absolute top-3 right-3 z-1"
        />
      </div>
      <p className="mt-4 eyebrow text-graphite tabular">
        {formatLot(lot.lot_number)} · {lot.city}
      </p>
      <Heading className="mt-1.5 font-serif text-title-3 font-semibold text-ink">
        <NextLink
          href={lotPath(lot.slug)}
          className="rounded-sm group-hover:text-green after:absolute after:inset-0 after:content-['']"
        >
          <VehicleTitle>{lot.title}</VehicleTitle>
        </NextLink>
      </Heading>
      <p className="mt-1 text-small text-graphite tabular">
        {formatDistance(lot.mileage_km)} · {transmissionLabels[lot.transmission]} ·{' '}
        {fuelTypeLabels[lot.fuel_type]}
      </p>
      <dl className="mt-4 grid grid-cols-2 gap-x-4 border-t border-mineral pt-3">
        <div>
          <dt className="text-small text-graphite">{priceLabel(lot.display_price)}</dt>
          <dd className="mt-0.5">
            <Money
              value={lot.display_price.amount}
              fallback="No bids"
              className="text-body font-semibold"
            />
          </dd>
        </div>
        <div>
          <dt className="text-small text-graphite">{timing.label}</dt>
          <dd className="mt-0.5 text-body font-semibold tabular">
            <LotTimingValue timing={timing} now={now} />
          </dd>
        </div>
      </dl>
      <div className="mt-3 flex flex-wrap items-center gap-x-4 gap-y-1 text-small text-graphite tabular">
        <StatusLabel tone={status.tone}>{status.label}</StatusLabel>
        <span>{formatCount(lot.bid_count, 'bid')}</span>
        {reserve && <span>{reserve}</span>}
      </div>
      {lot.phase === 'live' && (
        <p className="mt-1 text-small text-graphite">
          Closes <DateTime value={lot.ends_at} />
          {lot.extended && ' (extended)'}
        </p>
      )}
    </article>
  );
}

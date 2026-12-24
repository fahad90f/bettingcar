import { ArrowRight } from 'lucide-react';
import NextLink from 'next/link';
import { fuelTypeLabels, transmissionLabels } from '@/components/lot/labels';
import { VehicleTitle } from '@/components/lot/vehicle-title';
import { Countdown } from '@/components/ui/countdown';
import { DateTime } from '@/components/ui/date-time';
import { Col, Grid } from '@/components/ui/grid';
import { Icon } from '@/components/ui/icon';
import { LinkButton } from '@/components/ui/link';
import { Money } from '@/components/ui/money';
import { StatusLabel } from '@/components/ui/status-label';
import { Eyebrow, Heading, Text } from '@/components/ui/typography';
import { VehicleImage } from '@/components/ui/vehicle-image';
import { formatCount, formatDistance, formatLot, lotPath } from '@/lib/format';
import { lotStatus, priceLabel, reserveNote, type LotCardData } from './lot-facts.logic';
import { WatchButton } from './watch-button';

export interface FeaturedLotProps {
  lot: LotCardData;
  now: number;
  returnTo: string;
}

/** The lot staff chose for the front page: seven columns of photograph, five of facts. */
export function FeaturedLot({ lot, now, returnTo }: FeaturedLotProps) {
  const status = lotStatus(lot);
  const reserve = reserveNote(lot);
  const live = lot.phase === 'live';
  const href = lotPath(lot.slug);

  return (
    <article aria-labelledby="featured-lot">
      <Grid className="items-stretch">
        <Col lg={7}>
          <NextLink href={href} tabIndex={-1} aria-hidden="true" className="block">
            <VehicleImage
              image={lot.cover}
              ratio="4:3"
              priority
              sizes="(min-width: 1024px) 57vw, 100vw"
              alt=""
              illustrativeLabel="top"
            />
          </NextLink>
        </Col>
        <Col lg={5} className="flex flex-col lg:pl-4">
          <div className="flex flex-wrap items-center justify-between gap-3">
            <Eyebrow className="tabular">
              Featured · {formatLot(lot.lot_number)} · {lot.city}
            </Eyebrow>
            <StatusLabel tone={status.tone}>{status.label}</StatusLabel>
          </div>
          <Heading level={2} size="title-1" id="featured-lot" className="mt-4">
            <VehicleTitle>{lot.title}</VehicleTitle>
          </Heading>
          <Text tone="muted" className="mt-3 tabular">
            {formatDistance(lot.mileage_km)} · {transmissionLabels[lot.transmission]} ·{' '}
            {fuelTypeLabels[lot.fuel_type]}
          </Text>

          <dl className="mt-6 border-t border-mineral lg:mt-auto">
            <div className="border-b border-mineral py-4">
              <dt className="text-small text-graphite">{priceLabel(lot.display_price)}</dt>
              <dd className="mt-1 text-title-1 leading-tight font-semibold tabular">
                <Money value={lot.display_price.amount} fallback="No bids" />
              </dd>
              <dd className="mt-1 text-small text-graphite tabular">
                {formatCount(lot.bid_count, 'bid')}
                {reserve && ` · ${reserve}`}
              </dd>
            </div>
            <div className="border-b border-mineral py-4">
              <dt className="text-small text-graphite">{live ? 'Time left' : 'Opens'}</dt>
              <dd className="mt-1 text-title-3 font-semibold tabular">
                {live ? (
                  <Countdown endsAt={lot.ends_at} now={now} />
                ) : (
                  <DateTime value={lot.starts_at} />
                )}
              </dd>
              {live && (
                <dd className="mt-1 text-small text-graphite">
                  Closes <DateTime value={lot.ends_at} />
                </dd>
              )}
            </div>
          </dl>

          <div className="mt-6 flex flex-wrap gap-3">
            <LinkButton href={href} size="lg" iconEnd={<Icon icon={ArrowRight} />}>
              {live ? 'View lot and bid' : 'View lot'}
            </LinkButton>
            <WatchButton
              auctionId={lot.auction_id}
              title={lot.title}
              watching={lot.watching}
              returnTo={returnTo}
              variant="button"
              className="min-h-12"
            />
          </div>
        </Col>
      </Grid>
    </article>
  );
}

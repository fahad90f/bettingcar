import NextLink from 'next/link';
import { VehicleTitle } from '@/components/lot/vehicle-title';
import { Money } from '@/components/ui/money';
import { VehicleImage } from '@/components/ui/vehicle-image';
import { formatDistance, formatLot, lotPath } from '@/lib/format';
import { lotStatus, lotTiming, priceLabel, type LotCardData } from './lot-facts.logic';
import { LotTimingValue } from './lot-timing';

export interface LotRowsProps {
  /** Names the list for assistive technology. */
  label: string;
  lots: readonly LotCardData[];
  now: number;
}

/**
 * Lots as ruled lines instead of cards, where the reader compares facts rather than
 * photographs: what opens next, what sold and for how much.
 */
export function LotRows({ label, lots, now }: LotRowsProps) {
  return (
    <ul aria-label={label} className="border-t border-mineral">
      {lots.map((lot) => {
        const timing = lotTiming(lot);
        return (
          <li
            key={lot.auction_id}
            className="group relative grid grid-cols-[6rem_1fr] gap-x-4 border-b border-mineral py-4 sm:grid-cols-[8rem_1fr_auto] sm:gap-x-5"
          >
            <VehicleImage
              image={lot.cover}
              ratio="4:3"
              sizes="8rem"
              alt=""
              illustrativeLabel="bottom"
              className="row-span-2 sm:row-span-1"
            />
            <div className="min-w-0 self-center">
              <p className="eyebrow text-graphite tabular">
                {formatLot(lot.lot_number)} · {lot.city}
              </p>
              <h3 className="mt-1 text-body font-semibold text-ink">
                <NextLink
                  href={lotPath(lot.slug)}
                  className="rounded-sm group-hover:text-green after:absolute after:inset-0 after:content-['']"
                >
                  <VehicleTitle>{lot.title}</VehicleTitle>
                </NextLink>
              </h3>
              <p className="mt-0.5 text-small text-graphite tabular">
                {formatDistance(lot.mileage_km)}
                {lot.phase === 'closed' && ` · ${lotStatus(lot).label}`}
              </p>
            </div>
            <dl className="col-start-2 mt-2 self-center text-small tabular sm:col-start-3 sm:mt-0 sm:text-right">
              <div className="flex flex-wrap gap-x-2 sm:justify-end">
                <dt className="text-graphite">{priceLabel(lot.display_price)}</dt>
                <dd className="font-semibold text-ink">
                  <Money value={lot.display_price.amount} fallback="No bids" />
                </dd>
              </div>
              <div className="mt-0.5 flex flex-wrap gap-x-2 text-graphite sm:justify-end">
                <dt>{timing.label}</dt>
                <dd>
                  <LotTimingValue timing={timing} now={now} />
                </dd>
              </div>
            </dl>
          </li>
        );
      })}
    </ul>
  );
}

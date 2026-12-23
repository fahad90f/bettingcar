import NextLink from 'next/link';
import { Countdown } from '@/components/ui/countdown';
import { DateTime } from '@/components/ui/date-time';
import { Money } from '@/components/ui/money';
import { StatusLabel, type StatusTone } from '@/components/ui/status-label';
import { VehicleImage } from '@/components/ui/vehicle-image';
import type { VehicleImageData } from '@/components/ui/vehicle-image.logic';
import {
  formatCount,
  formatDistance,
  formatLot,
  lotPath,
  type DateInput,
  type Money as MoneyValue,
} from '@/lib/format';

export interface SampleLot {
  lotNumber: number;
  slug: string;
  title: string;
  city: string;
  mileageKm: number | null;
  detail: string;
  image: VehicleImageData | null;
  status: { tone: StatusTone; label: string };
  priceLabel: string;
  price: MoneyValue | null;
  bidCount: number;
  /** Set while bidding is open. */
  endsAt?: string;
  /** What to show in place of the countdown otherwise: "Opens" or "Closed", and when. */
  timing?: { label: string; at: DateInput };
}

/**
 * A sample of the catalogue card: photograph first, then a few facts on one
 * baseline grid, a fine rule, and the price beside the time. No frame and no shadow;
 * the grid and the photographs give the page its structure.
 */
export function SampleLotCard({ lot, now }: { lot: SampleLot; now: number }) {
  return (
    <article className="group relative flex flex-col">
      <VehicleImage
        image={lot.image}
        sizes="(min-width: 1024px) 30vw, (min-width: 640px) 45vw, 100vw"
      />
      <p className="mt-4 eyebrow text-graphite tabular">
        {formatLot(lot.lotNumber)} · {lot.city}
      </p>
      <h3 className="mt-1.5 font-serif text-title-3 font-semibold text-ink">
        <NextLink
          href={lotPath(lot.slug)}
          className="rounded-sm group-hover:text-green after:absolute after:inset-0 after:content-['']"
        >
          {lot.title}
        </NextLink>
      </h3>
      <p className="mt-1 text-small text-graphite tabular">
        {formatDistance(lot.mileageKm)} · {lot.detail}
      </p>
      <dl className="mt-4 grid grid-cols-2 gap-x-4 border-t border-mineral pt-3">
        <div>
          <dt className="text-small text-graphite">{lot.priceLabel}</dt>
          <dd className="mt-0.5">
            <Money value={lot.price} fallback="No bids" className="text-body font-semibold" />
          </dd>
        </div>
        <div>
          <dt className="text-small text-graphite">{lot.endsAt ? 'Time left' : 'Timing'}</dt>
          <dd className="mt-0.5 text-body font-semibold tabular">
            {lot.endsAt ? (
              <Countdown endsAt={lot.endsAt} now={now} />
            ) : (
              lot.timing && (
                <>
                  {lot.timing.label} <DateTime value={lot.timing.at} format="date" hideWeekday />
                </>
              )
            )}
          </dd>
        </div>
      </dl>
      <div className="mt-3 flex flex-wrap items-center gap-x-4 gap-y-1">
        <StatusLabel tone={lot.status.tone}>{lot.status.label}</StatusLabel>
        <span className="text-small text-graphite tabular">{formatCount(lot.bidCount, 'bid')}</span>
      </div>
    </article>
  );
}

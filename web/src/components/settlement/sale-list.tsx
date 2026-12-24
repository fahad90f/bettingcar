import { DateTime } from '@/components/ui/date-time';
import { TextLink } from '@/components/ui/link';
import { Money } from '@/components/ui/money';
import { StatusLabel } from '@/components/ui/status-label';
import { VehicleImage } from '@/components/ui/vehicle-image';
import type { Schema } from '@/lib/api/types';
import { formatLot } from '@/lib/format';
import { salePath, type SaleRole } from '@/lib/routes';
import { responsibleWords, settlementStatus } from './settlement-words';

/** Sales a person is part of, as buyer or seller, each with what happens next. */
export function SaleList({
  sales,
  label,
  role = 'buyer',
}: {
  sales: readonly Schema<'SettlementSummary'>[];
  label: string;
  /** Which side of these sales the person is on. */
  role?: SaleRole;
}) {
  return (
    <ul aria-label={label} className="border-t border-mineral">
      {sales.map((sale) => {
        const status = settlementStatus[sale.status];
        return (
          <li
            key={sale.id}
            className="grid grid-cols-[6rem_1fr] gap-4 border-b border-mineral py-5 sm:grid-cols-[8rem_1fr_auto]"
          >
            <VehicleImage image={sale.lot.cover} ratio="4:3" sizes="8rem" alt="" />
            <div className="min-w-0">
              <p className="eyebrow text-graphite tabular">{formatLot(sale.lot.lot_number)}</p>
              <TextLink href={salePath(sale.id, role)} className="font-semibold">
                {sale.lot.title}
              </TextLink>
              <p className="mt-2">
                <StatusLabel tone={status.tone}>{status.label}</StatusLabel>
              </p>
              {sale.next_step && (
                <p className="mt-1 text-small text-graphite">
                  Next: {sale.next_step.label} (
                  {responsibleWords[sale.next_step.responsible].toLowerCase()})
                </p>
              )}
            </div>
            <dl className="col-span-2 text-small tabular sm:col-span-1 sm:text-right">
              <div className="mb-1">
                <dt className="inline text-graphite">Winning bid </dt>
                <dd className="inline font-semibold">
                  <Money value={sale.winning_bid} />
                </dd>
              </div>
              {!sale.paid_at && sale.status === 'awaiting_payment' ? (
                <div>
                  <dt className="inline text-graphite">Payment due </dt>
                  <dd className="inline">
                    <DateTime value={sale.payment_due_at} hideWeekday />
                  </dd>
                </div>
              ) : (
                <div>
                  <dt className="inline text-graphite">Sold </dt>
                  <dd className="inline">
                    <DateTime value={sale.created_at} format="date" hideWeekday />
                  </dd>
                </div>
              )}
            </dl>
          </li>
        );
      })}
    </ul>
  );
}

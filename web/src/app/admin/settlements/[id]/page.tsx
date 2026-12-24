import type { Metadata } from 'next';
import { notFound } from 'next/navigation';
import { cache } from 'react';
import { adminAccess } from '@/components/admin/access';
import { isRecordId } from '@/components/admin/list-query.logic';
import { LotRef } from '@/components/admin/lot-ref';
import { readRecord } from '@/components/admin/read';
import { AsideGroup, RecordLayout } from '@/components/admin/record-layout';
import { RecordStatus } from '@/components/admin/record-status';
import {
  HoldPayout,
  ReconcileSettlement,
  RefundBuyer,
  ReleasePayout,
} from '@/components/admin/settlement-actions';
import {
  canHold,
  canRelease,
  refundSituation,
  releaseObstacles,
  saleUndone,
} from '@/components/admin/settlement.logic';
import { statusWord } from '@/components/admin/status';
import { Withheld } from '@/components/admin/withheld';
import { AreaHeading } from '@/components/layout/area-heading';
import { DateTime } from '@/components/ui/date-time';
import { TextLink } from '@/components/ui/link';
import { Money } from '@/components/ui/money';
import { Notice } from '@/components/ui/notice';
import { Text } from '@/components/ui/typography';
import { serverApi } from '@/lib/api/server';
import type { Schema } from '@/lib/api/types';
import { formatLot } from '@/lib/format';
import { pageMetadata } from '@/lib/metadata';
import { can } from '@/lib/permissions';
import { adminRecordPath, routes } from '@/lib/routes';
import { requireStaff, type SignedInSession } from '@/lib/session';
import {
  Cases,
  Evidence,
  Handover,
  Parties,
  Payments,
  ProviderEvents,
  Statements,
} from './_sections/settlement-sections';

type Settlement = Schema<'AdminSettlement'>;

interface SettlementPageProps {
  params: Promise<{ id: string }>;
}

const getSettlement = cache(async (id: string) => {
  if (!isRecordId(id)) notFound();
  const api = await serverApi();
  return readRecord(api.GET('/v1/admin/settlements/{id}', { params: { path: { id } } }));
});

export async function generateMetadata({ params }: SettlementPageProps): Promise<Metadata> {
  await requireStaff(...adminAccess.settlements);
  const { id } = await params;
  const sale = await getSettlement(id);
  return pageMetadata({
    title: `Settlement of ${formatLot(sale.auction.lot_number)}: ${sale.auction.title}`,
    path: adminRecordPath('settlement', id),
    noindex: true,
  });
}

export default async function SettlementPage({ params }: SettlementPageProps) {
  const session = await requireStaff(...adminAccess.settlements);
  const sale = await getSettlement((await params).id);
  const refund = refundSituation(sale);

  return (
    <>
      <AreaHeading
        breadcrumbs={[
          { label: 'Settlements', href: routes.adminSettlements },
          { label: formatLot(sale.auction.lot_number) },
        ]}
        title={`Settlement of ${formatLot(sale.auction.lot_number)}: ${sale.auction.title}`}
        lead={
          <span className="flex flex-wrap items-baseline gap-x-5 gap-y-1">
            <RecordStatus kind="settlement" value={sale.status} />
            {sale.status_before_hold && (
              <span className="text-small">
                Before the hold: {statusWord('settlement', sale.status_before_hold).label}
              </span>
            )}
          </span>
        }
      />
      {refund.state === 'possible' && refund.owed && (
        <Notice tone="attention" title="A refund is due" className="mb-8">
          The sale was cancelled, and <Money value={refund.amount} /> of what the buyer paid has not
          been returned.
          {!can(session, 'refunds.issue') && ' Finance issues the refund.'}
        </Notice>
      )}
      {sale.cancel_reason && (
        <Notice title="Why the sale was cancelled" className="mb-8">
          {sale.cancel_reason}
        </Notice>
      )}
      <RecordLayout
        aside={
          <>
            <PayoutGroup sale={sale} session={session} />
            <BuyerMoneyGroup sale={sale} session={session} />
            <AsideGroup title="Related">
              <LotRef auction={sale.auction} />
              {can(session, ...adminAccess.listings) && (
                <TextLink
                  href={adminRecordPath('listing', sale.listing_id)}
                  className="self-start text-small"
                >
                  The listing
                </TextLink>
              )}
            </AsideGroup>
          </>
        }
      >
        <Parties sale={sale} />
        <Cases sale={sale} holder={session} />
        <Handover sale={sale} holder={session} />
        <Statements sale={sale} />
        <Payments sale={sale} />
        <ProviderEvents sale={sale} />
        <Evidence sale={sale} holder={session} />
      </RecordLayout>
    </>
  );
}

function PayoutGroup({ sale, session }: { sale: Settlement; session: SignedInSession }) {
  const { payout } = sale;
  const { destination } = payout;
  const obstacles = releaseObstacles(sale);
  const mayRelease = can(session, 'payouts.release');
  const releasable = canRelease(sale);
  const holdable = canHold(sale);
  if (saleUndone(sale.status)) {
    return (
      <AsideGroup title="Payout to the seller">
        <Text size="small">None. The sale was undone, so the seller is not paid.</Text>
      </AsideGroup>
    );
  }
  return (
    <AsideGroup title="Payout to the seller">
      <p className="text-title-3">
        <Money value={payout.amount} />
      </p>
      <RecordStatus kind="payout" value={payout.status} />
      <Text size="small">
        {sale.withheld.includes('payout_destination') ? (
          <>
            Bank account: <Withheld />
          </>
        ) : destination ? (
          `${destination.bank_name}, ending in ${destination.iban_last4}, held by ${destination.account_title}.`
        ) : (
          'The seller has no approved bank account.'
        )}
      </Text>
      {payout.status === 'released' && (
        <Text size="small">
          Released by {payout.released_by?.display_name ?? 'a member of staff'}
          {payout.released_at && (
            <>
              , <DateTime value={payout.released_at} hideWeekday />
            </>
          )}
          . Bank’s reference: <span className="wrap-anywhere">{payout.reference}</span>
        </Text>
      )}
      {obstacles.length > 0 && (
        <div className="text-small">
          <p className="font-semibold">In the way of a release</p>
          <ul className="mt-1 list-disc pl-5">
            {obstacles.map((obstacle) => (
              <li key={obstacle}>{obstacle}</li>
            ))}
          </ul>
        </div>
      )}
      {mayRelease && (releasable || holdable) && (
        <>
          <div className="flex flex-wrap gap-2">
            {releasable && destination && (
              <ReleasePayout
                settlementId={sale.id}
                amount={payout.amount}
                account={`${destination.bank_name}, ending in ${destination.iban_last4}, held by ${destination.account_title}`}
              />
            )}
            {holdable && <HoldPayout settlementId={sale.id} />}
          </div>
          <Text size="small" tone="muted">
            A decision about the payout needs a fresh verification.
          </Text>
        </>
      )}
      {!mayRelease && payout.status !== 'released' && (
        <Text size="small" tone="muted">
          Finance releases or holds it.
        </Text>
      )}
    </AsideGroup>
  );
}

function BuyerMoneyGroup({ sale, session }: { sale: Settlement; session: SignedInSession }) {
  const refund = refundSituation(sale);
  return (
    <AsideGroup title="The buyer’s payment">
      <Text size="small">
        {sale.paid_at ? (
          <>
            Confirmed by the provider on <DateTime value={sale.paid_at} hideWeekday />.
          </>
        ) : (
          <>
            Due by <DateTime value={sale.payment_due_at} hideWeekday />.
          </>
        )}
      </Text>
      {can(session, 'refunds.issue') &&
        (refund.state === 'possible' ? (
          <div>
            <RefundBuyer settlementId={sale.id} most={refund.amount} />
          </div>
        ) : (
          <Text size="small" tone="muted">
            No refund: {refund.why.charAt(0).toLowerCase() + refund.why.slice(1)}
          </Text>
        ))}
      {can(session, 'settlements.manage') && sale.payment_orders.length > 0 && (
        <ReconcileSettlement settlementId={sale.id} />
      )}
    </AsideGroup>
  );
}

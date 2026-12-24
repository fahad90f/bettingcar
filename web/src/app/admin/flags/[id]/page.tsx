import type { Metadata } from 'next';
import { notFound } from 'next/navigation';
import { cache } from 'react';
import { adminAccess } from '@/components/admin/access';
import {
  describeEvidence,
  describeRule,
  flagRuleTitle,
} from '@/components/admin/flag-evidence.logic';
import { isRecordId } from '@/components/admin/list-query.logic';
import { LotRef } from '@/components/admin/lot-ref';
import { PersonRef } from '@/components/admin/person-ref';
import { readRecord } from '@/components/admin/read';
import { AsideGroup, RecordLayout } from '@/components/admin/record-layout';
import { RecordSection } from '@/components/admin/record-section';
import { RecordStatus } from '@/components/admin/record-status';
import { AreaHeading } from '@/components/layout/area-heading';
import { DataTable } from '@/components/ui/data-table';
import { DateTime } from '@/components/ui/date-time';
import { DescriptionItem, DescriptionList } from '@/components/ui/description-list';
import { LinkButton } from '@/components/ui/link';
import { Money } from '@/components/ui/money';
import { Text } from '@/components/ui/typography';
import { serverApi } from '@/lib/api/server';
import { formatLot } from '@/lib/format';
import { pageMetadata } from '@/lib/metadata';
import { adminRecordPath, routes } from '@/lib/routes';
import { requireStaff } from '@/lib/session';

interface FlagPageProps {
  params: Promise<{ id: string }>;
}

const getFlag = cache(async (id: string) => {
  if (!isRecordId(id)) notFound();
  const api = await serverApi();
  return readRecord(api.GET('/v1/admin/bidding-flags/{id}', { params: { path: { id } } }));
});

export async function generateMetadata({ params }: FlagPageProps): Promise<Metadata> {
  await requireStaff(...adminAccess.flags);
  const { id } = await params;
  const flag = await getFlag(id);
  return pageMetadata({
    title: `Flag: ${flagRuleTitle(flag.rule_code)}, ${formatLot(flag.auction.lot_number)}`,
    path: adminRecordPath('flag', id),
    noindex: true,
  });
}

export default async function FlagPage({ params }: FlagPageProps) {
  await requireStaff(...adminAccess.flags);
  const flag = await getFlag((await params).id);
  const api = await serverApi();
  const auction = await readRecord(
    api.GET('/v1/admin/auctions/{auction_id}', {
      params: { path: { auction_id: flag.auction.auction_id } },
    }),
  );
  const rule = describeRule(flag.rule_code);
  const concerned = new Map(flag.subjects.map(({ alias, user }) => [alias, user]));

  return (
    <>
      <AreaHeading
        breadcrumbs={[
          { label: 'Suspicious bidding', href: routes.adminFlags },
          { label: formatLot(flag.auction.lot_number) },
        ]}
        title={rule.title}
        lead={<RecordStatus kind="flag" value={flag.status} />}
      />
      <RecordLayout
        aside={
          <>
            <AsideGroup title={flag.status === 'open' ? 'Decide' : 'Decision'}>
              <Text size="small">
                {flag.status === 'open'
                  ? 'The review is recorded and decided in the case. Until then nothing happens to the accounts, the bids or the lot.'
                  : 'The case this flag belongs to has been decided.'}
              </Text>
              {flag.case ? (
                <LinkButton
                  href={adminRecordPath('case', flag.case.id)}
                  variant={flag.status === 'open' ? 'primary' : 'secondary'}
                >
                  Open case {flag.case.case_number}
                </LinkButton>
              ) : (
                <Text size="small" tone="muted">
                  No case has been opened for this flag.
                </Text>
              )}
            </AsideGroup>
            <AsideGroup title="Lot">
              <LotRef auction={flag.auction} />
              <RecordStatus kind="auction" value={flag.auction.status} />
            </AsideGroup>
          </>
        }
      >
        <RecordSection title="What was noticed">
          <Text>{rule.meaning}</Text>
          <Text className="mt-3">
            <span className="font-semibold">What it does not prove.</span> {rule.caution}
          </Text>
          <DescriptionList className="mt-5">
            {describeEvidence(flag.evidence).map((fact) => (
              <DescriptionItem key={fact.label} label={fact.label}>
                {'at' in fact.value ? (
                  <DateTime value={fact.value.at} seconds />
                ) : (
                  <span className="wrap-anywhere">{fact.value.text}</span>
                )}
              </DescriptionItem>
            ))}
            <DescriptionItem label="Raised">
              <DateTime value={flag.created_at} seconds />
            </DescriptionItem>
          </DescriptionList>
        </RecordSection>

        <RecordSection title="Accounts concerned">
          <DataTable
            caption="Accounts this flag concerns"
            hideCaption
            columns={[
              {
                id: 'account',
                header: 'Account',
                lead: true,
                cell: ({ user }) => <PersonRef user={user} />,
              },
              {
                id: 'part',
                header: 'Part in this lot',
                cell: ({ alias, user }) =>
                  alias ?? (user.id === auction.seller.id ? 'The seller' : 'On the seller’s team'),
              },
              {
                id: 'bids',
                header: 'Bids',
                numeric: true,
                cell: ({ alias }) =>
                  auction.bidders.find((bidder) => bidder.alias === alias)?.bid_count ?? 0,
              },
            ]}
            rows={flag.subjects}
            rowKey={({ user }) => user.id}
          />
        </RecordSection>

        <RecordSection
          title="The bids on this lot"
          lead="The whole ledger, newest first, with the accounts concerned by name. Nobody can change it."
        >
          <DataTable
            caption="Bid ledger of the lot"
            hideCaption
            dense
            columns={[
              {
                id: 'seq',
                header: 'No.',
                numeric: true,
                className: 'md:w-14',
                cell: (bid) => bid.seq,
              },
              {
                id: 'bidder',
                header: 'Bidder',
                lead: true,
                cell: (bid) => {
                  const user = concerned.get(bid.alias);
                  return user ? (
                    <span className="font-semibold">
                      {bid.alias}, {user.display_name}
                    </span>
                  ) : (
                    bid.alias
                  );
                },
              },
              {
                id: 'amount',
                header: 'Amount',
                numeric: true,
                cell: (bid) => <Money value={bid.amount} />,
              },
              {
                id: 'accepted',
                header: 'Accepted',
                cell: (bid) => <DateTime value={bid.accepted_at} seconds hideWeekday />,
              },
            ]}
            rows={[...auction.bids].reverse()}
            rowKey={(bid) => bid.id}
            empty={<Text tone="muted">No bid has been accepted.</Text>}
          />
        </RecordSection>
      </RecordLayout>
    </>
  );
}

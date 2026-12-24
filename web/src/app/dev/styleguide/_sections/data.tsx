import { Button } from '@/components/ui/button';
import { Checklist, ChecklistItem } from '@/components/ui/checklist';
import { Countdown } from '@/components/ui/countdown';
import { DataTable, type DataTableColumn } from '@/components/ui/data-table';
import { DateTime } from '@/components/ui/date-time';
import { DescriptionItem, DescriptionList } from '@/components/ui/description-list';
import { Money } from '@/components/ui/money';
import { Panel } from '@/components/ui/panel';
import { StatusLabel } from '@/components/ui/status-label';
import { Text } from '@/components/ui/typography';
import { settlement } from '@/config/market';
import { moneyFromMinor } from '@/lib/amount';
import { formatDistance, formatNumber } from '@/lib/format';
import type { Money as MoneyValue } from '@/lib/format';
import { Chapter, Specimen } from './frame';

interface BidRow {
  seq: number;
  bidder: string;
  amount: MoneyValue;
  at: string;
  extended: boolean;
}

function sampleBids(now: number): BidRow[] {
  const minutesAgo = (minutes: number) => new Date(now - minutes * 60_000).toISOString();
  return [
    {
      seq: 14,
      bidder: 'Bidder 6',
      amount: moneyFromMinor(845_000_000),
      at: minutesAgo(3),
      extended: false,
    },
    {
      seq: 13,
      bidder: 'Bidder 2',
      amount: moneyFromMinor(842_500_000),
      at: minutesAgo(11),
      extended: false,
    },
    {
      seq: 12,
      bidder: 'Bidder 6',
      amount: moneyFromMinor(840_000_000),
      at: minutesAgo(48),
      extended: false,
    },
    {
      seq: 11,
      bidder: 'Bidder 4',
      amount: moneyFromMinor(832_500_000),
      at: minutesAgo(190),
      extended: false,
    },
  ];
}

const bidColumns: DataTableColumn<BidRow>[] = [
  { id: 'seq', header: 'No.', numeric: true, className: 'md:w-14', cell: (bid) => bid.seq },
  { id: 'bidder', header: 'Bidder', cell: (bid) => bid.bidder },
  { id: 'at', header: 'Accepted', cell: (bid) => <DateTime value={bid.at} seconds hideWeekday /> },
  {
    id: 'amount',
    header: 'Amount',
    numeric: true,
    cell: (bid) => <Money value={bid.amount} className="font-medium" />,
  },
];

const stateBySample = [
  'done',
  'done',
  'current',
  'pending',
  'pending',
  'pending',
  'pending',
  'pending',
] as const;
const responsibleLabel = {
  buyer: 'Buyer',
  seller: 'Seller',
  both: 'Buyer and seller',
  staff: 'Auction house',
};

export function DataChapter({ now }: { now: number }) {
  const endsSoon = new Date(now + (4 * 3600 + 15 * 60 + 9) * 1000).toISOString();
  const endsLater = new Date(now + (2 * 86_400 + 4 * 3600 + 15 * 60) * 1000).toISOString();
  const paidAt = new Date(now - 26 * 3600 * 1000).toISOString();

  return (
    <Chapter
      id="data"
      title="Facts and figures"
      lead="Specifications, prices, times and progress. Missing facts say Unknown; they are never blank and never guessed."
    >
      <Specimen
        title="Specification list"
        note="<DescriptionList>, here in two columns from 768px."
      >
        <DescriptionList columns={2}>
          <DescriptionItem label="Make and model">Honda Civic RS</DescriptionItem>
          <DescriptionItem label="Model year">2022</DescriptionItem>
          <DescriptionItem label="Mileage" note="Seller statement, odometer photographed">
            {formatDistance(38_400)}
          </DescriptionItem>
          <DescriptionItem label="Engine">{formatNumber(1498)} cc turbo petrol</DescriptionItem>
          <DescriptionItem label="Transmission">CVT</DescriptionItem>
          <DescriptionItem label="Registered in">Punjab, 2022</DescriptionItem>
          <DescriptionItem label="Previous owners">{null}</DescriptionItem>
          <DescriptionItem label="Service history" note="Not stated by the seller" />
        </DescriptionList>
      </Specimen>

      <Specimen title="Money, dates and countdowns">
        <div className="grid grid-cols-1 gap-gutter md:grid-cols-2">
          <Panel>
            <Text size="small" tone="muted">
              Current bid
            </Text>
            <Money
              value={moneyFromMinor(845_000_000)}
              className="mt-1 block text-title-1 font-semibold"
            />
            <div className="mt-2 flex flex-wrap items-center gap-x-4 gap-y-1">
              <StatusLabel tone="positive">Reserve met</StatusLabel>
              <Text as="span" size="small" tone="muted">
                14 bids
              </Text>
            </div>
            <div className="mt-6 border-t border-mineral pt-5">
              <Text size="small" tone="muted" className="mb-2">
                Time left
              </Text>
              <Countdown endsAt={endsSoon} now={now} variant="segments" />
              <Text size="small" tone="muted" className="mt-3">
                Ends <DateTime value={endsSoon} />
              </Text>
            </div>
          </Panel>
          <dl className="grid grid-cols-[minmax(0,9rem)_minmax(0,1fr)] content-start gap-x-gutter gap-y-3">
            <dt className="text-small text-graphite">Inline countdown</dt>
            <dd>
              <Countdown endsAt={endsSoon} now={now} className="font-medium" />
            </dd>
            <dt className="text-small text-graphite">More than a day</dt>
            <dd>
              <Countdown endsAt={endsLater} now={now} className="font-medium" />
            </dd>
            <dt className="text-small text-graphite">At zero</dt>
            <dd>
              <Countdown
                endsAt={new Date(now - 1000).toISOString()}
                now={now}
                className="font-medium"
              />
            </dd>
            <dt className="text-small text-graphite">Date and time</dt>
            <dd>
              <DateTime value={endsSoon} />
            </dd>
            <dt className="text-small text-graphite">Date</dt>
            <dd>
              <DateTime value={endsSoon} format="date" />
            </dd>
            <dt className="text-small text-graphite">Time, with seconds</dt>
            <dd>
              <DateTime value={endsSoon} format="time" seconds />
            </dd>
            <dt className="text-small text-graphite">Missing amount</dt>
            <dd>
              <Money value={null} fallback="No bids yet" className="text-graphite" />
            </dd>
          </dl>
        </div>
      </Specimen>

      <Specimen title="Data table" note="A table from 768px; a stack of labelled rows on phones.">
        <DataTable
          caption="Bid history"
          columns={bidColumns}
          rows={sampleBids(now)}
          rowKey={(bid) => bid.seq}
        />
      </Specimen>

      <Specimen title="Progress checklist" note="The handover steps from config/market.json.">
        <Checklist className="max-w-2xl">
          {settlement.handover_steps.map((step, index) => {
            const state = stateBySample[index] ?? 'pending';
            return (
              <ChecklistItem
                key={step.code}
                state={state}
                title={step.label}
                meta={
                  state === 'done' ? (
                    <>
                      {responsibleLabel[step.responsible]} · <DateTime value={paidAt} />
                    </>
                  ) : (
                    responsibleLabel[step.responsible]
                  )
                }
                action={
                  state === 'current' ? (
                    <Button size="sm" variant="secondary">
                      Mark documents ready
                    </Button>
                  ) : undefined
                }
              >
                {state === 'current' &&
                  'The seller confirms the registration book and transfer letter are ready to hand over.'}
              </ChecklistItem>
            );
          })}
          <ChecklistItem state="blocked" title="Example of a blocked step" meta="Auction house">
            Shown in amber, with words, when a step needs someone&rsquo;s attention.
          </ChecklistItem>
        </Checklist>
      </Specimen>
    </Chapter>
  );
}

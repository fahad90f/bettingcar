import { flagRuleTitle } from '@/components/admin/flag-evidence.logic';
import { auctionEventLabels } from '@/components/admin/labels';
import { PersonRef } from '@/components/admin/person-ref';
import { RecordSection } from '@/components/admin/record-section';
import { RecordStatus } from '@/components/admin/record-status';
import { RefreshButton } from '@/components/admin/refresh-button';
import { humanise } from '@/components/admin/status';
import { Withheld } from '@/components/admin/withheld';
import { DataTable } from '@/components/ui/data-table';
import { DateTime } from '@/components/ui/date-time';
import { DescriptionItem, DescriptionList } from '@/components/ui/description-list';
import { TextLink } from '@/components/ui/link';
import { Money } from '@/components/ui/money';
import { Text } from '@/components/ui/typography';
import type { Schema } from '@/lib/api/types';
import { formatCount, formatDuration } from '@/lib/format';
import { adminRecordPath } from '@/lib/routes';

type Auction = Schema<'AdminAuction'>;

const phaseWords: Record<Schema<'AuctionPhase'>, string> = {
  upcoming: 'Bidding has not opened',
  live: 'Bidding is open',
  confirming: 'The deadline has passed and the result is being confirmed',
  closed: 'Closed',
  cancelled: 'Cancelled',
};

/** The lot as buyers see it, at the moment the page was read. */
export function PublicState({ state }: { state: Schema<'AuctionState'> }) {
  return (
    <RecordSection
      id="state"
      title="As buyers see it"
      lead={
        <>
          Read at <DateTime value={state.server_time} format="time" seconds />
        </>
      }
      actions={(state.phase === 'live' || state.phase === 'confirming') && <RefreshButton />}
    >
      <DescriptionList>
        <DescriptionItem label="Phase">{phaseWords[state.phase]}</DescriptionItem>
        <DescriptionItem label="Highest bid">
          <Money value={state.current_bid} fallback="No bids" />
          {state.leader_alias && ` by ${state.leader_alias}`}
        </DescriptionItem>
        <DescriptionItem label="Bids">{formatCount(state.bid_count, 'bid')}</DescriptionItem>
        {state.phase === 'live' && (
          <DescriptionItem label="Lowest next bid">
            <Money value={state.min_next_bid} />
          </DescriptionItem>
        )}
        <DescriptionItem label="Reserve">
          <RecordStatus kind="reserve" value={state.reserve_status} />
        </DescriptionItem>
        <DescriptionItem
          label="Deadline"
          note={
            state.extended ? (
              <>
                Moved {formatCount(state.extension_count, 'time')} by late bids. Scheduled:{' '}
                <DateTime value={state.scheduled_ends_at} seconds />
              </>
            ) : (
              'As scheduled. Only a late bid can move it, and only later.'
            )
          }
        >
          <DateTime value={state.ends_at} seconds />
        </DescriptionItem>
      </DescriptionList>
    </RecordSection>
  );
}

const deciders: Readonly<Record<string, string>> = {
  closing_worker: 'The closing process, from the ledger',
  staff_cancellation: 'A member of staff, before bidding opened',
  two_person_approval: 'Two members of staff',
};

export function Outcome({
  auction,
  linkSettlement,
  linkApproval,
}: {
  auction: Auction;
  /** The person may open settlements, or approvals. */
  linkSettlement: boolean;
  linkApproval: boolean;
}) {
  const { outcome, cancellation } = auction;
  if (!outcome && !cancellation) return null;
  const sold = outcome?.result === 'sold';
  return (
    <RecordSection
      id="outcome"
      title="Outcome"
      lead={
        cancellation
          ? 'A cancelled auction has no winner, and no sale results from it.'
          : 'Decided by the rules from the ledger. No person chose it, and no person can change it.'
      }
    >
      <DescriptionList>
        {outcome && (
          <>
            <DescriptionItem label="Result">
              <RecordStatus kind="result" value={outcome.result} />
            </DescriptionItem>
            <DescriptionItem label={sold ? 'Sale price' : 'Highest offer received'}>
              <Money value={outcome.final_amount} fallback="None" />
            </DescriptionItem>
            {sold && <DescriptionItem label="Winner">{outcome.winner_alias}</DescriptionItem>}
            <DescriptionItem label="Decided by">
              {deciders[outcome.decided_by] ?? humanise(outcome.decided_by)}
            </DescriptionItem>
            <DescriptionItem label="Decided">
              <DateTime value={outcome.decided_at} seconds />
            </DescriptionItem>
          </>
        )}
        {cancellation && (
          <>
            <DescriptionItem label="Cancelled">
              <DateTime value={cancellation.cancelled_at} seconds />
            </DescriptionItem>
            <DescriptionItem label="Reason given to the people concerned">
              {cancellation.reason}
            </DescriptionItem>
            {cancellation.approval_id && linkApproval && (
              <DescriptionItem label="Two-person approval">
                <TextLink href={adminRecordPath('approval', cancellation.approval_id)}>
                  Open the approval
                </TextLink>
              </DescriptionItem>
            )}
          </>
        )}
        {auction.settlement_id && linkSettlement && (
          <DescriptionItem label="Settlement">
            <TextLink href={adminRecordPath('settlement', auction.settlement_id)}>
              Open the settlement
            </TextLink>
          </DescriptionItem>
        )}
      </DescriptionList>
    </RecordSection>
  );
}

export function Terms({ auction }: { auction: Auction }) {
  const { terms } = auction;
  const draft = auction.status === 'draft';
  return (
    <RecordSection
      id="terms"
      title="Terms"
      lead={
        draft
          ? 'They can change until the auction is published.'
          : 'Frozen when the auction was published. Nobody can change them.'
      }
    >
      <DescriptionList>
        <DescriptionItem label="Opening bid">
          <Money value={terms.opening_bid} />
        </DescriptionItem>
        <DescriptionItem label="Least step between bids">
          <Money value={terms.increment} />
        </DescriptionItem>
        <DescriptionItem
          label="Reserve"
          note="Buyers see whether it has been met, never the amount."
        >
          {terms.reserve_status === 'no_reserve' ? (
            'No reserve'
          ) : auction.withheld.includes('reserve') ? (
            <>
              There is one. The amount: <Withheld />
            </>
          ) : (
            <Money value={terms.reserve} />
          )}
        </DescriptionItem>
        <DescriptionItem label="Bidding opens">
          <DateTime value={terms.starts_at} />
        </DescriptionItem>
        <DescriptionItem label="Scheduled end">
          <DateTime value={terms.scheduled_ends_at} />
        </DescriptionItem>
        <DescriptionItem label="Late bids">
          A bid in the last {formatDuration(terms.extension_window_seconds * 1000)} moves the
          deadline to at least {formatDuration(terms.extension_seconds * 1000)} after it.
        </DescriptionItem>
        <DescriptionItem label="Fee schedule">
          {terms.fee_schedule
            ? `${terms.fee_schedule.label}, version ${terms.fee_schedule.version}`
            : 'Bound at publication'}
        </DescriptionItem>
        <DescriptionItem label="Buyer terms">
          {terms.buyer_terms
            ? `Version ${terms.buyer_terms.version}${terms.buyer_terms.needs_legal_review ? ', a draft that counsel has not approved' : ''}`
            : 'Bound at publication'}
        </DescriptionItem>
      </DescriptionList>
    </RecordSection>
  );
}

/** Every accepted bid. It is read here and nowhere on the staff pages can it be written. */
export function Ledger({ auction }: { auction: Auction }) {
  return (
    <RecordSection
      id="ledger"
      title="Bid ledger"
      lead="Every accepted bid in the order of its acceptance, newest first. It is append-only: the database refuses a change to a bid or its removal, for staff as for everybody."
    >
      <DataTable
        caption="Accepted bids"
        hideCaption
        dense
        columns={[
          { id: 'seq', header: 'No.', numeric: true, className: 'md:w-14', cell: (bid) => bid.seq },
          { id: 'alias', header: 'Bidder', lead: true, cell: (bid) => bid.alias },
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
          {
            id: 'deadline',
            header: 'Deadline',
            cell: (bid) =>
              bid.extended ? (
                <>
                  Moved to <DateTime value={bid.ends_at_after} seconds hideWeekday />
                </>
              ) : (
                'Unchanged'
              ),
          },
        ]}
        rows={[...auction.bids].reverse()}
        rowKey={(bid) => bid.id}
        empty={<Text tone="muted">No bid has been accepted.</Text>}
      />
    </RecordSection>
  );
}

export function Bidders({ auction }: { auction: Auction }) {
  const withheld = auction.withheld.includes('bidder_accounts');
  return (
    <RecordSection
      id="bidders"
      title="Bidders"
      lead="The account behind an alias is for abuse review only, and reading it is recorded."
    >
      <DataTable
        caption="Bidders"
        hideCaption
        dense
        columns={[
          { id: 'alias', header: 'Alias', lead: true, cell: (bidder) => bidder.alias },
          {
            id: 'account',
            header: 'Account',
            cell: (bidder) => (bidder.user ? <PersonRef user={bidder.user} /> : <Withheld />),
          },
          { id: 'bids', header: 'Bids', numeric: true, cell: (bidder) => bidder.bid_count },
          {
            id: 'highest',
            header: 'Highest bid',
            numeric: true,
            cell: (bidder) => <Money value={bidder.highest_bid} />,
          },
        ]}
        rows={auction.bidders}
        rowKey={(bidder) => bidder.alias}
        empty={
          <Text tone="muted">
            Nobody has bid.{withheld && ' Your role would see aliases, not accounts.'}
          </Text>
        }
      />
    </RecordSection>
  );
}

export function Flags({ auction }: { auction: Auction }) {
  return (
    <RecordSection id="flags" title="Suspicious-bidding flags">
      {auction.withheld.includes('flags') ? (
        <Withheld />
      ) : (
        <DataTable
          caption="Flags on this lot"
          hideCaption
          columns={[
            {
              id: 'rule',
              header: 'What was noticed',
              lead: true,
              cell: (flag) => (
                <TextLink href={adminRecordPath('flag', flag.id)}>
                  {flagRuleTitle(flag.rule_code)}
                </TextLink>
              ),
            },
            {
              id: 'subjects',
              header: 'Accounts',
              cell: (flag) => flag.subjects.map(({ user }) => user.display_name).join(', '),
            },
            {
              id: 'status',
              header: 'Status',
              cell: (flag) => <RecordStatus kind="flag" value={flag.status} />,
            },
            {
              id: 'raised',
              header: 'Raised',
              cell: (flag) => <DateTime value={flag.created_at} hideWeekday />,
            },
          ]}
          rows={auction.flags}
          rowKey={(flag) => flag.id}
          empty={<Text tone="muted">No check has raised a flag on this lot.</Text>}
        />
      )}
    </RecordSection>
  );
}

export function Events({ auction }: { auction: Auction }) {
  return (
    <RecordSection
      id="events"
      title="Events"
      lead="Every change the public could see, newest first."
    >
      <DataTable
        caption="Events of this auction"
        hideCaption
        dense
        columns={[
          {
            id: 'version',
            header: 'No.',
            numeric: true,
            className: 'md:w-14',
            cell: (event) => event.version,
          },
          {
            id: 'type',
            header: 'Event',
            lead: true,
            cell: (event) => auctionEventLabels[event.type],
          },
          {
            id: 'at',
            header: 'When',
            cell: (event) => <DateTime value={event.occurred_at} seconds hideWeekday />,
          },
        ]}
        rows={[...auction.events].reverse()}
        rowKey={(event) => event.version}
        empty={<Text tone="muted">Nothing has been published yet.</Text>}
      />
    </RecordSection>
  );
}

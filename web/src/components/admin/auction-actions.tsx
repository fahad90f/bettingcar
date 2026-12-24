'use client';

import { useState } from 'react';
import { Field } from '@/components/ui/field';
import { Input } from '@/components/ui/input';
import { api, unwrap } from '@/lib/api/client';
import { serverNow } from '@/lib/clock';
import { fromMarketInput } from '@/lib/format';
import { AuctionTermsFields } from './auction-terms-fields';
import { termsProblems, type AuctionTermsValues } from './auction-terms.logic';
import { StaffAction } from './staff-action';

/** Corrects the terms of a draft. Publication freezes them for good. */
export function ChangeTerms({
  auctionId,
  recordedReserve,
  current,
}: {
  auctionId: string;
  recordedReserve: string | null;
  current: AuctionTermsValues;
}) {
  const [values, setValues] = useState(current);
  return (
    <StaffAction
      label="Change the terms"
      dialogSize="lg"
      title="Change the terms of this draft"
      description="Terms can change until the auction is published, and never afterwards."
      confirm="Save the terms"
      done="Terms saved"
      onOpen={() => setValues(current)}
      check={() => termsProblems(values, recordedReserve, serverNow())}
      send={(reason) =>
        unwrap(
          api.PATCH('/v1/admin/auctions/{auction_id}', {
            params: { path: { auction_id: auctionId } },
            body: {
              opening_bid: values.opening,
              increment: values.increment,
              reserve: values.reserveChoice === 'reserve' ? values.reserve : null,
              starts_at: fromMarketInput(values.starts) ?? undefined,
              ends_at: fromMarketInput(values.ends) ?? undefined,
              reason,
            },
          }),
        )
      }
    >
      {(errors) => <AuctionTermsFields values={values} onChange={setValues} errors={errors} />}
    </StaffAction>
  );
}

export function PublishAuction({ auctionId, opens }: { auctionId: string; opens: string }) {
  return (
    <StaffAction
      label="Publish"
      variant="primary"
      title="Publish this auction?"
      description={
        <>
          <p>
            The lot becomes public now, and bidding opens by itself on {opens}. The listing, its
            photographs and evidence, the terms, the fee schedule and the buyer terms are frozen as
            they are at this moment.
          </p>
          <p className="mt-2">
            After that nothing about the lot can be corrected. A material error means cancelling it
            and listing the vehicle again.
          </p>
        </>
      }
      irreversible
      confirm="Publish the auction"
      done="Auction published"
      send={(reason) =>
        unwrap(
          api.POST('/v1/admin/auctions/{auction_id}/publish', {
            params: { path: { auction_id: auctionId } },
            body: { reason },
          }),
        )
      }
    />
  );
}

export function FeaturedRank({ auctionId, rank }: { auctionId: string; rank: number | null }) {
  const [value, setValue] = useState('');
  return (
    <StaffAction
      label={rank === null ? 'Feature on the home page' : 'Change the featured rank'}
      size="sm"
      title="Featured rank"
      description="The home page shows the best-ranked lot that is live or, when none is, the next one to start. The rank is presentation only and has no effect on bidding."
      confirm="Save the rank"
      done="Featured rank saved"
      onOpen={() => setValue(rank === null ? '' : String(rank))}
      check={() =>
        value === '' || (/^\d{1,4}$/.test(value) && Number(value) >= 1)
          ? {}
          : { rank: 'Enter a whole number from 1, or leave it empty.' }
      }
      send={(reason) =>
        unwrap(
          api.PUT('/v1/admin/auctions/{auction_id}/featured', {
            params: { path: { auction_id: auctionId } },
            body: { rank: value === '' ? null : Number(value), reason },
          }),
        )
      }
    >
      {(errors) => (
        <Field
          label="Rank"
          optional
          hint="1 is the best. Empty takes the lot out of the selection."
          error={errors.rank}
          className="max-w-40"
        >
          <Input
            inputMode="numeric"
            value={value}
            onChange={(event) => setValue(event.target.value.trim())}
          />
        </Field>
      )}
    </StaffAction>
  );
}

/**
 * Cancels a lot whose bidding has not opened. Once it has, the same button only asks: a
 * different member of staff has to approve before anything is cancelled.
 */
export function CancelAuction({
  auctionId,
  stage,
}: {
  auctionId: string;
  stage: 'draft' | 'scheduled' | 'opened';
}) {
  const asks = stage === 'opened';
  return (
    <StaffAction
      label={asks ? 'Request cancellation' : 'Cancel the auction'}
      title={asks ? 'Ask for this live lot to be cancelled?' : 'Cancel this auction?'}
      description={
        asks ? (
          <>
            <p>
              Nothing is cancelled now. A second authorised person has to approve the request, and
              until then bidding goes on. If nobody approves before the lot closes, it is not
              cancelled.
            </p>
            <p className="mt-2">
              A cancelled lot has no winner. The bids already accepted stay in the ledger, and the
              vehicle can be offered again only through a new listing.
            </p>
          </>
        ) : (
          'The auction ends here, and the listing with it: the vehicle can be offered again only through a new listing.'
        )
      }
      irreversible={!asks}
      reasonHint={
        stage === 'draft'
          ? 'The seller reads this, so write it for them.'
          : asks
            ? 'If it is approved, the seller, the bidders and everybody watching read this, so write it for them.'
            : 'The seller and everybody watching read this, so write it for them.'
      }
      confirm={asks ? 'Send the request' : 'Cancel the auction'}
      done={asks ? 'Request sent to the second person' : 'Auction cancelled'}
      send={(reason) =>
        unwrap(
          api.POST('/v1/admin/auctions/{auction_id}/cancel', {
            params: { path: { auction_id: auctionId } },
            body: { reason },
          }),
        )
      }
    />
  );
}

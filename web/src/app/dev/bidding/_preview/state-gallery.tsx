'use client';

import { useState } from 'react';
import { BidBar } from '@/components/bidding/bid-bar';
import { BidPanel } from '@/components/bidding/bid-panel';
import { BiddingProvider } from '@/components/bidding/bidding-provider';
import { Container } from '@/components/ui/container';
import { Heading, Text } from '@/components/ui/typography';
import { priceBid, standingFor } from '@/test/fake-auction-server';
import { buyerTerms, lot024 } from '@/test/fixtures/bidding';
import { SimulatedBackend } from './simulated-backend';
import { buildSpecimens, type Specimen } from './specimens';

function SpecimenView({ specimen, now }: { specimen: Specimen; now: number }) {
  const { auction } = specimen;
  const { state } = auction;
  const standing = standingFor(auction, now);
  // What the server would price for the first paint: the caller's own bid while they
  // lead, the next minimum otherwise.
  const priced =
    standing?.is_leading && standing.my_highest_bid
      ? standing.my_highest_bid.amount
      : state.min_next_bid.amount;
  const open = state.phase === 'live' || state.phase === 'upcoming';

  return (
    <article aria-labelledby={`specimen-${specimen.id}`} className="border-t border-mineral pt-6">
      <div className="mb-5 max-w-2xl">
        <Heading level={3} size="heading" id={`specimen-${specimen.id}`}>
          {specimen.title}
        </Heading>
        <Text size="small" tone="muted" className="mt-1">
          {specimen.note}
        </Text>
      </div>
      <BiddingProvider
        lot={{ ...lot024, auction_id: state.auction_id }}
        initialState={state}
        buyerTerms={buyerTerms}
        signedIn={auction.viewer.signedIn}
        initialStanding={standing}
        initialEstimate={open ? priceBid(priced) : null}
        now={now}
        {...(specimen.timings ? { timings: specimen.timings } : {})}
      >
        <div className="grid grid-cols-1 items-start gap-gutter lg:grid-cols-[minmax(0,27rem)_minmax(0,24rem)]">
          <BidPanel entry="always" className="max-w-md" />
          <div className="max-w-sm">
            <p className="mb-2 eyebrow text-graphite">Bottom bar, below 1024px</p>
            <div className="overflow-hidden rounded-lg border border-mineral">
              <BidBar className="border-t-0 lg:block lg:px-4" />
            </div>
          </div>
        </div>
      </BiddingProvider>
    </article>
  );
}

/** Every state of the panel and the bar, side by side, each backed by its own simulated auction. */
export function StateGallery({ now }: { now: number }) {
  const [groups] = useState(() => buildSpecimens(now));
  const [auctions] = useState(() =>
    groups.flatMap((group) => group.specimens.map((specimen) => specimen.auction)),
  );

  return (
    <SimulatedBackend auctions={auctions}>
      {groups.map((group) => (
        <Container
          key={group.id}
          as="section"
          aria-labelledby={`group-${group.id}`}
          className="py-10"
        >
          <div className="mb-8 max-w-2xl">
            <Heading level={2} id={`group-${group.id}`}>
              {group.title}
            </Heading>
            <Text tone="muted" className="mt-2">
              {group.lead}
            </Text>
          </div>
          <div className="flex flex-col gap-12">
            {group.specimens.map((specimen) => (
              <SpecimenView key={specimen.id} specimen={specimen} now={now} />
            ))}
          </div>
        </Container>
      ))}
    </SimulatedBackend>
  );
}

'use client';

import { useState } from 'react';
import { BidBar } from '@/components/bidding/bid-bar';
import { BidHistory } from '@/components/bidding/bid-history';
import { BidPanel } from '@/components/bidding/bid-panel';
import { BiddingProvider } from '@/components/bidding/bidding-provider';
import { Container } from '@/components/ui/container';
import { Col, Grid } from '@/components/ui/grid';
import { Notice } from '@/components/ui/notice';
import { Eyebrow, Heading, Text } from '@/components/ui/typography';
import { formatDistance, formatLot } from '@/lib/format';
import { priceBid, standingFor } from '@/test/fake-auction-server';
import { buyerTerms, lot024 } from '@/test/fixtures/bidding';
import { SimulatedBackend } from './simulated-backend';
import { NORMAL_LATENCY_MS, SimulationControls } from './simulation-controls';
import { walkthroughAuction } from './specimens';

function Run({ now, onRestart }: { now: number; onRestart: () => void }) {
  const [auction] = useState(() => walkthroughAuction(now));
  const { state } = auction;

  return (
    <SimulatedBackend auctions={[auction]} latencyMs={NORMAL_LATENCY_MS}>
      <BiddingProvider
        lot={lot024}
        initialState={state}
        buyerTerms={buyerTerms}
        signedIn={auction.viewer.signedIn}
        initialStanding={standingFor(auction, now)}
        initialEstimate={priceBid(state.min_next_bid.amount)}
        now={now}
      >
        <Container className="py-10">
          <Notice title="This is a simulation" className="mb-10 max-w-3xl">
            The panel, the bar, the dialog and the history are the real components, using the real
            API client. The server they talk to is a simulated one that runs in this tab: no bid
            leaves this page, and reloading starts again. The controls on the left act on that
            server.
          </Notice>
          <Grid rowGap="section">
            <Col lg={8}>
              <Eyebrow className="tabular">
                {formatLot(lot024.lot_number)} · {lot024.city} · {formatDistance(lot024.mileage_km)}
              </Eyebrow>
              <Heading level={2} className="mt-2">
                {lot024.title}
              </Heading>
              <Text tone="muted" className="mt-2 mb-8 max-w-2xl">
                Where the photographs and the description of a lot page would be, this preview has a
                script. Work through it in order, or try the steps in any combination.
              </Text>
              <SimulationControls auctionId={state.auction_id} onRestart={onRestart} />
              <BidHistory
                initialBids={{
                  items: [...auction.bids].reverse(),
                  page: {
                    page: 1,
                    page_size: 24,
                    total: auction.bids.length,
                    total_pages: 1,
                  },
                }}
                className="mt-section"
              />
            </Col>
            <Col lg={4}>
              <BidPanel sticky />
            </Col>
          </Grid>
        </Container>
        <BidBar />
      </BiddingProvider>
    </SimulatedBackend>
  );
}

/**
 * A lot page in miniature around one simulated auction, with a script for walking
 * the whole flow: bid, be outbid, meet a stale minimum, lose a response, watch an
 * extension, and reach the end.
 */
export function Walkthrough({ now }: { now: number }) {
  // Starting again builds a new server and remounts everything that talks to it.
  const [run, setRun] = useState(0);
  return <Run key={run} now={now} onRestart={() => setRun((current) => current + 1)} />;
}

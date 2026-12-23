'use client';

import { useState, useSyncExternalStore, type ReactNode } from 'react';
import { Button } from '@/components/ui/button';
import { DateTime } from '@/components/ui/date-time';
import { Heading, Text } from '@/components/ui/typography';
import { subscribeToSeconds } from '@/lib/clock';
import { useSimulatedServer } from './simulated-backend';

const noEntries = [] as const;

/** How long the simulated server takes to answer, normally and when slowed down to be watched. */
export const NORMAL_LATENCY_MS = 350;
const SLOW_LATENCY_MS = 2_500;

function Step({
  number,
  title,
  children,
  actions,
}: {
  number: number;
  title: string;
  children: ReactNode;
  actions?: ReactNode;
}) {
  return (
    <li className="grid grid-cols-[2rem_minmax(0,1fr)] gap-x-3 border-b border-mineral py-5">
      <span aria-hidden="true" className="font-serif text-title-3 text-graphite tabular">
        {number}
      </span>
      <div>
        <Heading level={3} size="heading">
          {title}
        </Heading>
        <Text size="small" tone="muted" className="mt-1 max-w-prose">
          {children}
        </Text>
        {actions && <div className="mt-3 flex flex-wrap gap-2">{actions}</div>}
      </div>
    </li>
  );
}

/**
 * The script of the walkthrough: what to try, in order, with a control for each thing
 * that would otherwise need a second bidder, a failing network or a day of waiting.
 * Every control acts on the simulated server, never on the panel.
 */
export function SimulationControls({
  auctionId,
  onRestart,
}: {
  auctionId: string;
  onRestart: () => void;
}) {
  const server = useSimulatedServer();
  const log = useSyncExternalStore(
    (listener) => server.onLog(listener),
    () => server.log(),
    () => noEntries,
  );
  const serverTime = useSyncExternalStore(
    subscribeToSeconds,
    () => Math.floor(server.now() / 1000) * 1000,
    () => null,
  );
  const [streamBroken, setStreamBroken] = useState(false);
  const [offline, setOffline] = useState(false);
  const [slow, setSlow] = useState(false);

  const moveClock = (secondsBeforeClose: number) => {
    const endsAt = Date.parse(server.stateOf(auctionId).ends_at);
    server.setNow(endsAt - secondsBeforeClose * 1000);
  };

  return (
    <div>
      <ol className="border-t border-mineral">
        <Step number={1} title="Place the acceptance-example bid">
          In the panel, choose “Use minimum”, then “Review bid”. Accept the buyer terms, check the
          review, and press the final button. Nothing before that button places a bid.
        </Step>
        <Step
          number={2}
          title="Get outbid"
          actions={
            <Button variant="secondary" onClick={() => server.rivalBid(auctionId)}>
              A rival bids the minimum
            </Button>
          }
        >
          Another bidder bids. If you were leading, the panel says you have been outbid and the
          history gains a row.
        </Step>
        <Step
          number={3}
          title="Hit a stale minimum"
          actions={
            <>
              <Button
                variant="secondary"
                onClick={() => server.armRivalDuringReview(auctionId, 3_000)}
              >
                During my next review
              </Button>
              <Button variant="secondary" onClick={() => server.armRivalBeforeNextBid(auctionId)}>
                Just before my bid is decided
              </Button>
            </>
          }
        >
          Choose when a rival will bid, then review a bid of your own. “During my next review”
          changes the minimum three seconds after the review opens. “Just before my bid is decided”
          lets you press the final button and has the server refuse the bid. Either way your amount
          is kept and a new review is required.
        </Step>
        <Step
          number={4}
          title="Lose the response"
          actions={
            <>
              <Button
                variant="secondary"
                onClick={() => server.failNextBid(auctionId, 'lose_response')}
              >
                Lose the answer
              </Button>
              <Button
                variant="secondary"
                onClick={() => server.failNextBid(auctionId, 'drop_request')}
              >
                Drop the request
              </Button>
              <Button
                variant="secondary"
                onClick={() => server.failNextBid(auctionId, 'rate_limit')}
              >
                Rate-limit it
              </Button>
              <Button
                variant="secondary"
                onClick={() => {
                  server.setLatency(slow ? NORMAL_LATENCY_MS : SLOW_LATENCY_MS);
                  setSlow(!slow);
                }}
              >
                {slow ? 'Normal speed' : 'Slow the server down'}
              </Button>
            </>
          }
        >
          Choose what happens to your next bid, then place it. With a lost answer the bid was
          decided but the page does not know: it asks for the stored outcome before offering
          anything else. A dropped request leaves no record, and the page says so. A rate limit is
          an answer without a decision. Slow the server down to watch each waiting state for a few
          seconds.
        </Step>
        <Step
          number={5}
          title="Watch an extension"
          actions={
            <>
              <Button variant="secondary" onClick={() => moveClock(90)}>
                90 seconds to go
              </Button>
              <Button variant="secondary" onClick={() => server.rivalBid(auctionId)}>
                A rival bids the minimum
              </Button>
            </>
          }
        >
          Move the simulated server’s clock into the last two minutes, then have a rival bid or bid
          yourself. The close moves to two minutes after that bid and “Auction extended” appears.
        </Step>
        <Step
          number={6}
          title="Reach the end"
          actions={
            <Button variant="secondary" onClick={() => moveClock(10)}>
              10 seconds to go
            </Button>
          }
        >
          Move the clock to ten seconds before the close. At zero the panel shows “Confirming
          result”. This server commits the close five seconds after the deadline; only then does a
          result appear.
        </Step>
        <Step
          number={7}
          title="Break the connection"
          actions={
            <>
              <Button
                variant="secondary"
                onClick={() => {
                  server.setStream(auctionId, streamBroken ? 'open' : 'refused');
                  setStreamBroken(!streamBroken);
                }}
              >
                {streamBroken ? 'Restore the event stream' : 'Break the event stream'}
              </Button>
              <Button
                variant="secondary"
                onClick={() => {
                  server.setOffline(!offline);
                  setOffline(!offline);
                }}
              >
                {offline ? 'Bring the server back' : 'Take the server offline'}
              </Button>
            </>
          }
        >
          Without the stream the panel reconnects, then polls. With the server offline nothing
          answers, and after a few seconds the panel says its figures may be out of date.
        </Step>
      </ol>

      <div className="mt-6 flex flex-wrap items-center justify-between gap-x-6 gap-y-3">
        <p className="text-small text-graphite tabular">
          Simulated server clock:{' '}
          {serverTime === null ? 'starting' : <DateTime value={serverTime} seconds />}
        </p>
        <Button variant="quiet" onClick={onRestart}>
          Start the simulation again
        </Button>
      </div>

      <div className="mt-6">
        <Heading level={3} size="subheading">
          What the simulated server did
        </Heading>
        {log.length === 0 ? (
          <Text size="small" tone="muted" className="mt-2">
            Nothing yet.
          </Text>
        ) : (
          <ol className="mt-2 flex flex-col-reverse gap-1 text-small text-graphite">
            {log.slice(-8).map((entry) => (
              <li key={entry.id} className="flex gap-3">
                <DateTime
                  value={entry.at}
                  format="time"
                  seconds
                  className="shrink-0 text-ink tabular"
                />
                <span className="min-w-0">{entry.text}</span>
              </li>
            ))}
          </ol>
        )}
      </div>
    </div>
  );
}

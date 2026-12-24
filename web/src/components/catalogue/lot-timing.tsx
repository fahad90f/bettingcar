import { Countdown } from '@/components/ui/countdown';
import { DateTime } from '@/components/ui/date-time';
import type { LotTiming } from './lot-facts.logic';

/** The value beside "Time left", "Opens" or "Closed" on a card. */
export function LotTimingValue({ timing, now }: { timing: LotTiming; now: number }) {
  switch (timing.kind) {
    case 'countdown':
      return <Countdown endsAt={timing.at} now={now} />;
    case 'date':
      return <DateTime value={timing.at} format="date" hideWeekday />;
    case 'text':
      return timing.text;
  }
}

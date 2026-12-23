import { Money } from '@/components/ui/money';
import { Prose } from '@/components/ui/prose';
import { Text } from '@/components/ui/typography';
import { brand } from '@/config/market';
import { moneyFromMinor } from '@/lib/amount';
import { formatDateTime, formatDistance, formatLot } from '@/lib/format';
import { Chapter, Specimen } from './frame';

const scale = [
  {
    name: 'display',
    spec: 'Serif 400 · 32 to 56px',
    sample: 'A considered way to buy a car',
    classes: 'font-serif text-display',
  },
  {
    name: 'title-1',
    spec: 'Serif 400 · 28 to 40px',
    sample: '2022 Honda Civic RS',
    classes: 'font-serif text-title-1',
  },
  {
    name: 'title-2',
    spec: 'Serif 500 · 22 to 28px',
    sample: 'Condition and history',
    classes: 'font-serif text-title-2 font-medium',
  },
  {
    name: 'title-3',
    spec: 'Serif 600 · 20px',
    sample: '2019 Toyota Hilux Revo V',
    classes: 'font-serif text-title-3 font-semibold',
  },
  {
    name: 'lead',
    spec: 'Sans 400 · 18px',
    sample: 'Every lot is photographed to the same standard and described with its faults.',
    classes: 'text-lead text-graphite',
  },
  {
    name: 'body',
    spec: 'Sans 400 · 16px',
    sample: 'The seller reports one previous owner and a full service history.',
    classes: 'text-body',
  },
  {
    name: 'small',
    spec: 'Sans 400 · 14px',
    sample: 'Registered in Punjab · 38,400 km · Automatic',
    classes: 'text-small text-graphite',
  },
  { name: 'micro', spec: 'Sans 600 · 12px', sample: 'Lot 024', classes: 'eyebrow text-graphite' },
] as const;

export function TypeChapter() {
  const sample = moneyFromMinor(847_500_000);
  return (
    <Chapter
      id="type"
      title="Type"
      lead="Source Serif 4 for titles, Inter for everything a person reads closely or operates. Eight sizes, no others. Titles scale fluidly between 320px and 1280px."
    >
      <Specimen title="Scale">
        <dl className="border-t border-mineral">
          {scale.map((step) => (
            <div
              key={step.name}
              className="grid grid-cols-1 gap-x-gutter gap-y-2 border-b border-mineral py-5 md:grid-cols-[12rem_1fr] md:items-baseline"
            >
              <dt>
                <span className="block font-mono text-small text-ink">text-{step.name}</span>
                <span className="block text-small text-graphite">{step.spec}</span>
              </dt>
              <dd className={step.classes}>{step.sample}</dd>
            </div>
          ))}
        </dl>
      </Specimen>

      <Specimen
        title="Numerals"
        note="Money and time always use tabular figures: digits of equal width, so columns align and a changing value does not move."
      >
        <div className="grid max-w-2xl grid-cols-2 gap-x-gutter">
          <div>
            <Text size="small" tone="muted" className="mb-2">
              Tabular (class <span className="font-mono">tabular</span>)
            </Text>
            {['1,111,111', '8,475,000', '9,090,909'].map((value) => (
              <p key={value} className="text-title-3 font-semibold tabular">
                {value}
              </p>
            ))}
          </div>
          <div>
            <Text size="small" tone="muted" className="mb-2">
              Proportional, for running text only
            </Text>
            {['1,111,111', '8,475,000', '9,090,909'].map((value) => (
              <p key={value} className="text-title-3 font-semibold">
                {value}
              </p>
            ))}
          </div>
        </div>
      </Specimen>

      <Specimen title="Formats" note="Always produced by lib/format, never by hand.">
        <dl className="grid max-w-2xl grid-cols-[minmax(0,10rem)_minmax(0,1fr)] gap-x-gutter gap-y-2 text-body">
          <dt className="text-small text-graphite">Money</dt>
          <dd>
            <Money value={sample} />
          </dd>
          <dt className="text-small text-graphite">Date and time</dt>
          <dd className="tabular">{formatDateTime('2026-12-24T13:00:00Z')}</dd>
          <dt className="text-small text-graphite">Distance</dt>
          <dd className="tabular">{formatDistance(38_400)}</dd>
          <dt className="text-small text-graphite">Lot</dt>
          <dd className="tabular">{formatLot(24)}</dd>
          <dt className="text-small text-graphite">Missing fact</dt>
          <dd className="text-graphite">{formatDistance(null)}</dd>
        </dl>
      </Specimen>

      <Specimen title="Long-form text" note="<Prose> styles plain HTML for help and legal pages.">
        <Prose>
          <h2>How reserves work</h2>
          <p>
            A seller may set a <strong>reserve</strong>: the lowest price at which the vehicle will
            sell. The amount is confidential. Each lot shows only whether the reserve has been met,
            and a lot marked <em>No reserve</em> sells to the highest bidder.
          </p>
          <ul>
            <li>The reserve is fixed when the auction is published and cannot be raised.</li>
            <li>If bidding ends below the reserve, the lot is unsold.</li>
          </ul>
          <h3>Extensions</h3>
          <p>
            A bid placed in the final two minutes moves the deadline, so that every bidder has time
            to respond. Read the full <a href="#type">auction rules</a> for {brand.name}.
          </p>
        </Prose>
      </Specimen>
    </Chapter>
  );
}

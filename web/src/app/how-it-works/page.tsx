import { PageHeader, Section } from '@/components/layout/page-header';
import { Container } from '@/components/ui/container';
import { LinkButton, TextLink } from '@/components/ui/link';
import { bidding, feeSchedules, market } from '@/config/market';
import { formatBasisPoints, formatMoney } from '@/lib/format';
import { pageMetadata } from '@/lib/metadata';
import { routes } from '@/lib/routes';

const lead =
  'A timed auction with the rules published in advance. The same for every car and every bidder.';

export const metadata = pageMetadata({
  title: 'How it works',
  description: lead,
  path: routes.howItWorks,
});

const price = (amount: string) => formatMoney({ amount, currency: market.currency });

interface Step {
  title: string;
  text: string;
}

function Steps({ steps }: { steps: readonly Step[] }) {
  return (
    <ol className="border-t border-mineral">
      {steps.map((step, index) => (
        <li
          key={step.title}
          className="grid grid-cols-[2.5rem_1fr] gap-x-4 border-b border-mineral py-5 md:grid-cols-[4rem_16rem_1fr] md:gap-x-6"
        >
          <span aria-hidden="true" className="font-serif text-title-3 text-graphite tabular">
            {index + 1}
          </span>
          <h3 className="text-body font-semibold text-ink">{step.title}</h3>
          <p className="col-start-2 mt-1 text-graphite md:col-start-3 md:mt-0">{step.text}</p>
        </li>
      ))}
    </ol>
  );
}

export default function HowItWorksPage() {
  const fees = feeSchedules[0]!;
  const minutes = bidding.extension_window_seconds / 60;
  const buying: readonly Step[] = [
    {
      title: 'Look closely',
      text: 'Every lot has the same photographs, a numbered list of its faults, the seller’s own statement and, where there is one, an independent inspection. You need no account to read it.',
    },
    {
      title: 'Get approved',
      text: 'Verify your email address and mobile number, then send your bidder details. Staff review them before your first bid.',
    },
    {
      title: 'Bid an exact amount',
      text: `You type the amount and review the full cost: the bid, the ${formatBasisPoints(fees.buyer_fee.rate_bps)} buyer fee, known taxes and what is not included. Nothing is placed until you confirm the amount itself.`,
    },
    {
      title: 'Follow the close',
      text: `A bid in the last ${minutes} minutes moves the close to ${bidding.extension_seconds / 60} minutes after it, so there is always time to answer.`,
    },
    {
      title: 'Pay and collect',
      text: `The winner pays within ${fees.payment_window_hours} hours. Buyer and seller then follow one checklist through pickup, documents and transfer.`,
    },
  ];
  const selling: readonly Step[] = [
    {
      title: 'Describe the car',
      text: 'A guided form saves as you go: identity, documents, specifications, history, faults, photographs and your reserve.',
    },
    {
      title: 'Staff review',
      text: 'We check the documents and photographs and either approve the listing or tell you what to change.',
    },
    {
      title: 'The auction',
      text: 'The listing is frozen when it is published. You answer questions and watch the bidding with everyone else.',
    },
    {
      title: 'Handover and payment',
      text: 'You receive an itemised statement. Proceeds become due when both sides have confirmed the handover.',
    },
  ];
  return (
    <>
      <PageHeader
        title="How it works"
        lead={lead}
        actions={<LinkButton href={routes.auctions}>View live auctions</LinkButton>}
      />
      <Section title="Buying" ruled>
        <Steps steps={buying} />
        <p className="mt-6">
          <TextLink href={routes.helpBuying}>Read the buying guide</TextLink>
        </p>
      </Section>
      <Section title="What one bid costs" lead="An example with the current fee schedule." ruled>
        <dl className="max-w-xl">
          {[
            ['Winning bid', price('8475000')],
            [`Buyer fee, ${formatBasisPoints(fees.buyer_fee.rate_bps)}`, price('84750')],
          ].map(([term, value]) => (
            <div key={term} className="flex justify-between gap-6 border-t border-mineral py-3">
              <dt className="text-graphite">{term}</dt>
              <dd className="tabular">{value}</dd>
            </div>
          ))}
          <div className="flex justify-between gap-6 border-t border-ink py-3 font-semibold">
            <dt>Total to pay</dt>
            <dd className="tabular">{price('8559750')}</dd>
          </div>
        </dl>
        <p className="mt-2 max-w-xl text-small text-graphite">
          Not included: {fees.excluded_costs.map((cost) => cost.toLowerCase()).join('; ')}.{' '}
          <TextLink href={routes.helpFees}>Calculate another amount</TextLink>
        </p>
      </Section>
      <Section title="Selling" ruled>
        <Steps steps={selling} />
        <p className="mt-6">
          <TextLink href={routes.sell}>Start a submission</TextLink>
        </p>
      </Section>
      <Container className="pb-section">
        <div className="max-w-2xl border-t border-ink pt-4">
          <h2 className="text-body font-semibold text-ink">What we never do</h2>
          <ul className="mt-3 flex list-disc flex-col gap-1.5 pl-5 text-graphite">
            <li>Bid for the house, or let a seller bid on their own car.</li>
            <li>Raise or resend your bid without your confirmation.</li>
            <li>Change a bid, a deadline or a winner by hand.</li>
            <li>Charge the next highest bidder when a winner does not pay.</li>
          </ul>
        </div>
      </Container>
    </>
  );
}

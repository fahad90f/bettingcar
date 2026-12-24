import { ArrowRight } from 'lucide-react';
import { SellerProceedsCalculator } from '@/components/help/fee-calculator';
import { PageHeader, Section } from '@/components/layout/page-header';
import { Icon } from '@/components/ui/icon';
import { LinkButton, TextLink } from '@/components/ui/link';
import { feeSchedules, photoSlots } from '@/config/market';
import { formatBasisPoints } from '@/lib/format';
import { pageMetadata } from '@/lib/metadata';
import { routes, signInPath } from '@/lib/routes';
import { getSession } from '@/lib/session';

const lead =
  'Describe the car once, properly. Staff review it, bidders see the same facts, and you follow it to the handover.';

export const metadata = pageMetadata({ title: 'Sell a car', description: lead, path: routes.sell });

export default async function SellPage() {
  const session = await getSession();
  const start =
    session.state === 'signed_in' ? routes.sellingNewListing : signInPath(routes.sellingNewListing);
  const fees = feeSchedules[0]!;
  const required = photoSlots.filter((slot) => slot.required);
  const facts = [
    {
      title: 'You choose the reserve',
      text: 'The amount stays confidential. If it is not met, the car is not sold and you owe nothing.',
    },
    {
      title: 'You are told what to fix',
      text: 'Reviewers answer section by section. You correct what they name and send it back.',
    },
    {
      title: 'Your documents stay private',
      text: 'Ownership papers, your address and the full chassis number are never published.',
    },
  ];
  return (
    <>
      <PageHeader
        title="Sell a car"
        lead={lead}
        titleSize="display"
        actions={
          <LinkButton href={start} size="lg" iconEnd={<Icon icon={ArrowRight} />}>
            Start a submission
          </LinkButton>
        }
      />
      <Section className="pt-0">
        <dl className="grid gap-x-gutter gap-y-8 md:grid-cols-3">
          {facts.map((fact) => (
            <div key={fact.title} className="border-t border-ink pt-4">
              <dt className="font-semibold text-ink">{fact.title}</dt>
              <dd className="mt-2 text-graphite">{fact.text}</dd>
            </div>
          ))}
        </dl>
      </Section>
      <Section
        title="What you would receive"
        lead={`Commission is ${formatBasisPoints(fees.seller_commission.rate_bps)} of the sale price, plus the fees shown. There is no charge if the car does not sell.`}
        ruled
      >
        <div className="max-w-2xl">
          <SellerProceedsCalculator initialAmount="8475000" />
        </div>
      </Section>
      <Section title="Have these ready" ruled>
        <div className="grid gap-x-gutter gap-y-8 md:grid-cols-2">
          <ul className="flex list-disc flex-col gap-2 pl-5">
            <li>Your identity document</li>
            <li>The registration book, smart card or transfer letter</li>
            <li>The chassis number and registration number</li>
            <li>Service records and repair invoices, if you have them</li>
          </ul>
          <div>
            <p>{required.length} photographs in daylight:</p>
            <p className="mt-2 text-graphite">{required.map((slot) => slot.label).join(' · ')}</p>
            <p className="mt-4">
              <TextLink href={routes.helpSelling}>Read the selling guide</TextLink>
            </p>
          </div>
        </div>
      </Section>
    </>
  );
}

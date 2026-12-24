import { GuidePage } from '@/components/help/guide-page';
import { TextLink } from '@/components/ui/link';
import { photoSlots } from '@/config/market';
import { pageMetadata } from '@/lib/metadata';
import { legalPath, routes } from '@/lib/routes';

const lead = 'What to prepare, what staff look at, and how a listing becomes a sale.';

export const metadata = pageMetadata({
  title: 'Selling guide',
  description: lead,
  path: routes.helpSelling,
});

export default function SellingGuidePage() {
  const required = photoSlots.filter((slot) => slot.required);
  return (
    <GuidePage path={routes.helpSelling} title="Selling guide" lead={lead}>
      <h2>What you need</h2>
      <ul>
        <li>An identity document, and proof that you own the car or may sell it for the owner.</li>
        <li>The chassis number and registration details.</li>
        <li>Service records and invoices, if you have them.</li>
        <li>
          {required.length} photographs from fixed positions, taken in daylight:{' '}
          {required.map((slot) => slot.label.toLowerCase()).join(', ')}. Add a close-up of every
          fault you know about.
        </li>
      </ul>
      <p>
        Ownership documents, your address and the full chassis number stay private. Number plates
        and personal details are covered before photographs are published.
      </p>
      <h2>Say what is wrong with it</h2>
      <p>
        Declare accidents, repairs, finance and known faults. A fault that is described and
        photographed is part of what the buyer agreed to; one that is not may become a dispute. If
        you do not know something, say so: the page will read “Unknown”.
      </p>
      <h2>Reserve</h2>
      <p>
        A reserve is the lowest price at which the car sells. Nobody outside our staff sees the
        amount; bidders see only whether it has been met. You can also sell without one.{' '}
        <TextLink href={routes.helpReserves}>How reserves work</TextLink>
      </p>
      <h2>Review and publication</h2>
      <ol>
        <li>Your draft saves as you go. Submit it when the checklist is complete.</li>
        <li>
          Staff check your documents, the photographs and the description. They approve the listing
          or tell you, section by section, what to change.
        </li>
        <li>An approved car is scheduled with a start and an end time.</li>
        <li>
          On publication the description, photographs, reserve and fees are frozen. Nobody can
          change them, including us.
        </li>
      </ol>
      <h2>During the auction</h2>
      <p>
        Answer questions and viewing requests from your seller area. You, and anyone on your team,
        cannot bid on your own car.
      </p>
      <h2>After the sale</h2>
      <p>
        You see an itemised statement, agree the pickup with the buyer and prepare the ownership
        documents. Proceeds become due when both of you have confirmed the handover, and go to the
        payout account you registered. Two members of staff have to approve a new payout account.{' '}
        <TextLink href={routes.helpFees}>Estimate your proceeds</TextLink>, and read the{' '}
        <TextLink href={legalPath('seller_terms')}>Seller Terms</TextLink>.
      </p>
    </GuidePage>
  );
}

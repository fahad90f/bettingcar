import { GuidePage } from '@/components/help/guide-page';
import { TextLink } from '@/components/ui/link';
import { pageMetadata } from '@/lib/metadata';
import { legalPath, routes } from '@/lib/routes';

const lead =
  'What to do if a car is not as described, a payment fails or the other side stops answering.';

export const metadata = pageMetadata({
  title: 'Problems and disputes',
  description: lead,
  path: routes.helpDisputes,
});

export default function DisputesPage() {
  return (
    <GuidePage path={routes.helpDisputes} title="Problems and disputes" lead={lead}>
      <h2>Before you confirm the handover</h2>
      <p>
        Compare the car with its lot page: the Condition index, the odometer reading, the chassis
        number and the documents. Raise a problem before you confirm the handover, while the
        seller’s proceeds have not been released.
      </p>
      <h2>Open a dispute</h2>
      <ol>
        <li>
          Open the sale under Account, Wins (or Selling, Sales) and choose “Report a problem”.
        </li>
        <li>Say what is wrong and what you would like to happen. Add photographs or documents.</li>
        <li>
          The checklist and the seller’s proceeds are put on hold, and a member of staff takes the
          case.
        </li>
        <li>
          Staff may ask both sides for more. You can add messages and evidence while the case is
          open.
        </li>
        <li>You are told the decision and the reason for it.</li>
      </ol>
      <h2>If a buyer does not pay</h2>
      <p>
        An unpaid sale goes to staff review. They may give the buyer more time or cancel the sale.
        We never charge the next highest bidder automatically.
      </p>
      <h2>If a payment fails</h2>
      <p>
        Nothing has been bought or lost: try again from the sale’s page before the due time. A sale
        counts as paid only when our payment provider confirms it to us, not when your browser
        returns from the payment page.
      </p>
      <h2>Something looks wrong on a lot</h2>
      <p>
        Use “Report a problem with this lot” at the foot of the lot page. For anything else,{' '}
        <TextLink href={routes.helpContact}>contact us</TextLink>. Your rights and obligations are
        set out in the <TextLink href={legalPath('buyer_terms')}>Buyer Terms</TextLink> and{' '}
        <TextLink href={legalPath('seller_terms')}>Seller Terms</TextLink>.
      </p>
    </GuidePage>
  );
}

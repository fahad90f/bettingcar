import { GuidePage } from '@/components/help/guide-page';
import { TextLink } from '@/components/ui/link';
import { pageMetadata } from '@/lib/metadata';
import { routes } from '@/lib/routes';

const lead = 'How to read the Condition index and the inspection, and what they cannot tell you.';

export const metadata = pageMetadata({
  title: 'Inspections and condition',
  description: lead,
  path: routes.helpInspections,
});

export default function InspectionsPage() {
  return (
    <GuidePage path={routes.helpInspections} title="Inspections and condition" lead={lead}>
      <h2>The Condition index</h2>
      <p>
        The index numbers every known finding on the car. Choose one, in the list or on the
        photograph, to open its close-up. “Back to wider view” returns to the picture that shows
        where on the car it is. Each finding has a severity:
      </p>
      <ul>
        <li>
          <strong>For information:</strong> worth knowing, no repair needed.
        </li>
        <li>
          <strong>Minor:</strong> cosmetic or wear in line with age.
        </li>
        <li>
          <strong>Moderate:</strong> expect to repair it or to factor it into your bid.
        </li>
        <li>
          <strong>Major:</strong> affects the use, safety or value of the car.
        </li>
      </ul>
      <h2>Who found it</h2>
      <ul>
        <li>
          <strong>Seller statement:</strong> the seller told us. Nobody has checked it.
        </li>
        <li>
          <strong>Independent inspection:</strong> a third party looked at the car on the date shown
          and recorded it.
        </li>
        <li>
          <strong>Staff check:</strong> our staff saw it in the photographs or documents. They have
          not seen the car itself.
        </li>
      </ul>
      <h2>What an inspection is not</h2>
      <p>
        An inspection covers the items on its checklist, on one day. It does not predict what will
        wear out next, and it is not a warranty. Items marked “Not inspected” were not looked at. A
        lot without an independent inspection says so.
      </p>
      <h2>When a photograph is missing</h2>
      <p>
        We say “No photograph provided” rather than show a similar picture. Illustrations used in
        place of photographs are labelled as illustrative and are never evidence of a car’s
        condition.
      </p>
      <h2>If you want to see the car</h2>
      <p>
        Where the seller offers viewings, request one from the lot page, or bring your own mechanic
        by arrangement. See also{' '}
        <TextLink href={routes.helpVerificationLabels}>what each verification label means</TextLink>
        .
      </p>
    </GuidePage>
  );
}

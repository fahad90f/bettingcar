import { GuidePage } from '@/components/help/guide-page';
import { verificationLabels } from '@/config/market';
import { pageMetadata } from '@/lib/metadata';
import { routes } from '@/lib/routes';

const lead =
  'Each label records one check by our staff. It says what was looked at, and nothing more.';

export const metadata = pageMetadata({
  title: 'Verification labels',
  description: lead,
  path: routes.helpVerificationLabels,
});

export default function VerificationLabelsPage() {
  return (
    <GuidePage path={routes.helpVerificationLabels} title="Verification labels" lead={lead}>
      {verificationLabels.map((label) => (
        <section key={label.code} id={label.code}>
          <h2>{label.label}</h2>
          <p>
            <strong>What was checked.</strong> {label.covers}
          </p>
          <p>
            <strong>What it does not mean.</strong> {label.does_not_cover}
          </p>
        </section>
      ))}
      <h2>When a label is missing</h2>
      <p>
        The lot page lists the checks that were not done as well as those that were. A missing label
        does not mean that something is wrong, only that nobody on our staff has checked it.
      </p>
    </GuidePage>
  );
}

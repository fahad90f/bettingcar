import type { Metadata } from 'next';
import { PageHeader } from '@/components/layout/page-header';
import { Container } from '@/components/ui/container';
import { TabNav } from '@/components/ui/tabs';
import { requestTime } from '@/lib/request-time';
import { routes } from '@/lib/routes';
import { StateGallery } from './_preview/state-gallery';
import { Walkthrough } from './_preview/walkthrough';

export const metadata: Metadata = {
  title: 'Bidding panel',
  alternates: { canonical: routes.devBidding },
};

const WALKTHROUGH = 'walkthrough';

export default async function BiddingPreviewPage({
  searchParams,
}: {
  searchParams: Promise<{ view?: string | string[] }>;
}) {
  const { view } = await searchParams;
  const walkthrough = view === WALKTHROUGH;
  const now = requestTime();

  return (
    <>
      <PageHeader
        breadcrumbs={[{ label: 'Developer tools', href: routes.dev }, { label: 'Bidding panel' }]}
        eyebrow="Preview"
        title="Bidding panel"
        lead="The live bidding panel, its bottom bar, the review dialog and the bid history, with Lot 024 as fixture data. Everything here talks to a simulated auction server that runs in this browser tab."
        className="pb-6 lg:pb-8"
      />
      <Container>
        <TabNav
          label="Preview views"
          items={[
            { href: routes.devBidding, label: 'Every state', current: !walkthrough },
            {
              href: `${routes.devBidding}?view=${WALKTHROUGH}`,
              label: 'Walkthrough',
              current: walkthrough,
            },
          ]}
        />
      </Container>
      {walkthrough ? <Walkthrough now={now} /> : <StateGallery now={now} />}
    </>
  );
}

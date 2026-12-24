import type { Metadata } from 'next';
import { Container } from '@/components/ui/container';
import { LinkButton } from '@/components/ui/link';
import { Heading, Eyebrow, Text } from '@/components/ui/typography';
import { routes } from '@/lib/routes';

export const metadata: Metadata = {
  title: 'Page not found',
  robots: { index: false, follow: false },
};

export default function NotFound() {
  return (
    <Container size="reading" className="py-section">
      <Eyebrow>Error 404</Eyebrow>
      <Heading level={1} className="mt-4">
        This page could not be found
      </Heading>
      <Text size="lead" tone="muted" className="mt-4">
        The address may be mistyped, or the page may have moved. Lots stay online after they close,
        so a finished auction is still listed under results.
      </Text>
      <div className="mt-8 flex flex-wrap gap-3">
        <LinkButton href={routes.auctions}>View live auctions</LinkButton>
        <LinkButton href={routes.results} variant="secondary">
          Browse results
        </LinkButton>
        <LinkButton href={routes.home} variant="quiet">
          Go to the home page
        </LinkButton>
      </div>
    </Container>
  );
}

import { ArrowRight } from 'lucide-react';
import { Container } from '@/components/ui/container';
import { Icon } from '@/components/ui/icon';
import { LinkButton, TextLink } from '@/components/ui/link';
import { Notice } from '@/components/ui/notice';
import { Heading, Eyebrow, Text } from '@/components/ui/typography';
import { brand, market } from '@/config/market';
import { isLocalEnv } from '@/lib/env';
import { pageMetadata } from '@/lib/metadata';
import { routes } from '@/lib/routes';

export const metadata = pageMetadata({
  title: `${brand.name}: ${brand.tagline}`,
  absoluteTitle: true,
  description: `${brand.tagline} Browse live and upcoming auctions in ${market.country}, or consign a car.`,
  path: routes.home,
});

/** Placeholder for the home page: the catalogue team replaces the body of this file. */
export default function HomePage() {
  return (
    <Container className="py-section">
      <div className="max-w-3xl">
        <Eyebrow>{brand.descriptor}</Eyebrow>
        <Heading level={1} size="display" className="mt-4">
          {brand.tagline}
        </Heading>
        <Text size="lead" tone="muted" className="mt-6 max-w-2xl">
          Every lot is photographed to the same standard, described with its faults, and sold in a
          timed online auction with the rules published in advance.
        </Text>
        <div className="mt-8 flex flex-wrap gap-3">
          <LinkButton href={routes.auctions} size="lg" iconEnd={<Icon icon={ArrowRight} />}>
            View live auctions
          </LinkButton>
          <LinkButton href={routes.sell} size="lg" variant="secondary">
            Sell a car
          </LinkButton>
        </div>
      </div>

      {isLocalEnv() && (
        <Notice title="This page is a placeholder" className="mt-section max-w-2xl">
          The application shell, design tokens and interface primitives are in place; the catalogue
          pages are built on top of them. The{' '}
          <TextLink href={routes.devStyleguide}>styleguide</TextLink> shows every component.
        </Notice>
      )}
    </Container>
  );
}

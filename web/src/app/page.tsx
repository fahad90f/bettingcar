import { ArrowRight } from 'lucide-react';
import { FeaturedLot } from '@/components/catalogue/featured-lot';
import { LotCard } from '@/components/catalogue/lot-card';
import { LotRows } from '@/components/catalogue/lot-row';
import { Section } from '@/components/layout/page-header';
import { Container } from '@/components/ui/container';
import { EmptyState } from '@/components/ui/empty-state';
import { Col, Grid } from '@/components/ui/grid';
import { Icon } from '@/components/ui/icon';
import { LinkButton, TextLink } from '@/components/ui/link';
import { Heading, Text } from '@/components/ui/typography';
import { bidding, brand, feeSchedules, market } from '@/config/market';
import { serverApi, unwrap } from '@/lib/api/server';
import { formatBasisPoints, formatCount } from '@/lib/format';
import { pageMetadata } from '@/lib/metadata';
import { requestTime } from '@/lib/request-time';
import { routes } from '@/lib/routes';

export const metadata = pageMetadata({
  title: `${brand.name}: ${brand.tagline}`,
  absoluteTitle: true,
  description: `${brand.tagline} Browse live and upcoming auctions in ${market.country}, or consign a car.`,
  path: routes.home,
});

export default async function HomePage() {
  const api = await serverApi();
  const home = await unwrap(api.GET('/v1/home'));
  const now = requestTime();
  const buyerFee = feeSchedules[0]?.buyer_fee.rate_bps;

  return (
    <>
      <Container className="pt-8 pb-section lg:pt-12">
        <div className="mb-8 flex flex-wrap items-end justify-between gap-x-8 gap-y-3 lg:mb-10">
          <Heading level={1} size="title-2" className="max-w-2xl">
            {brand.tagline}
          </Heading>
          <Text tone="muted" className="tabular">
            <TextLink href={routes.auctions}>
              {formatCount(home.counts.live, 'auction')} live
            </TextLink>
            {' · '}
            <TextLink href={routes.upcoming}>{home.counts.upcoming} upcoming</TextLink>
          </Text>
        </div>
        {home.featured ? (
          <FeaturedLot lot={home.featured} now={now} returnTo={routes.home} />
        ) : (
          <EmptyState
            title="No featured lot at the moment"
            action={
              <LinkButton href={routes.results} variant="secondary">
                See past results
              </LinkButton>
            }
          >
            The next lots are being prepared. Past results show what has sold and for how much.
          </EmptyState>
        )}
      </Container>

      {home.ending_soon.length > 0 && (
        <Section
          title="Ending soon"
          ruled
          action={<TextLink href={routes.auctions}>All live auctions</TextLink>}
        >
          <ul className="grid gap-x-gutter gap-y-12 sm:grid-cols-2 lg:grid-cols-3">
            {home.ending_soon.slice(0, 6).map((lot) => (
              <li key={lot.auction_id}>
                <LotCard lot={lot} now={now} returnTo={routes.home} />
              </li>
            ))}
          </ul>
        </Section>
      )}

      {(home.upcoming.length > 0 || home.recent_results.length > 0) && (
        <Section ruled>
          <Grid rowGap="section">
            {home.upcoming.length > 0 && (
              <Col lg={6}>
                <div className="mb-6 flex flex-wrap items-end justify-between gap-3">
                  <Heading level={2}>Opening next</Heading>
                  <TextLink href={routes.upcoming}>All upcoming</TextLink>
                </div>
                <LotRows label="Upcoming auctions" lots={home.upcoming.slice(0, 4)} now={now} />
              </Col>
            )}
            {home.recent_results.length > 0 && (
              <Col lg={6}>
                <div className="mb-6 flex flex-wrap items-end justify-between gap-3">
                  <Heading level={2}>Recent results</Heading>
                  <TextLink href={routes.results}>All results</TextLink>
                </div>
                <LotRows label="Recent results" lots={home.recent_results.slice(0, 4)} now={now} />
              </Col>
            )}
          </Grid>
        </Section>
      )}

      <Section title="Before you bid" ruled>
        <dl className="grid gap-x-gutter gap-y-8 md:grid-cols-3">
          <div className="border-t border-ink pt-4">
            <dt className="font-semibold text-ink">The condition, finding by finding</dt>
            <dd className="mt-2 text-graphite">
              Each lot lists its faults by number, with a close-up of each. Where there is no
              photograph, it says so. Seller statements and independent inspections are kept apart.
            </dd>
          </div>
          <div className="border-t border-ink pt-4">
            <dt className="font-semibold text-ink">The full cost, before you commit</dt>
            <dd className="mt-2 text-graphite">
              {buyerFee !== undefined &&
                `The buyer fee is ${formatBasisPoints(buyerFee)} of the winning bid. `}
              You see it with the total before you confirm, and what is not included.{' '}
              <TextLink href={routes.helpFees}>Work out a total</TextLink>
            </dd>
          </div>
          <div className="border-t border-ink pt-4">
            <dt className="font-semibold text-ink">Time to answer a late bid</dt>
            <dd className="mt-2 text-graphite">
              A bid in the last {bidding.extension_window_seconds / 60} minutes moves the close to{' '}
              {bidding.extension_seconds / 60} minutes after it. The auction ends when nobody bids
              again. <TextLink href={routes.helpReserves}>Reserves and extensions</TextLink>
            </dd>
          </div>
        </dl>
      </Section>

      <div className="bg-sunken">
        <Container className="py-section">
          <Grid className="items-center">
            <Col lg={7}>
              <Heading level={2}>Have a car to sell?</Heading>
              <Text size="lead" tone="muted" className="mt-4 max-w-xl">
                Describe it, photograph it with our guide and choose a reserve. Staff review every
                submission, and you follow it from there to the handover.
              </Text>
            </Col>
            <Col lg={5} className="flex flex-wrap gap-3 lg:justify-end">
              <LinkButton href={routes.sell} size="lg" iconEnd={<Icon icon={ArrowRight} />}>
                Sell a car
              </LinkButton>
              <LinkButton href={routes.helpSelling} size="lg" variant="secondary">
                Read the selling guide
              </LinkButton>
            </Col>
          </Grid>
        </Container>
      </div>
    </>
  );
}

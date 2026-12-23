import NextLink from 'next/link';
import { Wordmark } from '@/components/brand/wordmark';
import { Container } from '@/components/ui/container';
import { Col, Grid } from '@/components/ui/grid';
import { brand, market } from '@/config/market';
import { routes } from '@/lib/routes';
import { footerNav } from './navigation';

const linkClasses =
  'rounded-sm text-small text-ink transition-colors duration-fast hover:text-green hover:underline hover:underline-offset-[0.2em]';

/** Help, selling and legal links, photo credits, and the standing notices. */
export function SiteFooter({ demo, year }: { demo: boolean; year: number }) {
  return (
    <footer data-chrome className="mt-section border-t border-mineral bg-page">
      <Container className="py-12 lg:py-16">
        <Grid rowGap="section">
          <Col lg={4}>
            <NextLink
              href={routes.home}
              aria-label={`${brand.name} home`}
              className="inline-flex rounded-sm"
            >
              <Wordmark variant="compact" height={32} className="sm:hidden" />
              <Wordmark variant="full" height={32} className="hidden sm:block" />
            </NextLink>
            <p className="mt-5 max-w-xs text-small text-graphite">{brand.tagline}</p>
            <p className="mt-4 max-w-xs text-small text-graphite">
              All times are shown in {market.country} time ({market.time_zone_label},{' '}
              {market.utc_offset_label}).
            </p>
          </Col>

          {footerNav.map((group) => (
            <Col key={group.title} span={6} md={3} lg={2} as="nav" aria-label={group.title}>
              <h2 className="eyebrow text-graphite">{group.title}</h2>
              <ul className="mt-4 flex flex-col gap-2.5 text-small">
                {group.items.map((item) => (
                  <li key={item.href}>
                    <NextLink href={item.href} className={linkClasses}>
                      {item.label}
                    </NextLink>
                  </li>
                ))}
              </ul>
            </Col>
          ))}
        </Grid>

        <div className="mt-12 flex flex-col gap-2 border-t border-mineral pt-6 text-small text-graphite">
          {demo && (
            <p>
              This is a demonstration. Vehicles, prices and bids are samples, photographs are
              illustrative, and no real sales or payments take place.
            </p>
          )}
          {brand.is_working_name && (
            <p>
              {brand.name} is a working name. No company is registered under it and it may change.
            </p>
          )}
          <p>
            <span className="tabular">© {year}</span> {brand.name}. Photographs are credited on the{' '}
            <NextLink
              href={routes.photoCredits}
              className="text-ink underline decoration-1 underline-offset-[0.2em] hover:text-green hover:decoration-2"
            >
              photo credits
            </NextLink>{' '}
            page.
          </p>
        </div>
      </Container>
    </footer>
  );
}

import type { ReactNode } from 'react';
import { Container } from '@/components/ui/container';
import { Col, Grid } from '@/components/ui/grid';
import { LotSectionNav, type LotNavItem } from './lot-section-nav';

export interface LotPageLayoutProps {
  /** The top of the page: breadcrumbs, the lot number and the vehicle's name as the h1. */
  header?: ReactNode;
  /** The photographs, in the eight columns on the left. */
  gallery: ReactNode;
  /**
   * The bidding panel. From 1024px it has the four columns on the right and stays in
   * view while the page scrolls; below that it follows the photographs.
   */
  bidding: ReactNode;
  /**
   * A compact bar for the current price and the bid action below 1024px. It stays at
   * the bottom edge of the viewport and comes to rest at the end of the page, so it
   * never covers the last lines of content or the footer.
   */
  bottomBar?: ReactNode;
  /** The sections the navigation links to, in page order. Each id is a section's `id`. */
  sections: readonly LotNavItem[];
  /** The Condition index and the content sections. */
  children: ReactNode;
}

/**
 * The composition of the vehicle page on the 12-column grid: photographs and content
 * in eight columns, the bidding panel pinned in the other four. On a narrow screen
 * everything is one column in reading order, with room kept for a bottom bar.
 */
export function LotPageLayout({
  header,
  gallery,
  bidding,
  bottomBar,
  sections,
  children,
}: LotPageLayoutProps) {
  return (
    <div data-lot-page>
      {header}
      <Container>
        <Grid rowGap="none" className="lg:grid-rows-[auto_1fr]">
          <Col lg={8}>{gallery}</Col>
          <Col
            as="aside"
            aria-label="Bidding"
            lg={4}
            lgStart={9}
            className="mt-8 lg:row-span-2 lg:row-start-1 lg:mt-0"
          >
            {/* Pinned below the site's own pinned bar, whose height the navigation measures. */}
            <div className="lg:sticky lg:top-[calc(var(--sticky-chrome,--spacing(8))+--spacing(4))]">
              {bidding}
            </div>
          </Col>
          <Col lg={8} className="mt-10 lg:mt-12">
            <LotSectionNav items={sections} />
            <div className="mt-10 flex flex-col gap-12 lg:gap-16">{children}</div>
          </Col>
        </Grid>
      </Container>
      {bottomBar && (
        <div className="sticky bottom-0 z-sticky mt-section border-t border-control bg-surface lg:hidden">
          <Container className="py-3">{bottomBar}</Container>
        </div>
      )}
    </div>
  );
}

import { AreaHeading } from '@/components/layout/area-heading';
import { ListingRows } from '@/components/selling/listing-rows';
import { NewListing } from '@/components/selling/new-listing';
import { getSellerProfile } from '@/components/selling/seller-data';
import { LinkButton } from '@/components/ui/link';
import { Notice } from '@/components/ui/notice';
import { Heading, Text } from '@/components/ui/typography';
import { serverApi, unwrap } from '@/lib/api/server';
import { formatCount } from '@/lib/format';
import { pageMetadata } from '@/lib/metadata';
import { routes } from '@/lib/routes';
import { requireUser } from '@/lib/session';

export const metadata = pageMetadata({
  title: 'List a car',
  path: routes.sellingNewListing,
  noindex: true,
});

export default async function NewListingPage() {
  await requireUser();
  const api = await serverApi();
  const [profile, drafts] = await Promise.all([
    getSellerProfile(),
    unwrap(
      api.GET('/v1/seller/listings', {
        params: { query: { status: ['draft'], page: 1, page_size: 20 } },
      }),
    ),
  ]);
  const heading = (
    <AreaHeading
      breadcrumbs={[{ label: 'Listings', href: routes.sellingListings }, { label: 'List a car' }]}
      title="List a car"
      lead="Eleven short steps, in any order. Everything is saved as you go, and nobody sees it until you submit it."
    />
  );
  if (profile.status === 'suspended') {
    return (
      <>
        {heading}
        <Notice
          tone="error"
          title="Your seller profile is suspended"
          actions={
            <LinkButton size="sm" variant="secondary" href={routes.sellingProfile}>
              See your profile
            </LinkButton>
          }
        >
          You cannot start a listing while it is.
        </Notice>
      </>
    );
  }
  if (drafts.items.length === 0) {
    return (
      <>
        {heading}
        <NewListing auto />
      </>
    );
  }
  return (
    <>
      {heading}
      <section aria-labelledby="drafts-title">
        <Heading level={2} size="title-3" id="drafts-title">
          {drafts.page.total === 1
            ? 'You have a draft already'
            : `You have ${formatCount(drafts.page.total, 'draft')} already`}
        </Heading>
        <Text tone="muted" className="mt-1 mb-4">
          Continue where you left off, or start another car.
        </Text>
        <ListingRows listings={drafts.items} label="Your drafts" />
      </section>
      <div className="mt-8">
        <NewListing />
      </div>
    </>
  );
}

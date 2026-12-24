import { bidStanding } from '@/components/account/bid-standing';
import { LotCard } from '@/components/catalogue/lot-card';
import { AreaHeading } from '@/components/layout/area-heading';
import { nextStepLine, settlementStatus } from '@/components/settlement/settlement-words';
import { EmptyState } from '@/components/ui/empty-state';
import { LinkButton, TextLink } from '@/components/ui/link';
import { Notice } from '@/components/ui/notice';
import { StatusLabel } from '@/components/ui/status-label';
import { Heading } from '@/components/ui/typography';
import { serverApi, unwrap } from '@/lib/api/server';
import { formatNumber } from '@/lib/format';
import { pageMetadata } from '@/lib/metadata';
import { requestTime } from '@/lib/request-time';
import { routes, salePath, withNextPath } from '@/lib/routes';
import { requireUser } from '@/lib/session';

export const metadata = pageMetadata({ title: 'Account', path: routes.account, noindex: true });

export default async function AccountPage() {
  const session = await requireUser();
  const api = await serverApi();
  const [overview, bids, wins] = await Promise.all([
    unwrap(api.GET('/v1/me/overview')),
    unwrap(
      api.GET('/v1/me/bids', { params: { query: { filter: 'active', page: 1, page_size: 3 } } }),
    ),
    unwrap(api.GET('/v1/me/wins', { params: { query: { page: 1, page_size: 10 } } })),
  ]);
  const waiting = wins.items.filter((win) => win.needs_action);
  const verified = session.email_verified && session.phone_verified;
  const now = requestTime();
  const figures = [
    { label: 'Active bids', value: overview.active_bids, href: routes.accountBids },
    { label: 'Leading', value: overview.leading, href: routes.accountBids },
    { label: 'Outbid', value: overview.outbid, href: routes.accountBids },
    { label: 'Watchlist', value: overview.watchlist, href: routes.watchlist },
  ];

  return (
    <>
      <AreaHeading title={`Hello, ${session.user.display_name}`} />
      <div className="flex flex-col gap-4">
        {!verified && !session.is_staff && (
          <Notice
            tone="attention"
            title="Verify your contact details"
            actions={
              <LinkButton href={withNextPath(routes.verifyContact, routes.account)} size="sm">
                Verify now
              </LinkButton>
            }
          >
            {session.email_verified ? 'Your mobile number is' : 'Your email address is'} not
            verified yet. Bidding, questions and selling need it.
          </Notice>
        )}
        {verified && !session.is_staff && session.bidder_status !== 'approved' && (
          <Notice
            title={
              session.bidder_status === 'pending'
                ? 'Your bidder approval is being reviewed'
                : 'You cannot bid yet'
            }
            actions={
              <LinkButton href={routes.accountBidderApproval} size="sm" variant="secondary">
                {session.bidder_status === 'pending' ? 'View details' : 'Get approved to bid'}
              </LinkButton>
            }
          >
            {session.bidder_status === 'pending'
              ? 'We tell you as soon as staff have decided.'
              : 'Staff approve every bidder once, from your details and an identity document.'}
          </Notice>
        )}
      </div>

      {waiting.length > 0 && (
        <section className="mt-10">
          <Heading level={2} size="title-3">
            Waiting for you
          </Heading>
          <ul className="mt-4 border-t border-mineral">
            {waiting.map((sale) => (
              <li
                key={sale.id}
                className="flex flex-wrap items-center justify-between gap-3 border-b border-mineral py-4"
              >
                <div>
                  <TextLink href={salePath(sale.id)}>{sale.lot.title}</TextLink>
                  <p className="mt-1 text-small text-graphite">
                    {nextStepLine(sale, 'buyer') ?? 'Open the sale to continue'}
                  </p>
                </div>
                <StatusLabel tone={settlementStatus[sale.status].tone}>
                  {settlementStatus[sale.status].label}
                </StatusLabel>
              </li>
            ))}
          </ul>
        </section>
      )}

      <dl className="mt-10 grid grid-cols-2 border-t border-mineral sm:grid-cols-4">
        {figures.map((figure) => (
          <div key={figure.label} className="border-b border-mineral py-4 pr-4">
            <dt className="text-small text-graphite">
              <TextLink href={figure.href} variant="quiet">
                {figure.label}
              </TextLink>
            </dt>
            <dd className="mt-1 text-title-2 font-semibold tabular">
              {formatNumber(figure.value)}
            </dd>
          </div>
        ))}
      </dl>

      <section className="mt-12">
        <div className="mb-6 flex flex-wrap items-end justify-between gap-3">
          <Heading level={2} size="title-3">
            Your active bids
          </Heading>
          {overview.active_bids > 3 && <TextLink href={routes.accountBids}>All bids</TextLink>}
        </div>
        {bids.items.length > 0 ? (
          <ul className="grid gap-x-gutter gap-y-10 sm:grid-cols-2 xl:grid-cols-3">
            {bids.items.map((bid) => (
              <li key={bid.lot.auction_id}>
                <LotCard
                  lot={bid.lot}
                  now={now}
                  returnTo={routes.account}
                  standing={bidStanding[bid.standing]}
                />
              </li>
            ))}
          </ul>
        ) : (
          <EmptyState
            title="You have no active bids"
            headingLevel={3}
            action={
              <LinkButton href={routes.auctions} variant="secondary">
                View live auctions
              </LinkButton>
            }
          >
            Lots you bid on appear here, with whether you lead.
          </EmptyState>
        )}
      </section>
    </>
  );
}

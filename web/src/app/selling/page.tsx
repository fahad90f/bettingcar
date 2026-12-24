import { AreaHeading } from '@/components/layout/area-heading';
import { attentionItems } from '@/components/selling/attention.logic';
import { ListingRows } from '@/components/selling/listing-rows';
import { getRecentSales, getSellerProfile } from '@/components/selling/seller-data';
import { SaleList } from '@/components/settlement/sale-list';
import { Checklist, ChecklistItem, type ChecklistState } from '@/components/ui/checklist';
import { LinkButton, TextLink } from '@/components/ui/link';
import { Notice } from '@/components/ui/notice';
import { Heading, Text } from '@/components/ui/typography';
import { serverApi, unwrap } from '@/lib/api/server';
import type { Schema } from '@/lib/api/types';
import { pageMetadata } from '@/lib/metadata';
import { routes, withNextPath } from '@/lib/routes';
import { requireUser } from '@/lib/session';

export const metadata = pageMetadata({ title: 'Selling', path: routes.selling, noindex: true });

interface Step {
  id: string;
  title: string;
  text: string;
  state: ChecklistState;
  stateLabel?: string;
  action?: { href: string; label: string };
}

/** The way to a first submission. Steps can be taken in any order; one is suggested. */
function firstSteps(verified: boolean, profile: Schema<'SellerProfile'>, listings: number): Step[] {
  const sent = profile.status !== 'draft';
  const steps: Step[] = [
    {
      id: 'contact',
      title: 'Verify your email address and mobile number',
      text: 'We use them to tell you about reviews, bids and payments. Bidders never see them.',
      state: verified ? 'done' : 'pending',
      action: { href: withNextPath(routes.verifyContact, routes.selling), label: 'Verify now' },
    },
    {
      id: 'profile',
      title: 'Say who is selling',
      text: 'Your name, address and identity document, checked once by staff.',
      state: sent ? 'done' : 'pending',
      ...(profile.status === 'pending' ? { stateLabel: 'Being reviewed' } : {}),
      action: { href: routes.sellingProfile, label: 'Fill in your profile' },
    },
    {
      id: 'car',
      title: 'Describe your first car',
      text: 'Photographs, history, known faults and a reserve. Everything is saved as you go.',
      state: listings > 0 ? 'done' : 'pending',
      action: { href: routes.sellingNewListing, label: 'List a car' },
    },
  ];
  const next = steps.find((step) => step.state === 'pending');
  return steps.map((step) =>
    step === next ? { ...step, state: 'current', stateLabel: 'Next' } : step,
  );
}

export default async function SellingPage() {
  const session = await requireUser();
  const api = await serverApi();
  const [profile, payout, waiting, recent, sales] = await Promise.all([
    getSellerProfile(),
    unwrap(api.GET('/v1/seller/payout-destination')),
    unwrap(
      api.GET('/v1/seller/listings', {
        params: { query: { status: ['changes_requested', 'in_auction'], page: 1, page_size: 60 } },
      }),
    ),
    unwrap(api.GET('/v1/seller/listings', { params: { query: { page: 1, page_size: 5 } } })),
    getRecentSales(),
  ]);
  const attention = attentionItems({ listings: waiting.items, sales, profile, payout });
  const verified = session.email_verified && session.phone_verified;
  const steps = firstSteps(verified, profile, recent.page.total);
  const newcomer = steps.some((step) => step.state === 'current');
  const open = sales.filter(
    (sale) => !['completed', 'cancelled', 'refunded'].includes(sale.status),
  );

  return (
    <>
      <AreaHeading
        title="Selling"
        lead="Your cars, from the first draft to the handover."
        actions={
          // Somebody without a listing finds this button among the first steps.
          recent.page.total > 0 && (
            <LinkButton
              href={routes.sellingNewListing}
              variant={newcomer ? 'secondary' : 'primary'}
            >
              List a car
            </LinkButton>
          )
        }
      />
      <div className="flex flex-col gap-12">
        {profile.status === 'suspended' && (
          <Notice
            tone="error"
            title="Your seller profile is suspended"
            actions={
              <LinkButton size="sm" variant="secondary" href={routes.sellingProfile}>
                See the reason
              </LinkButton>
            }
          >
            You cannot start or submit a listing while it is.
          </Notice>
        )}

        {attention.length > 0 && (
          <section aria-labelledby="attention-title">
            <Heading level={2} size="title-3" id="attention-title">
              Waiting for you
            </Heading>
            <ul className="mt-4 border-t border-mineral">
              {attention.map((item) => (
                <li key={item.id} className="border-b border-mineral py-4">
                  <TextLink href={item.href} className="font-semibold">
                    {item.title}
                  </TextLink>
                  <p className="mt-1 text-small text-graphite">{item.detail}</p>
                </li>
              ))}
            </ul>
          </section>
        )}

        {newcomer && (
          <section aria-labelledby="start-title" className="max-w-2xl">
            <Heading level={2} size="title-3" id="start-title">
              {recent.page.total === 0 ? 'How to start' : 'Before you can submit'}
            </Heading>
            <Text tone="muted" className="mt-1 mb-6">
              In any order. A listing can be submitted once all three are done.
            </Text>
            <Checklist>
              {steps.map((step) => (
                <ChecklistItem
                  key={step.id}
                  state={step.state}
                  stateLabel={step.stateLabel}
                  title={step.title}
                  action={
                    step.state !== 'done' &&
                    step.action && (
                      <LinkButton
                        size="sm"
                        href={step.action.href}
                        variant={step.state === 'current' ? 'primary' : 'secondary'}
                      >
                        {step.action.label}
                      </LinkButton>
                    )
                  }
                >
                  {step.text}
                </ChecklistItem>
              ))}
            </Checklist>
          </section>
        )}

        {recent.items.length > 0 && (
          <section aria-labelledby="listings-title">
            <div className="mb-4 flex flex-wrap items-end justify-between gap-3">
              <Heading level={2} size="title-3" id="listings-title">
                Your listings
              </Heading>
              {recent.page.total > recent.items.length && (
                <TextLink href={routes.sellingListings}>All {recent.page.total} listings</TextLink>
              )}
            </div>
            <ListingRows listings={recent.items} label="Your latest listings" />
          </section>
        )}

        {open.length > 0 && (
          <section aria-labelledby="sales-title">
            <div className="mb-4 flex flex-wrap items-end justify-between gap-3">
              <Heading level={2} size="title-3" id="sales-title">
                Sales under way
              </Heading>
              <TextLink href={routes.sellingSales}>All sales</TextLink>
            </div>
            <SaleList sales={open.slice(0, 5)} label="Sales under way" side="seller" />
          </section>
        )}
      </div>
    </>
  );
}

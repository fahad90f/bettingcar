'use client';

import { useRouter } from 'next/navigation';
import { useState } from 'react';
import { useSubmission } from '@/components/auth/use-submission';
import { announce } from '@/components/ui/announcer';
import { Button } from '@/components/ui/button';
import { Checkbox } from '@/components/ui/choice';
import { FieldError } from '@/components/ui/field';
import { Form } from '@/components/ui/form';
import { LinkButton, TextLink } from '@/components/ui/link';
import { Notice } from '@/components/ui/notice';
import { Heading, Text } from '@/components/ui/typography';
import { api, unwrap } from '@/lib/api/client';
import type { ApiError } from '@/lib/api/errors';
import type { Schema } from '@/lib/api/types';
import {
  legalPath,
  routes,
  sellingListingPath,
  sellingListingPreviewPath,
  sellingListingStepPath,
  withNextPath,
} from '@/lib/routes';
import { useDraft } from '../draft-context';
import { forgetDraft } from '../draft-registry';
import { listingSteps, requestsFor } from '../listing-steps.logic';
import { corrections, fieldPath, gaps, type Correction } from '../submission.logic';

/** What the account needs before anything can be submitted. */
export interface SellerReadiness {
  contactVerified: boolean;
  /** Whether the seller profile has been sent for review at least once. */
  profileSent: boolean;
}

function Missing() {
  const { state } = useDraft();
  const open = gaps(state.completeness);
  const { id } = state.listing;
  if (open.length === 0) {
    return (
      <Notice tone="success" title="Nothing required is missing">
        You can still change any step before you submit.
      </Notice>
    );
  }
  return (
    <dl className="border-t border-mineral">
      {open.map(({ step, items }) => (
        <div
          key={step.id}
          className="grid gap-x-gutter gap-y-1 border-b border-mineral py-3 sm:grid-cols-[12rem_minmax(0,1fr)]"
        >
          <dt className="py-0.5 font-medium">
            <TextLink href={sellingListingStepPath(id, step.id)}>{step.label}</TextLink>
          </dt>
          <dd>
            <ul className="flex flex-col">
              {items.map((item) => (
                <li key={`${item.section}.${item.field}`}>
                  <TextLink
                    href={fieldPath(id, item.section, item.field)}
                    variant="quiet"
                    className="inline-block py-0.5"
                  >
                    {item.label}
                  </TextLink>
                </li>
              ))}
            </ul>
          </dd>
        </div>
      ))}
    </dl>
  );
}

/** What the reviewer asked for, step by step, to go through before it is sent back. */
function Requested() {
  const { state } = useDraft();
  const { listing } = state;
  const asked = listingSteps
    .map((step) => ({ step, requests: requestsFor(listing, step.id) }))
    .filter(({ requests }) => requests.length > 0);
  if (asked.length === 0) return null;
  return (
    <section aria-labelledby="requested-title">
      <Heading level={2} size="title-3" id="requested-title" className="mb-4">
        What the reviewer asked for
      </Heading>
      <dl className="border-t border-mineral">
        {asked.map(({ step, requests }) => (
          <div
            key={step.id}
            className="grid gap-x-gutter gap-y-1 border-b border-mineral py-3 sm:grid-cols-[12rem_minmax(0,1fr)]"
          >
            <dt className="font-medium">
              <TextLink href={sellingListingStepPath(listing.id, step.id)}>{step.label}</TextLink>
            </dt>
            <dd>
              {requests.map((message) => (
                <p key={message}>{message}</p>
              ))}
            </dd>
          </div>
        ))}
      </dl>
    </section>
  );
}

function Prerequisites({ readiness }: { readiness: SellerReadiness }) {
  const { state } = useDraft();
  const back = sellingListingStepPath(state.listing.id, 'review');
  if (readiness.contactVerified && readiness.profileSent) return null;
  return (
    <div className="flex flex-col gap-3">
      {!readiness.contactVerified && (
        <Notice
          tone="attention"
          title="Verify your contact details"
          actions={
            <LinkButton size="sm" href={withNextPath(routes.verifyContact, back)}>
              Verify now
            </LinkButton>
          }
        >
          We need a verified email address and mobile number before you can submit.
        </Notice>
      )}
      {!readiness.profileSent && (
        <Notice
          tone="attention"
          title="Send your seller profile"
          actions={
            <LinkButton size="sm" href={withNextPath(routes.sellingProfile, back)}>
              Go to your profile
            </LinkButton>
          }
        >
          Staff review who is selling as well as the car. You fill the profile in once.
        </Notice>
      )}
    </div>
  );
}

export function ReviewStep({ readiness }: { readiness: SellerReadiness }) {
  const router = useRouter();
  const { draft, state } = useDraft();
  const form = useSubmission();
  const [accepted, setAccepted] = useState(false);
  const [needed, setNeeded] = useState<Correction[]>([]);
  const { listing } = state;
  const terms = listing.terms.current;
  const again = listing.status === 'changes_requested';
  const ready = state.completeness.complete && readiness.contactVerified && readiness.profileSent;

  function refusal(error: ApiError): string | undefined {
    switch (error.code) {
      case 'version_conflict':
        draft.noteConflict(error.problem.current as Schema<'SellerListing'>);
        return 'The listing was changed somewhere else. Choose which version to keep, then submit.';
      case 'listing_incomplete':
        setNeeded(corrections(listing.id, error));
        void draft.refreshMedia().catch(() => undefined);
        return 'Something still has to be corrected.';
      case 'terms_version_mismatch':
        setAccepted(false);
        router.refresh();
        return 'The seller terms have just changed. Read the new version and accept it.';
      default:
        return undefined;
    }
  }

  async function submit() {
    setNeeded([]);
    if (!accepted) {
      form.reject({ terms: 'Accept the seller terms to continue.' }, 'One thing is left to do.');
      return;
    }
    if (!(await draft.flush())) {
      form.reject(
        {},
        'Not everything you entered is saved yet. The line at the foot of this page says why.',
      );
      return;
    }
    const sent = await form.run(() => {
      const options = {
        params: { path: { id: listing.id } },
        body: { version: draft.version, accept_seller_terms_version: terms.version },
      };
      return unwrap(
        again
          ? api.POST('/v1/seller/listings/{id}/resubmit', options)
          : api.POST('/v1/seller/listings/{id}/submit', options),
      );
    }, refusal);
    if (!sent) return;
    forgetDraft(listing.id);
    announce('Your listing is with staff');
    router.push(sellingListingPath(listing.id));
    router.refresh();
  }

  return (
    <div className="flex flex-col gap-10">
      <Requested />
      <section aria-labelledby="missing-title">
        <Heading level={2} size="title-3" id="missing-title" className="mb-4">
          What is still missing
        </Heading>
        <Missing />
      </section>

      <section aria-labelledby="preview-title">
        <Heading level={2} size="title-3" id="preview-title">
          How buyers will see it
        </Heading>
        <Text tone="muted" className="mt-1 mb-4">
          The lot page as it stands now, without the auction’s price and dates.
        </Text>
        <LinkButton href={sellingListingPreviewPath(listing.id)} variant="secondary">
          Open the preview
        </LinkButton>
      </section>

      <section aria-labelledby="submit-title">
        <Heading level={2} size="title-3" id="submit-title">
          {again ? 'Send it back to staff' : 'Submit it to staff'}
        </Heading>
        <Text tone="muted" className="mt-1 mb-5">
          A reviewer reads the listing and looks at every photograph and document. While they do,
          you cannot change it. They approve it or tell you what to correct.
        </Text>
        <div className="flex flex-col gap-5">
          <Prerequisites readiness={readiness} />
          {form.message && (
            <Notice tone="error" live="assertive" title={form.message}>
              {needed.length > 0 && (
                <ul className="flex flex-col gap-1">
                  {needed.map((item) => (
                    <li key={item.href + item.message}>
                      <TextLink href={item.href}>{item.message}</TextLink>
                    </li>
                  ))}
                </ul>
              )}
            </Notice>
          )}
          <Form onSubmit={submit} className="flex flex-col gap-5">
            <div>
              <Checkbox
                checked={accepted}
                aria-invalid={Boolean(form.fields.terms) && !accepted}
                aria-describedby={form.fields.terms && !accepted ? 'terms-error' : undefined}
                onCheckedChange={(checked) => setAccepted(checked === true)}
              >
                I accept the {terms.title}, version {terms.version}
              </Checkbox>
              <p className="mt-1 pl-8 text-small">
                <TextLink href={legalPath('seller_terms', terms.version)} external>
                  Read the {terms.title}
                </TextLink>
                {terms.needs_legal_review && (
                  <span className="text-graphite"> (a draft that is still under legal review)</span>
                )}
              </p>
              {form.fields.terms && !accepted && (
                <div className="mt-2 pl-8">
                  <FieldError id="terms-error">{form.fields.terms}</FieldError>
                </div>
              )}
            </div>
            <div>
              <Button
                type="submit"
                size="lg"
                disabled={!ready}
                loading={form.busy}
                loadingLabel="Sending"
              >
                {again ? 'Send back for review' : 'Submit for review'}
              </Button>
              {!ready && (
                <Text size="small" tone="muted" className="mt-2">
                  You can submit once everything above is in place.
                </Text>
              )}
            </div>
          </Form>
        </div>
      </section>
    </div>
  );
}

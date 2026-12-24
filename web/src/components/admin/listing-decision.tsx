'use client';

import { useState } from 'react';
import { Button } from '@/components/ui/button';
import { Field, FieldError } from '@/components/ui/field';
import { Textarea } from '@/components/ui/input';
import { Select, SelectItem } from '@/components/ui/select';
import { api, unwrap } from '@/lib/api/client';
import type { Schema } from '@/lib/api/types';
import { listingSectionLabels } from './labels';
import { StaffAction } from './staff-action';

type Section = Schema<'ListingSection'>;

interface Request {
  key: number;
  section: Section | '';
  message: string;
}

const MESSAGE_MIN = 5;
const MAX_REQUESTS = 30;

/** Approves a submitted listing, sends it back with requests for each part, or rejects it. */
export function ListingDecision({
  listingId,
  checks,
}: {
  listingId: string;
  /** Things known to be in the way of an approval. The API has the last word. */
  checks: number;
}) {
  const [requests, setRequests] = useState<readonly Request[]>([]);
  const set = (key: number, changes: Partial<Request>) =>
    setRequests(requests.map((entry) => (entry.key === key ? { ...entry, ...changes } : entry)));
  const review = (body: Schema<'AdminListingReviewInput'>) =>
    unwrap(
      api.POST('/v1/admin/listings/{id}/review', { params: { path: { id: listingId } }, body }),
    );

  return (
    <div className="flex flex-wrap gap-2">
      <StaffAction
        label="Approve"
        variant="primary"
        title="Approve this listing?"
        description={
          <>
            <p>
              Its photographs are published and an auction can be drafted for it. The seller can no
              longer change it.
            </p>
            {checks > 0 && (
              <p className="mt-2">
                {checks === 1
                  ? 'One thing listed beside the record is still open, so the approval will be refused.'
                  : `${checks} things listed beside the record are still open, so the approval will be refused.`}
              </p>
            )}
          </>
        }
        confirm="Approve the listing"
        done="Listing approved"
        send={(reason) => review({ decision: 'approved', reason })}
      />
      <StaffAction
        label="Request changes"
        dialogSize="lg"
        title="What should the seller change?"
        description="The listing goes back to the seller, who changes it and submits it again. Nobody at the auction house edits a seller’s words."
        reasonHint="A sentence for the seller to read above your requests."
        confirm="Send the requests"
        done="Listing sent back to the seller"
        onOpen={() => setRequests([{ key: 0, section: '', message: '' }])}
        check={() => {
          const errors: Record<string, string> = {};
          if (requests.length === 0) errors.items = 'Add at least one request.';
          for (const { key, section, message } of requests) {
            if (!section) errors[`section-${key}`] = 'Choose the part of the listing.';
            if (message.trim().length < MESSAGE_MIN) {
              errors[`message-${key}`] = 'Say what to change.';
            }
          }
          return errors;
        }}
        send={(reason) =>
          review({
            decision: 'changes_requested',
            reason,
            items: requests.flatMap(({ section, message }) =>
              section ? [{ section, message: message.trim() }] : [],
            ),
          })
        }
      >
        {(errors) => (
          <div className="flex flex-col gap-4">
            {errors.items && <FieldError>{errors.items}</FieldError>}
            <ol className="flex flex-col border-t border-mineral">
              {requests.map(({ key, section, message }, index) => (
                <li
                  key={key}
                  className="grid gap-4 border-b border-mineral py-4 sm:grid-cols-[14rem_minmax(0,1fr)]"
                >
                  <div className="flex flex-col items-start gap-3">
                    <Field
                      label={`Request ${index + 1}: part of the listing`}
                      error={errors[`section-${key}`]}
                      className="w-full"
                    >
                      <Select
                        value={section}
                        placeholder="Choose a part"
                        onValueChange={(value) => set(key, { section: value as Section })}
                      >
                        {(Object.keys(listingSectionLabels) as Section[]).map((code) => (
                          <SelectItem key={code} value={code}>
                            {listingSectionLabels[code]}
                          </SelectItem>
                        ))}
                      </Select>
                    </Field>
                    {requests.length > 1 && (
                      <Button
                        variant="quiet"
                        size="sm"
                        aria-label={`Remove request ${index + 1}`}
                        onClick={() => setRequests(requests.filter((entry) => entry.key !== key))}
                      >
                        Remove
                      </Button>
                    )}
                  </div>
                  <Field
                    label="What to change"
                    hint="The seller reads this."
                    error={errors[`message-${key}`]}
                  >
                    <Textarea
                      rows={2}
                      maxLength={500}
                      value={message}
                      onChange={(event) => set(key, { message: event.target.value })}
                    />
                  </Field>
                </li>
              ))}
            </ol>
            <div>
              <Button
                variant="secondary"
                size="sm"
                disabled={requests.length >= MAX_REQUESTS}
                onClick={() =>
                  setRequests([
                    ...requests,
                    {
                      key: Math.max(-1, ...requests.map((entry) => entry.key)) + 1,
                      section: '',
                      message: '',
                    },
                  ])
                }
              >
                Add a request
              </Button>
            </div>
          </div>
        )}
      </StaffAction>
      <StaffAction
        label="Reject"
        title="Reject this listing?"
        description="The listing is closed. The seller can start a new one, but not change this one."
        irreversible
        reasonHint="The seller reads this, so write it for them."
        confirm="Reject the listing"
        done="Listing rejected"
        send={(reason) => review({ decision: 'rejected', reason })}
      />
    </div>
  );
}

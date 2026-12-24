'use client';

import { useRouter } from 'next/navigation';
import { useState } from 'react';
import { FormProblem } from '@/components/auth/form-problem';
import { useSubmission } from '@/components/auth/use-submission';
import { Button } from '@/components/ui/button';
import { DateTime } from '@/components/ui/date-time';
import { DescriptionItem, DescriptionList } from '@/components/ui/description-list';
import { Field } from '@/components/ui/field';
import { Form } from '@/components/ui/form';
import { Input, Textarea } from '@/components/ui/input';
import { Notice } from '@/components/ui/notice';
import { market } from '@/config/market';
import { api, unwrap } from '@/lib/api/client';
import type { Schema } from '@/lib/api/types';
import { fromMarketInput, toMarketInput } from '@/lib/format';
import type { SaleRole } from '@/lib/routes';

/**
 * Where and when the car changes hands. Either side proposes; sending the same values
 * back is what accepts them, so nobody can accept something they have not seen.
 */
export function PickupPanel({
  settlementId,
  side,
  pickup,
}: {
  settlementId: string;
  side: SaleRole;
  pickup: Schema<'SettlementPickup'>;
}) {
  const router = useRouter();
  const form = useSubmission();
  const proposed = pickup.location !== null && pickup.pickup_at !== null;
  const mine = side === 'buyer' ? pickup.buyer_accepted_at : pickup.seller_accepted_at;
  const [editing, setEditing] = useState(false);
  const other = side === 'buyer' ? 'seller' : 'buyer';

  async function save(body: Schema<'PickupInput'>) {
    const result = await form.run(() =>
      unwrap(
        api.PUT('/v1/me/settlements/{id}/pickup', {
          params: { path: { id: settlementId } },
          body,
        }),
      ),
    );
    if (result) {
      setEditing(false);
      router.refresh();
    }
  }

  function propose(data: FormData) {
    const at = fromMarketInput(String(data.get('pickup_at') ?? ''));
    const location = String(data.get('location') ?? '').trim();
    const note = String(data.get('contact_note') ?? '').trim();
    if (!at || location.length < 3) {
      form.reject({
        ...(at ? {} : { pickup_at: 'Enter a date and time.' }),
        ...(location.length >= 3 ? {} : { location: 'Enter the place to meet.' }),
      });
      return;
    }
    void save({ pickup_at: at, location, contact_note: note || null });
  }

  const showForm = pickup.can_change && (editing || !proposed);
  return (
    <div className="flex flex-col gap-5">
      <FormProblem message={form.message} />
      {proposed && (
        <>
          <DescriptionList>
            <DescriptionItem label="When">
              <DateTime value={pickup.pickup_at!} />
            </DescriptionItem>
            <DescriptionItem label="Where">{pickup.location}</DescriptionItem>
            {pickup.contact_note && (
              <DescriptionItem label="Note">{pickup.contact_note}</DescriptionItem>
            )}
          </DescriptionList>
          {pickup.agreed ? (
            <Notice tone="success">You have both agreed to this.</Notice>
          ) : mine ? (
            <Notice>Waiting for the {other} to accept or to propose something else.</Notice>
          ) : (
            <Notice tone="attention">The {other} proposed this. Accept it, or change it.</Notice>
          )}
        </>
      )}
      {proposed && pickup.can_change && !showForm && (
        <div className="flex flex-wrap gap-3">
          {!mine && (
            <Button
              loading={form.busy}
              loadingLabel="Accepting"
              onClick={() =>
                save({
                  pickup_at: pickup.pickup_at!,
                  location: pickup.location!,
                  contact_note: pickup.contact_note,
                })
              }
            >
              Accept this arrangement
            </Button>
          )}
          <Button variant="secondary" onClick={() => setEditing(true)}>
            Propose something else
          </Button>
        </div>
      )}
      {showForm && (
        <Form onSubmit={propose} className="flex max-w-xl flex-col gap-5">
          <Field
            label="Date and time"
            hint={`${market.country} time (${market.time_zone_label}, ${market.utc_offset_label}).`}
            error={form.fields.pickup_at}
          >
            <Input
              name="pickup_at"
              type="datetime-local"
              defaultValue={pickup.pickup_at ? toMarketInput(pickup.pickup_at) : undefined}
            />
          </Field>
          <Field
            label="Place"
            hint={
              pickup.listed_address
                ? `Address given with the listing: ${pickup.listed_address}`
                : undefined
            }
            error={form.fields.location}
          >
            <Input
              name="location"
              maxLength={300}
              defaultValue={pickup.location ?? pickup.listed_address ?? ''}
            />
          </Field>
          <Field label="Note" optional error={form.fields.contact_note}>
            <Textarea
              name="contact_note"
              rows={2}
              maxLength={500}
              defaultValue={pickup.contact_note ?? ''}
            />
          </Field>
          <div className="flex flex-wrap gap-3">
            <Button type="submit" loading={form.busy} loadingLabel="Sending">
              Send proposal
            </Button>
            {proposed && (
              <Button variant="secondary" onClick={() => setEditing(false)}>
                Keep the current one
              </Button>
            )}
          </div>
        </Form>
      )}
    </div>
  );
}

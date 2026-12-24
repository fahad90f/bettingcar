'use client';

import { ArrowDown, ArrowUp } from 'lucide-react';
import { useState, type ReactNode } from 'react';
import type { MediaAsset } from '@/components/uploads/upload';
import { announce } from '@/components/ui/announcer';
import { Field } from '@/components/ui/field';
import { Icon } from '@/components/ui/icon';
import { IconButton } from '@/components/ui/icon-button';
import { Select, SelectItem } from '@/components/ui/select';
import { StatusLabel } from '@/components/ui/status-label';
import { Heading, Text } from '@/components/ui/typography';
import { VehicleImage } from '@/components/ui/vehicle-image';
import type { Schema } from '@/lib/api/types';
import { formatCount } from '@/lib/format';
import { ConfirmButton } from '../confirm-button';
import { assetState } from '../documents';
import { useDraft } from '../draft-context';
import { PhotoDetails, useRegions } from '../photo-details';
import {
  categoryLabels,
  mediaCategories,
  moved,
  photoGroups,
  type MediaCategory,
} from '../photo-order.logic';
import { photoName } from '../photo-picker';
import { UploadButton, UploadProgress } from '../uploads';

function PhotoFrame({ asset }: { asset?: MediaAsset }) {
  if (asset?.preview) {
    return (
      <VehicleImage
        image={asset.preview}
        ratio="4:3"
        sizes="(min-width: 640px) 12rem, 90vw"
        alt={photoName(asset)}
      />
    );
  }
  return (
    <div
      aria-hidden="true"
      className="hidden aspect-4/3 place-items-center rounded-lg border border-dashed border-control text-small text-graphite sm:grid"
    >
      No photograph yet
    </div>
  );
}

/** Where one photograph stands and what still has to be known about it. */
function PhotoFacts({ asset }: { asset: MediaAsset }) {
  const regions = useRegions(asset);
  const status = assetState(asset);
  return (
    <div className="flex flex-wrap items-center gap-x-4 gap-y-1">
      <StatusLabel tone={status.tone}>{status.label}</StatusLabel>
      {regions.length > 0 && (
        <span className="text-small text-graphite">
          {formatCount(regions.length, 'region')} to hide
        </span>
      )}
      {asset.reject_reason && (
        <span className="w-full text-small text-red">{asset.reject_reason}</span>
      )}
    </div>
  );
}

function PhotoActions({
  asset,
  title,
  children,
}: {
  asset: MediaAsset;
  title: string;
  /** What else can be done with it, before the last button. */
  children?: ReactNode;
}) {
  const { draft } = useDraft();
  return (
    <div className="flex flex-wrap gap-2">
      {children}
      {asset.preview && <PhotoDetails asset={asset} title={title} />}
      <ConfirmButton
        size="sm"
        title={`Remove “${title}”?`}
        description="The photograph is taken out of your listing and deleted."
        confirm="Remove"
        onConfirm={async () => {
          await draft.removeAsset(asset.id);
          announce(`${title} removed`);
        }}
      >
        Remove<span className="sr-only">: {title}</span>
      </ConfirmButton>
    </div>
  );
}

function PhotoRow({ frame, children }: { frame: ReactNode; children: ReactNode }) {
  return (
    <div className="grid gap-x-6 gap-y-3 sm:grid-cols-[12rem_minmax(0,1fr)]">
      {frame}
      <div className="flex min-w-0 flex-col gap-3">{children}</div>
    </div>
  );
}

/** One guided photograph: what to take, and what has been taken. */
function Slot({ slot, assets }: Schema<'ListingSlotMedia'>) {
  const { state } = useDraft();
  const place = `photos.${slot.code}`;
  const target = {
    purpose: 'listing_photo',
    category: slot.category,
    slot: slot.code,
    listing_id: state.listing.id,
  } as const;
  const [first, ...others] = assets;
  return (
    <li className="flex flex-col gap-5 border-b border-mineral py-6">
      <PhotoRow frame={<PhotoFrame asset={first} />}>
        <div>
          <div className="flex flex-wrap items-baseline justify-between gap-x-4">
            <Heading level={3} size="heading" id={`photos-${slot.code}`} tabIndex={-1}>
              {slot.label}
            </Heading>
            <span className="text-small text-graphite">
              {slot.required ? 'Required' : 'Optional'}
            </span>
          </div>
          <Text tone="muted" className="mt-1">
            {slot.guidance}
          </Text>
        </div>
        {first && <PhotoFacts asset={first} />}
        <UploadProgress place={place} />
        {first ? (
          <PhotoActions asset={first} title={slot.label}>
            <UploadButton
              place={place}
              target={target}
              subject={slot.label}
              size="sm"
              replaces={first.id}
            >
              Replace
            </UploadButton>
          </PhotoActions>
        ) : (
          <div>
            <UploadButton place={place} target={target} subject={slot.label}>
              Upload
            </UploadButton>
          </div>
        )}
      </PhotoRow>
      {others.map((asset, index) => (
        <PhotoRow key={asset.id} frame={<PhotoFrame asset={asset} />}>
          <p className="font-medium">
            {slot.label}, photograph {index + 2}
          </p>
          <PhotoFacts asset={asset} />
          <PhotoActions asset={asset} title={`${slot.label}, photograph ${index + 2}`} />
        </PhotoRow>
      ))}
      {first && (
        <div className="sm:pl-54">
          <UploadButton
            place={place}
            target={target}
            subject={slot.label}
            variant="quiet"
            size="sm"
            multiple
          >
            Add another
          </UploadButton>
        </div>
      )}
    </li>
  );
}

function ExtraPhoto({
  asset,
  position,
  group,
}: {
  asset: MediaAsset;
  position: number;
  group: readonly MediaAsset[];
}) {
  const { draft, state } = useDraft();
  const title = photoName(asset);
  const fault = state.rows.findings.findIndex(
    ({ value }) => value.closeup_asset_id === asset.id || value.context_asset_id === asset.id,
  );
  const category =
    (state.inputs[`asset.${asset.id}.category`] as MediaCategory | undefined) ?? asset.category;

  function move(to: number) {
    for (const { id, sort_order } of moved(group, position, to)) {
      const current = group.find((entry) => entry.id === id);
      const known = state.inputs[`asset.${id}.sort_order`] ?? current?.sort_order;
      if (known !== sort_order) draft.describe(id, { sort_order }, { sort_order });
    }
    announce(`${title}: now ${to + 1} of ${group.length}`);
  }

  return (
    <li className="border-b border-mineral py-5">
      <PhotoRow frame={<PhotoFrame asset={asset} />}>
        <div>
          <p className="font-medium break-words">{title}</p>
          {fault >= 0 && (
            <p className="mt-0.5 text-small text-graphite">Used by fault {fault + 1}</p>
          )}
        </div>
        <PhotoFacts asset={asset} />
        <div className="flex flex-wrap items-end gap-2">
          <Field label="Shown under" className="w-full max-w-64">
            <Select
              value={category ?? ''}
              valueLabel={category ? categoryLabels[category] : undefined}
              onValueChange={(value) =>
                draft.describe(asset.id, { category: value as MediaCategory }, { category: value })
              }
            >
              {mediaCategories.map((entry) => (
                <SelectItem key={entry.id} value={entry.id}>
                  {entry.label}
                </SelectItem>
              ))}
            </Select>
          </Field>
          {group.length > 1 && (
            <>
              <IconButton
                label={`Move ${title} earlier`}
                variant="secondary"
                // Not `disabled`: at the end of its way the button keeps the focus.
                aria-disabled={position === 0}
                onClick={() => position > 0 && move(position - 1)}
              >
                <Icon icon={ArrowUp} size="sm" />
              </IconButton>
              <IconButton
                label={`Move ${title} later`}
                variant="secondary"
                aria-disabled={position === group.length - 1}
                onClick={() => position < group.length - 1 && move(position + 1)}
              >
                <Icon icon={ArrowDown} size="sm" />
              </IconButton>
            </>
          )}
        </div>
        <PhotoActions asset={asset} title={title} />
      </PhotoRow>
    </li>
  );
}

function ExtraPhotos() {
  const { state } = useDraft();
  const [category, setCategory] = useState<MediaCategory>('exterior');
  const groups = photoGroups(state.media.other_photos, state.inputs);
  return (
    <section aria-labelledby="extra-title">
      <Heading level={2} size="title-3" id="extra-title">
        More photographs
      </Heading>
      <Text tone="muted" className="mt-1">
        Anything else a buyer would ask to see. The order here is the order in the gallery.
      </Text>
      {groups.map((group) => (
        <div key={group.id} className="mt-6">
          <Heading level={3} size="heading">
            {group.label}
          </Heading>
          <ol className="mt-2 border-t border-mineral">
            {group.assets.map((asset, position) => (
              <ExtraPhoto key={asset.id} asset={asset} position={position} group={group.assets} />
            ))}
          </ol>
        </div>
      ))}
      <UploadProgress place="photos.extra" className="mt-4" />
      <div className="mt-4 flex flex-wrap items-end gap-3">
        <Field label="What do they show?" className="w-full max-w-64">
          <Select
            value={category}
            valueLabel={categoryLabels[category]}
            onValueChange={(value) => setCategory(value as MediaCategory)}
          >
            {mediaCategories.map((entry) => (
              <SelectItem key={entry.id} value={entry.id}>
                {entry.label}
              </SelectItem>
            ))}
          </Select>
        </Field>
        <UploadButton
          place="photos.extra"
          target={{
            purpose: category === 'documents' ? 'listing_document_public' : 'listing_photo',
            category,
            listing_id: state.listing.id,
          }}
          subject="More photographs"
          multiple
        >
          Add photographs
        </UploadButton>
      </div>
    </section>
  );
}

const slotGroups = [
  { id: 'exterior', title: 'Outside' },
  { id: 'interior', title: 'Inside' },
  { id: 'mechanical', title: 'Mechanical' },
] as const;

export function PhotographsStep() {
  const { state } = useDraft();
  const { slots } = state.media;
  const required = slots.filter((entry) => entry.slot.required);
  const missing = state.completeness.sections.photos.missing;
  const taken = required.filter((entry) => !missing.includes(entry.slot.code)).length;
  return (
    <div className="flex flex-col gap-10">
      <p className="text-ink">
        <span className="font-medium tabular">
          {taken} of {required.length}
        </span>{' '}
        required photographs are there. JPEG, PNG or WebP, up to 15 MB each.
      </p>
      {slotGroups.map((group) => {
        const entries = slots.filter((entry) => entry.slot.category === group.id);
        return (
          entries.length > 0 && (
            <section key={group.id} aria-labelledby={`${group.id}-title`}>
              <Heading level={2} size="title-3" id={`${group.id}-title`}>
                {group.title}
              </Heading>
              <ul className="mt-3 border-t border-mineral">
                {entries.map((entry) => (
                  <Slot key={entry.slot.code} {...entry} />
                ))}
              </ul>
            </section>
          )
        );
      })}
      <ExtraPhotos />
    </div>
  );
}

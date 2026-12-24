'use client';

import { useState } from 'react';
import type { MediaAsset, UploadTarget } from '@/components/uploads/upload';
import { Button } from '@/components/ui/button';
import { Dialog, DialogBody, DialogContent, DialogTrigger } from '@/components/ui/dialog';
import { FieldError } from '@/components/ui/field';
import { Text } from '@/components/ui/typography';
import { VehicleImage } from '@/components/ui/vehicle-image';
import { useDraft } from './draft-context';
import { useEntryProblem } from './entry-list';
import { allAssets } from './listing-draft';
import { UploadButton, UploadProgress } from './uploads';

/** What a photograph is called in this form: its slot, its description or its file. */
export function photoName(asset: MediaAsset): string {
  return asset.preview?.alt || asset.alt_text || asset.original_filename || 'Photograph';
}

/** The photographs of the listing that can be shown: processed and not refused. */
export function usePhotographs(): MediaAsset[] {
  const { state } = useDraft();
  return allAssets(state.media).filter(
    (asset) => asset.visibility === 'public_after_review' && asset.preview !== null,
  );
}

/** One photograph of a fault: uploaded here, or chosen from those already in the listing. */
export function PhotoPicker({
  path,
  label,
  hint,
  subject,
  target,
  assetId,
  choose,
  onChange,
}: {
  /** The field's path in the draft; also where its upload is shown. */
  path: string;
  label: string;
  hint: string;
  /** For a screen reader: "Close-up of fault 2". */
  subject: string;
  target: UploadTarget;
  assetId: string | null;
  /** Offer the photographs that are already there. */
  choose: boolean;
  onChange: (assetId: string | null) => void;
}) {
  const { state } = useDraft();
  const photographs = usePhotographs();
  const { error } = useEntryProblem(path);
  const [open, setOpen] = useState(false);
  const asset = allAssets(state.media).find((stored) => stored.id === assetId);
  return (
    <div role="group" aria-label={subject}>
      <p className="text-small font-medium text-ink">
        {label} <span className="font-normal text-graphite">(optional)</span>
      </p>
      <Text size="small" tone="muted" className="mt-1">
        {hint}
      </Text>
      {asset?.preview && (
        <VehicleImage
          image={asset.preview}
          ratio="4:3"
          sizes="12rem"
          alt={photoName(asset)}
          className="mt-3 w-48"
        />
      )}
      {assetId && !asset?.preview && (
        <Text size="small" className="mt-3">
          {asset
            ? `${photoName(asset)} is there, but it has no picture to show yet.`
            : 'The photograph was removed from the listing.'}
        </Text>
      )}
      <UploadProgress place={path} className="mt-3" />
      <div className="mt-3 flex flex-wrap gap-2">
        <UploadButton
          place={path}
          target={target}
          subject={subject}
          size="sm"
          onUploaded={(uploaded) => onChange(uploaded.id)}
        >
          {asset ? 'Upload another' : 'Upload'}
        </UploadButton>
        {choose && photographs.length > 0 && (
          <Dialog open={open} onOpenChange={setOpen}>
            <DialogTrigger asChild>
              <Button variant="secondary" size="sm">
                Choose from your photographs<span className="sr-only">: {subject}</span>
              </Button>
            </DialogTrigger>
            <DialogContent
              size="lg"
              title="Choose a photograph"
              description="Pick one that shows where on the car the fault is."
            >
              <DialogBody>
                <ul className="grid grid-cols-2 gap-4 sm:grid-cols-3">
                  {photographs.map((photograph) => (
                    <li key={photograph.id}>
                      <button
                        type="button"
                        aria-pressed={photograph.id === assetId}
                        onClick={() => {
                          onChange(photograph.id);
                          setOpen(false);
                        }}
                        className="group w-full rounded-lg text-left text-small text-ink"
                      >
                        <VehicleImage image={photograph.preview} ratio="4:3" sizes="16rem" alt="" />
                        <span className="mt-1.5 block break-words group-hover:underline">
                          {photoName(photograph)}
                          {photograph.id === assetId && ' (chosen)'}
                        </span>
                      </button>
                    </li>
                  ))}
                </ul>
              </DialogBody>
            </DialogContent>
          </Dialog>
        )}
        {assetId && (
          <Button variant="secondary" size="sm" onClick={() => onChange(null)}>
            Take out<span className="sr-only">: {subject}</span>
          </Button>
        )}
      </div>
      {error && (
        <div className="mt-2">
          <FieldError>{error}</FieldError>
        </div>
      )}
    </div>
  );
}

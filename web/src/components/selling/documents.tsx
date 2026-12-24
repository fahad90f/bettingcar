'use client';

import type { MediaAsset, UploadTarget } from '@/components/uploads/upload';
import { EvidenceLink } from '@/components/settlement/evidence-link';
import { StatusLabel, type StatusTone } from '@/components/ui/status-label';
import { ConfirmButton } from './confirm-button';
import { useDraft } from './draft-context';
import { DOCUMENT_TYPES, UploadButton, UploadProgress } from './uploads';

/** Where a file stands, in words. */
export function assetState(asset: MediaAsset): { tone: StatusTone; label: string } {
  switch (asset.status) {
    case 'ready':
      return { tone: 'positive', label: 'Received' };
    case 'published':
      return { tone: 'positive', label: 'Published' };
    case 'rejected':
      return { tone: 'critical', label: 'Not accepted' };
    case 'removed':
      return { tone: 'inactive', label: 'Removed' };
    case 'pending_upload':
    case 'quarantined':
    case 'processing':
      return { tone: 'neutral', label: 'Being checked' };
  }
}

/** The private files of one kind: open, withdraw, add. */
export function DocumentFiles({
  assets,
  place,
  target,
  subject,
  onUploaded,
}: {
  assets: readonly MediaAsset[];
  place: string;
  target: UploadTarget;
  /** What the files are: "Ownership document". */
  subject: string;
  onUploaded?: (asset: MediaAsset) => void;
}) {
  const { draft } = useDraft();
  return (
    <div>
      {assets.length > 0 && (
        <ul className="mt-3 border-t border-mineral">
          {assets.map((asset) => {
            const name = asset.original_filename ?? 'File';
            const status = assetState(asset);
            return (
              <li
                key={asset.id}
                className="flex flex-wrap items-center justify-between gap-x-4 gap-y-2 border-b border-mineral py-3"
              >
                <div className="min-w-0 flex-1 basis-48">
                  <p className="break-words">{name}</p>
                  <StatusLabel tone={status.tone} className="mt-0.5 text-graphite">
                    {status.label}
                  </StatusLabel>
                  {asset.reject_reason && (
                    <p className="mt-1 text-small text-red">{asset.reject_reason}</p>
                  )}
                </div>
                <div className="flex flex-wrap gap-2">
                  {asset.status === 'ready' && (
                    <EvidenceLink assetId={asset.id}>{`Open ${name}`}</EvidenceLink>
                  )}
                  <ConfirmButton
                    size="sm"
                    title={`Remove ${name}?`}
                    description="The file is taken out of your listing and deleted. Staff can no longer open it."
                    confirm="Remove"
                    onConfirm={() => draft.removeAsset(asset.id)}
                  >
                    Remove<span className="sr-only"> {name}</span>
                  </ConfirmButton>
                </div>
              </li>
            );
          })}
        </ul>
      )}
      <UploadProgress place={place} className="mt-3" />
      <div className="mt-3">
        <UploadButton
          place={place}
          target={target}
          subject={subject}
          accept={DOCUMENT_TYPES}
          size="sm"
          onUploaded={onUploaded}
        >
          {assets.length > 0 ? 'Add another file' : 'Choose a file'}
        </UploadButton>
      </div>
    </div>
  );
}

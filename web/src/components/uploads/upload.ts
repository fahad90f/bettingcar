'use client';

import { ApiError, api, unwrap } from '@/lib/api/client';
import type { Schema } from '@/lib/api/types';

export type MediaAsset = Schema<'MediaAsset'>;
type UploadInput = Schema<'UploadInput'>;

/** What the caller says about a file; the file itself supplies the rest. */
export type UploadTarget = Omit<UploadInput, 'filename' | 'content_type' | 'byte_size'>;

export type UploadStage = 'sending' | 'checking';

const TYPES: readonly string[] = ['image/jpeg', 'image/png', 'image/webp', 'application/pdf'];
const POLL_MS = 1000;
const POLL_LIMIT = 90;

/** Resolves after `ms`, or rejects at once when the upload is abandoned. */
function pause(ms: number, signal?: AbortSignal): Promise<void> {
  return new Promise((resolve, reject) => {
    const timer = setTimeout(resolve, ms);
    signal?.addEventListener('abort', () => {
      clearTimeout(timer);
      reject(signal.reason);
    });
  });
}

/**
 * Sends a file and waits until the server has scanned and processed it. The file goes
 * into quarantine first, so "sent" is not yet "accepted": only the returned asset is.
 * Rejects with an ApiError whose detail can be shown as it is.
 */
export async function uploadFile(
  file: File,
  target: UploadTarget,
  options: { signal?: AbortSignal; onStage?: (stage: UploadStage) => void } = {},
): Promise<MediaAsset> {
  const { signal, onStage } = options;
  if (!TYPES.includes(file.type)) {
    throw new ApiError(0, {
      code: 'unsupported_media_type',
      detail: 'Choose a JPEG, PNG or WebP image, or a PDF.',
    });
  }
  onStage?.('sending');
  const ticket = await unwrap(
    api.POST('/v1/uploads', {
      body: {
        ...target,
        filename: file.name,
        content_type: file.type as UploadInput['content_type'],
        byte_size: file.size,
      },
      signal,
    }),
  );
  if (file.size > ticket.max_bytes) {
    throw new ApiError(0, {
      code: 'payload_too_large',
      detail: `This file is too large. The limit is ${Math.floor(ticket.max_bytes / 1_048_576)} MB.`,
    });
  }
  await unwrap(
    api.PUT('/v1/uploads/{asset_id}/content', {
      params: { path: { asset_id: ticket.asset_id } },
      // The file is sent as it is; the generated type describes it as text.
      body: file as unknown as string,
      bodySerializer: (body: unknown) => body as BodyInit,
      headers: { 'Content-Type': file.type },
      signal,
    }),
  );

  onStage?.('checking');
  for (let attempt = 0; attempt < POLL_LIMIT; attempt += 1) {
    const asset = await unwrap(
      api.GET('/v1/media/{asset_id}', {
        params: { path: { asset_id: ticket.asset_id } },
        signal,
      }),
    );
    if (asset.status === 'ready' || asset.status === 'published') return asset;
    if (asset.status === 'rejected' || asset.status === 'removed') {
      throw new ApiError(0, {
        code: 'upload_rejected',
        detail: asset.reject_reason ?? 'This file was not accepted. Choose another one.',
      });
    }
    await pause(POLL_MS, signal);
  }
  throw new ApiError(0, {
    code: 'upload_pending',
    detail: 'The file arrived but is still being checked. Come back to this page in a few minutes.',
  });
}

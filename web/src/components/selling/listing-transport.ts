'use client';

import { uploadFile } from '@/components/uploads/upload';
import { api, unwrap } from '@/lib/api/client';
import type { Schema } from '@/lib/api/types';
import type { DraftTransport } from './listing-draft';

/** The requests of one listing's form, through the browser's API client. */
export function listingTransport(id: string): DraftTransport {
  const params = { path: { id } };
  return {
    patch: (version, patch) =>
      unwrap(api.PATCH('/v1/seller/listings/{id}', { params, body: { version, ...patch } })),
    replace: async (name, version, items) => {
      switch (name) {
        case 'findings':
          return unwrap(
            api.PUT('/v1/seller/listings/{id}/findings', {
              params,
              body: { version, findings: items as Schema<'FindingInput'>[] },
            }),
          );
        case 'service_records':
          return unwrap(
            api.PUT('/v1/seller/listings/{id}/service-records', {
              params,
              body: { version, service_records: items as Schema<'ServiceRecordInput'>[] },
            }),
          );
        case 'disclosures':
          return unwrap(
            api.PUT('/v1/seller/listings/{id}/disclosures', {
              params,
              body: { version, disclosures: items as Schema<'DisclosureInput'>[] },
            }),
          );
      }
    },
    describe: (assetId, patch) =>
      unwrap(
        api.PATCH('/v1/media/{asset_id}', {
          params: { path: { asset_id: assetId } },
          body: patch,
        }),
      ),
    upload: (file, target, onStage) => uploadFile(file, target, { onStage }),
    withdraw: (assetId) =>
      unwrap(api.DELETE('/v1/media/{asset_id}', { params: { path: { asset_id: assetId } } })),
    listing: () => unwrap(api.GET('/v1/seller/listings/{id}', { params })),
    media: () => unwrap(api.GET('/v1/seller/listings/{id}/media', { params })),
  };
}

import 'server-only';

import { cache } from 'react';
import { serverApi, unwrap, unwrapOrNotFound } from '@/lib/api/server';
import type { Schema } from '@/lib/api/types';

/** One of the seller's listings, read once for a page and its metadata. */
export const getListing = cache(async (id: string): Promise<Schema<'SellerListing'>> => {
  const api = await serverApi();
  return unwrapOrNotFound(api.GET('/v1/seller/listings/{id}', { params: { path: { id } } }));
});

export const getListingMedia = cache(async (id: string): Promise<Schema<'SellerListingMedia'>> => {
  const api = await serverApi();
  return unwrapOrNotFound(api.GET('/v1/seller/listings/{id}/media', { params: { path: { id } } }));
});

export const getSellerProfile = cache(async (): Promise<Schema<'SellerProfile'>> => {
  const api = await serverApi();
  return unwrap(api.GET('/v1/seller/profile'));
});

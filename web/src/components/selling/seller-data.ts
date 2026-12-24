import 'server-only';

import { cache } from 'react';
import { isApiError, serverApi, unwrap, unwrapOrNotFound } from '@/lib/api/server';
import type { Schema } from '@/lib/api/types';

/** One of the seller's listings, read once for a page and its metadata. */
export const getListing = cache(async (id: string): Promise<Schema<'SellerListing'>> => {
  const api = await serverApi();
  return unwrapOrNotFound(api.GET('/v1/seller/listings/{id}', { params: { path: { id } } }));
});

/**
 * The listing, or null for a person of the seller's team: they answer questions and
 * viewing requests but cannot open the listing itself.
 */
export const getListingIfOwn = cache(
  async (id: string): Promise<Schema<'SellerListing'> | null> => {
    const api = await serverApi();
    try {
      return await unwrap(api.GET('/v1/seller/listings/{id}', { params: { path: { id } } }));
    } catch (error) {
      if (isApiError(error) && error.status === 404) return null;
      throw error;
    }
  },
);

export const getListingMedia = cache(async (id: string): Promise<Schema<'SellerListingMedia'>> => {
  const api = await serverApi();
  return unwrapOrNotFound(api.GET('/v1/seller/listings/{id}/media', { params: { path: { id } } }));
});

export const getSellerProfile = cache(async (): Promise<Schema<'SellerProfile'>> => {
  const api = await serverApi();
  return unwrap(api.GET('/v1/seller/profile'));
});

/**
 * The seller's sales, newest first. Read for the overview and for the timeline of a
 * listing; a seller with more than one page of them finds the rest in the list of sales.
 */
export const getRecentSales = cache(async (): Promise<Schema<'SettlementSummary'>[]> => {
  const api = await serverApi();
  const { items } = await unwrap(
    api.GET('/v1/seller/sales', { params: { query: { page: 1, page_size: 60 } } }),
  );
  return items;
});

import 'server-only';

import { notFound } from 'next/navigation';
import { cache } from 'react';
import { isApiError, serverApi, unwrap } from '@/lib/api/server';
import type { Schema } from '@/lib/api/types';

/**
 * Reads one staff record. A record that does not exist and one the API will not show to
 * this session (`403 forbidden`, such as a case of a type the person does not work) are
 * both "not found": the page says nothing about which it was.
 */
export async function readRecord<T>(call: Promise<{ data?: T; response: Response }>): Promise<T> {
  try {
    return await unwrap(call);
  } catch (error) {
    if (isApiError(error) && (error.status === 404 || error.code === 'forbidden')) notFound();
    throw error;
  }
}

/** Queue sizes and health, read once for the navigation and the overview page. */
export const readOverview = cache(async (): Promise<Schema<'AdminOverview'>> => {
  const api = await serverApi();
  return unwrap(api.GET('/v1/admin/overview'));
});

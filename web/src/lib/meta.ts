import 'server-only';

import { cache } from 'react';
import { cachedServerApi, isApiError, unwrap } from '@/lib/api/server';
import type { Schema } from '@/lib/api/types';
import { demoModeFlag } from '@/lib/env';

const META_REVALIDATE_SECONDS = 60;

/**
 * What the API says about this deployment: environment, features that are really
 * available, bidding rules. Null when the API cannot be reached.
 */
export const getMeta = cache(async (): Promise<Schema<'Meta'> | null> => {
  try {
    return await unwrap(cachedServerApi(META_REVALIDATE_SECONDS).GET('/v1/meta'));
  } catch (error) {
    if (isApiError(error)) return null;
    throw error;
  }
});

/**
 * True when visitors must be told that nothing here is a real sale: DEMO_MODE is set
 * for this process, or the API reports a demo database or demo facilities.
 */
export async function isDemoEnvironment(): Promise<boolean> {
  if (demoModeFlag()) return true;
  const meta = await getMeta();
  return meta !== null && (meta.environment.kind === 'demo' || meta.environment.demo_mode);
}

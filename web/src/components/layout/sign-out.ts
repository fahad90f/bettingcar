import { api, isApiError, resetCsrfToken } from '@/lib/api/client';

/**
 * Ends the session. Resolves once the API has revoked it, or reports that there was
 * none to revoke; rejects with ApiError otherwise, in which case the visitor is still
 * signed in and must be told.
 */
export async function signOut(): Promise<void> {
  try {
    await api.POST('/v1/auth/sign-out');
  } catch (error) {
    // 401 means the session had already ended: the outcome the visitor asked for.
    if (!isApiError(error) || error.status !== 401) throw error;
  }
  resetCsrfToken();
}

/*
 * The visitor's session, for server components.
 *
 *   const session = await getSession();          // never throws, never redirects
 *   const session = await requireUser();         // or redirects to /sign-in?next=...
 *   const session = await requireStaff();        // or 404 for everyone else
 *
 * These helpers decide what to render. They are not the access control: the API
 * authorises every request on its own.
 */
import 'server-only';

import { headers } from 'next/headers';
import { notFound, redirect } from 'next/navigation';
import { cache } from 'react';
import { z } from 'zod';
import { apiErrorFromFailure } from '@/lib/api/errors';
import { forwardedHeaders } from '@/lib/api/server';
import type { Schema } from '@/lib/api/types';
import { apiInternalUrl } from '@/lib/env';
import { routes, safeNextPath, signInPath } from '@/lib/routes';

/*
 * GET /v1/session as the contract (api/src/identity.yaml, schema Session) defines
 * it, minus the CSRF token: server components have no use for it, and leaving it out
 * keeps it from travelling to the browser inside props. The response is validated
 * because the shell must survive whatever sits in front of the API answering instead.
 */
const sessionSchema = z.object({
  authenticated: z.boolean(),
  user: z
    .object({
      id: z.string(),
      display_name: z.string(),
      email: z.string(),
    })
    .nullable(),
  /** Staff roles held by the account. Empty for buyers and sellers. */
  roles: z.array(z.string()),
  is_staff: z.boolean(),
  email_verified: z.boolean(),
  phone_verified: z.boolean(),
  mfa: z.object({ required: z.boolean(), enrolled: z.boolean(), verified: z.boolean() }),
  /** Null for an account that has not saved a bidder profile. */
  bidder_status: z.string().nullable(),
  /** Null for an account that has not saved a seller profile. */
  seller_status: z.string().nullable(),
  unread_notifications: z.number(),
});

type SessionData = z.infer<typeof sessionSchema>;

// Compile-time link to the contract: this stops compiling when the generated Session
// type no longer provides a field that the schema above reads.
type AssertTrue<T extends true> = T;
type _SessionFollowsContract = AssertTrue<Schema<'Session'> extends SessionData ? true : false>;

/** A staff role, as the contract names them. */
export type StaffRole = Schema<'StaffRole'>;

/** Holds every staff permission (docs/ARCHITECTURE.md, "Staff roles and permissions"). */
const ADMIN_ROLE: StaffRole = 'admin';

export type SessionUser = NonNullable<SessionData['user']>;

/** A signed-in session, in the API's own field names. */
export type SignedInSession = Omit<SessionData, 'authenticated' | 'user'> & {
  state: 'signed_in';
  user: SessionUser;
};

export type Session =
  | SignedInSession
  | { state: 'signed_out' }
  /** The API did not answer. Render as signed out and say that sign-in is unavailable. */
  | { state: 'unavailable' };

/** Request header in which the proxy records the path being rendered. */
export const CURRENT_PATH_HEADER = 'x-current-path';

async function loadSession(): Promise<Session> {
  // Read outside the try: while the site is being built, reading the request is how
  // Next.js learns that a page depends on its visitor and must not be rendered in
  // advance. Caught here, that signal would look like an API that does not answer.
  const requestHeaders = await forwardedHeaders();
  let response: Response;
  try {
    response = await fetch(`${apiInternalUrl()}/v1/session`, {
      headers: requestHeaders,
      cache: 'no-store',
    });
  } catch {
    return { state: 'unavailable' };
  }
  if (!response.ok) return { state: 'unavailable' };

  const parsed = sessionSchema.safeParse(await response.json().catch(() => null));
  if (!parsed.success) {
    console.error('GET /v1/session returned an unexpected body', parsed.error.issues);
    return { state: 'unavailable' };
  }
  const { authenticated, user, ...details } = parsed.data;
  if (!authenticated || !user) return { state: 'signed_out' };
  return { state: 'signed_in', user, ...details };
}

/** The current session, read once per request. Tolerates the API being down. */
export const getSession = cache(loadSession);

async function currentPath(): Promise<string> {
  return safeNextPath((await headers()).get(CURRENT_PATH_HEADER), '/');
}

/**
 * Returns the signed-in session or redirects to the sign-in page, which sends the
 * visitor back to `returnTo` (by default the page being rendered) afterwards.
 */
export async function requireUser(returnTo?: string): Promise<SignedInSession> {
  const session = await getSession();
  if (session.state === 'signed_in') return session;
  if (session.state === 'unavailable') {
    // Shown by the nearest error boundary; a sign-in page that cannot work helps nobody.
    throw apiErrorFromFailure(new Error('The session service did not respond'));
  }
  redirect(signInPath(returnTo ? safeNextPath(returnTo) : await currentPath()));
}

function holdsAnyRole(session: SignedInSession, roles: readonly StaffRole[]): boolean {
  const accepted = new Set<string>([ADMIN_ROLE, ...roles]);
  return session.roles.some((role) => accepted.has(role));
}

/**
 * Returns the session of a signed-in member of staff. Visitors are sent to sign in.
 * Signed-in accounts without a staff role (or without one of `roles`) get the
 * not-found page, so the staff area does not reveal itself. Staff who have not yet
 * passed a second factor, which every staff route requires, are sent to set one up.
 */
export async function requireStaff(
  roles?: readonly StaffRole[],
  returnTo?: string,
): Promise<SignedInSession> {
  const session = await requireUser(returnTo);
  const allowed = roles ? holdsAnyRole(session, roles) : session.is_staff;
  if (!allowed) notFound();
  if (session.mfa.required && !session.mfa.verified) redirect(routes.accountSecurity);
  return session;
}

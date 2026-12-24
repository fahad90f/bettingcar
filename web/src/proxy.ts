/*
 * Runs before every page request. It issues the per-request nonce for the Content
 * Security Policy, sets the security response headers, marks signed-in areas as
 * private and uncacheable, tells server components which path is being rendered, and
 * keeps the local tools under /dev out of every other environment.
 *
 * It does not authenticate anyone: pages call requireUser / requireStaff, and the
 * API authorises every request on its own.
 */
import { NextResponse, type NextRequest } from 'next/server';
import { appEnv, isLocalEnv, mediaOrigins } from '@/lib/env';
import { PRIVATE_PREFIXES, routes } from '@/lib/routes';
import { contentSecurityPolicy, hasPathPrefix, securityHeaders } from '@/lib/security/headers';

/*
 * No page can have this path (a folder that starts with an underscore is not a
 * route), so sending a request to it produces the not-found page with status 404.
 */
const NOT_FOUND_PATH = '/_not-found';

// Must match CURRENT_PATH_HEADER in lib/session.ts, which cannot be imported here
// because that module is server-component only.
const CURRENT_PATH_HEADER = 'x-current-path';

export function proxy(request: NextRequest) {
  const nonce = Buffer.from(crypto.getRandomValues(new Uint8Array(18))).toString('base64');
  const { pathname, search, protocol, host } = request.nextUrl;
  const isHttps = protocol === 'https:' || request.headers.get('x-forwarded-proto') === 'https';

  const csp = contentSecurityPolicy({
    nonce,
    isDevelopment: process.env.NODE_ENV === 'development',
    mediaOrigins: mediaOrigins(),
    host,
    upgradeInsecureRequests: isHttps,
  });

  // Next.js reads the nonce from the policy on the request and applies it to the
  // scripts it renders. The path lets requireUser() build the sign-in return link.
  const requestHeaders = new Headers(request.headers);
  requestHeaders.set('x-nonce', nonce);
  requestHeaders.set('Content-Security-Policy', csp);
  requestHeaders.set(CURRENT_PATH_HEADER, `${pathname}${search}`);

  // Local tools do not exist anywhere else, and the decision is made here, before
  // routing. A check in the /dev layout could not make it: a page is rendered
  // alongside its layouts, and what it renders is sent to the browser even when a
  // layout answers "not found".
  const isHiddenTool = hasPathPrefix(pathname, [routes.dev]) && !isLocalEnv();
  const forwarded = { request: { headers: requestHeaders } };
  const response = isHiddenTool
    ? NextResponse.rewrite(new URL(NOT_FOUND_PATH, request.url), forwarded)
    : NextResponse.next(forwarded);
  const headers = securityHeaders({
    contentSecurityPolicy: csp,
    isProduction: process.env.NODE_ENV === 'production',
    isPrivate: hasPathPrefix(pathname, PRIVATE_PREFIXES),
    discourageIndexing: appEnv() !== 'production',
  });
  for (const [name, value] of Object.entries(headers)) {
    response.headers.set(name, value);
  }
  return response;
}

export const config = {
  matcher: [
    // Every path except the API rewrite and build assets. A path is not exempt for
    // ending like a file: dynamic segments accept any text, so /lots/x.png is a page.
    '/((?!api/|_next/static|_next/image).*)',
  ],
};

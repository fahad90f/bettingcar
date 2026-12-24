/*
 * The Content Security Policy and the other security response headers. Pure
 * functions, used by src/proxy.ts and covered by unit tests.
 */

export interface ContentSecurityPolicyOptions {
  /** Per-request nonce; Next.js applies it to every script it emits. */
  nonce: string;
  /** `next dev`: allows what React and the dev server need, and nothing else changes. */
  isDevelopment: boolean;
  /** Origin that serves vehicle photographs when it is not this site. */
  mediaOrigin: string | null;
  /** Host of the current request, for the dev server's hot-reload socket. */
  host: string;
  /** Add upgrade-insecure-requests; only meaningful when the page is served over HTTPS. */
  upgradeInsecureRequests: boolean;
}

export function contentSecurityPolicy(options: ContentSecurityPolicyOptions): string {
  const { nonce, isDevelopment, mediaOrigin, host } = options;
  const nonceSource = `'nonce-${nonce}'`;

  const directives: Record<string, string[]> = {
    'default-src': ["'self'"],
    // Scripts run only with this request's nonce; 'strict-dynamic' extends that trust
    // to the chunks those scripts load. React needs eval in development only, to
    // rebuild server stack traces in the browser.
    'script-src': [
      "'self'",
      nonceSource,
      "'strict-dynamic'",
      ...(isDevelopment ? ["'unsafe-eval'"] : []),
    ],
    // Stylesheets come from this origin; a <style> element needs the nonce. The dev
    // server injects un-nonced <style> elements for hot reloading.
    'style-src': ["'self'", isDevelopment ? "'unsafe-inline'" : nonceSource],
    // style="" attributes are allowed: next/image, Radix positioning and the image
    // placeholder colour all render them on the server, and a nonce cannot cover an
    // attribute. An injected attribute cannot use selectors or load anything that
    // img-src and font-src do not already permit.
    'style-src-attr': ["'unsafe-inline'"],
    'img-src': ["'self'", 'data:', 'blob:', ...(mediaOrigin ? [mediaOrigin] : [])],
    'font-src': ["'self'"],
    'connect-src': ["'self'", ...(isDevelopment ? [`ws://${host}`, `wss://${host}`] : [])],
    'object-src': ["'none'"],
    'base-uri': ["'none'"],
    'form-action': ["'self'"],
    'frame-ancestors': ["'none'"],
  };

  const policy = Object.entries(directives).map(
    ([name, sources]) => `${name} ${sources.join(' ')}`,
  );
  if (options.upgradeInsecureRequests) policy.push('upgrade-insecure-requests');
  return policy.join('; ');
}

/**
 * Browser features the application does not use are switched off for this origin and
 * for anything it embeds. Passkeys (WebAuthn) and full-screen galleries stay available
 * to the site itself.
 */
export const PERMISSIONS_POLICY = [
  'accelerometer=()',
  'autoplay=()',
  'camera=()',
  'display-capture=()',
  'encrypted-media=()',
  'fullscreen=(self)',
  'geolocation=()',
  'gyroscope=()',
  'hid=()',
  'idle-detection=()',
  'magnetometer=()',
  'microphone=()',
  'midi=()',
  'payment=()',
  'picture-in-picture=()',
  'publickey-credentials-create=(self)',
  'publickey-credentials-get=(self)',
  'screen-wake-lock=()',
  'serial=()',
  'usb=()',
  'xr-spatial-tracking=()',
].join(', ');

export interface SecurityHeaderOptions {
  contentSecurityPolicy: string;
  /** Production build: adds HSTS. Browsers ignore it over plain HTTP. */
  isProduction: boolean;
  /** The path is in a signed-in area: never cache, never index. */
  isPrivate: boolean;
  /** Not the production environment: keep every page out of search engines. */
  discourageIndexing: boolean;
}

export function securityHeaders(options: SecurityHeaderOptions): Record<string, string> {
  const headers: Record<string, string> = {
    'Content-Security-Policy': options.contentSecurityPolicy,
    'Referrer-Policy': 'strict-origin-when-cross-origin',
    'X-Content-Type-Options': 'nosniff',
    'X-Frame-Options': 'DENY',
    'Cross-Origin-Opener-Policy': 'same-origin',
    'Permissions-Policy': PERMISSIONS_POLICY,
  };
  if (options.isProduction) {
    headers['Strict-Transport-Security'] = 'max-age=63072000; includeSubDomains';
  }
  if (options.isPrivate) {
    headers['Cache-Control'] = 'private, no-store';
  }
  if (options.isPrivate || options.discourageIndexing) {
    headers['X-Robots-Tag'] = 'noindex';
  }
  return headers;
}

/** True when `pathname` is one of `prefixes` or lies beneath one. */
export function hasPathPrefix(pathname: string, prefixes: readonly string[]): boolean {
  return prefixes.some((prefix) => pathname === prefix || pathname.startsWith(`${prefix}/`));
}

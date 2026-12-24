/*
 * Server-side environment. Functions rather than constants: values are read on each
 * call, so one build can run in any environment. None of these are secrets, but
 * none of them reach the browser either.
 */

export type AppEnv = 'local' | 'test' | 'staging' | 'production';

const APP_ENVS: readonly AppEnv[] = ['local', 'test', 'staging', 'production'];

/**
 * The deployment environment, shared with the API's APP_ENV. When unset, only
 * `next dev` counts as local; a production build never does by accident.
 */
export function appEnv(): AppEnv {
  const value = process.env.APP_ENV?.trim().toLowerCase();
  const known = APP_ENVS.find((env) => env === value);
  if (known) return known;
  return process.env.NODE_ENV === 'development' ? 'local' : 'production';
}

/** Local-only facilities (/dev pages) are available. */
export function isLocalEnv(): boolean {
  return appEnv() === 'local';
}

/** DEMO_MODE as set for this process. The API can also report a demo database. */
export function demoModeFlag(): boolean {
  const value = process.env.DEMO_MODE?.trim().toLowerCase();
  return value === 'true' || value === '1';
}

/** Base URL of the Go API as seen from this server, without a trailing slash. */
export function apiInternalUrl(): string {
  return (process.env.API_INTERNAL_URL?.trim() || 'http://127.0.0.1:8080').replace(/\/+$/, '');
}

/** Public origin of the site, for canonical URLs and Open Graph metadata. */
export function siteUrl(): URL {
  const value = process.env.NEXT_PUBLIC_SITE_URL?.trim();
  try {
    return new URL(value || 'http://localhost:3000');
  } catch {
    return new URL('http://localhost:3000');
  }
}

function httpOrigin(value: string | undefined): string | null {
  try {
    const url = new URL(value?.trim() ?? '');
    return url.protocol === 'https:' || url.protocol === 'http:' ? url.origin : null;
  } catch {
    return null;
  }
}

/**
 * Origins that serve vehicle photographs when it is not this site: the public one
 * (the same MEDIA_PUBLIC_BASE_URL the API uses), and the one that answers the API's
 * short-lived links to unpublished photographs, which sellers and staff look at
 * before publication.
 */
export function mediaOrigins(): string[] {
  const origins = [
    httpOrigin(process.env.MEDIA_PUBLIC_BASE_URL),
    httpOrigin(process.env.MEDIA_PRIVATE_ORIGIN),
  ];
  return [...new Set(origins.filter((origin) => origin !== null))];
}

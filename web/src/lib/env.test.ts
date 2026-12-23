import { describe, expect, it, vi } from 'vitest';
import { apiInternalUrl, appEnv, demoModeFlag, isLocalEnv, mediaOrigin, siteUrl } from './env';

describe('appEnv', () => {
  it('uses APP_ENV when it names a known environment', () => {
    vi.stubEnv('APP_ENV', 'staging');
    expect(appEnv()).toBe('staging');
    vi.stubEnv('APP_ENV', ' LOCAL ');
    expect(appEnv()).toBe('local');
    expect(isLocalEnv()).toBe(true);
  });

  it('is local only under the development server when APP_ENV is missing or unknown', () => {
    vi.stubEnv('APP_ENV', '');
    vi.stubEnv('NODE_ENV', 'development');
    expect(appEnv()).toBe('local');

    vi.stubEnv('NODE_ENV', 'production');
    expect(appEnv()).toBe('production');
    expect(isLocalEnv()).toBe(false);

    vi.stubEnv('APP_ENV', 'sandbox');
    expect(appEnv()).toBe('production');
  });
});

describe('demoModeFlag', () => {
  it('is on only for an explicit true', () => {
    vi.stubEnv('DEMO_MODE', 'true');
    expect(demoModeFlag()).toBe(true);
    vi.stubEnv('DEMO_MODE', '1');
    expect(demoModeFlag()).toBe(true);
    vi.stubEnv('DEMO_MODE', 'false');
    expect(demoModeFlag()).toBe(false);
    vi.stubEnv('DEMO_MODE', '');
    expect(demoModeFlag()).toBe(false);
  });
});

describe('apiInternalUrl', () => {
  it('defaults to the local API and drops a trailing slash', () => {
    vi.stubEnv('API_INTERNAL_URL', '');
    expect(apiInternalUrl()).toBe('http://127.0.0.1:8080');
    vi.stubEnv('API_INTERNAL_URL', 'http://api:8080/');
    expect(apiInternalUrl()).toBe('http://api:8080');
  });
});

describe('siteUrl', () => {
  it('reads NEXT_PUBLIC_SITE_URL and survives a bad value', () => {
    vi.stubEnv('NEXT_PUBLIC_SITE_URL', 'https://www.example.test');
    expect(siteUrl().origin).toBe('https://www.example.test');
    vi.stubEnv('NEXT_PUBLIC_SITE_URL', 'not a url');
    expect(siteUrl().origin).toBe('http://localhost:3000');
  });
});

describe('mediaOrigin', () => {
  it('is the origin of MEDIA_PUBLIC_BASE_URL', () => {
    vi.stubEnv('MEDIA_PUBLIC_BASE_URL', 'https://media.example.test/public/');
    expect(mediaOrigin()).toBe('https://media.example.test');
  });

  it('is null when media is served by this site or the value is unusable', () => {
    vi.stubEnv('MEDIA_PUBLIC_BASE_URL', '');
    expect(mediaOrigin()).toBeNull();
    vi.stubEnv('MEDIA_PUBLIC_BASE_URL', '/media');
    expect(mediaOrigin()).toBeNull();
    vi.stubEnv('MEDIA_PUBLIC_BASE_URL', "javascript:alert(1)//'; script-src *");
    expect(mediaOrigin()).toBeNull();
  });
});

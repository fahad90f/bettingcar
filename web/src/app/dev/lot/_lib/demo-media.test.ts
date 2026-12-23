// @vitest-environment node
import { describe, expect, it, vi } from 'vitest';
import { GET } from '../media/[...file]/route';

/*
 * The route that hands the demo plates to the lot preview. Image paths do not pass
 * through the proxy, so the route itself has to refuse everything outside the local
 * environment and everything the manifest does not list.
 */

const COVER = 'lot-024/01-cover.jpg';

function get(file: string, query = '') {
  return GET(new Request(`http://localhost:3102/dev/lot/media/${file}${query}`), {
    params: Promise.resolve({ file: file.split('/') }),
  });
}

describe('the demo media route', () => {
  it('streams a plate from seed/demo/media in the local environment', async () => {
    vi.stubEnv('APP_ENV', 'local');
    const response = await get(COVER);

    expect(response.status).toBe(200);
    expect(response.headers.get('content-type')).toBe('image/jpeg');
    expect(response.headers.get('x-content-type-options')).toBe('nosniff');
    const bytes = new Uint8Array(await response.arrayBuffer());
    expect(bytes.byteLength).toBe(Number(response.headers.get('content-length')));
    // A JPEG starts with the bytes FF D8.
    expect([bytes[0], bytes[1]]).toEqual([0xff, 0xd8]);
  });

  it('serves a narrower rendition of the same plate', async () => {
    vi.stubEnv('APP_ENV', 'local');
    const [full, narrow] = await Promise.all([get(COVER), get(COVER, '?w=480')]);

    expect(narrow.status).toBe(200);
    expect(narrow.headers.get('content-type')).toBe('image/jpeg');
    const size = async (response: Response) => (await response.arrayBuffer()).byteLength;
    expect(await size(narrow)).toBeLessThan(await size(full));
  });

  it.each(['staging', 'production', 'test'])(
    'does not exist in the %s environment',
    async (env) => {
      vi.stubEnv('APP_ENV', env);
      expect((await get(COVER)).status).toBe(404);
    },
  );

  it('does not exist in a production build that sets no environment', async () => {
    vi.stubEnv('APP_ENV', '');
    vi.stubEnv('NODE_ENV', 'production');
    expect((await get(COVER)).status).toBe(404);
  });

  it.each([
    ['a file the manifest does not list', 'manifest.json'],
    ['the inventory, by climbing out of the directory', '../inventory.json'],
    ['an encoded climb', '..%2f..%2finventory.json'],
    ['an absolute path', '/etc/hostname'],
    ['a plate that does not exist', 'lot-024/99-missing.jpg'],
    ['a directory', 'lot-024'],
  ])('refuses %s', async (_, file) => {
    vi.stubEnv('APP_ENV', 'local');
    expect((await get(file)).status).toBe(404);
  });

  it.each(['?w=481', '?w=0', '?w=-480', '?w=abc', '?w=', '?w=100000'])(
    'refuses the width in %s',
    async (query) => {
      vi.stubEnv('APP_ENV', 'local');
      expect((await get(COVER, query)).status).toBe(404);
    },
  );
});

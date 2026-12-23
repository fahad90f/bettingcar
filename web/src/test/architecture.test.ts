import { existsSync } from 'node:fs';
import { join } from 'node:path';
import { describe, expect, it } from 'vitest';

const app = join(import.meta.dirname, '..', 'app');

describe('application structure', () => {
  // A loading.tsx wraps everything beneath it in a boundary whose placeholder is sent
  // first, with status 200. After that notFound() cannot answer 404 and redirect()
  // cannot answer 307. At the root that would cover every page of the site.
  // See CONVENTIONS.md, "Status codes and loading".
  it('has no loading boundary at the root, so that pages decide their own HTTP status', () => {
    for (const name of ['loading.tsx', 'loading.ts', 'loading.jsx', 'loading.js']) {
      expect(existsSync(join(app, name)), `src/app/${name} must not exist`).toBe(false);
    }
  });
});

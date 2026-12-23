import '@testing-library/jest-dom/vitest';
import { cleanup } from '@testing-library/react';
import { afterEach } from 'vitest';

afterEach(() => {
  cleanup();
});

/*
 * jsdom has no fetch API of its own, so tests get Node's, which rejects the relative
 * URLs that browsers resolve against the page. This restores the browser behaviour.
 * Test files that opt into the plain Node environment keep Node's Request.
 */
if (typeof window !== 'undefined') {
  const NodeRequest = globalThis.Request;

  class BrowserRequest extends NodeRequest {
    constructor(input: RequestInfo | URL, init?: RequestInit) {
      super(typeof input === 'string' ? new URL(input, window.location.href) : input, init);
    }
  }

  globalThis.Request = BrowserRequest;
}

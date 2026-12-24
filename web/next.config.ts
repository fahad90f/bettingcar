import path from 'node:path';
import type { NextConfig } from 'next';

const apiInternalUrl = (process.env.API_INTERNAL_URL ?? 'http://127.0.0.1:8080').replace(
  /\/+$/,
  '',
);

// config/market.json lives one level above this package and is imported directly, so
// the bundler and the output tracer both need the repository root.
const repositoryRoot = path.join(import.meta.dirname, '..');

const nextConfig: NextConfig = {
  // A self-contained server for the container image (deploy/web.Dockerfile).
  ...(process.env.BUILD_STANDALONE === 'true' ? { output: 'standalone' as const } : {}),
  reactStrictMode: true,
  poweredByHeader: false,
  // Server-Sent Events pass through the /api rewrite. They are marked no-transform, which
  // keeps the compression from holding them back (e2e/marketplace.spec.ts depends on it).
  compress: true,
  // Titles and descriptions are sent with the page's first bytes, to everyone. Streamed
  // after it, they are taken out and put back when a page refreshes in place, which left a
  // page without a title for up to 0.7 s on a slow phone.
  htmlLimitedBots: /.*/,
  turbopack: { root: repositoryRoot },
  outputFileTracingRoot: repositoryRoot,
  async headers() {
    // The build assets are the only answers src/proxy.ts does not see. Browsers ignore
    // Strict-Transport-Security on a plain HTTP answer, so local use is not affected.
    return [
      {
        source: '/_next/:path*',
        headers: [
          { key: 'X-Content-Type-Options', value: 'nosniff' },
          { key: 'Strict-Transport-Security', value: 'max-age=63072000; includeSubDomains' },
        ],
      },
      {
        source: '/_next/static/:path*',
        headers: [
          {
            key: 'Content-Security-Policy',
            value: "default-src 'none'; base-uri 'none'; frame-ancestors 'none'",
          },
        ],
      },
    ];
  },
  async rewrites() {
    // Keeps the browser same-origin with the API. Resolved when the app is built.
    return [{ source: '/api/:path*', destination: `${apiInternalUrl}/:path*` }];
  },
};

export default nextConfig;

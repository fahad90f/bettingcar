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
  reactStrictMode: true,
  poweredByHeader: false,
  // Server-Sent Events pass through the /api rewrite and must not be buffered by gzip.
  // The edge proxy compresses responses in production.
  compress: false,
  turbopack: { root: repositoryRoot },
  outputFileTracingRoot: repositoryRoot,
  async headers() {
    // The build assets are the only answers src/proxy.ts does not see.
    return [
      {
        source: '/_next/:path*',
        headers: [{ key: 'X-Content-Type-Options', value: 'nosniff' }],
      },
    ];
  },
  async rewrites() {
    // Keeps the browser same-origin with the API. Resolved when the app is built.
    return [{ source: '/api/:path*', destination: `${apiInternalUrl}/:path*` }];
  },
};

export default nextConfig;

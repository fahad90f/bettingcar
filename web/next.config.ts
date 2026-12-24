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
  // Server-Sent Events pass through the /api rewrite and must not be buffered by gzip.
  // The edge proxy compresses responses in production.
  compress: false,
  turbopack: { root: repositoryRoot },
  outputFileTracingRoot: repositoryRoot,
  async rewrites() {
    // Keeps the browser same-origin with the API. Resolved when the app is built.
    return [{ source: '/api/:path*', destination: `${apiInternalUrl}/:path*` }];
  },
};

export default nextConfig;

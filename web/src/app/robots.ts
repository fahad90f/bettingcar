import type { MetadataRoute } from 'next';
import { appEnv, siteUrl } from '@/lib/env';
import { PRIVATE_PREFIXES, routes } from '@/lib/routes';

export const dynamic = 'force-dynamic';

/** Only production is indexed; private areas and the API never are. */
export default function robots(): MetadataRoute.Robots {
  if (appEnv() !== 'production') return { rules: { userAgent: '*', disallow: '/' } };
  return {
    rules: {
      userAgent: '*',
      allow: ['/', '/api/v1/files/public/'],
      disallow: ['/api/', ...PRIVATE_PREFIXES, routes.signIn, routes.signUp, routes.recover],
    },
    sitemap: new URL('/sitemap.xml', siteUrl()).toString(),
  };
}

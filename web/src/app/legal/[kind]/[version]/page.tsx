import type { Metadata } from 'next';
import { notFound } from 'next/navigation';
import { LegalDocumentView } from '@/components/legal/legal-document';
import { legalDocuments } from '@/config/market';
import { cachedServerApi, unwrap, unwrapOrNotFound } from '@/lib/api/server';
import { pageMetadata } from '@/lib/metadata';
import { legalKindFromSlug, legalPath } from '@/lib/routes';

interface LegalVersionPageProps {
  params: Promise<{ kind: string; version: string }>;
}

export async function generateMetadata({ params }: LegalVersionPageProps): Promise<Metadata> {
  const { kind: slug, version } = await params;
  const kind = legalKindFromSlug(slug) ?? notFound();
  const document = legalDocuments.find((item) => item.kind === kind) ?? notFound();
  // Search engines are pointed at the current version; older ones stay readable.
  return pageMetadata({
    title: `${document.title}, version ${decodeURIComponent(version)}`,
    path: legalPath(kind),
  });
}

/** A version somebody accepted stays readable at its own address for good. */
export default async function LegalVersionPage({ params }: LegalVersionPageProps) {
  const { kind: slug, version } = await params;
  const kind = legalKindFromSlug(slug) ?? notFound();
  const api = cachedServerApi(60);
  const [document, versions] = await Promise.all([
    unwrapOrNotFound(
      api.GET('/v1/terms/{kind}/versions/{version}', {
        params: { path: { kind, version: decodeURIComponent(version) } },
      }),
    ),
    unwrap(api.GET('/v1/terms/{kind}/versions', { params: { path: { kind } } })),
  ]);
  return <LegalDocumentView document={document} versions={versions.items} />;
}

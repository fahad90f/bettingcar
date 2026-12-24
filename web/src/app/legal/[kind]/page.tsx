import type { Metadata } from 'next';
import { notFound } from 'next/navigation';
import { LegalDocumentView } from '@/components/legal/legal-document';
import { legalDocuments } from '@/config/market';
import { cachedServerApi, unwrap, unwrapOrNotFound } from '@/lib/api/server';
import { pageMetadata } from '@/lib/metadata';
import { legalKindFromSlug, legalPath } from '@/lib/routes';

interface LegalPageProps {
  params: Promise<{ kind: string }>;
}

export async function generateMetadata({ params }: LegalPageProps): Promise<Metadata> {
  const kind = legalKindFromSlug((await params).kind) ?? notFound();
  const document = legalDocuments.find((item) => item.kind === kind) ?? notFound();
  return pageMetadata({ title: document.title, path: legalPath(kind) });
}

export default async function LegalPage({ params }: LegalPageProps) {
  const kind = legalKindFromSlug((await params).kind) ?? notFound();
  const api = cachedServerApi(60);
  const path = { params: { path: { kind } } };
  const [document, versions] = await Promise.all([
    unwrapOrNotFound(api.GET('/v1/terms/{kind}', path)),
    unwrap(api.GET('/v1/terms/{kind}/versions', path)),
  ]);
  return <LegalDocumentView document={document} versions={versions.items} />;
}

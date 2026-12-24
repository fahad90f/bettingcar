/* eslint-disable react/no-array-index-key -- the parts of a published text never reorder */
import { PageHeader } from '@/components/layout/page-header';
import { Container } from '@/components/ui/container';
import { DateTime } from '@/components/ui/date-time';
import { TextLink } from '@/components/ui/link';
import { Notice } from '@/components/ui/notice';
import { Prose } from '@/components/ui/prose';
import { Text } from '@/components/ui/typography';
import type { Schema } from '@/lib/api/types';
import { parseLegalMarkdown, type Block, type Inline } from '@/lib/markdown/legal-markdown';
import { legalPath } from '@/lib/routes';

function Words({ content }: { content: readonly Inline[] }) {
  return content.map((part, index) =>
    part.bold ? <strong key={index}>{part.text}</strong> : <span key={index}>{part.text}</span>,
  );
}

function BlockView({ block }: { block: Block }) {
  switch (block.kind) {
    // The banner and the title are shown by the page itself.
    case 'banner':
    case 'title':
      return null;
    case 'heading':
      return <h2 id={block.id}>{block.text}</h2>;
    case 'paragraph':
      return (
        <p>
          <Words content={block.content} />
        </p>
      );
    case 'counsel':
      return (
        <p className="border-l-2 border-amber-border pl-4 text-small text-graphite">
          <strong>Open question for counsel.</strong> {block.text}
        </p>
      );
    case 'list':
      return (
        <ul>
          {block.items.map((item, index) => (
            <li key={index}>
              <Words content={item} />
            </li>
          ))}
        </ul>
      );
  }
}

export interface LegalDocumentViewProps {
  document: Schema<'TermsDocument'>;
  versions: readonly Schema<'TermsDocumentSummary'>[];
}

/** One version of a legal document, with its status, its contents and its other versions. */
export function LegalDocumentView({ document, versions }: LegalDocumentViewProps) {
  const blocks = parseLegalMarkdown(document.body_markdown);
  const headings = blocks.filter((block) => block.kind === 'heading');
  const others = versions.filter((version) => version.version !== document.version);
  return (
    <>
      <PageHeader
        title={document.title}
        lead={
          <>
            Version {document.version}, published{' '}
            <DateTime value={document.published_at} format="date" />
          </>
        }
      />
      <Container className="grid gap-x-gutter gap-y-10 pb-section lg:grid-cols-12">
        <div className="min-w-0 lg:col-span-8">
          {document.needs_legal_review && (
            <Notice tone="attention" title="Draft for legal review" className="mb-8">
              This text has not been approved by counsel and must not be relied on.
            </Notice>
          )}
          {document.status !== 'published' && (
            <Notice tone="attention" title="This is not the current version" className="mb-8">
              <TextLink href={legalPath(document.kind)}>Read the current version</TextLink>
            </Notice>
          )}
          <Prose>
            {blocks.map((block, index) => (
              <BlockView key={index} block={block} />
            ))}
          </Prose>
        </div>
        <aside className="lg:col-span-3 lg:col-start-10">
          <nav aria-label="Contents">
            <Text size="small" className="font-semibold">
              Contents
            </Text>
            <ol className="mt-3 border-t border-mineral">
              {headings.map((heading) => (
                <li key={heading.id} className="border-b border-mineral">
                  <TextLink
                    href={`#${heading.id}`}
                    variant="quiet"
                    className="block py-2.5 text-small"
                  >
                    {heading.text}
                  </TextLink>
                </li>
              ))}
            </ol>
          </nav>
          {others.length > 0 && (
            <nav aria-label="Other versions" className="mt-8">
              <Text size="small" className="font-semibold">
                Other versions
              </Text>
              <ul className="mt-3 flex flex-col gap-2 text-small">
                {others.map((version) => (
                  <li key={version.version}>
                    <TextLink href={legalPath(document.kind, version.version)}>
                      Version {version.version}
                    </TextLink>
                  </li>
                ))}
              </ul>
            </nav>
          )}
          <p className="text-caption mt-8 break-all text-graphite">
            Text fingerprint (SHA-256): {document.content_sha256}
          </p>
        </aside>
      </Container>
    </>
  );
}

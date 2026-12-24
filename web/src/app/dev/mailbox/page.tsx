import { notFound } from 'next/navigation';
import { PageHeader } from '@/components/layout/page-header';
import { Badge } from '@/components/ui/badge';
import { Container } from '@/components/ui/container';
import { DateTime } from '@/components/ui/date-time';
import { EmptyState } from '@/components/ui/empty-state';
import { TextLink } from '@/components/ui/link';
import { Pagination } from '@/components/ui/pagination';
import { Text } from '@/components/ui/typography';
import { parsePage, type SearchParams } from '@/components/catalogue/catalogue-query.logic';
import { serverApi, unwrapOrNotFound } from '@/lib/api/server';
import { isLocalEnv } from '@/lib/env';
import { routes } from '@/lib/routes';

export const metadata = { title: 'Mailbox' };

/** A link in a message, reduced to a path so that it works on whatever host this is. */
function localPath(link: string): string | null {
  try {
    const url = new URL(link);
    return `${url.pathname}${url.search}`;
  } catch {
    return null;
  }
}

export default async function MailboxPage({
  searchParams,
}: {
  searchParams: Promise<SearchParams>;
}) {
  if (!isLocalEnv()) notFound();
  const params = await searchParams;
  const to = typeof params.to === 'string' ? params.to : undefined;
  const api = await serverApi();
  const mailbox = await unwrapOrNotFound(
    api.GET('/v1/dev/mailbox', {
      params: { query: { to, page: parsePage(params), page_size: 20 } },
    }),
  );
  return (
    <>
      <PageHeader
        breadcrumbs={[{ label: 'Developer tools', href: routes.dev }, { label: 'Mailbox' }]}
        title="Mailbox"
        lead="Email and text messages captured on this computer. Nothing here was sent to anyone."
        size="content"
      />
      <Container size="content" className="pb-section">
        {to && (
          <p className="mb-6 text-graphite">
            Messages to {to}. <TextLink href={routes.devMailbox}>Show all</TextLink>
          </p>
        )}
        {mailbox.items.length === 0 ? (
          <EmptyState title="No messages yet">
            Create an account or ask for a code, and the message appears here.
          </EmptyState>
        ) : (
          <ul className="border-t border-mineral">
            {mailbox.items.map((message) => (
              <li key={message.id} className="border-b border-mineral py-5">
                <div className="flex flex-wrap items-baseline justify-between gap-x-6 gap-y-1">
                  <p className="font-semibold">{message.subject ?? 'Text message'}</p>
                  <Text as="span" size="small" tone="muted">
                    <DateTime value={message.created_at} seconds />
                  </Text>
                </div>
                <p className="mt-1 flex flex-wrap items-center gap-3 text-small text-graphite">
                  <Badge>{message.channel === 'sms' ? 'SMS' : 'Email'}</Badge>
                  <TextLink href={`${routes.devMailbox}?to=${encodeURIComponent(message.to)}`}>
                    {message.to}
                  </TextLink>
                </p>
                <p className="mt-3">{message.preview}</p>
                {message.codes.length > 0 && (
                  <p className="mt-3">
                    Code: <strong className="tabular">{message.codes.join(', ')}</strong>
                  </p>
                )}
                {message.links.length > 0 && (
                  <ul className="mt-3 flex flex-col gap-1">
                    {message.links.map((link) => {
                      const path = localPath(link);
                      return (
                        path && (
                          <li key={link} className="break-all">
                            <TextLink href={path}>{path}</TextLink>
                          </li>
                        )
                      );
                    })}
                  </ul>
                )}
              </li>
            ))}
          </ul>
        )}
        <Pagination
          page={mailbox.page.page}
          totalPages={mailbox.page.total_pages}
          pathname={routes.devMailbox}
          searchParams={params}
          label="Messages"
          className="mt-8"
        />
      </Container>
    </>
  );
}

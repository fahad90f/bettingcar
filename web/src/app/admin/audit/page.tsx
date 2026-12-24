import { adminAccess } from '@/components/admin/access';
import { AuditEntries } from '@/components/admin/audit-entries';
import { AuditFilters } from '@/components/admin/audit-filters';
import { olderEntriesPath, readAuditQuery } from '@/components/admin/audit.logic';
import { param, type SearchParams } from '@/components/admin/list-query.logic';
import { AreaHeading } from '@/components/layout/area-heading';
import { EmptyState } from '@/components/ui/empty-state';
import { LinkButton, TextLink } from '@/components/ui/link';
import { serverApi, unwrap } from '@/lib/api/server';
import { pageMetadata } from '@/lib/metadata';
import { routes, withQuery } from '@/lib/routes';
import { requireStaff } from '@/lib/session';

export const metadata = pageMetadata({
  title: 'Audit log',
  path: routes.adminAudit,
  noindex: true,
});

const PAGE = 50;

export default async function AuditPage({ searchParams }: { searchParams: Promise<SearchParams> }) {
  const session = await requireStaff(...adminAccess.audit);
  const query = await searchParams;
  const { filters, before, problems } = readAuditQuery(query);
  const api = await serverApi();
  const { items, next_before: older } = await unwrap(
    api.GET('/v1/admin/audit-log', {
      params: { query: { ...filters, before, limit: PAGE } },
    }),
  );
  const actor = filters.actor
    ? (items.find((entry) => entry.actor?.id === filters.actor)?.actor?.display_name ??
      'one account')
    : null;

  return (
    <>
      <AreaHeading
        title="Audit log"
        lead="Who did what, and why, newest first. Nobody can change or remove an entry, administrators included, and reading the log is recorded in it too."
      />
      <AuditFilters
        key={JSON.stringify([filters, problems])}
        filters={filters}
        typed={{ action: param(query, 'action'), target_id: param(query, 'target_id') }}
        problems={problems}
      />
      {actor && (
        <p className="mb-4 text-small">
          Only what {actor} did.{' '}
          <TextLink href={withQuery(routes.adminAudit, { ...filters, actor: undefined })}>
            Show everybody
          </TextLink>
        </p>
      )}
      {items.length === 0 ? (
        <EmptyState title="No entry matches">
          {before ? 'There is nothing older.' : 'Change the filters to see more of the log.'}
        </EmptyState>
      ) : (
        <AuditEntries
          entries={items}
          reader={session}
          caption="Entries of the audit log"
          actorPath={(id) => withQuery(routes.adminAudit, { ...filters, actor: id })}
        />
      )}
      {(before || older !== null) && (
        <nav aria-label="Pages of the audit log" className="mt-6 flex flex-wrap gap-3">
          {before && (
            <LinkButton href={withQuery(routes.adminAudit, filters)} variant="secondary">
              Newest entries
            </LinkButton>
          )}
          {older !== null && (
            <LinkButton href={olderEntriesPath(filters, older)} variant="secondary">
              Older entries
            </LinkButton>
          )}
        </nav>
      )}
    </>
  );
}

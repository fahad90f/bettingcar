import {
  MarkAllRead,
  NotificationItems,
  NotificationPreferences,
} from '@/components/account/notification-center';
import { parsePage, type SearchParams } from '@/components/catalogue/catalogue-query.logic';
import { AreaHeading } from '@/components/layout/area-heading';
import { EmptyState } from '@/components/ui/empty-state';
import { Pagination } from '@/components/ui/pagination';
import { Heading } from '@/components/ui/typography';
import { serverApi, unwrap } from '@/lib/api/server';
import { formatCount } from '@/lib/format';
import { pageMetadata } from '@/lib/metadata';
import { routes } from '@/lib/routes';
import { requireUser } from '@/lib/session';

export const metadata = pageMetadata({
  title: 'Notifications',
  path: routes.accountNotifications,
  noindex: true,
});

export default async function NotificationsPage({
  searchParams,
}: {
  searchParams: Promise<SearchParams>;
}) {
  await requireUser();
  const params = await searchParams;
  const api = await serverApi();
  const [list, preferences] = await Promise.all([
    unwrap(
      api.GET('/v1/me/notifications', {
        params: { query: { page: parsePage(params), page_size: 20 } },
      }),
    ),
    unwrap(api.GET('/v1/me/notification-preferences')),
  ]);
  return (
    <>
      <AreaHeading
        title="Notifications"
        lead={
          list.unread_count > 0 ? `${formatCount(list.unread_count, 'unread message')}.` : undefined
        }
        actions={list.unread_count > 0 ? <MarkAllRead /> : undefined}
      />
      {list.items.length === 0 ? (
        <EmptyState title="Nothing yet">
          We write here when something needs you: a bid that was beaten, a decision, a payment.
        </EmptyState>
      ) : (
        <NotificationItems items={list.items} />
      )}
      <Pagination
        page={list.page.page}
        totalPages={list.page.total_pages}
        pathname={routes.accountNotifications}
        searchParams={params}
        label="Notifications"
        className="mt-10"
      />
      <section id="preferences" className="mt-14 scroll-mt-24 border-t border-ink pt-6">
        <Heading level={2} size="title-2" className="mb-2">
          What we tell you, and where
        </Heading>
        <NotificationPreferences preferences={preferences.preferences} />
      </section>
    </>
  );
}

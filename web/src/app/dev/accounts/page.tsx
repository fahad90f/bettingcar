import { notFound } from 'next/navigation';
import { DemoSignIn } from '@/components/help/demo-sign-in';
import { PageHeader } from '@/components/layout/page-header';
import { Container } from '@/components/ui/container';
import { EmptyState } from '@/components/ui/empty-state';
import { Heading } from '@/components/ui/typography';
import { serverApi, unwrapOrNotFound } from '@/lib/api/server';
import { isLocalEnv } from '@/lib/env';
import { routes, safeNextPath } from '@/lib/routes';

export const metadata = { title: 'Demo accounts' };

export default async function DemoAccountsPage({
  searchParams,
}: {
  searchParams: Promise<{ next?: string }>;
}) {
  if (!isLocalEnv()) notFound();
  const next = safeNextPath((await searchParams).next, '') || undefined;
  const api = await serverApi();
  const accounts = await unwrapOrNotFound(api.GET('/v1/dev/demo-accounts'));
  const groups = [
    { title: 'Buyers', items: accounts.buyers },
    { title: 'Sellers', items: accounts.sellers },
    { title: 'Staff', items: accounts.staff },
  ];
  return (
    <>
      <PageHeader
        breadcrumbs={[{ label: 'Developer tools', href: routes.dev }, { label: 'Demo accounts' }]}
        title="Demo accounts"
        lead="Invented people for trying the product on this computer. To act as two buyers at once, open a private window for the second."
        size="content"
      />
      <Container size="content" className="flex flex-col gap-12 pb-section">
        {groups.every((group) => group.items.length === 0) && (
          <EmptyState title="No demo accounts">Load the demo data with “make seed”.</EmptyState>
        )}
        {groups
          .filter((group) => group.items.length > 0)
          .map((group) => (
            <section key={group.title}>
              <Heading level={2} size="title-3" className="mb-4">
                {group.title}
              </Heading>
              <DemoSignIn accounts={group.items} next={next} />
            </section>
          ))}
      </Container>
    </>
  );
}

import type { ReactNode } from 'react';
import { adminNavigation } from '@/components/admin/admin-nav.logic';
import { readOverview } from '@/components/admin/read';
import { AreaLayout } from '@/components/layout/area-layout';
import { isApiError } from '@/lib/api/server';
import { requireStaff } from '@/lib/session';

/**
 * Arranges the staff pages. It protects nothing: a page is rendered alongside its
 * layout, so each of them calls requireStaff() with the permissions it needs.
 */
export default async function AdminLayout({ children }: { children: ReactNode }) {
  const session = await requireStaff();
  // The navigation works without its counts; the overview page reports the failure.
  const overview = await readOverview().catch((error: unknown) => {
    if (isApiError(error)) return null;
    throw error;
  });
  return (
    <AreaLayout
      label="Staff area"
      groups={adminNavigation(session, overview ? overview.queues : null)}
    >
      {children}
    </AreaLayout>
  );
}

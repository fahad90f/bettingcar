import { AreaHeading } from '@/components/layout/area-heading';
import { LinkButton } from '@/components/ui/link';
import { routes } from '@/lib/routes';

/** Shown to staff inside their area: no such record, or not one their role may open. */
export default function AdminNotFound() {
  return (
    <>
      <AreaHeading
        title="Nothing to show here"
        lead="There is no such record, or your role does not include it. If you need it for your work, ask an administrator to look at your roles."
      />
      <LinkButton href={routes.admin} variant="secondary">
        Go to the overview
      </LinkButton>
    </>
  );
}

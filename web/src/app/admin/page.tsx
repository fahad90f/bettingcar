import { healthLines, workableQueues, type Queue } from '@/components/admin/overview.logic';
import { readOverview } from '@/components/admin/read';
import { RecordSection } from '@/components/admin/record-section';
import { roleLabels } from '@/components/admin/labels';
import { Since } from '@/components/admin/since';
import { humanise } from '@/components/admin/status';
import { AreaHeading } from '@/components/layout/area-heading';
import { DataTable, type DataTableColumn } from '@/components/ui/data-table';
import { DateTime } from '@/components/ui/date-time';
import { TextLink } from '@/components/ui/link';
import { StatusLabel } from '@/components/ui/status-label';
import { Text } from '@/components/ui/typography';
import { formatNumber } from '@/lib/format';
import { pageMetadata } from '@/lib/metadata';
import { routes } from '@/lib/routes';
import { requireStaff } from '@/lib/session';
import { readNextInLine } from './_sections/next-in-line';

export const metadata = pageMetadata({
  title: 'Staff overview',
  path: routes.admin,
  noindex: true,
});

export default async function AdminOverviewPage() {
  const session = await requireStaff();
  const overview = await readOverview();
  const queues = workableQueues(overview.queues);
  const next = await readNextInLine(queues);
  const health = healthLines(overview.health);
  const healthy = health.every((line) => line.healthy);

  const columns: DataTableColumn<Queue>[] = [
    {
      id: 'queue',
      header: 'Queue',
      lead: true,
      cell: (queue) => (
        <span className="inline-flex flex-col">
          <TextLink href={queue.href}>{queue.label}</TextLink>
          <span className="text-small text-graphite">{queue.about}</span>
        </span>
      ),
    },
    {
      id: 'count',
      header: 'Waiting',
      numeric: true,
      className: 'md:w-24',
      cell: (queue) =>
        queue.count > 0 ? (
          <span className="font-semibold">{formatNumber(queue.count)}</span>
        ) : (
          <span className="text-graphite">None</span>
        ),
    },
    {
      id: 'next',
      header: 'Next in line',
      className: 'md:w-60',
      cell: (queue) => {
        const first = next.get(queue.key);
        if (first) return <TextLink href={first.href}>{first.label}</TextLink>;
        return (
          <span className="text-graphite">{queue.count > 0 ? 'See the list' : 'Nothing'}</span>
        );
      },
    },
    {
      id: 'since',
      header: 'Waiting since',
      className: 'md:w-56',
      cell: (queue) => {
        const first = next.get(queue.key);
        if (first) return <Since value={first.since} />;
        return (
          <span className="text-graphite">
            {queue.count > 0 ? 'Not given for this list' : 'Nothing'}
          </span>
        );
      },
    },
  ];

  const roles = session.roles.map(
    (role) => (roleLabels as Readonly<Record<string, string>>)[role] ?? humanise(role),
  );

  return (
    <>
      <AreaHeading
        title="Overview"
        lead={`${session.user.display_name}. ${roles.join(', ')}. Only the queues your role works are listed.`}
      />
      <RecordSection title="Waiting for you">
        <DataTable
          caption="Queues you can work"
          hideCaption
          columns={columns}
          rows={queues}
          rowKey={(queue) => queue.key}
          empty={<Text tone="muted">Your role works no queue.</Text>}
        />
      </RecordSection>
      <RecordSection
        title="Is the platform keeping up?"
        lead={
          healthy
            ? 'Yes. Every check is clear.'
            : 'Something needs attention that no queue will show.'
        }
      >
        <ul className="border-t border-mineral">
          {health.map((line) => (
            <li
              key={line.key}
              className="grid gap-x-6 gap-y-1 border-b border-mineral py-3 sm:grid-cols-[14rem_minmax(0,1fr)]"
            >
              <StatusLabel tone={line.healthy ? 'positive' : 'attention'}>
                {`${line.label}: ${line.healthy ? 'fine' : 'needs attention'}`}
              </StatusLabel>
              <Text>{line.text}</Text>
            </li>
          ))}
        </ul>
        <Text size="small" tone="muted" className="mt-3">
          Counted at <DateTime value={overview.generated_at} format="time" seconds />.
        </Text>
      </RecordSection>
    </>
  );
}

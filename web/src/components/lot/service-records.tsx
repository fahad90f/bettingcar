import { DataTable, type DataTableColumn } from '@/components/ui/data-table';
import { Text } from '@/components/ui/typography';
import type { Schema } from '@/lib/api/types';
import { formatDistance, UNKNOWN } from '@/lib/format';
import { CalendarDate } from './calendar-date';
import { LotSection } from './lot-section';
import { SourceLabel } from './source-label';

type ServiceRecord = Schema<'ServiceRecord'>;

const columns: readonly DataTableColumn<ServiceRecord>[] = [
  {
    id: 'date',
    header: 'Date',
    cell: (record) => <CalendarDate value={record.serviced_on} className="tabular" />,
    className: 'md:w-32',
  },
  {
    id: 'mileage',
    header: 'Mileage',
    cell: (record) => <span className="tabular">{formatDistance(record.odometer_km)}</span>,
    className: 'md:w-28',
  },
  {
    id: 'work',
    header: 'Work',
    cell: (record) => (
      <>
        <span className="block">{record.summary}</span>
        <span className="mt-0.5 block text-small text-graphite">
          Carried out by: {record.provider || UNKNOWN}
        </span>
      </>
    ),
  },
  {
    id: 'record',
    header: 'Record',
    cell: (record) => <SourceLabel kind={record.source} />,
    className: 'md:w-44',
  },
];

export interface ServiceRecordsProps {
  /** Newest first, as the API sends them. */
  records: readonly ServiceRecord[];
  /** The seller's own summary of the service history, if one was given. */
  summary: string | null;
  id?: string;
  headingLevel?: 2 | 3;
  className?: string;
}

/**
 * The service history: the seller's summary, then each service with its date, its
 * mileage, the work done and whether staff saw a document for it.
 */
export function ServiceRecords({
  records,
  summary,
  id = 'service',
  headingLevel = 3,
  className,
}: ServiceRecordsProps) {
  return (
    <LotSection id={id} title="Service records" level={headingLevel} className={className}>
      <div className="flex flex-wrap items-baseline gap-x-3 gap-y-2">
        <SourceLabel kind="seller_statement" />
        <Text
          className="min-w-0 flex-1 basis-64 whitespace-pre-line"
          tone={summary ? 'default' : 'muted'}
        >
          {summary ?? 'The seller gave no summary of the service history.'}
        </Text>
      </div>

      {records.length === 0 ? (
        <Text tone="muted" className="mt-5">
          No individual services were recorded for this lot, so no invoice or service-book entry has
          been seen.
        </Text>
      ) : (
        <>
          <DataTable
            caption="Service records, newest first"
            hideCaption
            columns={columns}
            rows={records}
            rowKey={(record) =>
              `${record.serviced_on ?? ''}:${record.odometer_km ?? ''}:${record.summary}`
            }
            className="mt-5"
          />
          <Text size="small" tone="muted" className="mt-3 max-w-2xl">
            &ldquo;Document seen&rdquo; means staff viewed an invoice or a service-book entry for
            that service. &ldquo;Seller statement&rdquo; means the seller described it and no
            document was seen.
          </Text>
        </>
      )}
    </LotSection>
  );
}

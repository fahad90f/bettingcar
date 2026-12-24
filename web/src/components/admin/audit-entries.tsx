import { DataTable } from '@/components/ui/data-table';
import { DateTime } from '@/components/ui/date-time';
import { TextLink } from '@/components/ui/link';
import { Money } from '@/components/ui/money';
import type { Schema } from '@/lib/api/types';
import { moneyFromMinor } from '@/lib/amount';
import { auditFacts, auditTargetLabel, auditTargetPath } from './audit.logic';
import { actorKindLabels, roleLabels } from './labels';
import { isRecordId } from './list-query.logic';
import { humanise } from './status';

type Entry = Schema<'AdminAuditEntry'>;

/** Entries of the audit log. It is read here and written nowhere: there is nothing to press. */
export function AuditEntries({
  entries,
  caption,
  actorPath,
}: {
  entries: readonly Entry[];
  caption: string;
  /** Where the entries of one person alone are shown. Their name leads there. */
  actorPath?: (actorId: string) => string;
}) {
  return (
    <DataTable
      caption={caption}
      hideCaption
      dense
      columns={[
        {
          id: 'action',
          header: 'What happened',
          lead: true,
          cell: (entry) => (
            <span className="flex min-w-0 flex-col gap-1">
              <span className="font-semibold">{humanise(entry.action)}</span>
              {entry.reason && <span className="max-w-prose break-words">{entry.reason}</span>}
              <Details entry={entry} />
            </span>
          ),
        },
        {
          id: 'record',
          header: 'Record',
          cell: (entry) => <Target entry={entry} />,
        },
        {
          id: 'actor',
          header: 'By',
          cell: (entry) => (
            <Actor entry={entry} path={entry.actor && actorPath?.(entry.actor.id)} />
          ),
        },
        {
          id: 'when',
          header: 'When',
          className: 'md:w-52',
          cell: (entry) => <DateTime value={entry.occurred_at} seconds hideWeekday />,
        },
      ]}
      rows={entries}
      rowKey={(entry) => entry.id}
    />
  );
}

function Target({ entry }: { entry: Entry }) {
  const path = auditTargetPath(entry);
  const label = auditTargetLabel(entry.target_type);
  // The first part of an identifier is enough to tell two records apart by eye.
  const short = isRecordId(entry.target_id) ? entry.target_id.slice(0, 8) : null;
  return (
    <span className="inline-flex min-w-0 flex-col">
      {path ? (
        <TextLink href={path} aria-label={`${label} ${short}`} className="self-start">
          {label}
        </TextLink>
      ) : (
        <span>{label}</span>
      )}
      {short && <span className="text-graphite tabular">{short}</span>}
    </span>
  );
}

function Actor({ entry, path }: { entry: Entry; path?: string | null | undefined }) {
  const roles = entry.actor_roles
    .map((role) => roleLabels[role as Schema<'StaffRole'>] ?? humanise(role))
    .join(', ');
  return (
    <span className="inline-flex min-w-0 flex-col">
      {entry.actor && path ? (
        <TextLink
          href={path}
          aria-label={`${entry.actor.display_name}: only what they did`}
          className="self-start"
        >
          {entry.actor.display_name}
        </TextLink>
      ) : (
        <span>{entry.actor?.display_name ?? actorKindLabels[entry.actor_kind]}</span>
      )}
      {entry.actor && (
        <span className="text-graphite">{roles || actorKindLabels[entry.actor_kind]}</span>
      )}
    </span>
  );
}

function Details({ entry }: { entry: Entry }) {
  const facts = auditFacts(entry.metadata);
  return (
    <details>
      <summary className="cursor-pointer text-graphite underline-offset-2 hover:underline">
        Details of entry {entry.id}
      </summary>
      <dl className="mt-2 grid grid-cols-[minmax(6rem,auto)_1fr] gap-x-4 gap-y-1">
        {facts.map(({ label, value }) => (
          <div key={label} className="contents">
            <dt className="text-graphite">{label}</dt>
            <dd className="min-w-0 wrap-anywhere">
              {'minor' in value ? (
                <Money value={moneyFromMinor(value.minor, value.currency)} />
              ) : (
                value.text
              )}
            </dd>
          </div>
        ))}
        <dt className="text-graphite">Record’s identifier</dt>
        <dd className="min-w-0 wrap-anywhere">{entry.target_id}</dd>
        {entry.request_id && (
          <>
            <dt className="text-graphite">Request</dt>
            <dd className="min-w-0 wrap-anywhere">{entry.request_id}</dd>
          </>
        )}
        {entry.ip && (
          <>
            <dt className="text-graphite">Network address</dt>
            <dd className="min-w-0 wrap-anywhere">{entry.ip}</dd>
          </>
        )}
      </dl>
    </details>
  );
}

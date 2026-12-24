import { mayOpenDocument } from '@/components/admin/access';
import {
  caseFacts,
  eventActor,
  eventReaders,
  eventTitle,
  evidenceAsset,
} from '@/components/admin/case-history.logic';
import { outcomeLabel, reasonReaders } from '@/components/admin/case-outcomes.logic';
import { describeEvidence, flagRuleTitle } from '@/components/admin/flag-evidence.logic';
import {
  discrepancyLabels,
  disputeReasonLabels,
  reportReasonLabels,
  supportTopicLabels,
} from '@/components/admin/labels';
import { OpenDocument } from '@/components/admin/open-document';
import { PersonRef } from '@/components/admin/person-ref';
import { RecordSection } from '@/components/admin/record-section';
import { RecordStatus } from '@/components/admin/record-status';
import { Statement } from '@/components/admin/statement';
import { DateTime } from '@/components/ui/date-time';
import { DescriptionItem, DescriptionList } from '@/components/ui/description-list';
import { TextLink } from '@/components/ui/link';
import { Money } from '@/components/ui/money';
import { Text } from '@/components/ui/typography';
import type { Schema } from '@/lib/api/types';
import { moneyFromMinor } from '@/lib/amount';
import { cn } from '@/lib/cn';
import { adminRecordPath } from '@/lib/routes';

type AdminCase = Schema<'AdminCase'>;

export function Decision({
  record,
  resolution,
}: {
  record: AdminCase;
  resolution: Schema<'AdminCaseResolution'>;
}) {
  return (
    <RecordSection title="Decision" lead="The case is closed and does not reopen.">
      <DescriptionList>
        <DescriptionItem label="Outcome">
          {resolution.code
            ? outcomeLabel(record.type, resolution.code)
            : 'Dismissed without an outcome'}
        </DescriptionItem>
        <DescriptionItem label="Decided by">
          {resolution.resolved_by.display_name}, <DateTime value={resolution.resolved_at} />
        </DescriptionItem>
        <DescriptionItem label="Reason">
          {resolution.reason}
          {reasonReaders(record.type) && (
            <span className="block text-small text-graphite">
              The buyer and the seller can read it.
            </span>
          )}
        </DescriptionItem>
      </DescriptionList>
    </RecordSection>
  );
}

/** What opened the case, in the words of the person who did where there is one. */
export function Opening({ record }: { record: AdminCase }) {
  const facts = caseFacts(record);
  const { report, support_request: request } = record;
  const kind = record.details.kind;
  return (
    <RecordSection title={openingTitles[record.type]}>
      <div className="flex flex-col gap-5">
        {report ? (
          <>
            <Statement label={`Reported: ${reportReasonLabels[report.reason_code].toLowerCase()}`}>
              {report.details}
            </Statement>
            <DescriptionList>
              <DescriptionItem label="Sent by">
                {report.reporter ? (
                  <PersonRef user={report.reporter} />
                ) : (
                  (report.reporter_email ?? 'A visitor who left no address')
                )}
              </DescriptionItem>
              <DescriptionItem label="Sent">
                <DateTime value={report.created_at} />
              </DescriptionItem>
            </DescriptionList>
          </>
        ) : request ? (
          <>
            <Statement label={`About: ${supportTopicLabels[request.topic].toLowerCase()}`}>
              {request.message}
            </Statement>
            <DescriptionList>
              <DescriptionItem label="Written by">
                {request.name}
                <span className="block text-small wrap-anywhere text-graphite">
                  {request.email}
                </span>
              </DescriptionItem>
              <DescriptionItem label="Account">
                {request.user ? (
                  <PersonRef user={request.user} />
                ) : (
                  'Sent without signing in, so the address has not been checked'
                )}
              </DescriptionItem>
              <DescriptionItem label="Sent">
                <DateTime value={request.created_at} />
              </DescriptionItem>
            </DescriptionList>
          </>
        ) : record.type === 'dispute' ? (
          <Dispute record={record} />
        ) : (
          <>
            <Text>{record.summary}</Text>
            <DescriptionList>
              {typeof kind === 'string' && kind in discrepancyLabels && (
                <DescriptionItem label="Difference">
                  {discrepancyLabels[kind as keyof typeof discrepancyLabels]}
                </DescriptionItem>
              )}
              {facts.map(({ label, value }) => (
                <DescriptionItem key={label} label={label}>
                  {'at' in value ? (
                    <DateTime value={value.at} />
                  ) : 'minor' in value ? (
                    <Money value={moneyFromMinor(value.minor, value.currency)} />
                  ) : (
                    <span className="wrap-anywhere">{value.text}</span>
                  )}
                </DescriptionItem>
              ))}
              <DescriptionItem label="Opened">
                {record.opened_by ? record.opened_by.display_name : 'Automatically'},{' '}
                <DateTime value={record.created_at} />
              </DescriptionItem>
            </DescriptionList>
          </>
        )}
      </div>
    </RecordSection>
  );
}

const openingTitles: Record<AdminCase['type'], string> = {
  report: 'The report',
  support_request: 'The request',
  suspicious_bidding: 'What was noticed',
  dispute: 'The complaint',
  settlement_exception: 'What went wrong',
  default_review: 'The overdue payment',
};

function Dispute({ record }: { record: AdminCase }) {
  const { reason_code: code, details, opened_by: side } = record.details;
  const known = typeof code === 'string' && code in disputeReasonLabels;
  return (
    <>
      <Statement
        label={
          known
            ? `In dispute: ${disputeReasonLabels[code as keyof typeof disputeReasonLabels].toLowerCase()}`
            : 'In dispute'
        }
      >
        {typeof details === 'string' ? details : record.summary}
      </Statement>
      <DescriptionList>
        {record.opened_by && (
          <DescriptionItem
            label={side === 'seller' ? 'Raised by the seller' : 'Raised by the buyer'}
          >
            <PersonRef user={record.opened_by} />
          </DescriptionItem>
        )}
        <DescriptionItem label="Raised">
          <DateTime value={record.created_at} />
        </DescriptionItem>
      </DescriptionList>
    </>
  );
}

export function FlagsUnderReview({ record }: { record: AdminCase }) {
  return (
    <RecordSection
      title="Flags under review"
      lead="Each is a pattern an automatic check found. None is a finding by itself."
    >
      <ul className="border-t border-mineral">
        {record.flags.map((flag) => (
          <li key={flag.id} className="flex flex-col gap-1 border-b border-mineral py-4">
            <span className="flex flex-wrap items-baseline justify-between gap-x-4 gap-y-1">
              <TextLink href={adminRecordPath('flag', flag.id)}>
                {flagRuleTitle(flag.rule_code)}
              </TextLink>
              <RecordStatus kind="flag" value={flag.status} />
            </span>
            <span className="text-small text-graphite">
              {flag.subjects
                .map(({ user, alias }) =>
                  alias ? `${user.display_name} (${alias})` : user.display_name,
                )
                .join(', ')}
            </span>
            <span className="text-small text-graphite">
              {describeEvidence(flag.evidence)
                .flatMap(({ label, value }) =>
                  'text' in value ? [`${label}: ${value.text.toLowerCase()}`] : [],
                )
                .join('. ')}
            </span>
          </li>
        ))}
      </ul>
    </RecordSection>
  );
}

/** Everything that happened in the case. What the parties can read is marked on each entry. */
export function CaseHistory({
  record,
  holder,
}: {
  record: AdminCase;
  holder: { permissions: readonly string[] };
}) {
  return (
    <RecordSection
      title="History"
      lead="Oldest first. Entries cannot be edited. Each one says who can read it."
    >
      <ol className="border-t border-mineral">
        {record.events.map((event) => {
          const asset = evidenceAsset(event);
          return (
            <li key={event.id} className="border-b border-mineral py-4">
              <div className="flex flex-wrap items-baseline justify-between gap-x-6 gap-y-1">
                <p className="font-semibold">{eventTitle(event, record)}</p>
                <p
                  className={cn(
                    'text-small',
                    event.visible_to_parties ? 'font-semibold text-ink' : 'text-graphite',
                  )}
                >
                  {eventReaders(event, record)}
                </p>
              </div>
              <p className="text-small text-graphite">
                {eventActor(event)}, <DateTime value={event.created_at} hideWeekday />
              </p>
              {event.body && event.kind !== 'opened' && (
                <p className="mt-2 max-w-prose break-words whitespace-pre-line">{event.body}</p>
              )}
              {asset && mayOpenDocument(holder, 'dispute_evidence') && (
                <div className="mt-3">
                  <OpenDocument assetId={asset} name="Evidence in this dispute" />
                </div>
              )}
            </li>
          );
        })}
      </ol>
    </RecordSection>
  );
}

import {
  findingSourceLabels,
  inspectionSourceLabels,
  listingSectionLabels,
  mediaPurposeLabels,
  recordSourceLabels,
  reviewDecisionLabels,
} from '@/components/admin/labels';
import { isPublicMedia, labelEvidence } from '@/components/admin/listing-checks.logic';
import { OpenDocument } from '@/components/admin/open-document';
import { RecordSection } from '@/components/admin/record-section';
import { RecordStatus } from '@/components/admin/record-status';
import { Statement } from '@/components/admin/statement';
import { CalendarDate } from '@/components/lot/calendar-date';
import {
  checklistResultLabels,
  disclosureKindLabels,
  NO_PHOTOGRAPH,
  severityLabels,
} from '@/components/lot/labels';
import { DataTable } from '@/components/ui/data-table';
import { DateTime } from '@/components/ui/date-time';
import { TextLink } from '@/components/ui/link';
import { Notice } from '@/components/ui/notice';
import { Heading, Text } from '@/components/ui/typography';
import { verificationLabels } from '@/config/market';
import type { Schema } from '@/lib/api/types';
import { formatBytes, formatDistance, formatLot, UNKNOWN } from '@/lib/format';
import { adminRecordPath } from '@/lib/routes';
import type { ReactNode } from 'react';

type Listing = Schema<'AdminListing'>;

const matchWords = {
  chassis_number: 'chassis number',
  registration_number: 'registration number',
} as const;

/** Other listings of the same vehicle, whoever submitted them. */
export function Duplicates({ listing }: { listing: Listing }) {
  if (listing.duplicate_vehicles.length === 0) return null;
  return (
    <Notice tone="attention" title="The same vehicle has been listed before" className="mb-8">
      <p>Check why it is back, and whether the same person is selling it.</p>
      <ul className="mt-3 flex flex-col gap-3">
        {listing.duplicate_vehicles.map((other) => (
          <li key={other.listing_id}>
            <TextLink href={adminRecordPath('listing', other.listing_id)}>
              {other.lot_number === null ? 'Listing' : formatLot(other.lot_number)} of{' '}
              {other.seller.display_name}
            </TextLink>
            . Same {other.matched_on.map((field) => matchWords[field]).join(' and ')},{' '}
            {other.same_seller ? 'same seller' : 'a different seller'}
            {other.submitted_at && (
              <>
                , submitted <DateTime value={other.submitted_at} format="date" />
              </>
            )}
            . <RecordStatus kind="listing" value={other.status} />
          </li>
        ))}
      </ul>
    </Notice>
  );
}

/** Private papers of the listing. Each is opened on its own, with a reason. */
export function Documents({
  listing,
  mayOpen,
}: {
  listing: Listing;
  /** Whether this person's role may open a file of this purpose. */
  mayOpen: (purpose: Schema<'MediaPurpose'>) => boolean;
}) {
  const documents = listing.media.filter((asset) => !isPublicMedia(asset));
  return (
    <RecordSection
      id="documents"
      title="Documents"
      lead="Private files. None is ever published, and every opening is recorded with its reason."
    >
      <DataTable
        caption="Private documents of this listing"
        hideCaption
        columns={[
          {
            id: 'purpose',
            header: 'Document',
            lead: true,
            cell: (asset) => (
              <span className="inline-flex flex-col">
                {mediaPurposeLabels[asset.purpose]}
                <span className="text-small wrap-anywhere text-graphite">
                  {asset.original_filename ?? 'No file name'}
                  {asset.byte_size !== null && `, ${formatBytes(asset.byte_size)}`}
                </span>
              </span>
            ),
          },
          {
            id: 'scan',
            header: 'Checks',
            cell: (asset) =>
              asset.status === 'rejected' ? (
                <RecordStatus kind="media" value={asset.status} />
              ) : (
                <RecordStatus kind="scan" value={asset.scan_status} />
              ),
          },
          {
            id: 'received',
            header: 'Received',
            cell: (asset) => <DateTime value={asset.created_at} hideWeekday />,
          },
          {
            id: 'open',
            header: 'Open',
            hideHeader: true,
            numeric: true,
            cell: (asset) =>
              !asset.original_available ? (
                <span className="text-small text-graphite">No file is kept</span>
              ) : mayOpen(asset.purpose) ? (
                <OpenDocument assetId={asset.id} name={mediaPurposeLabels[asset.purpose]} />
              ) : (
                <span className="text-small text-graphite">Not open to your role</span>
              ),
          },
        ]}
        rows={documents}
        rowKey={(asset) => asset.id}
        empty={<Text tone="muted">No document has been uploaded for this listing.</Text>}
      />
    </RecordSection>
  );
}

/** The Condition index as the lot page will number it. */
export function Findings({ listing, actions }: { listing: Listing; actions?: ReactNode }) {
  return (
    <RecordSection
      id="condition"
      title="Condition index"
      lead="The seller’s statements stay as the seller wrote them. Inspection findings are entered here from the inspector’s report."
      actions={actions}
    >
      <DataTable
        caption="Condition findings"
        hideCaption
        columns={[
          {
            id: 'finding',
            header: 'Finding',
            lead: true,
            cell: (finding) => (
              <span className="inline-flex flex-col">
                <span>
                  <span className="tabular">{finding.seq}.</span> {finding.finding}, {finding.area}
                </span>
                {finding.description && (
                  <span className="text-small text-graphite">{finding.description}</span>
                )}
              </span>
            ),
          },
          {
            id: 'severity',
            header: 'Severity',
            cell: (finding) => severityLabels[finding.severity],
          },
          {
            id: 'source',
            header: 'Source',
            cell: (finding) => findingSourceLabels[finding.source],
          },
          {
            id: 'photograph',
            header: 'Close-up',
            cell: (finding) => (finding.closeup_asset_id ? 'Yes' : NO_PHOTOGRAPH),
          },
        ]}
        rows={listing.findings}
        rowKey={(finding) => finding.id}
        empty={<Text tone="muted">Nobody has stated a finding.</Text>}
      />
    </RecordSection>
  );
}

export function ServiceAndDisclosures({
  listing,
  mayOpen,
}: {
  listing: Listing;
  mayOpen: (purpose: Schema<'MediaPurpose'>) => boolean;
}) {
  return (
    <RecordSection title="Service records and disclosures" id="records">
      <DataTable
        caption="Service records"
        columns={[
          {
            id: 'summary',
            header: 'Work',
            lead: true,
            cell: (record) => (
              <span className="inline-flex flex-col">
                {record.summary}
                <span className="text-small text-graphite">{record.provider ?? UNKNOWN}</span>
              </span>
            ),
          },
          {
            id: 'date',
            header: 'Date',
            cell: (record) =>
              record.serviced_on ? <CalendarDate value={record.serviced_on} /> : UNKNOWN,
          },
          {
            id: 'odometer',
            header: 'Odometer',
            numeric: true,
            cell: (record) => formatDistance(record.odometer_km),
          },
          {
            id: 'source',
            header: 'Source',
            cell: (record) => recordSourceLabels[record.source],
          },
          {
            id: 'evidence',
            header: 'Evidence',
            cell: (record) =>
              record.evidence_asset_id === null ? (
                'None'
              ) : mayOpen('service_evidence') ? (
                <OpenDocument assetId={record.evidence_asset_id} name="Service record" />
              ) : (
                'Uploaded'
              ),
          },
        ]}
        rows={listing.service_records}
        rowKey={(record) => record.id}
        empty={<Text tone="muted">No service record was given.</Text>}
      />
      <div className="mt-6">
        <DataTable
          caption="Disclosures"
          columns={[
            {
              id: 'kind',
              header: 'What',
              lead: true,
              cell: (disclosure) => (
                <span className="inline-flex flex-col">
                  {disclosureKindLabels[disclosure.kind]}
                  <span className="text-small text-graphite">{disclosure.description}</span>
                </span>
              ),
            },
            {
              id: 'date',
              header: 'Date',
              cell: (disclosure) =>
                disclosure.occurred_on ? <CalendarDate value={disclosure.occurred_on} /> : UNKNOWN,
            },
            {
              id: 'source',
              header: 'Source',
              cell: (disclosure) => recordSourceLabels[disclosure.source],
            },
          ]}
          rows={listing.disclosures}
          rowKey={(disclosure) => disclosure.id}
          empty={<Text tone="muted">Nothing was disclosed.</Text>}
        />
      </div>
    </RecordSection>
  );
}

export function Inspections({
  listing,
  actions,
  mayOpen,
}: {
  listing: Listing;
  actions?: ReactNode;
  mayOpen: (purpose: Schema<'MediaPurpose'>) => boolean;
}) {
  return (
    <RecordSection id="inspections" title="Inspections" actions={actions}>
      {listing.inspections.length === 0 ? (
        <Text tone="muted">No inspection is on record.</Text>
      ) : (
        <ul className="flex flex-col gap-8">
          {listing.inspections.map((inspection, index) => (
            <li key={inspection.id}>
              <Heading level={3} size="heading">
                {inspectionSourceLabels[inspection.source]},{' '}
                <CalendarDate value={inspection.inspected_on} />
              </Heading>
              <Text size="small" tone="muted" className="mt-1">
                {index === 0 ? 'The one the lot page shows. ' : ''}
                Company: {inspection.inspector_org ?? UNKNOWN}. Inspector, not published:{' '}
                {inspection.inspector_name ?? UNKNOWN}. Grade:{' '}
                {inspection.overall_grade ?? 'none given'}.
              </Text>
              {inspection.summary && (
                <div className="mt-3">
                  <Statement label="The inspector’s summary">{inspection.summary}</Statement>
                </div>
              )}
              {inspection.checklist.length > 0 && (
                <div className="mt-4">
                  <DataTable
                    caption={`Checklist, ${inspection.checklist.length} lines`}
                    dense
                    columns={[
                      {
                        id: 'item',
                        header: 'Item',
                        lead: true,
                        cell: (line) => `${line.section}: ${line.item}`,
                      },
                      {
                        id: 'result',
                        header: 'Result',
                        cell: (line) => checklistResultLabels[line.result],
                      },
                      { id: 'note', header: 'Note', cell: (line) => line.note ?? 'None' },
                    ]}
                    rows={inspection.checklist}
                    rowKey={(line) => `${line.section}:${line.item}`}
                  />
                </div>
              )}
              {inspection.report_asset_id && mayOpen('inspection_report') && (
                <div className="mt-3">
                  <OpenDocument assetId={inspection.report_asset_id} name="Inspection report" />
                </div>
              )}
            </li>
          ))}
        </ul>
      )}
    </RecordSection>
  );
}

/** The labels the lot will carry, each with its evidence and who vouched for it. */
export function Verifications({ listing, actions }: { listing: Listing; actions?: ReactNode }) {
  const codes = listing.verifications.map(({ code }) => code);
  return (
    <RecordSection
      id="verification"
      title="Verification labels"
      lead="A label says exactly what its definition says, and rests on what is on record here."
      actions={actions}
    >
      <DataTable
        caption="Verification labels"
        hideCaption
        columns={[
          {
            id: 'label',
            header: 'Label',
            lead: true,
            cell: (label) => (
              <span className="inline-flex flex-col">
                {verificationLabels.find(({ code }) => code === label.code)?.label ?? label.code}
                <span className="text-small text-graphite">
                  {labelEvidence(label.code, listing, codes).text}
                </span>
              </span>
            ),
          },
          { id: 'note', header: 'Note', cell: (label) => label.note ?? 'None' },
          {
            id: 'by',
            header: 'Recorded',
            cell: (label) => (
              <span className="inline-flex flex-col">
                {label.verified_by.display_name}
                <span className="text-small text-graphite">
                  <DateTime value={label.verified_at} hideWeekday />
                </span>
              </span>
            ),
          },
        ]}
        rows={listing.verifications}
        rowKey={(label) => label.code}
        empty={<Text tone="muted">The lot would carry no label. That is allowed.</Text>}
      />
    </RecordSection>
  );
}

export function ReviewHistory({ listing }: { listing: Listing }) {
  return (
    <RecordSection id="reviews" title="Earlier reviews">
      {listing.reviews.length === 0 ? (
        <Text tone="muted">This listing has not been reviewed yet.</Text>
      ) : (
        <ol className="flex flex-col border-t border-mineral">
          {listing.reviews.map((review) => (
            <li key={review.id} className="border-b border-mineral py-4">
              <p className="text-body font-semibold">
                {reviewDecisionLabels[review.decision]}, submission {review.revision}
              </p>
              <p className="text-small text-graphite">
                {review.reviewer.display_name}, <DateTime value={review.decided_at} />
              </p>
              <p className="mt-2 max-w-prose wrap-anywhere whitespace-pre-line">{review.reason}</p>
              {review.items.length > 0 && (
                <ul className="mt-2 flex list-disc flex-col gap-1 pl-5">
                  {review.items.map((item) => (
                    <li key={`${item.section}:${item.message}`}>
                      {listingSectionLabels[item.section]}: {item.message}
                    </li>
                  ))}
                </ul>
              )}
            </li>
          ))}
        </ol>
      )}
    </RecordSection>
  );
}

import { caseAccess, mayOpenDocument } from '@/components/admin/access';
import { caseTypeLabels, mediaPurposeLabels } from '@/components/admin/labels';
import { OpenDocument } from '@/components/admin/open-document';
import { PersonRef } from '@/components/admin/person-ref';
import { RecordSection } from '@/components/admin/record-section';
import { RecordStatus } from '@/components/admin/record-status';
import { humanise } from '@/components/admin/status';
import { Withheld } from '@/components/admin/withheld';
import { CostSummary } from '@/components/bidding/cost-summary';
import { SellerProceeds } from '@/components/settlement/seller-proceeds';
import { responsibleWords, stepStatus } from '@/components/settlement/settlement-words';
import { DataTable } from '@/components/ui/data-table';
import { DateTime } from '@/components/ui/date-time';
import { DescriptionItem, DescriptionList } from '@/components/ui/description-list';
import { TextLink } from '@/components/ui/link';
import { Money } from '@/components/ui/money';
import { StatusLabel } from '@/components/ui/status-label';
import { Heading, Text } from '@/components/ui/typography';
import { compareAmounts } from '@/lib/amount';
import type { Schema } from '@/lib/api/types';
import { can } from '@/lib/permissions';
import { adminRecordPath } from '@/lib/routes';

type Settlement = Schema<'AdminSettlement'>;
type Holder = { permissions: readonly string[] };

export function Parties({ sale }: { sale: Settlement }) {
  return (
    <RecordSection title="Buyer and seller">
      <div className="grid gap-8 md:grid-cols-2">
        <Party name="Buyer" party={sale.buyer} confirmed={sale.buyer_confirmed_at} />
        <Party name="Seller" party={sale.seller} confirmed={sale.seller_confirmed_at} />
      </div>
    </RecordSection>
  );
}

function Party({
  name,
  party,
  confirmed,
}: {
  name: string;
  party: Schema<'AdminSettlementParty'>;
  confirmed: string | null;
}) {
  return (
    <DescriptionList>
      <DescriptionItem label={name}>
        <PersonRef user={party.user} />
      </DescriptionItem>
      <DescriptionItem label="Legal name">{party.legal_name ?? 'Not given'}</DescriptionItem>
      <DescriptionItem label="Telephone">{party.phone ?? 'Not given'}</DescriptionItem>
      <DescriptionItem label="City">{party.city ?? 'Not given'}</DescriptionItem>
      <DescriptionItem label="Confirmed completion">
        {confirmed ? <DateTime value={confirmed} hideWeekday /> : 'Not yet'}
      </DescriptionItem>
    </DescriptionList>
  );
}

export function Cases({ sale, holder }: { sale: Settlement; holder: Holder }) {
  if (sale.cases.length === 0) return null;
  return (
    <RecordSection title="Cases" lead="Disputes, overdue payments and exceptions, newest first.">
      <DataTable
        caption="Cases about this sale"
        hideCaption
        columns={[
          {
            id: 'case',
            header: 'Case',
            lead: true,
            cell: (record) => (
              <span className="inline-flex min-w-0 flex-col">
                {can(holder, caseAccess[record.type]) ? (
                  <TextLink href={adminRecordPath('case', record.id)}>{record.title}</TextLink>
                ) : (
                  <span>{record.title}</span>
                )}
                <span className="text-small text-graphite">
                  No. {record.case_number}. {caseTypeLabels[record.type]}
                </span>
              </span>
            ),
          },
          {
            id: 'status',
            header: 'Status',
            cell: (record) => <RecordStatus kind="case" value={record.status} />,
          },
          {
            id: 'opened',
            header: 'Opened',
            cell: (record) => <DateTime value={record.created_at} hideWeekday />,
          },
        ]}
        rows={sale.cases}
        rowKey={(record) => record.id}
      />
    </RecordSection>
  );
}

export function Handover({ sale, holder }: { sale: Settlement; holder: Holder }) {
  const { pickup } = sale;
  const addressWithheld = sale.withheld.includes('pickup_address');
  return (
    <RecordSection
      title="Handover"
      lead="The buyer and the seller confirm the steps on the page of their sale. Nobody else can confirm for them."
    >
      <DataTable
        caption="Handover steps"
        hideCaption
        columns={[
          {
            id: 'step',
            header: 'Step',
            lead: true,
            cell: (step) => (
              <span className="inline-flex min-w-0 flex-col">
                <span>{step.label}</span>
                {step.note && (
                  <span className="max-w-prose text-small text-graphite">{step.note}</span>
                )}
                {step.evidence_asset_id && mayOpenDocument(holder, 'handover_evidence') && (
                  <span className="mt-2">
                    <OpenDocument
                      assetId={step.evidence_asset_id}
                      name={`Evidence: ${step.label}`}
                    />
                  </span>
                )}
              </span>
            ),
          },
          {
            id: 'responsible',
            header: 'By',
            cell: (step) => responsibleWords[step.responsible],
          },
          {
            id: 'status',
            header: 'Status',
            cell: (step) => (
              <StatusLabel tone={stepStatus[step.status].tone}>
                {stepStatus[step.status].label}
              </StatusLabel>
            ),
          },
          {
            id: 'when',
            header: 'When',
            cell: (step) => <StepTimes step={step} />,
          },
        ]}
        rows={sale.checklist}
        rowKey={(step) => step.code}
      />
      <Heading level={3} size="subheading" className="mt-8 mb-3">
        Pickup
      </Heading>
      <DescriptionList>
        <DescriptionItem label="State">
          {pickup.agreed
            ? 'Agreed by both'
            : pickup.proposed_by
              ? `Proposed by the ${pickup.proposed_by}, not agreed yet`
              : 'Nothing proposed yet'}
        </DescriptionItem>
        {pickup.pickup_at && (
          <DescriptionItem label="Time">
            <DateTime value={pickup.pickup_at} />
          </DescriptionItem>
        )}
        <DescriptionItem label="Place">
          {addressWithheld ? <Withheld /> : (pickup.location ?? 'Not proposed yet')}
        </DescriptionItem>
        <DescriptionItem label="Address on the listing">
          {addressWithheld ? <Withheld /> : (pickup.listed_address ?? 'None given')}
        </DescriptionItem>
        {pickup.contact_note && (
          <DescriptionItem label="Contact on the day">{pickup.contact_note}</DescriptionItem>
        )}
      </DescriptionList>
    </RecordSection>
  );
}

function StepTimes({ step }: { step: Schema<'AdminHandoverStep'> }) {
  if (step.completed_at) {
    return (
      <span className="inline-flex flex-col">
        <DateTime value={step.completed_at} hideWeekday />
        {step.completed_by && (
          <span className="text-small text-graphite">{step.completed_by.display_name}</span>
        )}
      </span>
    );
  }
  const half = step.buyer_confirmed_at
    ? 'The buyer has confirmed'
    : step.seller_confirmed_at
      ? 'The seller has confirmed'
      : null;
  if (!half && !step.due_at) return <span className="text-graphite">Not yet</span>;
  return (
    <span className="inline-flex flex-col">
      {half}
      {step.due_at && (
        <span className="text-small text-graphite">
          Expected by <DateTime value={step.due_at} hideWeekday />
        </span>
      )}
    </span>
  );
}

export function Statements({ sale }: { sale: Settlement }) {
  return (
    <RecordSection
      title="Statements"
      lead="Exactly as the buyer and the seller see them. The amounts were fixed when the lot closed and never change."
    >
      <div className="grid gap-x-gutter gap-y-8 lg:grid-cols-2">
        <div>
          <Heading level={3} size="subheading" className="mb-3">
            Buyer
          </Heading>
          <CostSummary
            costs={sale.buyer_statement}
            bidLabel="Winning bid"
            totalLabel="Buyer pays"
            density="comfortable"
          />
        </div>
        <div>
          <Heading level={3} size="subheading" className="mb-3">
            Seller
          </Heading>
          <SellerProceeds proceeds={sale.seller_statement} totalLabel="Seller receives" />
        </div>
      </div>
      {sale.invoices.length > 0 && (
        <DescriptionList className="mt-6">
          {sale.invoices.map((invoice) => (
            <DescriptionItem
              key={invoice.id}
              label={invoice.kind === 'buyer_invoice' ? 'Buyer’s invoice' : 'Seller’s statement'}
            >
              <span className="tabular">{invoice.number}</span>, issued{' '}
              <DateTime value={invoice.issued_at} hideWeekday />
            </DescriptionItem>
          ))}
        </DescriptionList>
      )}
    </RecordSection>
  );
}

export function Payments({ sale }: { sale: Settlement }) {
  return (
    <RecordSection
      title="Payment orders"
      lead="Newest first. Only the payment provider can say that one succeeded."
    >
      <DataTable
        caption="Payment orders"
        hideCaption
        columns={[
          {
            id: 'ref',
            header: 'Provider’s reference',
            lead: true,
            cell: (order) => (
              <span className="inline-flex min-w-0 flex-col">
                <span className="wrap-anywhere">{order.provider_ref ?? 'None issued yet'}</span>
                <span className="text-small text-graphite">
                  {order.sandbox ? 'Test provider: no money moves' : humanise(order.provider)}
                </span>
              </span>
            ),
          },
          {
            id: 'status',
            header: 'Status',
            cell: (order) => (
              <span className="inline-flex flex-col max-md:items-end">
                <RecordStatus kind="payment_order" value={order.status} />
                {order.failure_reason && (
                  <span className="text-small text-graphite">{order.failure_reason}</span>
                )}
              </span>
            ),
          },
          {
            id: 'amount',
            header: 'Amount',
            numeric: true,
            cell: (order) => (
              <span className="inline-flex flex-col">
                <Money value={order.amount} />
                {compareAmounts(order.refunded.amount, '0') > 0 && (
                  <span className="text-small text-graphite">
                    <Money value={order.refunded} /> returned
                  </span>
                )}
              </span>
            ),
          },
          {
            id: 'provider',
            header: 'Provider says',
            cell: (order) =>
              order.last_provider_status ? (
                <span className="inline-flex flex-col">
                  <span>{humanise(order.last_provider_status)}</span>
                  {order.last_reconciled_at && (
                    <span className="text-small text-graphite">
                      Compared <DateTime value={order.last_reconciled_at} hideWeekday />
                    </span>
                  )}
                </span>
              ) : (
                <span className="text-graphite">Nothing yet</span>
              ),
          },
          {
            id: 'created',
            header: 'Placed',
            cell: (order) => <DateTime value={order.created_at} hideWeekday />,
          },
        ]}
        rows={sale.payment_orders}
        rowKey={(order) => order.id}
        empty={<Text tone="muted">The buyer has not started a payment.</Text>}
      />
    </RecordSection>
  );
}

export function ProviderEvents({ sale }: { sale: Settlement }) {
  return (
    <RecordSection
      title="Messages from the provider"
      lead="Every signed message received for these orders, oldest first, and what it changed."
    >
      <DataTable
        caption="Messages from the payment provider"
        hideCaption
        dense
        columns={[
          {
            id: 'type',
            header: 'Message',
            lead: true,
            cell: (event) => (
              <span className="inline-flex min-w-0 flex-col">
                <span>{humanise(event.event_type)}</span>
                <span className="wrap-anywhere text-graphite">{event.provider_event_id}</span>
              </span>
            ),
          },
          {
            id: 'outcome',
            header: 'What came of it',
            cell: (event) => (
              <span className="inline-flex flex-col max-md:items-end">
                <RecordStatus kind="payment_event" value={event.outcome} />
                {event.note && <span className="text-graphite">{event.note}</span>}
              </span>
            ),
          },
          {
            id: 'amount',
            header: 'Amount',
            numeric: true,
            cell: (event) =>
              event.amount ? (
                <Money value={event.amount} />
              ) : (
                <span className="text-graphite">None named</span>
              ),
          },
          {
            id: 'received',
            header: 'Received',
            cell: (event) => <DateTime value={event.received_at} seconds hideWeekday />,
          },
        ]}
        rows={sale.provider_events}
        rowKey={(event) => event.provider_event_id}
        empty={<Text tone="muted">No message has been received.</Text>}
      />
    </RecordSection>
  );
}

export function Evidence({ sale, holder }: { sale: Settlement; holder: Holder }) {
  if (sale.evidence.length === 0) return null;
  return (
    <RecordSection title="Files from the parties" lead="Opening one is recorded with your reason.">
      <DataTable
        caption="Files from the parties"
        hideCaption
        columns={[
          {
            id: 'purpose',
            header: 'File',
            lead: true,
            cell: (file) => mediaPurposeLabels[file.purpose],
          },
          {
            id: 'scan',
            header: 'Malware scan',
            cell: (file) => <RecordStatus kind="scan" value={file.scan_status} />,
          },
          {
            id: 'uploaded',
            header: 'Uploaded',
            cell: (file) => <DateTime value={file.created_at} hideWeekday />,
          },
          {
            id: 'open',
            header: 'Open',
            cell: (file) =>
              mayOpenDocument(holder, file.purpose) ? (
                <OpenDocument assetId={file.asset_id} name={mediaPurposeLabels[file.purpose]} />
              ) : (
                <Withheld />
              ),
          },
        ]}
        rows={sale.evidence}
        rowKey={(file) => file.asset_id}
      />
    </RecordSection>
  );
}

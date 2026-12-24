import { redirect } from 'next/navigation';
import { CostSummary } from '@/components/bidding/cost-summary';
import { SellerProceeds } from '@/components/settlement/seller-proceeds';
import { AreaHeading } from '@/components/layout/area-heading';
import { Checklist, ChecklistItem, type ChecklistState } from '@/components/ui/checklist';
import { DateTime } from '@/components/ui/date-time';
import { DescriptionItem, DescriptionList } from '@/components/ui/description-list';
import { TextLink } from '@/components/ui/link';
import { Notice } from '@/components/ui/notice';
import { StatusLabel } from '@/components/ui/status-label';
import { Heading, Text } from '@/components/ui/typography';
import { serverApi, unwrapOrNotFound } from '@/lib/api/server';
import type { Schema } from '@/lib/api/types';
import { formatLot, lotPath } from '@/lib/format';
import { invoicePath, routes, salePath, type SaleRole } from '@/lib/routes';
import { requireUser } from '@/lib/session';
import { CaseMessageForm, OpenDispute } from './dispute-panel';
import { EvidenceLink } from './evidence-link';
import { PaymentPanel } from './payment-panel';
import { PickupPanel } from './pickup-panel';
import {
  caseStatus,
  disputeReasons,
  paymentStatus,
  payoutStatus,
  responsibleWords,
  settlementStatus,
  stepStateLabel,
} from './settlement-words';
import { StepAction } from './step-action';

type Settlement = Schema<'SettlementDetail'>;

const stepStates: Record<Schema<'HandoverStepStatus'>, ChecklistState> = {
  pending: 'pending',
  in_progress: 'current',
  done: 'done',
  waived: 'done',
  blocked: 'blocked',
};

/**
 * One sale as the buyer or the seller sees it. The result of the auction, the payment,
 * the handover and the documents are separate things and are shown separately.
 */
export async function SalePage({ id, side }: { id: string; side: SaleRole }) {
  await requireUser();
  const api = await serverApi();
  const sale = await unwrapOrNotFound(
    api.GET('/v1/me/settlements/{id}', { params: { path: { id } } }),
  );
  // A link meant for the other side of the sale leads to the reader's own.
  if (sale.role !== side) redirect(salePath(id, sale.role));

  const status = settlementStatus[sale.status];
  const list =
    side === 'buyer'
      ? { label: 'Wins', href: routes.accountWins }
      : { label: 'Sales', href: routes.sellingSales };
  const other = side === 'buyer' ? 'Seller' : 'Buyer';
  const { counterparty, dispute } = sale;
  const openDispute = dispute && dispute.resolved_at === null;

  return (
    <>
      <AreaHeading
        breadcrumbs={[list, { label: formatLot(sale.lot.lot_number) }]}
        title={sale.lot.title}
        lead={
          <>
            <TextLink href={lotPath(sale.lot.slug)}>{formatLot(sale.lot.lot_number)}</TextLink>,
            sold <DateTime value={sale.created_at} />
          </>
        }
        actions={<StatusLabel tone={status.tone}>{status.label}</StatusLabel>}
      />

      <div className="grid gap-x-gutter gap-y-12 xl:grid-cols-10">
        <div className="flex min-w-0 flex-col gap-12 xl:col-span-6">
          {sale.status === 'default_review' && (
            <Notice tone="attention" title="The payment is overdue">
              {side === 'buyer'
                ? sale.messages.length > 0
                  ? 'Payment is paused while staff review this sale. Answer them below if you still want the car.'
                  : 'Payment is paused while staff review this sale. If you still want the car, use “Report a problem” below to tell them.'
                : 'Staff are reviewing this sale and will tell you what happens next. Nobody else is charged automatically.'}
            </Notice>
          )}
          {sale.status === 'cancelled' && (
            <Notice title="This sale was cancelled">{sale.cancel_reason ?? undefined}</Notice>
          )}

          {side === 'buyer' && (
            <section aria-labelledby="payment">
              <div className="mb-4 flex flex-wrap items-baseline justify-between gap-3">
                <Heading level={2} size="title-3" id="payment">
                  Payment
                </Heading>
                <StatusLabel tone={paymentStatus[sale.payment.status].tone}>
                  {paymentStatus[sale.payment.status].label}
                </StatusLabel>
              </div>
              <DescriptionList className="mb-5">
                {sale.payment.paid_at ? (
                  <DescriptionItem label="Confirmed">
                    <DateTime value={sale.payment.paid_at} />
                  </DescriptionItem>
                ) : (
                  <DescriptionItem
                    label="Due"
                    note={sale.payment.overdue ? 'This time has passed.' : undefined}
                  >
                    <DateTime value={sale.payment.due_at} />
                  </DescriptionItem>
                )}
              </DescriptionList>
              {sale.buyer_costs && (
                <PaymentPanel
                  settlementId={sale.id}
                  total={sale.buyer_costs.total}
                  payment={sale.payment}
                  holdExplained={sale.status === 'default_review'}
                />
              )}
            </section>
          )}

          <section aria-labelledby="checklist">
            <Heading level={2} size="title-3" id="checklist" className="mb-5">
              Handover checklist
            </Heading>
            <Checklist>
              {sale.checklist.map((step) => (
                <Step key={step.code} sale={sale} step={step} side={side} />
              ))}
            </Checklist>
          </section>

          {sale.pickup && (
            <section aria-labelledby="pickup">
              <Heading level={2} size="title-3" id="pickup" className="mb-4">
                Pickup
              </Heading>
              <PickupPanel settlementId={sale.id} side={side} pickup={sale.pickup} />
            </section>
          )}

          <section aria-labelledby="problems">
            <Heading level={2} size="title-3" id="problems" className="mb-4">
              Problems and messages
            </Heading>
            {dispute && <Dispute dispute={dispute} side={side} />}
            {sale.messages.length > 0 && (
              <ul className="my-5 border-t border-mineral">
                {sale.messages.map((message) => (
                  <li
                    key={`${message.case_number}-${message.sent_at}`}
                    className="border-b border-mineral py-4"
                  >
                    <p className="text-small text-graphite">
                      {message.sent_by === side ? 'You' : 'Our staff'} ·{' '}
                      <DateTime value={message.sent_at} hideWeekday />
                    </p>
                    <p className="mt-1 whitespace-pre-line">{message.body}</p>
                  </li>
                ))}
              </ul>
            )}
            {openDispute ? (
              <CaseMessageForm settlementId={sale.id} caseNumber={dispute.case_number} />
            ) : (
              <MessageCase sale={sale} />
            )}
            {sale.can_open_dispute && (
              <div className="mt-2">
                <Text tone="muted" className="mb-4">
                  If something is not as agreed, tell us before you confirm the handover.
                </Text>
                <OpenDispute settlementId={sale.id} />
              </div>
            )}
            {!dispute && !sale.can_open_dispute && sale.messages.length === 0 && (
              <Text tone="muted">Nothing to report on this sale.</Text>
            )}
          </section>
        </div>

        <aside className="flex min-w-0 flex-col gap-10 xl:col-span-4 xl:pl-4">
          <section aria-labelledby="statement">
            <Heading level={2} size="title-3" id="statement" className="mb-4">
              {side === 'buyer' ? 'What you pay' : 'What you receive'}
            </Heading>
            {sale.buyer_costs && (
              <CostSummary
                costs={sale.buyer_costs}
                bidLabel="Winning bid"
                totalLabel="Total to pay"
                density="comfortable"
              />
            )}
            {sale.seller_proceeds && <SellerProceeds proceeds={sale.seller_proceeds} />}
            {sale.invoices.length > 0 && (
              <ul className="mt-4 flex flex-col gap-2">
                {sale.invoices.map((invoice) => (
                  <li key={invoice.id}>
                    <TextLink href={invoicePath(invoice.id, side)}>
                      {invoice.kind === 'buyer_invoice' ? 'Invoice' : 'Seller statement'}{' '}
                      {invoice.number}
                    </TextLink>
                  </li>
                ))}
              </ul>
            )}
          </section>

          {sale.payout && (
            <section aria-labelledby="payout">
              <Heading level={2} size="title-3" id="payout" className="mb-4">
                Your proceeds
              </Heading>
              <DescriptionList>
                <DescriptionItem label="Status">
                  <StatusLabel tone={payoutStatus[sale.payout.status].tone}>
                    {payoutStatus[sale.payout.status].label}
                  </StatusLabel>
                </DescriptionItem>
                <DescriptionItem label="Account">
                  {sale.payout.destination_last4
                    ? `Ending in ${sale.payout.destination_last4}`
                    : 'None registered'}
                </DescriptionItem>
                {sale.payout.released_at && (
                  <DescriptionItem label="Sent" note={sale.payout.reference ?? undefined}>
                    <DateTime value={sale.payout.released_at} />
                  </DescriptionItem>
                )}
              </DescriptionList>
              {!sale.payout.destination_ready && (
                <Notice tone="attention" className="mt-4">
                  We cannot send your proceeds without an approved account.{' '}
                  <TextLink href={routes.sellingPayout}>Register one</TextLink>
                </Notice>
              )}
              {sale.payout.status === 'not_due' && (
                <Text size="small" tone="muted" className="mt-3">
                  Proceeds become due when you and the buyer have both confirmed the handover.
                </Text>
              )}
            </section>
          )}

          <section aria-labelledby="counterparty">
            <Heading level={2} size="title-3" id="counterparty" className="mb-4">
              {other}
            </Heading>
            <DescriptionList>
              <DescriptionItem label="Name">
                {counterparty.business_name ?? counterparty.full_name ?? counterparty.first_name}
              </DescriptionItem>
              <DescriptionItem label="City">{counterparty.city}</DescriptionItem>
            </DescriptionList>
            <Text size="small" tone="muted" className="mt-3">
              {counterparty.full_name
                ? 'Arrange the meeting through the pickup section, so that there is a record of it.'
                : 'The full name is shown once payment is confirmed.'}
            </Text>
          </section>
        </aside>
      </div>
    </>
  );
}

function Step({
  sale,
  step,
  side,
}: {
  sale: Settlement;
  step: Schema<'HandoverStep'>;
  side: SaleRole;
}) {
  const other = side === 'buyer' ? 'seller' : 'buyer';
  const mine = side === 'buyer' ? step.buyer_confirmed_at : step.seller_confirmed_at;
  const theirs = side === 'buyer' ? step.seller_confirmed_at : step.buyer_confirmed_at;
  const half = step.responsible === 'both' && step.status !== 'done';
  return (
    <ChecklistItem
      state={stepStates[step.status]}
      stateLabel={stepStateLabel(step, side)}
      title={step.label}
      meta={
        <>
          {responsibleWords[step.responsible]}
          {step.completed_at ? (
            <>
              {' · '}
              <DateTime value={step.completed_at} hideWeekday />
            </>
          ) : (
            step.due_at && (
              <>
                {' · by '}
                <DateTime value={step.due_at} hideWeekday />
              </>
            )
          )}
        </>
      }
      action={
        step.can_act ? (
          <StepAction settlementId={sale.id} code={step.code} side={side} />
        ) : undefined
      }
    >
      {half && mine && <p>You have confirmed. The {other} still has to.</p>}
      {half && !mine && theirs && <p>The {other} has confirmed.</p>}
      {step.note && <p className="whitespace-pre-line">{step.note}</p>}
      {step.evidence_asset_id && <EvidenceLink assetId={step.evidence_asset_id} />}
    </ChecklistItem>
  );
}

function Dispute({ dispute, side }: { dispute: Schema<'SettlementDispute'>; side: SaleRole }) {
  const status = caseStatus[dispute.status];
  return (
    <div className="mb-5">
      <DescriptionList>
        <DescriptionItem label="Case">
          <span className="tabular">{dispute.case_number}</span>
        </DescriptionItem>
        <DescriptionItem label="Status">
          <StatusLabel tone={status.tone}>{status.label}</StatusLabel>
        </DescriptionItem>
        <DescriptionItem label="Reported">
          {disputeReasons[dispute.reason_code]}, by{' '}
          {dispute.opened_by === side ? 'you' : `the ${dispute.opened_by}`},{' '}
          <DateTime value={dispute.opened_at} hideWeekday />
        </DescriptionItem>
        {dispute.details && (
          <DescriptionItem label="Your description">
            <span className="whitespace-pre-line">{dispute.details}</span>
          </DescriptionItem>
        )}
        {dispute.resolution && (
          <DescriptionItem label="Decision">{dispute.resolution}</DescriptionItem>
        )}
      </DescriptionList>
      {!dispute.resolved_at && (
        <Text size="small" tone="muted" className="mt-3">
          The handover and the seller’s proceeds are on hold until staff have decided.
        </Text>
      )}
    </div>
  );
}

/** An overdue payment is reviewed under a case of its own, which the parties can write to. */
function MessageCase({ sale }: { sale: Settlement }) {
  const latest = sale.messages.at(-1);
  if (sale.status !== 'default_review' || !latest) return null;
  return <CaseMessageForm settlementId={sale.id} caseNumber={latest.case_number} />;
}

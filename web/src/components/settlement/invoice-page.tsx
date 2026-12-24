import { redirect } from 'next/navigation';
import { CostSummary } from '@/components/bidding/cost-summary';
import { SellerProceeds } from '@/components/settlement/seller-proceeds';
import { DateTime } from '@/components/ui/date-time';
import { DescriptionItem, DescriptionList } from '@/components/ui/description-list';
import { TextLink } from '@/components/ui/link';
import { Notice } from '@/components/ui/notice';
import { Heading, Text } from '@/components/ui/typography';
import { serverApi, unwrapOrNotFound } from '@/lib/api/server';
import { formatLot } from '@/lib/format';
import { invoicePath, salePath, type SaleRole } from '@/lib/routes';
import { requireUser } from '@/lib/session';
import { PrintButton } from './print-button';

/** The buyer's invoice or the seller's statement, made to be printed. */
export async function InvoicePage({ id, side }: { id: string; side: SaleRole }) {
  await requireUser();
  const api = await serverApi();
  const invoice = await unwrapOrNotFound(
    api.GET('/v1/me/invoices/{id}', { params: { path: { id } } }),
  );
  const owner: SaleRole = invoice.kind === 'buyer_invoice' ? 'buyer' : 'seller';
  if (owner !== side) redirect(invoicePath(id, owner));
  const title = invoice.kind === 'buyer_invoice' ? 'Invoice' : 'Seller statement';
  return (
    <article className="max-w-2xl">
      <div className="mb-8 flex flex-wrap items-center justify-between gap-4 print:hidden">
        <TextLink href={salePath(invoice.settlement_id, side)}>Back to the sale</TextLink>
        <PrintButton />
      </div>
      {invoice.is_demo && (
        <Notice tone="attention" title="Demonstration document" className="mb-8">
          This sale did not take place. The document has no legal or tax effect.
        </Notice>
      )}
      <header className="flex flex-wrap items-start justify-between gap-6 border-b border-ink pb-5">
        <div>
          <Heading level={1} size="title-2">
            {title}
          </Heading>
          <Text className="mt-1 tabular">{invoice.number}</Text>
        </div>
        <div className="text-small sm:text-right">
          <p className="font-semibold">{invoice.issuer.name}</p>
          <p className="text-graphite">{invoice.issuer.legal_entity}</p>
          <p className="text-graphite">{invoice.issuer.support_email}</p>
        </div>
      </header>
      <DescriptionList className="mt-6 border-t-0">
        <DescriptionItem label="Issued">
          <DateTime value={invoice.issued_at} format="date" />
        </DescriptionItem>
        <DescriptionItem label="To" note={invoice.recipient.city ?? undefined}>
          {invoice.recipient.name}
        </DescriptionItem>
        <DescriptionItem label={side === 'buyer' ? 'Seller' : 'Buyer'}>
          {invoice.counterparty.name}
        </DescriptionItem>
        <DescriptionItem
          label="Vehicle"
          note={
            invoice.chassis_number_masked
              ? `Chassis number ${invoice.chassis_number_masked}`
              : undefined
          }
        >
          {invoice.lot.title}, {formatLot(invoice.lot.lot_number)}
        </DescriptionItem>
        <DescriptionItem label="Auction closed">
          <DateTime value={invoice.auction_closed_at} />
        </DescriptionItem>
      </DescriptionList>
      <div className="mt-8">
        {invoice.buyer_costs && (
          <CostSummary
            costs={invoice.buyer_costs}
            bidLabel="Winning bid"
            totalLabel="Total"
            density="comfortable"
          />
        )}
        {invoice.seller_proceeds && <SellerProceeds proceeds={invoice.seller_proceeds} />}
      </div>
      <Text size="small" tone="muted" className="mt-8">
        Under the {invoice.terms.title}, version {invoice.terms.version}.
      </Text>
    </article>
  );
}

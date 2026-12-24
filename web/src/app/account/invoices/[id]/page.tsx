import { InvoicePage } from '@/components/settlement/invoice-page';
import { pageMetadata } from '@/lib/metadata';

export const metadata = pageMetadata({
  title: 'Invoice',
  path: '/account/invoices',
  noindex: true,
});

export default async function Page({ params }: { params: Promise<{ id: string }> }) {
  return <InvoicePage id={(await params).id} role="buyer" />;
}

import { InvoicePage } from '@/components/settlement/invoice-page';
import { pageMetadata } from '@/lib/metadata';

export const metadata = pageMetadata({
  title: 'Seller statement',
  path: '/selling/statements',
  noindex: true,
});

export default async function Page({ params }: { params: Promise<{ id: string }> }) {
  return <InvoicePage id={(await params).id} role="seller" />;
}

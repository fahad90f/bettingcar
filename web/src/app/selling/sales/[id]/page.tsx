import { SalePage } from '@/components/settlement/sale-page';
import { pageMetadata } from '@/lib/metadata';

export const metadata = pageMetadata({ title: 'Your sale', path: '/selling/sales', noindex: true });

export default async function Page({ params }: { params: Promise<{ id: string }> }) {
  return <SalePage id={(await params).id} role="seller" />;
}

import { notFound } from 'next/navigation';
import { AuthPage } from '@/components/auth/auth-page';
import { SandboxPayment } from '@/components/settlement/sandbox-payment';
import { DescriptionItem, DescriptionList } from '@/components/ui/description-list';
import { LinkButton } from '@/components/ui/link';
import { Money } from '@/components/ui/money';
import { Notice } from '@/components/ui/notice';
import { serverApi, unwrapOrNotFound } from '@/lib/api/server';
import { isLocalEnv } from '@/lib/env';
import { routes, safeNextPath } from '@/lib/routes';

export const metadata = { title: 'Sandbox payment' };

/**
 * The payment sandbox's hosted page. A real provider hosts its own; this one asks for
 * no card number, because there is nothing to charge.
 */
export default async function SandboxPaymentPage({
  params,
}: {
  params: Promise<{ token: string }>;
}) {
  if (!isLocalEnv()) notFound();
  const { token } = await params;
  const api = await serverApi();
  const payment = await unwrapOrNotFound(
    api.GET('/v1/dev/sandbox-payments/{token}', { params: { path: { token } } }),
  );
  const returnPath = safeNextPath(payment.return_path, routes.accountWins);
  return (
    <AuthPage
      title="Sandbox payment"
      lead="A pretend payment provider for this demonstration. No money moves."
    >
      <DescriptionList className="mb-8">
        <DescriptionItem label="To">{payment.merchant_name}</DescriptionItem>
        <DescriptionItem label="Amount">
          <Money value={payment.amount} className="font-semibold" />
        </DescriptionItem>
        <DescriptionItem label="Reference">
          <span className="break-all">{payment.order_reference}</span>
        </DescriptionItem>
      </DescriptionList>
      {payment.can_decide ? (
        <SandboxPayment token={token} outcomes={payment.outcomes} returnPath={returnPath} />
      ) : (
        <Notice
          title="This payment has been decided"
          actions={<LinkButton href={returnPath}>Return to the sale</LinkButton>}
        >
          Its result is shown on the page of the sale.
        </Notice>
      )}
    </AuthPage>
  );
}

import { AuthPage } from '@/components/auth/auth-page';
import { CompleteRecoveryForm } from '@/components/auth/recovery-forms';
import { LinkButton } from '@/components/ui/link';
import { Notice } from '@/components/ui/notice';
import { pageMetadata } from '@/lib/metadata';
import { routes } from '@/lib/routes';

export const metadata = {
  ...pageMetadata({ title: 'Choose a new password', path: routes.recover, noindex: true }),
  // The address of this page holds a single-use token.
  referrer: 'no-referrer' as const,
};

export default async function ResetPage({
  searchParams,
}: {
  searchParams: Promise<{ token?: string }>;
}) {
  const { token } = await searchParams;
  return (
    <AuthPage title="Choose a new password">
      {token ? (
        <CompleteRecoveryForm token={token} />
      ) : (
        <Notice
          tone="attention"
          title="This link is incomplete"
          actions={<LinkButton href={routes.recover}>Send a new link</LinkButton>}
        >
          Open the link from your email again, or ask for a new one.
        </Notice>
      )}
    </AuthPage>
  );
}

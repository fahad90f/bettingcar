import { AuthPage } from '@/components/auth/auth-page';
import { StartRecoveryForm } from '@/components/auth/recovery-forms';
import { pageMetadata } from '@/lib/metadata';
import { routes } from '@/lib/routes';

export const metadata = pageMetadata({
  title: 'Recover your account',
  path: routes.recover,
  noindex: true,
});

export default function RecoverPage() {
  return (
    <AuthPage
      title="Recover your account"
      lead="Enter the address you registered with. We send it a link for choosing a new password."
    >
      <StartRecoveryForm />
    </AuthPage>
  );
}

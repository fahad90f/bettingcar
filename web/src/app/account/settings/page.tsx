import { DetailsForm, EmailForm } from '@/components/account/settings-forms';
import { VerifyPhone } from '@/components/auth/verify-forms';
import { AreaHeading } from '@/components/layout/area-heading';
import { StatusLabel } from '@/components/ui/status-label';
import { Heading, Text } from '@/components/ui/typography';
import { serverApi, unwrap } from '@/lib/api/server';
import { pageMetadata } from '@/lib/metadata';
import { routes } from '@/lib/routes';
import { requireUser } from '@/lib/session';

export const metadata = pageMetadata({
  title: 'Settings',
  path: routes.accountSettings,
  noindex: true,
});

export default async function SettingsPage() {
  await requireUser();
  const api = await serverApi();
  const account = await unwrap(api.GET('/v1/me'));
  return (
    <>
      <AreaHeading title="Settings" />
      <div className="flex flex-col gap-12">
        <section aria-labelledby="details">
          <Heading level={2} size="title-3" id="details" className="mb-4">
            Your details
          </Heading>
          <DetailsForm account={account} />
        </section>
        <section aria-labelledby="email" className="border-t border-mineral pt-8">
          <div className="mb-4 flex max-w-md flex-wrap items-baseline justify-between gap-3">
            <Heading level={2} size="title-3" id="email">
              Email address
            </Heading>
            <StatusLabel tone={account.email_verified ? 'positive' : 'attention'}>
              {account.email_verified ? 'Verified' : 'Not verified'}
            </StatusLabel>
          </div>
          <EmailForm current={account.email} pending={account.pending_email} />
        </section>
        <section aria-labelledby="phone" className="border-t border-mineral pt-8">
          <div className="mb-4 flex max-w-md flex-wrap items-baseline justify-between gap-3">
            <Heading level={2} size="title-3" id="phone">
              Mobile number
            </Heading>
            <StatusLabel tone={account.phone_verified ? 'positive' : 'attention'}>
              {account.phone_verified ? 'Verified' : 'Not verified'}
            </StatusLabel>
          </div>
          {account.phone && <Text className="mb-4 tabular">{account.phone}</Text>}
          <div className="max-w-md">
            <VerifyPhone phone={account.phone_verified ? '' : (account.phone ?? '')} />
          </div>
        </section>
      </div>
    </>
  );
}

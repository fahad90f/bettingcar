import { ContactForm } from '@/components/help/contact-form';
import { GuidePage } from '@/components/help/guide-page';
import { TextLink } from '@/components/ui/link';
import { brand } from '@/config/market';
import { pageMetadata } from '@/lib/metadata';
import { routes } from '@/lib/routes';
import { getSession } from '@/lib/session';

const lead = 'Send the support team a question. We reply by email.';

export const metadata = pageMetadata({
  title: 'Contact us',
  description: lead,
  path: routes.helpContact,
});

export default async function ContactPage() {
  const session = await getSession();
  const user = session.state === 'signed_in' ? session.user : null;
  return (
    <GuidePage
      path={routes.helpContact}
      title="Contact us"
      lead={lead}
      after={
        <div className="mt-8">
          <ContactForm name={user?.display_name} email={user?.email} />
        </div>
      }
    >
      <p>
        About a sale you are part of? Use the messages on its page, so that everything stays with
        the case. To ask the seller something about a car, use the Questions section of its lot
        page. You can also write to{' '}
        <TextLink href={`mailto:${brand.support_email}`}>{brand.support_email}</TextLink>.
      </p>
    </GuidePage>
  );
}

import NextLink from 'next/link';
import { PageHeader, Section } from '@/components/layout/page-header';
import { Text } from '@/components/ui/typography';
import { routes } from '@/lib/routes';

/** Local tools. Add an entry here when a new page is created under /dev. */
const tools = [
  {
    href: routes.devStyleguide,
    title: 'Styleguide',
    description: 'Design tokens, measured contrast, and every interface primitive in every state.',
  },
  {
    href: routes.devLot,
    title: 'Lot page preview',
    description:
      'The gallery, the Condition index and the content sections of the vehicle page, from fixture data, in every state.',
  },
  {
    href: routes.devBidding,
    title: 'Bidding panel',
    description:
      'Every state of the live bidding panel, and a simulated auction for walking the whole bid flow.',
  },
  {
    href: routes.devMailbox,
    title: 'Mailbox',
    description: 'Email and text messages captured locally instead of being sent.',
  },
  {
    href: routes.devAccounts,
    title: 'Demo accounts',
    description: 'Sign in as a seeded buyer, seller or member of staff.',
  },
];

export default function DevIndexPage() {
  return (
    <>
      <PageHeader
        eyebrow="Local environment"
        title="Developer tools"
        lead="These pages are served only when APP_ENV is local. Everywhere else they return the not-found page."
        size="content"
      />
      <Section size="content" className="pt-0">
        <ul className="border-t border-mineral">
          {tools.map((tool) => (
            <li key={tool.href} className="border-b border-mineral">
              <NextLink
                href={tool.href}
                className="group flex flex-col gap-1 py-5 sm:flex-row sm:items-baseline sm:gap-8"
              >
                <span className="font-serif text-title-3 font-semibold text-ink group-hover:text-green sm:w-56 sm:shrink-0">
                  {tool.title}
                </span>
                <Text as="span" tone="muted">
                  {tool.description}
                </Text>
              </NextLink>
            </li>
          ))}
        </ul>
      </Section>
    </>
  );
}

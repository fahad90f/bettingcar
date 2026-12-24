import NextLink from 'next/link';
import { helpPages } from '@/components/help/guide-page';
import { PageHeader } from '@/components/layout/page-header';
import { Container } from '@/components/ui/container';
import { Text } from '@/components/ui/typography';
import { pageMetadata } from '@/lib/metadata';
import { routes } from '@/lib/routes';

export const metadata = pageMetadata({
  title: 'Help',
  description: 'Guides to buying, selling, fees, inspections and resolving problems.',
  path: routes.help,
});

export default function HelpPage() {
  return (
    <>
      <PageHeader title="Help" lead="Guides for buyers and sellers, and a way to reach us." />
      <Container className="pb-section">
        <ul className="grid gap-x-gutter border-t border-mineral md:grid-cols-2">
          {helpPages.map((page) => (
            <li key={page.href} className="border-b border-mineral">
              <NextLink href={page.href} className="group block py-6">
                <span className="font-serif text-title-3 font-semibold text-ink group-hover:text-green">
                  {page.label}
                </span>
                <Text tone="muted" className="mt-1">
                  {page.summary}
                </Text>
              </NextLink>
            </li>
          ))}
        </ul>
      </Container>
    </>
  );
}

import type { ReactNode } from 'react';
import { PageHeader } from '@/components/layout/page-header';
import { Container } from '@/components/ui/container';
import { TextLink } from '@/components/ui/link';
import { Prose } from '@/components/ui/prose';
import { cn } from '@/lib/cn';
import { routes } from '@/lib/routes';

export const helpPages = [
  {
    href: routes.helpBuying,
    label: 'Buying guide',
    summary: 'From creating an account to collecting the car.',
  },
  {
    href: routes.helpSelling,
    label: 'Selling guide',
    summary: 'What to prepare, how review works and when you are paid.',
  },
  {
    href: routes.helpFees,
    label: 'Fees and calculator',
    summary: 'What a purchase costs in total, and what a sale leaves you.',
  },
  {
    href: routes.helpReserves,
    label: 'Reserves and extensions',
    summary: 'When a lot sells, and why the closing time can move.',
  },
  {
    href: routes.helpInspections,
    label: 'Inspections and condition',
    summary: 'What the Condition index shows, and what it cannot.',
  },
  {
    href: routes.helpVerificationLabels,
    label: 'Verification labels',
    summary: 'What staff checked for each label, and what they did not.',
  },
  {
    href: routes.helpDisputes,
    label: 'Problems and disputes',
    summary: 'What to do when something is not as described.',
  },
  {
    href: routes.helpContact,
    label: 'Contact us',
    summary: 'Send a question to the support team.',
  },
] as const;

export interface GuidePageProps {
  /** Path of this page, marked as the current one in the list beside it. */
  path: string;
  title: string;
  lead: string;
  /** Long-form HTML: headings, paragraphs, lists. */
  children: ReactNode;
  /** Shown under the text at full column width: a calculator, a form. */
  after?: ReactNode;
}

/** A help article with the list of the others beside it. */
export function GuidePage({ path, title, lead, children, after }: GuidePageProps) {
  return (
    <>
      <PageHeader
        breadcrumbs={[{ label: 'Help', href: routes.help }, { label: title }]}
        title={title}
        lead={lead}
      />
      <Container className="grid gap-x-gutter gap-y-12 pb-section lg:grid-cols-12">
        <div className="min-w-0 lg:col-span-8">
          <Prose>{children}</Prose>
          {after}
        </div>
        <nav aria-label="Help pages" className="lg:col-span-3 lg:col-start-10">
          <ul className="border-t border-mineral">
            {helpPages.map((page) => (
              <li key={page.href} className="border-b border-mineral">
                <TextLink
                  href={page.href}
                  variant="quiet"
                  aria-current={page.href === path ? 'page' : undefined}
                  className={cn('block py-3', page.href === path && 'font-semibold')}
                >
                  {page.label}
                </TextLink>
              </li>
            ))}
          </ul>
        </nav>
      </Container>
    </>
  );
}

import type { Metadata } from 'next';
import { PageHeader } from '@/components/layout/page-header';
import { Container } from '@/components/ui/container';
import { requestTime } from '@/lib/request-time';
import { routes } from '@/lib/routes';
import { ActionsChapter } from './_sections/actions';
import { BrandChapter } from './_sections/brand';
import { ColourChapter } from './_sections/colour';
import { DataChapter } from './_sections/data';
import { FeedbackChapter } from './_sections/feedback';
import { FormsChapter } from './_sections/forms';
import { LayoutChapter } from './_sections/layout';
import { MediaChapter } from './_sections/media';
import { NavigationChapter } from './_sections/navigation';
import { TypeChapter } from './_sections/type';

export const metadata: Metadata = {
  title: 'Styleguide',
  alternates: { canonical: routes.devStyleguide },
};

const chapters = [
  { id: 'brand', label: 'Wordmark' },
  { id: 'colour', label: 'Colour' },
  { id: 'type', label: 'Type' },
  { id: 'layout', label: 'Space and grid' },
  { id: 'actions', label: 'Buttons and links' },
  { id: 'forms', label: 'Forms' },
  { id: 'feedback', label: 'Status and messages' },
  { id: 'navigation', label: 'Navigation' },
  { id: 'data', label: 'Facts and figures' },
  { id: 'media', label: 'Photographs and lots' },
];

export default function StyleguidePage() {
  const now = requestTime();

  return (
    <>
      <PageHeader
        breadcrumbs={[{ label: 'Developer tools', href: routes.dev }, { label: 'Styleguide' }]}
        eyebrow="Design system"
        title="Styleguide"
        titleSize="display"
        lead="Tokens, measured contrast and every interface primitive in every state. If something is not here, it is not part of the system yet: add it here first."
      />
      <Container as="nav" aria-label="Styleguide chapters" className="pb-10">
        <ul className="flex flex-wrap gap-x-6 gap-y-2 text-small">
          {chapters.map((chapter) => (
            <li key={chapter.id}>
              <a
                href={`#${chapter.id}`}
                className="rounded-sm text-green underline decoration-1 underline-offset-[0.2em] hover:decoration-2"
              >
                {chapter.label}
              </a>
            </li>
          ))}
        </ul>
      </Container>

      <BrandChapter />
      <ColourChapter />
      <TypeChapter />
      <LayoutChapter />
      <ActionsChapter />
      <FormsChapter />
      <FeedbackChapter />
      <NavigationChapter />
      <DataChapter now={now} />
      <MediaChapter now={now} />
    </>
  );
}

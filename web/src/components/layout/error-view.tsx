'use client';

import { useEffect } from 'react';
import { Button } from '@/components/ui/button';
import { Container } from '@/components/ui/container';
import { LinkButton } from '@/components/ui/link';
import { Heading, Eyebrow, Text } from '@/components/ui/typography';
import { routes } from '@/lib/routes';

export interface ErrorViewProps {
  error: unknown;
  retry: () => void;
}

/** A server-rendered error arrives without its message, only this reference. */
function referenceOf(error: unknown): string | undefined {
  if (typeof error !== 'object' || error === null) return undefined;
  const { digest } = error as { digest?: unknown };
  return typeof digest === 'string' ? digest : undefined;
}

/**
 * The body of an error page, in the house style. Route segments re-export it from
 * their `error.tsx`. It never shows the error's message: that may carry internals.
 */
export function ErrorView({ error, retry }: ErrorViewProps) {
  useEffect(() => {
    console.error(error);
  }, [error]);

  const reference = referenceOf(error);

  return (
    <Container size="reading" className="py-section">
      <Eyebrow>Something went wrong</Eyebrow>
      <Heading level={1} className="mt-4">
        We could not load this page
      </Heading>
      <Text size="lead" tone="muted" className="mt-4">
        The problem is on our side and nothing you entered has been lost or submitted twice. Try
        again; if it keeps happening, the auction itself is unaffected and continues on the server.
      </Text>
      <div className="mt-8 flex flex-wrap gap-3">
        <Button onClick={retry}>Try again</Button>
        <LinkButton href={routes.home} variant="secondary">
          Go to the home page
        </LinkButton>
      </div>
      {reference && (
        <Text size="small" tone="muted" className="mt-8">
          Reference for support: <span className="font-mono text-ink">{reference}</span>
        </Text>
      )}
    </Container>
  );
}

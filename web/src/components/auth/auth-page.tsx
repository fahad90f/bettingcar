import type { ReactNode } from 'react';
import { Container } from '@/components/ui/container';
import { Heading, Text } from '@/components/ui/typography';

/** The narrow page every sign-in, recovery and verification step uses. */
export function AuthPage({
  title,
  lead,
  children,
}: {
  title: string;
  lead?: ReactNode;
  children: ReactNode;
}) {
  return (
    <Container className="py-10 lg:py-section">
      <div className="mx-auto w-full max-w-md">
        <Heading level={1} size="title-1">
          {title}
        </Heading>
        {lead && (
          <Text tone="muted" className="mt-3">
            {lead}
          </Text>
        )}
        <div className="mt-8">{children}</div>
      </div>
    </Container>
  );
}

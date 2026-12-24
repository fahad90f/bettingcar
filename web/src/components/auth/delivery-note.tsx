import { TextLink } from '@/components/ui/link';
import { Text } from '@/components/ui/typography';
import type { Schema } from '@/lib/api/types';
import { routes } from '@/lib/routes';

/** Says so when a message was kept on this computer instead of being sent. */
export function DeliveryNote({
  delivery,
  to,
}: {
  delivery: Schema<'MessageDelivery'>;
  to: string;
}) {
  if (delivery !== 'captured') return null;
  return (
    <Text size="small" tone="muted">
      Demonstration: nothing was sent. Read the message in the{' '}
      <TextLink href={`${routes.devMailbox}?to=${encodeURIComponent(to)}`}>local mailbox</TextLink>.
    </Text>
  );
}

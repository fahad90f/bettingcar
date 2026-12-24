import { Notice } from '@/components/ui/notice';
import { Text } from '@/components/ui/typography';
import { formatCount } from '@/lib/format';
import type { Concern } from './profile-decision.logic';

/** What a reviewer should know before deciding, or that there is nothing of the kind. */
export function ConcernList({ concerns, clear }: { concerns: readonly Concern[]; clear: string }) {
  if (concerns.length === 0) {
    return (
      <Text size="small" tone="muted">
        {clear}
      </Text>
    );
  }
  return (
    <Notice
      tone="attention"
      title={`${formatCount(concerns.length, 'thing')} to look at first`}
      className="w-full"
    >
      <ul className="flex list-disc flex-col gap-1 pl-5">
        {concerns.map((concern) => (
          <li key={concern.key}>
            {concern.text}
            {concern.blocks && ' The approval will be refused until this is put right.'}
          </li>
        ))}
      </ul>
    </Notice>
  );
}

import { StatusLabel } from '@/components/ui/status-label';
import { cn } from '@/lib/cn';
import { statusWord, type StatusKind, type StatusOf } from './status';

/** The status of a staff record as a word: `<RecordStatus kind="case" value={status} />`. */
export function RecordStatus<Kind extends StatusKind>({
  kind,
  value,
  className,
}: {
  kind: Kind;
  value: StatusOf<Kind>;
  className?: string;
}) {
  const { label, tone } = statusWord(kind, value);
  return (
    <StatusLabel tone={tone} className={cn('whitespace-normal', className)}>
      {label}
    </StatusLabel>
  );
}

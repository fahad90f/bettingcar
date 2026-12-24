import type { ReactNode } from 'react';

/**
 * Words somebody else wrote, set apart and kept exactly as they were: the seller's
 * description, a reporter's message, the reason given with a decision.
 */
export function Statement({
  label,
  children,
  empty = 'Nothing was written here.',
  note,
}: {
  label: ReactNode;
  children: string | null | undefined;
  empty?: string;
  note?: ReactNode;
}) {
  return (
    <div className="border-l-2 border-mineral pl-4">
      <p className="text-small text-graphite">{label}</p>
      {children ? (
        <p className="mt-1 max-w-prose text-body break-words whitespace-pre-line text-ink">
          {children}
        </p>
      ) : (
        <p className="mt-1 text-body text-graphite">{empty}</p>
      )}
      {note && <p className="mt-1 text-small text-graphite">{note}</p>}
    </div>
  );
}

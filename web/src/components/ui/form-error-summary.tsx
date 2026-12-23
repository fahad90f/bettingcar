'use client';

import { CircleAlert } from 'lucide-react';
import { useEffect, useRef } from 'react';
import { cn } from '@/lib/cn';
import { Icon } from './icon';

export interface FormErrorItem {
  message: string;
  /** The id of the control to jump to. Omit for errors that belong to no single field. */
  fieldId?: string;
}

export interface FormErrorSummaryProps {
  errors: readonly FormErrorItem[];
  title?: string;
  className?: string;
}

/**
 * The list of problems at the top of a form after a failed submit. It takes focus
 * when errors appear, so keyboard and screen-reader users land on it, and each entry
 * links to its field. Renders nothing while there are no errors.
 */
export function FormErrorSummary({
  errors,
  title = 'Check the following before continuing',
  className,
}: FormErrorSummaryProps) {
  const ref = useRef<HTMLDivElement>(null);
  const signature = errors.map((error) => `${error.fieldId ?? ''}:${error.message}`).join('|');

  useEffect(() => {
    if (signature) ref.current?.focus();
  }, [signature]);

  if (errors.length === 0) return null;

  return (
    <div
      ref={ref}
      role="alert"
      tabIndex={-1}
      className={cn(
        'flex gap-3 rounded-md border border-red-border bg-red-tint p-4 text-ink',
        className,
      )}
    >
      <Icon icon={CircleAlert} className="mt-0.5 text-red" />
      <div className="min-w-0">
        <p className="font-semibold">{title}</p>
        <ul className="mt-2 flex flex-col gap-1 text-small">
          {errors.map((error) => (
            <li key={`${error.fieldId ?? ''}:${error.message}`}>
              {error.fieldId ? (
                <a
                  href={`#${error.fieldId}`}
                  className="rounded-sm text-red underline decoration-1 underline-offset-[0.2em] hover:decoration-2"
                >
                  {error.message}
                </a>
              ) : (
                error.message
              )}
            </li>
          ))}
        </ul>
      </div>
    </div>
  );
}

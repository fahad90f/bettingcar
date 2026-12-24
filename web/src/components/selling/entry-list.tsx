'use client';

import { Plus } from 'lucide-react';
import { useId, useRef, useState, type ReactNode } from 'react';
import { announce } from '@/components/ui/announcer';
import { Button } from '@/components/ui/button';
import { FieldError } from '@/components/ui/field';
import { Icon } from '@/components/ui/icon';
import { ConfirmButton } from './confirm-button';
import { useDraft, useProblem } from './draft-context';
import { rowKey, type ListInputs, type ListName, type Row } from './listing-draft';

/** What the fields of one entry need to show it and to change it. */
export interface EntryContext<Name extends ListName> {
  row: Row<ListInputs[Name]>;
  /** Position in the list, from 1. */
  number: number;
  change: (changes: Partial<ListInputs[Name]>) => void;
  /** Error message and focus handlers of one field of this entry. */
  path: (field: string) => string;
}

export interface EntryListProps<Name extends ListName> {
  name: Name;
  /** One entry in the singular: "fault". */
  noun: string;
  /** Shown while there is none. */
  empty: ReactNode;
  addLabel: string;
  blank: ListInputs[Name];
  max: number;
  /** The entry in one line, while it is closed. */
  summary: (value: ListInputs[Name]) => ReactNode;
  /** The fields of an open entry. The first control takes focus when one is added. */
  children: (entry: EntryContext<Name>) => ReactNode;
}

/** Entries that are written one by one: faults, service records, disclosures. */
export function EntryList<Name extends ListName>({
  name,
  noun,
  empty,
  addLabel,
  blank,
  max,
  summary,
  children,
}: EntryListProps<Name>) {
  const { draft, state } = useDraft();
  const id = useId();
  const list = useRef<HTMLOListElement>(null);
  const addButton = useRef<HTMLButtonElement>(null);
  const rows: readonly Row<ListInputs[Name]>[] = state.rows[name];
  const [open, setOpen] = useState<ReadonlySet<string>>(new Set());

  const toggle = (key: string) =>
    setOpen((current) => {
      const next = new Set(current);
      if (!next.delete(key)) next.add(key);
      return next;
    });

  function add() {
    const row = { key: rowKey(), value: { ...blank } };
    draft.setRows(name, [...rows, row]);
    setOpen((current) => new Set(current).add(row.key));
    announce(`A new ${noun} is ready to fill in`);
    // After React has drawn it.
    requestAnimationFrame(() => {
      list.current
        ?.querySelector<HTMLElement>('li:last-of-type :is(input, textarea, [role=combobox])')
        ?.focus();
    });
  }

  function remove(row: Row<ListInputs[Name]>, number: number) {
    draft.setRows(
      name,
      rows.filter((entry) => entry !== row),
    );
    announce(`Removed ${noun} ${number}`);
    requestAnimationFrame(() => addButton.current?.focus());
  }

  const listError = state.errors[`${name}.list`];
  return (
    <div>
      {rows.length === 0 ? (
        <div className="border-y border-mineral py-5 text-graphite">{empty}</div>
      ) : (
        <ol ref={list} className="border-t border-mineral">
          {rows.map((row, index) => {
            const number = index + 1;
            const prefix = `${name}.${row.key}`;
            const wrong = Object.keys(state.errors).some((path) => path.startsWith(`${prefix}.`));
            const unfinished = state.unfinished.includes(prefix);
            const expanded = open.has(row.key) || wrong || unfinished;
            return (
              <li key={row.key} className="border-b border-mineral py-4">
                <div className="flex flex-wrap items-center justify-between gap-x-4 gap-y-2">
                  <div className="flex min-w-0 flex-1 basis-60 items-baseline gap-3">
                    <span className="shrink-0 text-small text-graphite tabular">{number}</span>
                    <div className="min-w-0 break-words" id={`${id}-${row.key}`}>
                      {unfinished ? (
                        <span className="text-graphite">Not finished, so not saved yet</span>
                      ) : (
                        summary(row.value)
                      )}
                    </div>
                  </div>
                  <div className="flex gap-2">
                    {/* An entry that still needs something stays open. */}
                    {!wrong && !unfinished && (
                      <Button
                        variant="secondary"
                        size="sm"
                        aria-expanded={expanded}
                        onClick={() => toggle(row.key)}
                      >
                        {expanded ? 'Close' : 'Edit'}
                        <span className="sr-only">
                          {' '}
                          {noun} {number}
                        </span>
                      </Button>
                    )}
                    <ConfirmButton
                      size="sm"
                      title={`Remove ${noun} ${number}?`}
                      description="It is taken out of your listing. You can write it again later."
                      confirm="Remove"
                      onConfirm={() => remove(row, number)}
                    >
                      Remove
                      <span className="sr-only">
                        {' '}
                        {noun} {number}
                      </span>
                    </ConfirmButton>
                  </div>
                </div>
                {expanded && (
                  <div
                    role="group"
                    aria-label={`${noun[0]?.toUpperCase()}${noun.slice(1)} ${number}`}
                    className="mt-5 flex flex-col gap-6 pb-3 sm:pl-6"
                  >
                    {children({
                      row,
                      number,
                      change: (changes) =>
                        draft.setRows(
                          name,
                          rows.map((entry) =>
                            entry === row
                              ? { ...entry, value: { ...entry.value, ...changes } }
                              : entry,
                          ),
                        ),
                      path: (field) => `${prefix}.${field}`,
                    })}
                  </div>
                )}
              </li>
            );
          })}
        </ol>
      )}
      {listError && (
        <div className="mt-3">
          <FieldError>{listError}</FieldError>
        </div>
      )}
      <Button
        ref={addButton}
        variant="secondary"
        className="mt-4"
        disabled={rows.length >= max}
        iconStart={<Icon icon={Plus} size="sm" />}
        onClick={add}
      >
        {addLabel}
      </Button>
    </div>
  );
}

/** Error and focus handling for one field of an entry. */
export function useEntryProblem(path: string) {
  const { state } = useDraft();
  return useProblem(path, state.errors[path]);
}

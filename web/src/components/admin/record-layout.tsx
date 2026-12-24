import type { ReactNode } from 'react';

/**
 * A staff record with what can be done about it beside it, where it stays in view. On
 * small screens the actions come first, under the heading, so that nobody has to scroll
 * past the record to find them.
 */
export function RecordLayout({ aside, children }: { aside: ReactNode; children: ReactNode }) {
  return (
    <div className="grid gap-x-gutter gap-y-10 xl:grid-cols-12">
      <div className="min-w-0 xl:order-last xl:col-span-4">
        <div className="flex flex-col gap-6 rounded-lg border border-mineral bg-surface p-5 xl:sticky xl:top-14 xl:max-h-[calc(100dvh-5rem)] xl:overflow-y-auto">
          {aside}
        </div>
      </div>
      <div className="min-w-0 xl:col-span-8">{children}</div>
    </div>
  );
}

/** One group inside the panel beside a record: a small heading and its content. */
export function AsideGroup({ title, children }: { title: string; children: ReactNode }) {
  return (
    <section
      aria-label={title}
      className="not-first:border-t not-first:border-mineral not-first:pt-5"
    >
      <h2 className="mb-3 text-small font-semibold text-ink">{title}</h2>
      <div className="flex flex-col items-start gap-3">{children}</div>
    </section>
  );
}

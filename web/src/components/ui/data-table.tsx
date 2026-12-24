import type { ReactNode } from 'react';
import { cn } from '@/lib/cn';

export interface DataTableColumn<Row> {
  /** Unique within the table. */
  id: string;
  /** Column heading. Also labels the value when rows are stacked on phones. */
  header: string;
  /** Renders the cell for one row. */
  cell: (row: Row) => ReactNode;
  /** Right-align and use tabular digits: money, counts, times. */
  numeric?: boolean;
  /** Hide the heading visually (for a column of actions). It is still announced. */
  hideHeader?: boolean;
  /**
   * The value that names the row. When rows are stacked on phones it stands first,
   * without its label, and the other values follow under it.
   */
  lead?: boolean;
  /** Classes for the column's header and cells, usually a width from 768px: `md:w-20`. */
  className?: string;
}

export interface DataTableProps<Row> {
  /** Names the table for assistive technology; shown above it unless `hideCaption`. */
  caption: string;
  hideCaption?: boolean;
  columns: readonly DataTableColumn<Row>[];
  rows: readonly Row[];
  rowKey: (row: Row) => string | number;
  /** Shown instead of the table body when there are no rows, usually an `<EmptyState>`. */
  empty?: ReactNode;
  /** Smaller type and tighter rows, for long ledgers and logs that people scan. */
  dense?: boolean;
  className?: string;
}

/*
 * Below 768px the table is restyled as a list of labelled rows. Changing `display`
 * on table elements makes some browsers drop their table semantics, so the roles are
 * stated explicitly and survive the restyling. The lint rules below object to roles
 * that repeat an element's own; here that repetition is the point.
 */
/* eslint-disable jsx-a11y/no-redundant-roles, jsx-a11y/no-interactive-element-to-noninteractive-role */

/** A table that becomes a stack of labelled rows on phones. */
export function DataTable<Row>({
  caption,
  hideCaption = false,
  columns,
  rows,
  rowKey,
  empty,
  dense = false,
  className,
}: DataTableProps<Row>) {
  if (rows.length === 0 && empty) return <>{empty}</>;

  return (
    <table role="table" className={cn('w-full border-collapse text-left max-md:block', className)}>
      <caption
        className={cn(
          'pb-3 text-left text-small font-semibold text-ink max-md:block',
          hideCaption && 'sr-only',
        )}
      >
        {caption}
      </caption>
      <thead role="rowgroup" className="max-md:sr-only">
        <tr role="row" className="border-b border-control">
          {columns.map((column) => (
            <th
              key={column.id}
              role="columnheader"
              scope="col"
              className={cn(
                'px-3 py-2.5 text-small font-semibold text-graphite first:pl-0 last:pr-0',
                column.numeric && 'text-right',
                column.className,
              )}
            >
              {column.hideHeader ? <span className="sr-only">{column.header}</span> : column.header}
            </th>
          ))}
        </tr>
      </thead>
      <tbody role="rowgroup" className="max-md:block">
        {rows.map((row) => (
          <tr
            key={rowKey(row)}
            role="row"
            className="border-b border-mineral max-md:block max-md:py-3"
          >
            {columns.map((column) => (
              <td
                key={column.id}
                role="cell"
                className={cn(
                  'px-3 align-top text-ink first:pl-0 last:pr-0',
                  dense ? 'py-2 text-small' : 'py-3 text-body',
                  'max-md:flex max-md:items-baseline max-md:justify-between max-md:gap-4 max-md:px-0 max-md:py-1',
                  column.lead && 'max-md:pb-2',
                  column.numeric && 'tabular md:text-right',
                  column.className,
                )}
              >
                {/* Visual label for the stacked layout; the column header already names the cell. */}
                {!column.hideHeader && !column.lead && (
                  <span aria-hidden="true" className="shrink-0 text-small text-graphite md:hidden">
                    {column.header}
                  </span>
                )}
                <span className={cn('min-w-0', !column.lead && 'max-md:text-right')}>
                  {column.cell(row)}
                </span>
              </td>
            ))}
          </tr>
        ))}
      </tbody>
    </table>
  );
}

import type { ReactNode } from 'react';
import { DataTable, type DataTableColumn } from '@/components/ui/data-table';
import { EmptyState } from '@/components/ui/empty-state';
import { Pagination } from '@/components/ui/pagination';
import type { Schema } from '@/lib/api/types';
import { formatCount } from '@/lib/format';
import type { SearchParams } from './list-query.logic';

/** A page of records: how many there are, the table, and the way to the other pages. */
export function RecordList<Row>({
  caption,
  noun,
  nouns,
  order,
  columns,
  list,
  rowKey,
  pathname,
  searchParams,
  empty,
  dense = false,
}: {
  /** Names the table for assistive technology. */
  caption: string;
  /** "seller", counted as "12 sellers". */
  noun: string;
  nouns?: string;
  /** The order of the list in words: "Oldest first". */
  order?: string;
  columns: readonly DataTableColumn<Row>[];
  list: { items: readonly Row[]; page: Schema<'PageInfo'> };
  rowKey: (row: Row) => string | number;
  pathname: string;
  searchParams: SearchParams;
  empty: { title: string; text: ReactNode };
  dense?: boolean;
}) {
  const { items, page } = list;
  return (
    <>
      <p role="status" className="mb-3 text-small text-graphite tabular">
        {formatCount(page.total, noun, nouns)}
        {order && page.total > 1 && `. ${order}.`}
      </p>
      <DataTable
        caption={caption}
        hideCaption
        columns={columns}
        rows={items}
        rowKey={rowKey}
        dense={dense}
        empty={<EmptyState title={empty.title}>{empty.text}</EmptyState>}
      />
      <Pagination
        page={page.page}
        totalPages={page.total_pages}
        pathname={pathname}
        searchParams={searchParams}
        label={`Pages of ${caption.toLowerCase()}`}
        className="mt-6"
      />
    </>
  );
}

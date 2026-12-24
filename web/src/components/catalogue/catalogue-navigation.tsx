'use client';

import { useRouter } from 'next/navigation';
import {
  createContext,
  use,
  useCallback,
  useMemo,
  useOptimistic,
  useTransition,
  type ReactNode,
} from 'react';
import { cn } from '@/lib/cn';
import { catalogueHref, type CatalogueQuery } from './catalogue-query.logic';

interface CatalogueNavigation {
  /** The query on screen, or the one being loaded. */
  query: CatalogueQuery;
  pending: boolean;
  /** Shows another query. The address changes; the scroll position does not. */
  show: (next: CatalogueQuery) => void;
}

const Context = createContext<CatalogueNavigation | null>(null);

export function useCatalogue(): CatalogueNavigation {
  const value = use(Context);
  if (!value) throw new Error('Catalogue controls must be rendered inside <CatalogueProvider>');
  return value;
}

/**
 * Lets the filters, the sort and the list of active filters change the same query. The
 * address bar is the only place the query is kept: what is shown here is what a shared
 * link would show.
 */
export function CatalogueProvider({
  pathname,
  query,
  children,
}: {
  pathname: string;
  query: CatalogueQuery;
  children: ReactNode;
}) {
  const router = useRouter();
  const [pending, startTransition] = useTransition();
  const [shown, setShown] = useOptimistic(query);

  const show = useCallback(
    (next: CatalogueQuery) => {
      startTransition(() => {
        setShown(next);
        router.push(catalogueHref(pathname, next), { scroll: false });
      });
    },
    [pathname, router, setShown],
  );

  const value = useMemo(() => ({ query: shown, pending, show }), [shown, pending, show]);
  return <Context value={value}>{children}</Context>;
}

/** The results, marked busy while another query is on its way. */
export function CatalogueResults({
  className,
  children,
}: {
  className?: string;
  children: ReactNode;
}) {
  const { pending } = useCatalogue();
  return (
    <div
      aria-busy={pending}
      className={cn('transition-opacity', pending && 'opacity-60', className)}
    >
      {children}
    </div>
  );
}

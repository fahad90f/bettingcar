'use client';

import { useRouter } from 'next/navigation';
import { useTransition } from 'react';
import { Button } from '@/components/ui/button';

/** Reads the record again. Staff pages show one moment; this fetches the next one. */
export function RefreshButton({ label = 'Refresh' }: { label?: string }) {
  const router = useRouter();
  const [busy, startTransition] = useTransition();
  return (
    <Button
      variant="secondary"
      size="sm"
      loading={busy}
      loadingLabel="Refreshing"
      onClick={() => startTransition(() => router.refresh())}
    >
      {label}
    </Button>
  );
}

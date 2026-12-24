'use client';

import { FileText } from 'lucide-react';
import { useState } from 'react';
import { Button } from '@/components/ui/button';
import { Icon } from '@/components/ui/icon';
import { api, isApiError, unwrap } from '@/lib/api/client';

/**
 * Opens a private file through a link that works for a few minutes. The link is asked
 * for on the click, so none is ever part of the page.
 */
export function EvidenceLink({
  assetId,
  children = 'Open the evidence',
}: {
  assetId: string;
  children?: string;
}) {
  const [busy, setBusy] = useState(false);
  const [failure, setFailure] = useState<string | null>(null);
  return (
    <div>
      <Button
        variant="quiet"
        size="sm"
        className="-ml-3"
        iconStart={<Icon icon={FileText} size="sm" />}
        loading={busy}
        loadingLabel="Preparing the file"
        onClick={async () => {
          setBusy(true);
          setFailure(null);
          try {
            const access = await unwrap(
              api.GET('/v1/media/{asset_id}/access', { params: { path: { asset_id: assetId } } }),
            );
            window.open(access.url, '_blank', 'noopener,noreferrer');
          } catch (error) {
            setFailure((isApiError(error) && error.detail) || 'The file could not be opened.');
          } finally {
            setBusy(false);
          }
        }}
      >
        {children}
      </Button>
      {failure && (
        <p role="alert" className="text-small text-red">
          {failure}
        </p>
      )}
    </div>
  );
}

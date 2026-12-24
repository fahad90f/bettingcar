'use client';

import { Bookmark, BookmarkCheck } from 'lucide-react';
import NextLink from 'next/link';
import { useState } from 'react';
import { announce } from '@/components/ui/announcer';
import { Button } from '@/components/ui/button';
import { Icon } from '@/components/ui/icon';
import { IconButton } from '@/components/ui/icon-button';
import { LinkButton } from '@/components/ui/link';
import { toast } from '@/components/ui/toast';
import { api, isApiError, unwrap } from '@/lib/api/client';
import { cn } from '@/lib/cn';
import { signInPath } from '@/lib/routes';

export interface WatchButtonProps {
  auctionId: string;
  title: string;
  /** Null for a visitor: saving needs an account. */
  watching: boolean | null;
  /** Where signing in returns to. */
  returnTo: string;
  /** `icon` over a photograph, `button` with words beside other actions. */
  variant?: 'icon' | 'button';
  className?: string;
}

/** Saves a lot to the watchlist or removes it. A visitor is taken to sign in and back. */
export function WatchButton({
  auctionId,
  title,
  watching: initial,
  returnTo,
  variant = 'icon',
  className,
}: WatchButtonProps) {
  const [watching, setWatching] = useState(initial ?? false);
  const [busy, setBusy] = useState(false);

  if (initial === null) {
    const label = `Sign in to save ${title}`;
    return variant === 'button' ? (
      <LinkButton
        href={signInPath(returnTo)}
        variant="secondary"
        iconStart={<Icon icon={Bookmark} />}
        className={className}
      >
        Sign in to save
      </LinkButton>
    ) : (
      <NextLink
        href={signInPath(returnTo)}
        aria-label={label}
        title={label}
        className={cn(
          'inline-flex size-10 items-center justify-center rounded-md border border-control bg-surface text-ink hover:border-ink hover:bg-sunken pointer-coarse:size-11',
          className,
        )}
      >
        <Icon icon={Bookmark} />
      </NextLink>
    );
  }

  async function toggle() {
    const next = !watching;
    setBusy(true);
    setWatching(next);
    try {
      const params = { params: { path: { auction_id: auctionId } } };
      if (next) await unwrap(api.PUT('/v1/me/watchlist/{auction_id}', params));
      else await unwrap(api.DELETE('/v1/me/watchlist/{auction_id}', params));
      announce(next ? `${title} saved to your watchlist` : `${title} removed from your watchlist`);
    } catch (error) {
      setWatching(!next);
      toast({
        tone: 'attention',
        title: next ? 'The lot was not saved' : 'The lot was not removed',
        description: (isApiError(error) && error.detail) || 'Check your connection and try again.',
      });
    } finally {
      setBusy(false);
    }
  }

  const icon = <Icon icon={watching ? BookmarkCheck : Bookmark} />;
  return variant === 'button' ? (
    <Button
      variant="secondary"
      iconStart={icon}
      aria-pressed={watching}
      disabled={busy}
      onClick={toggle}
      className={className}
    >
      {watching ? 'Saved' : 'Save lot'}
    </Button>
  ) : (
    <IconButton
      variant="secondary"
      label={watching ? `Remove ${title} from your watchlist` : `Save ${title} to your watchlist`}
      aria-pressed={watching}
      disabled={busy}
      onClick={toggle}
      className={className}
    >
      {icon}
    </IconButton>
  );
}

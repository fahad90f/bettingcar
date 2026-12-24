'use client';

import { useRouter } from 'next/navigation';
import { useEffect, useState, useTransition } from 'react';
import { Button } from '@/components/ui/button';
import {
  AlertDialog,
  AlertDialogAction,
  AlertDialogCancel,
  AlertDialogContent,
  DialogFooter,
} from '@/components/ui/dialog';
import { sellingListingPath } from '@/lib/routes';
import { useDraft } from './draft-context';
import { forgetDraft } from './draft-registry';
import { saveWords } from './save-state.logic';

/** The link a plain click on `event` would follow within this tab, if any. */
function followedLink(event: MouseEvent): URL | null {
  if (event.defaultPrevented || event.button !== 0) return null;
  if (event.metaKey || event.ctrlKey || event.shiftKey || event.altKey) return null;
  const link = event.target instanceof Element ? event.target.closest('a[href]') : null;
  if (!(link instanceof HTMLAnchorElement)) return null;
  if ((link.target && link.target !== '_self') || link.hasAttribute('download')) return null;
  const url = new URL(link.href);
  const here = window.location;
  if (url.origin !== here.origin) return null;
  if (url.pathname === here.pathname && url.search === here.search) return null;
  return url;
}

/**
 * Stores what was typed before a link is followed. Between the steps of the form
 * nothing is ever lost; when somebody leaves the form with input that could not be
 * saved, they are asked first. Closing the tab is covered by the browser's own question.
 */
export function LeaveGuard({ listingId }: { listingId: string }) {
  const { draft, state } = useDraft();
  const router = useRouter();
  const [leavingTo, setLeavingTo] = useState<string | null>(null);
  const [, startNavigation] = useTransition();

  useEffect(() => {
    const beforeUnload = (event: BeforeUnloadEvent) => {
      if (!draft.unsaved) return;
      void draft.flush();
      event.preventDefault();
    };
    const click = async (event: MouseEvent) => {
      if (!draft.unsaved) return;
      const url = followedLink(event);
      if (!url) return;
      event.preventDefault();
      event.stopImmediatePropagation();
      const target = `${url.pathname}${url.search}${url.hash}`;
      const stored = await draft.flush();
      const withinForm = url.pathname.startsWith(`${sellingListingPath(listingId)}/edit/`);
      if (draft.snapshot().phase === 'conflict') return;
      if (stored || withinForm) startNavigation(() => router.push(target));
      else setLeavingTo(target);
    };
    window.addEventListener('beforeunload', beforeUnload);
    document.addEventListener('click', click, { capture: true });
    return () => {
      window.removeEventListener('beforeunload', beforeUnload);
      document.removeEventListener('click', click, { capture: true });
    };
  }, [draft, listingId, router]);

  return (
    <AlertDialog
      open={leavingTo !== null}
      onOpenChange={(open) => {
        if (!open) setLeavingTo(null);
      }}
    >
      <AlertDialogContent
        title="Leave without saving?"
        description={
          draft.uploading
            ? 'A file is still being sent. If you leave the form now it may not arrive.'
            : `${saveWords(state).text}. If you leave now, that input is lost.`
        }
      >
        <DialogFooter>
          <AlertDialogCancel asChild>
            <Button variant="secondary">Stay on this page</Button>
          </AlertDialogCancel>
          <AlertDialogAction asChild>
            <Button
              variant="danger"
              onClick={() => {
                const target = leavingTo;
                forgetDraft(listingId);
                if (target) startNavigation(() => router.push(target));
              }}
            >
              Leave without saving
            </Button>
          </AlertDialogAction>
        </DialogFooter>
      </AlertDialogContent>
    </AlertDialog>
  );
}

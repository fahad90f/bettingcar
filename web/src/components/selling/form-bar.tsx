'use client';

import { ArrowLeft, ArrowRight } from 'lucide-react';
import { useEffect, useRef } from 'react';
import { announce } from '@/components/ui/announcer';
import { Button } from '@/components/ui/button';
import { Icon } from '@/components/ui/icon';
import { LinkButton, TextLink } from '@/components/ui/link';
import { cn } from '@/lib/cn';
import { sellingListingStepPath, signInPath } from '@/lib/routes';
import { useDraft } from './draft-context';
import { neighbours, stepWords, type ListingStep } from './listing-steps.logic';
import { saveWords } from './save-state.logic';

const tones = {
  quiet: 'text-graphite',
  attention: 'text-amber',
  error: 'text-red',
} as const;

/**
 * Says whether what was typed is stored. A failure is spoken at once; a success only
 * after a failure or for the first time, so that a screen reader is not interrupted
 * every time somebody pauses.
 */
export function SaveState({ className }: { className?: string }) {
  const { draft, state, step } = useDraft();
  const words = saveWords(state);
  const spoken = useRef<'saved' | 'problem' | null>(null);
  useEffect(() => {
    if (words.tone !== 'quiet') {
      spoken.current = 'problem';
      announce(words.text, words.action ? 'assertive' : 'polite');
    } else if (state.phase === 'saved' && spoken.current !== 'saved') {
      spoken.current = 'saved';
      announce('Your changes are saved');
    }
  }, [words.tone, words.text, words.action, state.phase]);

  return (
    <p
      data-save-state={state.phase}
      className={cn(
        'flex flex-wrap items-center gap-x-3 gap-y-1 text-small font-medium',
        tones[words.tone],
        className,
      )}
    >
      <span className="tabular">{words.text}</span>
      {words.action === 'sign_in' && (
        <TextLink href={signInPath(sellingListingStepPath(state.listing.id, step))} external>
          Sign in again
        </TextLink>
      )}
      {(words.action === 'retry' || words.action === 'sign_in') && (
        <Button size="sm" variant="secondary" onClick={draft.retry}>
          Try again
        </Button>
      )}
    </p>
  );
}

/** The foot of every step: the way back and on, and the state of saving, always in view. */
export function FormBar({
  listingId,
  readOnly = false,
  className,
}: {
  listingId: string;
  /** Nothing can be typed, so there is nothing to say about saving. */
  readOnly?: boolean;
  className?: string;
}) {
  const { step, draft, state } = useDraft();
  const saving = !readOnly || draft.unsaved;
  const { previous, next } = neighbours(step);
  const nameOf = (entry: ListingStep) => stepWords(entry, !state.listing.actions.edit).label;
  return (
    <div
      className={cn(
        'sticky bottom-0 z-sticky flex flex-wrap items-center justify-between gap-x-4 gap-y-2 border-t border-control bg-page py-3',
        className,
      )}
    >
      {saving && <SaveState className="w-full sm:order-2 sm:w-auto" />}
      {previous && (
        <LinkButton
          href={sellingListingStepPath(listingId, previous.id)}
          variant="secondary"
          className="sm:order-1"
          iconStart={<Icon icon={ArrowLeft} size="sm" />}
        >
          <span className="sr-only sm:not-sr-only">{nameOf(previous)}</span>
          <span aria-hidden="true" className="sm:hidden">
            Back
          </span>
        </LinkButton>
      )}
      {next && (
        <LinkButton
          href={sellingListingStepPath(listingId, next.id)}
          className="ml-auto sm:order-3 sm:ml-0"
          iconEnd={<Icon icon={ArrowRight} size="sm" />}
        >
          <span className="sr-only sm:not-sr-only">{nameOf(next)}</span>
          <span aria-hidden="true" className="sm:hidden">
            Next
          </span>
        </LinkButton>
      )}
    </div>
  );
}

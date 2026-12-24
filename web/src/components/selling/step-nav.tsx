'use client';

import NextLink from 'next/link';
import { Check, ChevronDown, TriangleAlert } from 'lucide-react';
import { useState } from 'react';
import { Icon } from '@/components/ui/icon';
import { cn } from '@/lib/cn';
import { formatCount } from '@/lib/format';
import { sellingListingStepPath } from '@/lib/routes';
import { useDraft } from './draft-context';
import {
  listingSteps,
  requestsFor,
  stepStates,
  stepStateWords,
  stepWords,
  type OptionalContent,
  type StepState,
} from './listing-steps.logic';
import type { DraftSnapshot } from './listing-draft';

/** What the optional steps hold, with what has been typed but not saved yet. */
export function draftContent(state: DraftSnapshot): OptionalContent {
  const typed = (path: string, stored: string | null) => {
    const input = state.inputs[path];
    return typeof input === 'string' ? input.trim() || null : stored;
  };
  const byStaff = (entries: readonly { source: string }[]) =>
    entries.filter((entry) => entry.source !== 'seller_statement').length;
  const { listing, rows } = state;
  return {
    findings: rows.findings.length + byStaff(listing.findings),
    service_records: rows.service_records.length + byStaff(listing.service_records),
    known_faults_summary: typed(
      'history.known_faults_summary',
      listing.history.known_faults_summary,
    ),
    service_history_summary: typed(
      'history.service_history_summary',
      listing.history.service_history_summary,
    ),
  };
}

function Marker({
  state,
  number,
  current,
  requested,
}: {
  state: StepState;
  number: number;
  current: boolean;
  /** The reviewer asked for a change here: a filled-in step is not done then. */
  requested: boolean;
}) {
  const complete = state.kind === 'complete' && !requested;
  return (
    <span
      aria-hidden="true"
      className={cn(
        'grid size-6 shrink-0 place-items-center rounded-full border text-micro font-semibold tabular',
        complete
          ? 'border-green bg-green text-on-inverse'
          : requested
            ? 'border-amber-border bg-amber-tint text-amber'
            : current
              ? 'border-green bg-surface text-green'
              : 'border-control bg-surface text-graphite',
      )}
    >
      {complete ? (
        <Icon icon={Check} size="sm" />
      ) : requested ? (
        <Icon icon={TriangleAlert} size="sm" />
      ) : (
        number
      )}
    </span>
  );
}

/**
 * The steps of the listing form, in any order. Beside the form from the lg breakpoint;
 * on smaller screens one line that opens.
 */
export function StepNav({ listingId, className }: { listingId: string; className?: string }) {
  const { state, step } = useDraft();
  const [open, setOpen] = useState(false);
  const states = stepStates(state.completeness, draftContent(state));
  const index = listingSteps.findIndex((entry) => entry.id === step);
  const requestedHere = requestsFor(state.listing, step).length;
  return (
    <nav aria-label="Steps of this listing" className={cn('mb-8 lg:mb-0', className)}>
      <button
        type="button"
        aria-expanded={open}
        aria-controls="listing-steps"
        onClick={() => setOpen(!open)}
        className="flex min-h-11 w-full items-center justify-between gap-3 border-y border-mineral py-2 text-left text-small lg:hidden"
      >
        <span>
          <span className="text-graphite tabular">
            Step {index + 1} of {listingSteps.length}
          </span>
          <span className="block font-medium text-ink">
            {requestedHere > 0 && states[step].kind === 'complete'
              ? `${formatCount(requestedHere, 'change')} requested`
              : stepStateWords(states[step])}
          </span>
        </span>
        <span className="flex items-center gap-1.5 font-medium text-green">
          {open ? 'Hide steps' : 'All steps'}
          <Icon
            icon={ChevronDown}
            size="sm"
            className={cn('transition-transform duration-base', open && 'rotate-180')}
          />
        </span>
      </button>
      <ol
        id="listing-steps"
        className={cn(
          'flex-col lg:sticky lg:top-24 lg:flex lg:border-l lg:border-mineral lg:pl-6',
          open ? 'flex border-b border-mineral py-2' : 'hidden',
        )}
      >
        {listingSteps.map((entry, position) => {
          const current = entry.id === step;
          const entryState = states[entry.id];
          const requests = requestsFor(state.listing, entry.id).length;
          return (
            <li key={entry.id}>
              <NextLink
                href={sellingListingStepPath(listingId, entry.id)}
                aria-current={current ? 'step' : undefined}
                className="group flex items-start gap-3 rounded-sm py-1.5"
              >
                <Marker
                  state={entryState}
                  number={position + 1}
                  current={current}
                  requested={requests > 0}
                />
                <span className="min-w-0 pt-0.5">
                  <span
                    className={cn(
                      'block text-small text-ink group-hover:underline group-hover:underline-offset-[0.2em]',
                      current && 'font-semibold',
                    )}
                  >
                    {stepWords(entry, !state.listing.actions.edit).label}
                  </span>
                  <span
                    className={cn(
                      'block text-small text-graphite',
                      entryState.kind === 'complete' && 'sr-only',
                    )}
                  >
                    {stepStateWords(entryState)}
                  </span>
                  {requests > 0 && (
                    <span className="block text-small text-amber">
                      {formatCount(requests, 'change')} requested
                    </span>
                  )}
                </span>
              </NextLink>
            </li>
          );
        })}
      </ol>
    </nav>
  );
}

'use client';

import {
  createContext,
  use,
  useCallback,
  useMemo,
  useState,
  useSyncExternalStore,
  type ReactNode,
} from 'react';
import type { DraftSnapshot, ListingDraft, PatchSection } from './listing-draft';
import { fieldProblem, storedInput, type Entered } from './listing-fields.logic';
import type { StepId } from './listing-steps.logic';

interface Focused {
  path: string;
  /** Whether the field already had a problem when the person entered it. */
  hadProblem: boolean;
}

interface DraftContextValue {
  draft: ListingDraft;
  step: StepId;
  focused: Focused | null;
  setFocused: (focused: Focused | null) => void;
}

const DraftContext = createContext<DraftContextValue | null>(null);

export function DraftProvider({
  draft,
  step,
  children,
}: {
  draft: ListingDraft;
  step: StepId;
  children: ReactNode;
}) {
  const [focused, setFocused] = useState<Focused | null>(null);
  const value = useMemo(() => ({ draft, step, focused, setFocused }), [draft, step, focused]);
  return <DraftContext value={value}>{children}</DraftContext>;
}

function useDraftContext(): DraftContextValue {
  const value = use(DraftContext);
  if (!value) throw new Error('This belongs inside a <ListingEditor>.');
  return value;
}

/** The listing being written, and its state as it changes. */
export function useDraft(): { draft: ListingDraft; state: DraftSnapshot; step: StepId } {
  const { draft, step } = useDraftContext();
  const state = useSyncExternalStore(draft.subscribe, draft.snapshot, draft.snapshot);
  return { draft, state, step };
}

/**
 * Shows a problem once the person has left the field, not while they are still typing
 * the rest of it. A field that was entered to be corrected keeps its message.
 */
export function useProblem(path: string, problem: string | undefined) {
  const { focused, setFocused } = useDraftContext();
  const beingWritten = focused?.path === path && !focused.hadProblem;
  return {
    error: beingWritten ? undefined : problem,
    onFocus: () => setFocused({ path, hadProblem: problem !== undefined }),
    onBlur: () => setFocused(null),
  };
}

export interface FieldBinding {
  /** Names the control, so that a link can lead to it. */
  id: string;
  /** What stands in the field now. */
  input: unknown;
  text: string;
  error: string | undefined;
  enter: (input: unknown, result: Entered) => void;
  /** To spread on the control: its problem waits until the person has left it. */
  focus: { onFocus: () => void; onBlur: () => void };
}

/** Connects one field of the listing form with the draft. */
export function useField(section: PatchSection, field: string): FieldBinding {
  const { draft, state } = useDraft();
  const path = `${section}.${field}`;
  const input =
    path in state.inputs ? state.inputs[path] : storedInput(state.listing, section, field);
  const { error, ...focus } = useProblem(path, fieldProblem(state, section, field, input));
  const enter = useCallback(
    (next: unknown, result: Entered) => draft.enter(section, field, next, result),
    [draft, section, field],
  );
  return {
    id: `${section}-${field}`,
    input,
    text: typeof input === 'string' ? input : '',
    error,
    enter,
    focus,
  };
}

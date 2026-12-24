/* What the form says about saving: one calm sentence, whatever the state. */
import { formatCount, formatTime } from '@/lib/format';
import type { DraftSnapshot } from './listing-draft';

export interface SaveWords {
  tone: 'quiet' | 'attention' | 'error';
  text: string;
  /** What the person can do about it. */
  action?: 'retry' | 'sign_in' | 'choose';
}

type State = Pick<
  DraftSnapshot,
  'phase' | 'savedAt' | 'problem' | 'errors' | 'unfinished' | 'uploads'
>;

export function saveWords(state: State): SaveWords {
  const sending = state.uploads.filter((upload) => upload.error === null).length;
  switch (state.phase) {
    case 'failed':
      return { tone: 'error', text: 'Not saved: check your connection', action: 'retry' };
    case 'signed_out':
      return { tone: 'error', text: 'Not saved: you have been signed out', action: 'sign_in' };
    case 'conflict':
      return {
        tone: 'attention',
        text: 'Not saved: this listing was changed somewhere else',
        action: 'choose',
      };
    case 'locked':
      return {
        tone: 'error',
        text: `Not saved: ${state.problem ?? 'this listing can no longer be changed.'}`,
      };
    default:
  }
  if (sending > 0) return { tone: 'quiet', text: `Sending ${formatCount(sending, 'file')}` };
  if (state.phase === 'pending' || state.phase === 'saving') {
    return { tone: 'quiet', text: 'Saving' };
  }
  const errors = Object.keys(state.errors).length;
  if (errors > 0) {
    return { tone: 'error', text: `${formatCount(errors, 'field')} not saved: see the message` };
  }
  if (state.unfinished.length > 0) {
    return {
      tone: 'attention',
      text: `${formatCount(state.unfinished.length, 'entry', 'entries')} not saved: not finished yet`,
    };
  }
  return {
    tone: 'quiet',
    text: state.savedAt ? `Saved ${formatTime(state.savedAt)}` : 'Changes are saved as you go',
  };
}

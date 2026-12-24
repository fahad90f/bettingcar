import { describe, expect, it } from 'vitest';
import { saveWords } from './save-state.logic';

const quiet = {
  phase: 'idle',
  savedAt: null,
  problem: null,
  errors: {},
  unfinished: [],
  uploads: [],
} as const;
const upload = { id: '1', place: 'odometer', name: 'a.jpg', stage: 'sending' } as const;

describe('saveWords', () => {
  it('stays calm while things go well', () => {
    expect(saveWords(quiet).text).toBe('Changes are saved as you go');
    expect(saveWords({ ...quiet, phase: 'saving' }).text).toBe('Saving');
    expect(saveWords({ ...quiet, phase: 'saved', savedAt: '2026-12-24T09:02:00Z' })).toEqual({
      tone: 'quiet',
      text: 'Saved 14:02 PKT',
    });
  });

  it('says what did not get through, and what to do', () => {
    expect(saveWords({ ...quiet, phase: 'failed' })).toMatchObject({
      text: 'Not saved: check your connection',
      action: 'retry',
    });
    expect(saveWords({ ...quiet, phase: 'signed_out' }).action).toBe('sign_in');
    expect(saveWords({ ...quiet, phase: 'conflict' }).action).toBe('choose');
  });

  it('never calls everything saved while something is not', () => {
    const saved = { ...quiet, phase: 'refused', savedAt: '2026-12-24T09:02:00Z' } as const;
    expect(saveWords({ ...saved, errors: { 'specification.year': 'No.' } }).text).toBe(
      '1 field not saved: see the message',
    );
    expect(
      saveWords({ ...quiet, phase: 'saved', unfinished: ['findings.a', 'findings.b'] }).text,
    ).toBe('2 entries not saved: not finished yet');
    expect(saveWords({ ...quiet, uploads: [{ ...upload, error: null }] }).text).toBe(
      'Sending 1 file',
    );
    expect(saveWords({ ...quiet, uploads: [{ ...upload, error: 'Too large.' }] }).tone).toBe(
      'quiet',
    );
  });
});

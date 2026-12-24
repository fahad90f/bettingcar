import { describe, expect, it } from 'vitest';
import { photoSlots } from '@/config/market';
import { completeness } from '@/test/fixtures/listing';
import {
  findStep,
  listingSteps,
  missingByStep,
  missingWords,
  neighbours,
  resumeStep,
  stepOfSection,
  stepStates,
  stepStateWords,
  stepWords,
} from './listing-steps.logic';

const nothing = {
  findings: 0,
  known_faults_summary: null,
  service_records: 0,
  service_history_summary: null,
};

describe('missingByStep', () => {
  it('puts each missing item on the step that has its field', () => {
    const missing = missingByStep(
      completeness({
        authority: ['authority_to_sell', 'ownership_document', 'authority_document'],
        history: [
          'lien_status',
          'disclosures.lien',
          'service_history_summary',
          'known_faults_summary',
        ],
        photos: ['odometer'],
        condition: ['findings.1.closeup_asset_id'],
        reserve: ['reserve'],
      }),
    );
    const fields = Object.fromEntries(
      Object.entries(missing).map(([step, items]) => [step, items.map((item) => item.field)]),
    );
    expect(fields).toEqual({
      authority: ['authority_to_sell'],
      documents: ['ownership_document', 'authority_document'],
      history: ['lien_status', 'disclosures.lien'],
      service: ['service_history_summary'],
      faults: ['known_faults_summary', 'findings.1.closeup_asset_id'],
      photographs: ['odometer'],
      reserve: ['reserve'],
      identification: [],
      specification: [],
      collection: [],
      review: [],
    });
  });

  it('has words for every item the API can name', () => {
    for (const slot of photoSlots) {
      expect(missingWords('photos', slot.code)).toBe(`Photograph: ${slot.label}`);
    }
    expect(missingWords('condition', 'findings.1.closeup_asset_id')).toBe(
      'A usable photograph for fault 2',
    );
    expect(missingWords('specification', 'something_new')).toBe('something new');
  });
});

describe('stepStates', () => {
  it('says what is complete, what is not, and what was left empty', () => {
    const states = stepStates(
      completeness({ specification: ['year', 'make'], photos: ['odometer'] }),
      nothing,
    );
    expect(states.specification).toEqual({ kind: 'missing', count: 2 });
    expect(states.review).toEqual({ kind: 'missing', count: 3 });
    expect(states.authority).toEqual({ kind: 'complete' });
    expect(states.faults).toEqual({ kind: 'empty' });
    expect(states.service).toEqual({ kind: 'empty' });
    expect(stepStateWords(states.specification)).toBe('2 to complete');
  });

  it('counts optional steps as complete once something is there', () => {
    const states = stepStates(completeness(), { ...nothing, findings: 1, service_records: 2 });
    expect(Object.values(states).every((state) => state.kind === 'complete')).toBe(true);
  });
});

describe('moving through the steps', () => {
  it('knows what comes before and after', () => {
    expect(neighbours('authority')).toMatchObject({ next: { id: 'identification' } });
    expect(neighbours('authority').previous).toBeUndefined();
    expect(neighbours('review')).toMatchObject({ previous: { id: 'reserve' } });
    expect(neighbours('review').next).toBeUndefined();
  });

  it('calls the last step a submission once nothing can be submitted', () => {
    const review = findStep('review')!;
    expect(stepWords(review, false).label).toBe('Review and submit');
    expect(stepWords(review, true).label).toBe('Submission');
    const history = findStep('history')!;
    expect(stepWords(history, true).label).toBe(stepWords(history, false).label);
  });

  it('resumes where the person left off, or at the first gap', () => {
    const gaps = completeness({ specification: ['year'], photos: ['odometer'] });
    expect(resumeStep({ draft_step: 'faults', completeness: gaps })).toBe('faults');
    expect(resumeStep({ draft_step: null, completeness: gaps })).toBe('specification');
    expect(resumeStep({ draft_step: 'gone', completeness: completeness() })).toBe('review');
  });

  it('leads from a reviewer’s section to a step', () => {
    expect(
      (
        [
          'authority',
          'identification',
          'specification',
          'history',
          'photos',
          'condition',
          'collection',
          'reserve',
          'terms',
        ] as const
      ).map(stepOfSection),
    ).toEqual([
      'authority',
      'identification',
      'specification',
      'history',
      'photographs',
      'faults',
      'collection',
      'reserve',
      'review',
    ]);
    expect(new Set(listingSteps.map((step) => step.id)).size).toBe(listingSteps.length);
  });
});

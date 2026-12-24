import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { ApiError } from '@/lib/api/errors';
import { asset, completeness, listing, listingMedia } from '@/test/fixtures/listing';
import {
  ListingDraft,
  mergePatches,
  patchedPaths,
  rowKey,
  withoutFields,
  type DraftTransport,
} from './listing-draft';

const DELAY = 800;

function saved(version: number, minute = 2) {
  return {
    version,
    saved_at: `2026-12-10T09:0${minute}:00Z`,
    completeness: completeness(),
  };
}

const refusal = (fields: Record<string, string>) =>
  new ApiError(400, {
    code: 'validation_failed',
    errors: Object.entries(fields).map(([field, message]) => ({ field, code: 'invalid', message })),
  });

/** The server of one listing: it counts versions and refuses a stale one. */
function server(version = 6) {
  let current = version;
  const accept = (sent: number) => {
    if (sent !== current) throw new ApiError(409, { code: 'version_conflict' });
    current += 1;
    return saved(current);
  };
  const transport = {
    patch: vi.fn<DraftTransport['patch']>(async (sent) => accept(sent)),
    replace: vi.fn<DraftTransport['replace']>(async (_, sent) => accept(sent)),
    describe: vi.fn<DraftTransport['describe']>(async (id, patch) =>
      asset({ id, alt_text: patch.alt_text ?? null }),
    ),
    upload: vi.fn<DraftTransport['upload']>(async () => asset({ id: 'new' })),
    withdraw: vi.fn<DraftTransport['withdraw']>(async () => undefined),
    listing: vi.fn<DraftTransport['listing']>(async () => listing({ version: current })),
    media: vi.fn<DraftTransport['media']>(async () => listingMedia()),
  };
  return {
    transport,
    /** Somebody else saves something. */
    changeElsewhere: () => {
      current += 1;
      return current;
    },
  };
}

function open(from = server()) {
  const draft = new ListingDraft(listing(), listingMedia(), from.transport, { retryMs: 1000 });
  return { draft, ...from };
}

const wait = (ms = DELAY) => vi.advanceTimersByTimeAsync(ms);

describe('patches', () => {
  it('are joined field by field, the later one winning', () => {
    expect(
      mergePatches(
        { specification: { make: 'Honda', year: 2021 }, history: { lien_status: 'unknown' } },
        { specification: { year: 2022 }, draft_step: 'history' },
      ),
    ).toEqual({
      specification: { make: 'Honda', year: 2022 },
      history: { lien_status: 'unknown' },
      draft_step: 'history',
    });
  });

  it('give up single fields', () => {
    const { patch, removed } = withoutFields(
      { specification: { make: 'Honda', year: 1 }, reserve: { reserve: '0' } },
      ['specification.year', 'reserve.reserve', 'history.lien_status'],
    );
    expect(patch).toEqual({ specification: { make: 'Honda' } });
    expect(removed).toEqual(['specification.year', 'reserve.reserve']);
    expect(patchedPaths(patch)).toEqual(['specification.make']);
  });
});

describe('ListingDraft', () => {
  beforeEach(() => vi.useFakeTimers());
  afterEach(() => vi.useRealTimers());

  it('waits for a pause, then saves everything typed in one request', async () => {
    const { draft, transport } = open();
    draft.reach('specification');
    draft.enter('specification', 'model', 'C', { value: 'C' });
    await wait(DELAY / 2);
    draft.enter('specification', 'model', 'City', { value: 'City' });
    draft.enter('specification', 'year', '2020', { value: 2020 });
    expect(draft.snapshot().phase).toBe('pending');
    expect(transport.patch).not.toHaveBeenCalled();

    await wait();
    expect(transport.patch).toHaveBeenCalledExactlyOnceWith(6, {
      draft_step: 'specification',
      specification: { model: 'City', year: 2020 },
    });
    expect(draft.snapshot()).toMatchObject({ phase: 'saved', savedAt: '2026-12-10T09:02:00Z' });
    expect(draft.unsaved).toBe(false);
    expect(draft.version).toBe(7);
  });

  it('has nothing unsaved while it looks for something to send', async () => {
    const { draft, transport } = open();
    const done = draft.flush();
    expect(draft.unsaved).toBe(false);
    expect(await done).toBe(true);
    expect(transport.patch).not.toHaveBeenCalled();
  });

  it('visiting a step changes nothing', async () => {
    const { draft, transport } = open();
    draft.reach('photographs');
    expect(draft.unsaved).toBe(false);
    await draft.flush();
    expect(transport.patch).not.toHaveBeenCalled();
  });

  it('sends one request at a time, each with the version the last one returned', async () => {
    const { draft, transport } = open();
    const sent: number[] = [];
    let release = () => {};
    transport.patch.mockImplementationOnce(async (version) => {
      sent.push(version);
      await new Promise<void>((resolve) => (release = resolve));
      return saved(7);
    });
    transport.patch.mockImplementationOnce(async (version) => {
      sent.push(version);
      return saved(8);
    });
    draft.enter('specification', 'make', 'Honda', { value: 'Honda' });
    await wait();
    expect(draft.snapshot().phase).toBe('saving');
    draft.enter('specification', 'model', 'City', { value: 'City' });
    draft.enter('history', 'lien_status', 'unknown', { value: 'unknown' });
    await wait();
    expect(sent).toEqual([6]);
    release();
    await wait(0);
    expect(sent).toEqual([6, 7]);
    expect(transport.patch).toHaveBeenLastCalledWith(7, {
      specification: { model: 'City' },
      history: { lien_status: 'unknown' },
    });
    expect(draft.snapshot().phase).toBe('saved');
  });

  it('keeps what could not be sent and sends it again by itself', async () => {
    const { draft, transport } = open();
    transport.patch.mockRejectedValueOnce(new ApiError(0, { code: 'network_error' }));
    draft.enter('specification', 'model', 'City', { value: 'City' });
    await wait();
    expect(draft.snapshot().phase).toBe('failed');
    expect(draft.unsaved).toBe(true);
    // Typing goes on meanwhile; the later value of a field wins.
    draft.enter('specification', 'trim', 'Aspire', { value: 'Aspire' });
    await wait(1000);
    expect(transport.patch).toHaveBeenLastCalledWith(6, {
      specification: { model: 'City', trim: 'Aspire' },
    });
    expect(draft.snapshot().phase).toBe('saved');
  });

  it('does not repeat a request sooner than the service allows', async () => {
    const { draft, transport } = open();
    transport.patch.mockRejectedValueOnce(
      new ApiError(429, { code: 'rate_limited', retry_after_seconds: 30 }),
    );
    draft.enter('specification', 'model', 'City', { value: 'City' });
    await wait();
    await wait(29_000);
    expect(transport.patch).toHaveBeenCalledTimes(1);
    await wait(1000);
    expect(transport.patch).toHaveBeenCalledTimes(2);
  });

  it('keeps a refused value in its field and saves the others', async () => {
    const { draft, transport } = open();
    transport.patch.mockRejectedValueOnce(
      refusal({ 'specification.engine_cc': 'Must be at most 20000.' }),
    );
    draft.enter('specification', 'engine_cc', '99999', { value: 99_999 });
    draft.enter('specification', 'model', 'City', { value: 'City' });
    await wait();
    expect(transport.patch).toHaveBeenLastCalledWith(6, { specification: { model: 'City' } });
    expect(draft.snapshot()).toMatchObject({
      phase: 'refused',
      errors: { 'specification.engine_cc': 'Must be at most 20000.' },
      inputs: { 'specification.engine_cc': '99999' },
    });
    expect(draft.unsaved).toBe(true);

    draft.enter('specification', 'engine_cc', '1498', { value: 1498 });
    expect(draft.snapshot().errors).toEqual({});
    await wait();
    expect(draft.snapshot().phase).toBe('saved');
    expect(draft.unsaved).toBe(false);
  });

  it('never sends what cannot be right, nor the value it replaces', async () => {
    const { draft, transport } = open();
    draft.enter('specification', 'year', '2020', { value: 2020 });
    draft.enter('specification', 'year', '20', { error: 'Enter the year with four digits.' });
    await wait();
    expect(transport.patch).not.toHaveBeenCalled();
    expect(draft.snapshot()).toMatchObject({
      phase: 'refused',
      errors: { 'specification.year': 'Enter the year with four digits.' },
    });
  });

  it('puts a duplicate vehicle on the chassis number', async () => {
    const { draft, transport } = open();
    transport.patch.mockRejectedValueOnce(
      new ApiError(409, { code: 'duplicate_vehicle', detail: 'Already listed.' }),
    );
    draft.enter('identification', 'chassis_number', 'NLHFE1650N0204531', {
      value: 'NLHFE1650N0204531',
    });
    await wait();
    expect(draft.snapshot().errors).toEqual({ 'identification.chassis_number': 'Already listed.' });
  });

  it('stops for good when the listing can no longer be edited', async () => {
    const { draft, transport } = open();
    transport.patch.mockRejectedValueOnce(
      new ApiError(409, { code: 'listing_not_editable', detail: 'No longer.' }),
    );
    draft.enter('specification', 'model', 'City', { value: 'City' });
    await wait();
    expect(draft.snapshot()).toMatchObject({ phase: 'locked', problem: 'No longer.' });
    draft.enter('specification', 'trim', 'X', { value: 'X' });
    await wait();
    expect(transport.patch).toHaveBeenCalledTimes(1);
  });

  it('goes on after the person has signed in again', async () => {
    const { draft, transport } = open();
    transport.patch.mockRejectedValueOnce(new ApiError(401, { code: 'unauthenticated' }));
    draft.enter('specification', 'model', 'City', { value: 'City' });
    await wait();
    expect(draft.snapshot().phase).toBe('signed_out');
    draft.retry();
    await wait(0);
    expect(draft.snapshot().phase).toBe('saved');
  });

  describe('when the listing changed somewhere else', () => {
    async function conflicting() {
      const opened = open();
      const version = opened.changeElsewhere();
      const current = listing({
        version,
        specification: { ...listing().specification, model: 'Accord', trim: 'EX' },
      });
      opened.transport.patch.mockRejectedValueOnce(
        new ApiError(409, { code: 'version_conflict', current }),
      );
      opened.draft.enter('specification', 'model', 'City', { value: 'City' });
      await wait();
      return opened;
    }

    it('saves nothing until the person has chosen', async () => {
      const { draft, transport } = await conflicting();
      expect(draft.snapshot().phase).toBe('conflict');
      expect(draft.snapshot().conflict?.specification.model).toBe('Accord');
      draft.enter('specification', 'year', '2020', { value: 2020 });
      await wait(10_000);
      expect(transport.patch).toHaveBeenCalledTimes(1);
      expect(draft.snapshot().phase).toBe('conflict');
    });

    it('stores these changes over the other version', async () => {
      const { draft, transport } = await conflicting();
      await draft.resolve('mine');
      expect(transport.patch).toHaveBeenLastCalledWith(7, { specification: { model: 'City' } });
      expect(draft.snapshot()).toMatchObject({
        phase: 'saved',
        conflict: null,
        inputs: { 'specification.model': 'City' },
      });
      // What was not touched here follows the other version.
      expect(draft.snapshot().listing.specification.trim).toBe('EX');
    });

    it('or drops them', async () => {
      const { draft, transport } = await conflicting();
      await draft.resolve('theirs');
      expect(transport.patch).toHaveBeenCalledTimes(1);
      expect(draft.snapshot()).toMatchObject({ phase: 'idle', conflict: null, inputs: {} });
      expect(draft.snapshot().listing.specification.model).toBe('Accord');
      expect(draft.unsaved).toBe(false);
    });
  });

  describe('lists', () => {
    const row = (area: string, finding = 'Scratch') => ({
      key: rowKey(),
      value: { area, finding, severity: 'minor' as const, description: '  ' },
    });

    it('are replaced as a whole, without the entries that are not finished', async () => {
      const { draft, transport } = open();
      const unfinished = row('');
      draft.setRows('findings', [row('Left door'), unfinished]);
      await wait();
      expect(transport.replace).toHaveBeenCalledExactlyOnceWith('findings', 6, [
        { area: 'Left door', finding: 'Scratch', severity: 'minor', description: null },
      ]);
      expect(draft.snapshot().rows.findings).toHaveLength(2);
      expect(draft.snapshot().unfinished).toEqual([`findings.${unfinished.key}`]);
      expect(draft.unsaved).toBe(true);
    });

    it('are not sent again because an entry was started', async () => {
      const { draft, transport } = open();
      draft.setRows('findings', [...draft.snapshot().rows.findings, row('')]);
      await wait();
      expect(transport.replace).not.toHaveBeenCalled();
      expect(draft.snapshot().unfinished).toHaveLength(1);
      expect(draft.unsaved).toBe(true);
      draft.setRows('findings', draft.snapshot().rows.findings.slice(0, 1));
      expect(draft.unsaved).toBe(false);
    });

    it('name the entry a refusal is about, whatever its position', async () => {
      const { draft, transport } = open();
      transport.replace.mockRejectedValueOnce(refusal({ 'findings.1.area': 'Too long.' }));
      const [first, unfinished, second] = [row('Bonnet'), row(''), row('Roof')];
      draft.setRows('findings', [first, unfinished, second]);
      await wait();
      expect(draft.snapshot().errors).toEqual({ [`findings.${second.key}.area`]: 'Too long.' });
      draft.setRows('findings', [first]);
      await wait();
      expect(draft.snapshot()).toMatchObject({ phase: 'saved', errors: {}, unfinished: [] });
    });

    it('share the listing’s version with the fields', async () => {
      const { draft, transport } = open();
      draft.setRows('disclosures', [
        { key: rowKey(), value: { kind: 'repaint', description: 'Rear bumper.' } },
      ]);
      draft.enter('history', 'accident_history', 'unknown', { value: 'unknown' });
      await wait();
      expect(transport.patch).toHaveBeenCalledWith(6, expect.anything());
      expect(transport.replace).toHaveBeenCalledWith('disclosures', 7, expect.anything());
    });
  });

  describe('photographs', () => {
    const photo = asset().id;

    it('are described without touching the version', async () => {
      const { draft, transport } = open();
      draft.describe(photo, { alt_text: 'Front' }, { alt_text: 'Front' });
      draft.describe(photo, { caption: 'By the gate' }, { caption: 'By the gate' });
      await wait();
      expect(transport.describe).toHaveBeenCalledExactlyOnceWith(photo, {
        alt_text: 'Front',
        caption: 'By the gate',
      });
      expect(draft.version).toBe(6);
      expect(draft.snapshot().media.slots[0]?.assets[0]?.alt_text).toBe('Front');
    });

    it('keep a refused caption in its field', async () => {
      const { draft, transport } = open();
      transport.describe.mockRejectedValueOnce(refusal({ caption: 'No phone numbers.' }));
      draft.describe(photo, { caption: '0300', alt_text: 'Front' }, { caption: '0300' });
      await wait();
      expect(transport.describe).toHaveBeenLastCalledWith(photo, { alt_text: 'Front' });
      expect(draft.snapshot().errors).toEqual({ [`asset.${photo}.caption`]: 'No phone numbers.' });
      expect(draft.snapshot().inputs).toMatchObject({ [`asset.${photo}.caption`]: '0300' });
    });

    it('are replaced only once the new one is accepted', async () => {
      const { draft, transport } = open();
      const file = new File(['x'], 'new.jpg', { type: 'image/jpeg' });
      transport.upload.mockRejectedValueOnce(new ApiError(422, { detail: 'Not a photograph.' }));
      const place = { purpose: 'listing_photo' } as const;
      expect(await draft.upload(file, place, 'odometer', { replaces: photo })).toBeNull();
      expect(transport.withdraw).not.toHaveBeenCalled();
      expect(draft.snapshot().uploads).toMatchObject([
        { place: 'odometer', name: 'new.jpg', error: 'Not a photograph.' },
      ]);
      expect(draft.uploading).toBe(false);

      await draft.upload(file, place, 'odometer', { replaces: photo });
      expect(transport.withdraw).toHaveBeenCalledExactlyOnceWith(photo);
      expect(draft.snapshot().uploads).toEqual([]);
    });

    it('under way count as unsaved', async () => {
      const { draft, transport } = open();
      let finish = () => {};
      transport.upload.mockImplementationOnce(async (_, __, onStage) => {
        onStage('checking');
        await new Promise<void>((resolve) => (finish = resolve));
        return asset();
      });
      const sending = draft.upload(new File(['x'], 'a.jpg'), { purpose: 'listing_photo' }, 'extra');
      await wait(0);
      expect(draft.snapshot().uploads).toMatchObject([{ stage: 'checking', error: null }]);
      expect(draft.unsaved).toBe(true);
      finish();
      await sending;
      expect(draft.unsaved).toBe(false);
    });
  });

  it('takes over a newly read listing only when there is nothing to keep', async () => {
    const { draft } = open();
    const newer = listing({ version: 9, title: 'Read later' });
    draft.enter('specification', 'model', 'City', { value: 'City' });
    draft.adopt(newer, listingMedia());
    expect(draft.snapshot().listing.title).toBe('2022 Honda Civic RS');
    await wait();
    draft.adopt(newer, listingMedia());
    expect(draft.snapshot().listing.title).toBe('Read later');
    expect(draft.version).toBe(9);
    // The last save is still true, so it stays in view from one step to the next.
    expect(draft.snapshot().phase).toBe('saved');
  });
});

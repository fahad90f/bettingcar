/*
 * One listing being written, with everything that has been typed but not stored yet.
 *
 * The form reads its values from here and tells it about each change. Changes are
 * collected for a moment and sent one request at a time, because every request that
 * changes the listing carries the version it was made against. The promises:
 *
 *   - nothing typed is ever dropped. What could not be sent is kept and sent again;
 *   - a value the API refuses is kept in its field with the reason, and does not hold
 *     back the other changes;
 *   - when the listing was changed somewhere else, nothing is sent until the person has
 *     chosen which version to keep.
 *
 * The object outlives the page that created it, so moving between the steps loses
 * neither input nor an upload that is under way.
 */
import type { MediaAsset, UploadStage, UploadTarget } from '@/components/uploads/upload';
import { ApiError, isApiError } from '@/lib/api/errors';
import type { Schema } from '@/lib/api/types';

type Listing = Schema<'SellerListing'>;
type ListingMedia = Schema<'SellerListingMedia'>;
type Completeness = Schema<'ListingCompleteness'>;
export type AssetPatch = Schema<'MediaAssetPatch'>;
export type ListingPatch = Omit<Schema<'SellerListingPatch'>, 'version'>;
export type PatchSection = Exclude<keyof ListingPatch, 'draft_step'>;

/** The lists that are replaced as a whole. */
export interface ListInputs {
  findings: Schema<'FindingInput'>;
  service_records: Schema<'ServiceRecordInput'>;
  disclosures: Schema<'DisclosureInput'>;
}
export type ListName = keyof ListInputs;

/** One entry of a list as it is being written. */
export interface Row<T> {
  /** Stable while the page is open; names the entry in error messages. */
  key: string;
  value: T;
}
export type Rows = { [Name in ListName]: readonly Row<ListInputs[Name]>[] };

interface Saved {
  version: number;
  saved_at: string;
  completeness: Completeness;
}

/** The requests a draft makes. */
export interface DraftTransport {
  patch: (version: number, patch: ListingPatch) => Promise<Saved>;
  replace: (name: ListName, version: number, items: readonly unknown[]) => Promise<Saved>;
  describe: (assetId: string, patch: AssetPatch) => Promise<MediaAsset>;
  upload: (
    file: File,
    target: UploadTarget,
    onStage: (stage: UploadStage) => void,
  ) => Promise<MediaAsset>;
  withdraw: (assetId: string) => Promise<unknown>;
  listing: () => Promise<Listing>;
  media: () => Promise<ListingMedia>;
}

export type SavePhase =
  /** Nothing has been changed since the page was opened. */
  | 'idle'
  /** There are changes that have not been sent yet. */
  | 'pending'
  | 'saving'
  | 'saved'
  /** The request did not get through. It is repeated by itself. */
  | 'failed'
  /** The listing was changed somewhere else; the person has to choose. */
  | 'conflict'
  /** Everything was stored except the fields that carry an error. */
  | 'refused'
  /** The session ended. Sending goes on once the person has signed in again. */
  | 'signed_out'
  /** The listing can no longer be edited. */
  | 'locked';

export interface UploadState {
  id: string;
  /** Where on the page the file belongs: a slot, "extra", a finding. */
  place: string;
  name: string;
  stage: UploadStage;
  error: string | null;
}

export interface DraftSnapshot {
  /** The listing as last read from the server. */
  listing: Listing;
  media: ListingMedia;
  completeness: Completeness;
  phase: SavePhase;
  savedAt: string | null;
  /** Why the last request failed, when that can be told. */
  problem: string | null;
  /** What was typed into each field, by path: "specification.mileage_km". */
  inputs: Readonly<Record<string, unknown>>;
  /** What the API, or a check in the browser, says about a field. */
  errors: Readonly<Record<string, string>>;
  rows: Rows;
  /** Entries that cannot be sent yet because something in them is missing. */
  unfinished: readonly string[];
  uploads: readonly UploadState[];
  /** The listing as it stands on the server, while there is a conflict. */
  conflict: Listing | null;
}

interface Pending {
  patch: ListingPatch;
  lists: { [Name in ListName]?: readonly Row<ListInputs[Name]>[] };
  assets: Record<string, AssetPatch>;
}

const listNames = ['findings', 'service_records', 'disclosures'] as const;
const patchSections = [
  'authority',
  'identification',
  'specification',
  'history',
  'collection',
  'reserve',
] as const satisfies readonly PatchSection[];

const isEmpty = (value: object) => Object.keys(value).length === 0;

/** Joins two patches; what `later` says about a field wins. */
export function mergePatches(earlier: ListingPatch, later: ListingPatch): ListingPatch {
  const merged: Record<string, unknown> = { ...earlier, ...later };
  for (const section of patchSections) {
    if (earlier[section] && later[section]) {
      merged[section] = { ...earlier[section], ...later[section] };
    }
  }
  return merged as ListingPatch;
}

/** A patch without the fields named by `paths`, and which of them it contained. */
export function withoutFields(
  patch: ListingPatch,
  paths: readonly string[],
): { patch: ListingPatch; removed: string[] } {
  const rest: Record<string, unknown> = { ...patch };
  const removed: string[] = [];
  for (const path of paths) {
    const [section = '', field = ''] = path.split('.');
    const values = rest[section];
    if (typeof values !== 'object' || values === null || !(field in values)) continue;
    const { [field]: _, ...others } = values as Record<string, unknown>;
    removed.push(`${section}.${field}`);
    if (isEmpty(others)) delete rest[section];
    else rest[section] = others;
  }
  return { patch: rest as ListingPatch, removed };
}

/** The fields a patch changes, as paths. The step reached is not a field. */
export function patchedPaths(patch: ListingPatch): string[] {
  return patchSections.flatMap((section) =>
    Object.keys(patch[section] ?? {}).map((field) => `${section}.${field}`),
  );
}

/** Whether an entry has what the API requires before it can be stored. */
export function isFinished<Name extends ListName>(name: Name, value: ListInputs[Name]): boolean {
  switch (name) {
    case 'findings': {
      const { area, finding } = value as ListInputs['findings'];
      return area.trim() !== '' && finding.trim() !== '';
    }
    case 'service_records':
      return (value as ListInputs['service_records']).summary.trim() !== '';
    default:
      return (value as ListInputs['disclosures']).description.trim() !== '';
  }
}

let sequence = 0;
/** A key for a new entry, made in the browser. A stored entry goes by its own id. */
export function rowKey(): string {
  sequence += 1;
  return `row-${sequence}`;
}

/** The seller's own entries of a listing as rows. What staff recorded is not here. */
export function rowsOf(listing: Listing): Rows {
  return {
    findings: listing.findings
      .filter((finding) => finding.source === 'seller_statement')
      .map((finding) => ({
        key: finding.id,
        value: {
          area: finding.area,
          finding: finding.finding,
          severity: finding.severity,
          description: finding.description,
          closeup_asset_id: finding.closeup_asset_id,
          context_asset_id: finding.context_asset_id,
          marker: finding.marker,
        },
      })),
    service_records: listing.service_records
      .filter((record) => record.source === 'seller_statement')
      .map((record) => ({
        key: record.id,
        value: {
          serviced_on: record.serviced_on,
          odometer_km: record.odometer_km,
          provider: record.provider,
          summary: record.summary,
          evidence_asset_id: record.evidence_asset_id,
        },
      })),
    disclosures: listing.disclosures
      .filter((disclosure) => disclosure.source === 'seller_statement')
      .map((disclosure) => ({
        key: disclosure.id,
        value: {
          kind: disclosure.kind,
          occurred_on: disclosure.occurred_on,
          description: disclosure.description,
        },
      })),
  };
}

/** Texts the API takes only with content: a cleared one is sent as null. */
function cleaned(value: object): Record<string, unknown> {
  return Object.fromEntries(
    Object.entries(value).map(([field, content]) => [
      field,
      typeof content === 'string' ? content.trim() || null : content,
    ]),
  );
}

export interface DraftOptions {
  /** How long to wait after a change before saving, in milliseconds. */
  delayMs?: number;
  /** The first pause before a failed request is repeated; it doubles up to a minute. */
  retryMs?: number;
}

export class ListingDraft {
  #snapshot: DraftSnapshot;
  #pending: Pending = { patch: {}, lists: {}, assets: {} };
  #running: Promise<void> | null = null;
  #timer: ReturnType<typeof setTimeout> | undefined;
  #failures = 0;
  #version: number;
  #step: string | null = null;
  readonly #listeners = new Set<() => void>();
  readonly #transport: DraftTransport;
  readonly #delayMs: number;
  readonly #retryMs: number;

  constructor(
    listing: Listing,
    media: ListingMedia,
    transport: DraftTransport,
    options: DraftOptions = {},
  ) {
    this.#transport = transport;
    this.#delayMs = options.delayMs ?? 800;
    this.#retryMs = options.retryMs ?? 4000;
    this.#version = listing.version;
    this.#snapshot = {
      listing,
      media,
      completeness: listing.completeness,
      phase: 'idle',
      savedAt: null,
      problem: null,
      inputs: {},
      errors: {},
      rows: rowsOf(listing),
      unfinished: [],
      uploads: [],
      conflict: null,
    };
  }

  // Bound once, so that React can pass them around.
  subscribe = (listener: () => void): (() => void) => {
    this.#listeners.add(listener);
    return () => this.#listeners.delete(listener);
  };
  snapshot = (): DraftSnapshot => this.#snapshot;

  #set(changes: Partial<DraftSnapshot>): void {
    this.#snapshot = { ...this.#snapshot, ...changes };
    for (const listener of this.#listeners) listener();
  }

  get version(): number {
    return this.#version;
  }

  get #hasPending(): boolean {
    const { patch, lists, assets } = this.#pending;
    return !isEmpty(patch) || !isEmpty(lists) || !isEmpty(assets);
  }

  /** Whether a file is being sent or checked right now. */
  get uploading(): boolean {
    return this.#snapshot.uploads.some((upload) => upload.error === null);
  }

  /** Whether closing the page now would lose something. */
  get unsaved(): boolean {
    return (
      this.#hasPending ||
      this.#running !== null ||
      this.uploading ||
      this.#snapshot.unfinished.length > 0 ||
      Object.keys(this.#snapshot.errors).length > 0
    );
  }

  /** What has been changed here and is not stored yet: fields by path, and lists. */
  get waiting(): { paths: string[]; lists: ListName[] } {
    return {
      paths: patchedPaths(this.#pending.patch),
      lists: listNames.filter((name) => this.#pending.lists[name]),
    };
  }

  /** Takes over a listing that has just been read, unless there is something to keep. */
  adopt(listing: Listing, media: ListingMedia): void {
    if (this.unsaved || this.#snapshot.conflict) return;
    this.#rebuild(listing, media);
  }

  #rebuild(listing: Listing, media: ListingMedia = this.#snapshot.media): void {
    this.#version = listing.version;
    this.#set({
      listing,
      media,
      completeness: listing.completeness,
      inputs: {},
      errors: {},
      rows: rowsOf(listing),
      unfinished: [],
      conflict: null,
      problem: null,
    });
  }

  // --- Changes ------------------------------------------------------------------

  /**
   * Records what was typed or chosen in a field. `result` is the value to store, or
   * the reason why this cannot be stored yet.
   */
  enter(
    section: PatchSection,
    field: string,
    input: unknown,
    result: { value: unknown } | { error: string },
  ): void {
    const path = `${section}.${field}`;
    const { [path]: _, ...errors } = this.#snapshot.errors;
    // Whatever was waiting to be sent for this field is out of date.
    this.#pending.patch = withoutFields(this.#pending.patch, [path]).patch;
    if ('error' in result) {
      this.#set({
        inputs: { ...this.#snapshot.inputs, [path]: input },
        errors: { ...errors, [path]: result.error },
      });
    } else {
      this.#pending.patch = mergePatches(this.#pending.patch, {
        [section]: { [field]: result.value },
      });
      this.#set({ inputs: { ...this.#snapshot.inputs, [path]: input }, errors });
    }
    this.#changed();
  }

  /** The step the person is on. It is stored with the next change, never by itself. */
  reach(step: string): void {
    this.#step = step;
  }

  /** Replaces the entries of a list. Unfinished ones stay on the page and are not sent. */
  setRows<Name extends ListName>(name: Name, rows: readonly Row<ListInputs[Name]>[]): void {
    const finished = rows.filter((row) => isFinished(name, row.value));
    const prefix = `${name}.`;
    const before = this.#snapshot.rows[name].filter((row) => isFinished(name, row.value));
    const refused = Object.keys(this.#snapshot.errors).some((path) => path.startsWith(prefix));
    // Starting an entry, or typing into one that is not finished, stores nothing new.
    if (refused || JSON.stringify(finished) !== JSON.stringify(before)) {
      this.#pending.lists = { ...this.#pending.lists, [name]: finished };
    }
    this.#set({
      rows: { ...this.#snapshot.rows, [name]: rows },
      errors: Object.fromEntries(
        Object.entries(this.#snapshot.errors).filter(([path]) => !path.startsWith(prefix)),
      ),
      unfinished: [
        ...this.#snapshot.unfinished.filter((path) => !path.startsWith(prefix)),
        ...rows.filter((row) => !finished.includes(row)).map((row) => prefix + row.key),
      ],
    });
    this.#changed();
  }

  /** Changes the text, order, category or hidden regions of an upload. */
  describe(assetId: string, patch: AssetPatch, inputs: Record<string, unknown> = {}): void {
    this.#pending.assets = {
      ...this.#pending.assets,
      [assetId]: { ...this.#pending.assets[assetId], ...patch },
    };
    const paths = Object.keys(patch).map((field) => `asset.${assetId}.${field}`);
    this.#set({
      inputs: {
        ...this.#snapshot.inputs,
        ...Object.fromEntries(
          Object.entries(inputs).map(([field, input]) => [`asset.${assetId}.${field}`, input]),
        ),
      },
      errors: Object.fromEntries(
        Object.entries(this.#snapshot.errors).filter(([path]) => !paths.includes(path)),
      ),
    });
    this.#changed();
  }

  #changed(): void {
    const { phase } = this.#snapshot;
    if (phase === 'conflict' || phase === 'locked') return;
    if (phase !== 'saving') this.#set({ phase: this.#hasPending ? 'pending' : this.#rest() });
    if (this.#hasPending) this.#schedule(this.#delayMs);
  }

  /** The phase when nothing is waiting to be sent. */
  #rest(): SavePhase {
    if (Object.keys(this.#snapshot.errors).length > 0) return 'refused';
    return this.#snapshot.savedAt ? 'saved' : 'idle';
  }

  // --- Saving ---------------------------------------------------------------------

  #schedule(delay: number): void {
    clearTimeout(this.#timer);
    this.#timer = setTimeout(() => void this.flush(), delay);
  }

  /** Sends everything that is waiting. Resolves to whether all of it was stored. */
  async flush(): Promise<boolean> {
    clearTimeout(this.#timer);
    if (!this.#running && !this.#hasPending) {
      // Nothing to send must not look like sending, not even for a moment.
      const { phase } = this.#snapshot;
      const rest = this.#rest();
      if (phase !== 'conflict' && phase !== 'locked' && phase !== rest) this.#set({ phase: rest });
      return !this.unsaved;
    }
    this.#running ??= this.#drain().finally(() => {
      this.#running = null;
    });
    await this.#running;
    return !this.unsaved;
  }

  async #drain(): Promise<void> {
    const { phase } = this.#snapshot;
    if (phase === 'conflict' || phase === 'locked') return;
    while (this.#hasPending) {
      this.#set({ phase: 'saving' });
      const goOn = await this.#sendNext();
      if (!goOn) return;
    }
    this.#set({ phase: this.#rest() });
  }

  /** Sends one request. False when sending has to stop for now. */
  async #sendNext(): Promise<boolean> {
    const { patch, lists, assets } = this.#pending;
    if (!isEmpty(patch)) {
      this.#pending.patch = {};
      return this.#attempt(
        async () => {
          const step = this.#step ? { draft_step: this.#step } : {};
          this.#stored(await this.#transport.patch(this.#version, { ...step, ...patch }));
        },
        () => {
          this.#pending.patch = mergePatches(patch, this.#pending.patch);
        },
        (error) => this.#refusedPatch(patch, error),
      );
    }
    const name = listNames.find((candidate) => lists[candidate]);
    if (name) {
      const rows: readonly Row<object>[] = lists[name] ?? [];
      const { [name]: _, ...others } = lists;
      this.#pending.lists = others;
      return this.#attempt(
        async () =>
          this.#stored(
            await this.#transport.replace(
              name,
              this.#version,
              rows.map((row) => cleaned(row.value)),
            ),
          ),
        () => {
          this.#pending.lists = { [name]: rows, ...this.#pending.lists };
        },
        (error) => this.#refusedRows(name, rows, error),
      );
    }
    const assetId = Object.keys(assets)[0]!;
    const { [assetId]: change = {}, ...others } = assets;
    this.#pending.assets = others;
    return this.#attempt(
      async () => {
        const asset = await this.#transport.describe(assetId, change);
        this.#set({ media: replaceAsset(this.#snapshot.media, asset), savedAt: asset.updated_at });
      },
      () => {
        this.#pending.assets = {
          ...this.#pending.assets,
          [assetId]: { ...change, ...this.#pending.assets[assetId] },
        };
      },
      (error) => this.#refusedAsset(assetId, change, error),
    );
  }

  #stored(saved: Saved): void {
    this.#version = saved.version;
    this.#set({ savedAt: saved.saved_at, completeness: saved.completeness });
  }

  async #attempt(
    send: () => Promise<void>,
    putBack: () => void,
    refused: (error: ApiError) => void,
  ): Promise<boolean> {
    try {
      await send();
      this.#failures = 0;
      this.#set({ problem: null });
      return true;
    } catch (reason) {
      const error = isApiError(reason) ? reason : new ApiError(0, { code: 'unexpected' });
      switch (error.status) {
        case 409:
          if (error.code === 'version_conflict') {
            putBack();
            this.#set({
              phase: 'conflict',
              conflict: (error.problem.current as Listing | undefined) ?? null,
            });
            return false;
          }
          if (error.code === 'listing_not_editable') {
            putBack();
            this.#set({ phase: 'locked', problem: error.detail ?? null });
            return false;
          }
          refused(error);
          return true;
        case 400:
        case 422:
          refused(error);
          return true;
        case 401:
          putBack();
          this.#set({ phase: 'signed_out' });
          return false;
        case 403:
        case 404:
          putBack();
          this.#set({ phase: 'locked', problem: error.detail ?? null });
          return false;
        default: {
          // The network, a limit or the service. Nothing is wrong with the input.
          putBack();
          this.#failures += 1;
          const wait = Math.min(this.#retryMs * 2 ** (this.#failures - 1), 60_000);
          this.#set({ phase: 'failed', problem: null });
          this.#schedule(Math.max(wait, (error.retryAfterSeconds ?? 0) * 1000));
          return false;
        }
      }
    }
  }

  #refusedPatch(patch: ListingPatch, error: ApiError): void {
    // This refusal names the vehicle; the number is the field that decides it.
    const messages: Record<string, string> =
      error.code === 'duplicate_vehicle'
        ? { 'identification.chassis_number': error.detail ?? 'This car is already listed.' }
        : error.fieldErrorMap();
    const { patch: rest, removed } = withoutFields(patch, Object.keys(messages));
    if (removed.length === 0) {
      // The refusal names nothing that was sent, so sending the rest again cannot help.
      this.#noteErrors(
        Object.fromEntries(
          patchedPaths(patch).map((path) => [path, error.detail ?? 'This was not accepted.']),
        ),
      );
      return;
    }
    this.#pending.patch = mergePatches(rest, this.#pending.patch);
    const superseded = patchedPaths(this.#pending.patch);
    this.#noteErrors(
      Object.fromEntries(
        Object.entries(messages)
          .map(([path, message]) => [path.split('.').slice(0, 2).join('.'), message] as const)
          .filter(([path]) => removed.includes(path) && !superseded.includes(path)),
      ),
    );
  }

  #refusedRows(name: ListName, rows: readonly Row<object>[], error: ApiError): void {
    // A newer version of the list is already waiting; its answer is the one that counts.
    if (this.#pending.lists[name]) return;
    const errors: Record<string, string> = {};
    for (const [path, message] of Object.entries(error.fieldErrorMap())) {
      const [, index, ...field] = path.split('.');
      const row = rows[Number(index)];
      errors[row ? [name, row.key, ...field].join('.') : `${name}.list`] = message;
    }
    if (isEmpty(errors)) errors[`${name}.list`] = error.detail ?? 'This was not accepted.';
    this.#noteErrors(errors);
  }

  #refusedAsset(assetId: string, change: AssetPatch, error: ApiError): void {
    const messages = error.fieldErrorMap();
    const rest = Object.fromEntries(
      Object.entries(change).filter(([field]) => !(field in messages)),
    );
    if (Object.keys(rest).length < Object.keys(change).length && !isEmpty(rest)) {
      this.#pending.assets = {
        ...this.#pending.assets,
        [assetId]: { ...rest, ...this.#pending.assets[assetId] },
      };
    }
    this.#noteErrors(
      Object.fromEntries(
        Object.keys(change).flatMap((field) => {
          const message = isEmpty(messages) ? error.detail : messages[field];
          return message ? [[`asset.${assetId}.${field}`, message]] : [];
        }),
      ),
    );
  }

  #noteErrors(errors: Record<string, string>): void {
    this.#set({ errors: { ...this.#snapshot.errors, ...errors } });
  }

  /** Tries again at once, after a failure or after signing in again. */
  retry = (): void => {
    if (this.#snapshot.phase === 'failed' || this.#snapshot.phase === 'signed_out') {
      void this.flush();
    }
  };

  /**
   * Settles a conflict. "mine" stores the unsaved changes over the listing as it now
   * stands; "theirs" drops them and shows the listing as it now stands.
   */
  async resolve(choice: 'mine' | 'theirs'): Promise<void> {
    const current = this.#snapshot.conflict ?? (await this.#transport.listing());
    if (choice === 'theirs') {
      this.#pending = { patch: {}, lists: {}, assets: {} };
      const media = await this.#transport.media();
      this.#rebuild(current, media);
      this.#set({ phase: 'idle', savedAt: null });
      return;
    }
    this.#version = current.version;
    // Lists that were not touched here follow the other version; the rest is resent.
    const rows: Record<ListName, readonly Row<object>[]> = { ...rowsOf(current) };
    for (const name of listNames) {
      if (this.#pending.lists[name]) rows[name] = this.#snapshot.rows[name];
    }
    const changed = patchedPaths(this.#pending.patch);
    this.#set({
      listing: current,
      completeness: current.completeness,
      rows: rows as Rows,
      inputs: Object.fromEntries(
        Object.entries(this.#snapshot.inputs).filter(
          ([path]) =>
            changed.includes(path) || path in this.#snapshot.errors || path.startsWith('asset.'),
        ),
      ),
      conflict: null,
      phase: 'pending',
    });
    await this.flush();
  }

  /** Records a conflict that another request about this listing ran into. */
  noteConflict(current: Listing): void {
    this.#set({ phase: 'conflict', conflict: current });
  }

  // --- Files ------------------------------------------------------------------------

  /** Sends one file and shows its progress at `place`. Resolves to the asset, or null. */
  async upload(
    file: File,
    target: UploadTarget,
    place: string,
    options: { replaces?: string } = {},
  ): Promise<MediaAsset | null> {
    const id = rowKey();
    // A new attempt at the same place clears what went wrong with the last one.
    this.#set({
      uploads: [
        ...this.#snapshot.uploads.filter((entry) => entry.place !== place || entry.error === null),
        { id, place, name: file.name, stage: 'sending', error: null },
      ],
    });
    const change = (changes: Partial<UploadState>) =>
      this.#set({
        uploads: this.#snapshot.uploads.map((entry) =>
          entry.id === id ? { ...entry, ...changes } : entry,
        ),
      });
    try {
      const asset = await this.#transport.upload(file, target, (stage) => change({ stage }));
      // The old picture goes only once the new one has been accepted.
      if (options.replaces) await this.#transport.withdraw(options.replaces).catch(() => undefined);
      await this.refreshMedia();
      this.#set({ uploads: this.#snapshot.uploads.filter((entry) => entry.id !== id) });
      return asset;
    } catch (reason) {
      change({
        error:
          (isApiError(reason) && reason.detail) || 'The file was not sent. Check your connection.',
      });
      return null;
    }
  }

  dismissUpload(id: string): void {
    this.#set({ uploads: this.#snapshot.uploads.filter((entry) => entry.id !== id) });
  }

  /** Withdraws an upload. Rejects with an ApiError when it cannot be withdrawn. */
  async removeAsset(assetId: string): Promise<void> {
    await this.#transport.withdraw(assetId);
    const { [assetId]: _, ...assets } = this.#pending.assets;
    this.#pending.assets = assets;
    this.#set({
      errors: Object.fromEntries(
        Object.entries(this.#snapshot.errors).filter(
          ([path]) => !path.startsWith(`asset.${assetId}.`),
        ),
      ),
    });
    await this.refreshMedia();
  }

  /** Reads the files again, and with them what the listing still needs. */
  refreshMedia = async (): Promise<void> => {
    const [media, listing] = await Promise.all([
      this.#transport.media(),
      this.#transport.listing(),
    ]);
    this.#set({
      media,
      // An answer to an earlier version says nothing about the changes since.
      ...(listing.version === this.#version ? { completeness: listing.completeness } : {}),
    });
  };
}

/** Every upload of a listing in one list. */
export function allAssets(media: ListingMedia): MediaAsset[] {
  return [
    ...media.slots.flatMap((entry) => entry.assets),
    ...media.other_photos,
    ...media.documents,
  ];
}

function replaceAsset(media: ListingMedia, asset: MediaAsset): ListingMedia {
  const swap = (assets: MediaAsset[]) =>
    assets
      .map((entry) => (entry.id === asset.id ? asset : entry))
      .sort((a, b) => a.sort_order - b.sort_order);
  return {
    slots: media.slots.map((entry) => ({ ...entry, assets: swap(entry.assets) })),
    other_photos: swap(media.other_photos),
    documents: media.documents.map((entry) => (entry.id === asset.id ? asset : entry)),
  };
}

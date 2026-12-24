import { randomInt, randomUUID } from 'node:crypto';
import { readFileSync, readdirSync } from 'node:fs';
import path from 'node:path';
import { request, type APIRequestContext, type APIResponse } from '@playwright/test';

/*
 * Work for the staff pages, made the way the product makes it: every record below
 * comes about through the requests a buyer, a seller or a member of staff would send,
 * each from a session of their own. Nothing is written to the database directly, so the
 * records are complete, and a test can use them up without touching the demo data.
 *
 * Needs the API with its workers and the demo facilities on, and a demo account for each
 * staff role (`alder seed`).
 */

export type StaffRole =
  'support' | 'reviewer' | 'auction_manager' | 'finance' | 'compliance' | 'admin';

type Json = Record<string, unknown>;

/** The password of every account made here. */
export const PASSWORD = 'correct-horse-battery-9';
const REASON = 'Checked against the documents provided.';
const MEDIA = path.join(import.meta.dirname, '../../seed/demo/media');
const PDF = Buffer.from(
  '%PDF-1.4\n1 0 obj << /Type /Catalog /Pages 2 0 R >> endobj\n' +
    '2 0 obj << /Type /Pages /Kids [] /Count 0 >> endobj\ntrailer << /Root 1 0 R >>\n%%EOF\n',
);

/** The guided photographs every listing needs, and the demo plate that stands in for each. */
const REQUIRED_PHOTOS = [
  ['front_three_quarter', 'exterior', 'front-and-left-side'],
  ['rear_three_quarter', 'exterior', 'rear-and-right-side'],
  ['left_side', 'exterior', 'cover'],
  ['right_side', 'exterior', 'right-side'],
  ['dashboard', 'interior', 'dashboard'],
  ['odometer', 'interior', 'odometer'],
  ['front_seats', 'interior', 'front-seats'],
  ['engine_bay', 'mechanical', 'engine-bay'],
] as const;

const digits = (count: number) =>
  Array.from({ length: count }, () => String(randomInt(10))).join('');

const pause = (ms: number) => new Promise((resolve) => setTimeout(resolve, ms));

/** Repeats a check until it holds: workers act a moment after a request is answered. */
export async function eventually(what: string, check: () => Promise<boolean>, seconds = 30) {
  for (const deadline = Date.now() + seconds * 1000; Date.now() < deadline;) {
    if (await check()) return;
    await pause(200);
  }
  throw new Error(`${what} did not happen within ${seconds} seconds`);
}

/** Somebody with a browser session of their own, talking to the API through the web server. */
export class Person {
  readonly #context: APIRequestContext;
  readonly #base: string;
  readonly email: string;
  readonly name: string;
  id = '';
  #csrf: string | null = null;

  private constructor(context: APIRequestContext, base: string, email: string, name: string) {
    this.#context = context;
    this.#base = base;
    this.email = email;
    this.name = name;
  }

  /** `base` is where the API answers: the web origin with /api, or the API itself. */
  static async create(base: string, email = '', name = ''): Promise<Person> {
    const context = await request.newContext({
      // Each person arrives from an address of their own, as far as the API can tell.
      extraHTTPHeaders: {
        'X-Forwarded-For': `198.18.${randomInt(1, 255)}.${randomInt(1, 255)}`,
        'User-Agent': `alder-e2e ${randomUUID()}`,
      },
    });
    return new Person(context, base, email, name);
  }

  async #token(): Promise<string> {
    if (this.#csrf === null) {
      const session = (await (await this.#context.get(`${this.#base}/v1/session`)).json()) as {
        csrf_token: string;
        user: { id: string } | null;
      };
      this.#csrf = session.csrf_token;
      this.id = session.user?.id ?? '';
    }
    return this.#csrf;
  }

  /** The session changed hands: read its token again before the next change. */
  async renewed(): Promise<void> {
    this.#csrf = null;
    await this.#token();
  }

  async #read<T>(response: APIResponse, what: string): Promise<T> {
    if (!response.ok()) {
      throw new Error(`${what}: ${response.status()} ${(await response.text()).slice(0, 600)}`);
    }
    return (response.status() === 204 ? null : await response.json()) as T;
  }

  async get<T = Json>(url: string): Promise<T> {
    return this.#read<T>(await this.#context.get(`${this.#base}${url}`), `GET ${url}`);
  }

  async send<T = Json>(
    method: 'POST' | 'PUT' | 'PATCH',
    url: string,
    data?: Json,
    headers: Record<string, string> = {},
  ): Promise<T> {
    const response = await this.#context.fetch(`${this.#base}${url}`, {
      method,
      data,
      headers: { 'X-CSRF-Token': await this.#token(), ...headers },
    });
    return this.#read<T>(response, `${method} ${url}`);
  }

  /** Sends a file through quarantine and waits until it can be used. */
  async upload(target: Json, file: { name: string; type: string; data: Buffer }): Promise<string> {
    const ticket = await this.send<{ asset_id: string }>('POST', '/v1/uploads', {
      ...target,
      filename: file.name,
      content_type: file.type,
      byte_size: file.data.length,
    });
    const response = await this.#context.put(
      `${this.#base}/v1/uploads/${ticket.asset_id}/content`,
      {
        data: file.data,
        headers: { 'X-CSRF-Token': await this.#token(), 'Content-Type': file.type },
      },
    );
    await this.#read(response, 'sending a file');
    await eventually('processing an upload', async () => {
      const asset = await this.get<{ status: string }>(`/v1/media/${ticket.asset_id}`);
      return asset.status === 'ready';
    });
    return ticket.asset_id;
  }

  async close(): Promise<void> {
    await this.#context.dispose();
  }
}

/** A demo plate by its name without the number in front: "engine-bay". */
function photograph(folder: string, plate: string) {
  const name = readdirSync(path.join(MEDIA, folder)).find((file) =>
    new RegExp(`^\\d+-${plate}\\.jpg$`).test(file),
  );
  if (!name) throw new Error(`There is no plate "${plate}" in ${folder}.`);
  return { name, type: 'image/jpeg', data: readFileSync(path.join(MEDIA, folder, name)) };
}

/** The address of the demo account that holds a staff role. */
export async function staffEmail(base: string, role: StaffRole): Promise<string> {
  const visitor = await Person.create(base);
  const accounts = await visitor.get<{ staff: { email: string; staff_roles: string[] }[] }>(
    '/v1/dev/demo-accounts',
  );
  await visitor.close();
  const account = accounts.staff.find(
    ({ staff_roles: roles }) => roles.length === 1 && roles[0] === role,
  );
  if (!account) throw new Error(`There is no demo account for the ${role} role: run the seed.`);
  return account.email;
}

/** A session of the demo account that holds a staff role. */
export async function staffMember(base: string, role: StaffRole): Promise<Person> {
  const person = await Person.create(base, await staffEmail(base, role), role);
  await person.send('POST', '/v1/dev/demo-login', { email: person.email });
  await person.renewed();
  return person;
}

/** A new account with a verified email address and mobile number. */
export async function newMember(base: string, name: string): Promise<Person> {
  const person = await Person.create(base, `e2e-${randomUUID()}@demo.alder.example`, name);
  await person.send('POST', '/v1/auth/sign-up', {
    email: person.email,
    password: PASSWORD,
    display_name: name,
  });
  await person.renewed();
  const messages = async (to: string) =>
    (
      await person.get<{ items: { template: string; links: string[]; codes: string[] }[] }>(
        `/v1/dev/mailbox?to=${encodeURIComponent(to)}`,
      )
    ).items;
  const link = (await messages(person.email)).find((item) => item.template === 'email_verify');
  const token = new URL(link!.links[0]!).searchParams.get('token');
  await person.send('POST', '/v1/auth/email/verify', { token });
  const phone = `+92300${digits(7)}`;
  await person.send('POST', '/v1/auth/phone/start', { phone });
  const text = (await messages(phone)).find((item) => item.template === 'phone_otp');
  await person.send('POST', '/v1/auth/phone/verify', { code: text!.codes[0] });
  await person.renewed();
  return person;
}

const identityDocument = (person: Person) =>
  person.upload({ purpose: 'identity_document' }, photograph('lot-024', 'documents'));

const nationalId = () => `35202-${digits(7)}-${digits(1)}`;

/** A seller profile that waits for review. */
export async function applyToSell(person: Person, overrides: Json = {}): Promise<void> {
  await person.send('PUT', '/v1/seller/profile', {
    seller_type: 'individual',
    legal_name: person.name,
    business_name: null,
    address_line: 'House 14, Street 7, Phase 5',
    city: 'Lahore',
    national_id_number: nationalId(),
    id_document_asset_id: await identityDocument(person),
    ...overrides,
  });
  await person.send('POST', '/v1/seller/profile/submit');
}

/** A bidder profile that waits for review. */
export async function applyToBid(person: Person): Promise<void> {
  await person.send('PUT', '/v1/me/bidder-profile', {
    legal_name: person.name,
    address_line: 'Flat 3, Block C, Model Town',
    city: 'Karachi',
    national_id_number: nationalId(),
    id_document_asset_id: await identityDocument(person),
  });
  await person.send('POST', '/v1/me/bidder-profile/submit');
}

export async function verifiedSeller(
  base: string,
  reviewer: Person,
  name: string,
  overrides: Json = {},
): Promise<Person> {
  const seller = await newMember(base, name);
  await applyToSell(seller, overrides);
  await reviewer.send('POST', `/v1/admin/seller-profiles/${seller.id}/decision`, {
    decision: 'verify',
    reason: REASON,
  });
  return seller;
}

export async function approvedBidder(
  base: string,
  reviewer: Person,
  name: string,
): Promise<Person> {
  const buyer = await newMember(base, name);
  await applyToBid(buyer);
  await reviewer.send('POST', `/v1/admin/bidder-profiles/${buyer.id}/decision`, {
    decision: 'approve',
    reason: REASON,
  });
  return buyer;
}

export interface ListingOptions {
  /** Folder of demo plates to use as photographs. */
  media?: string;
  specification?: Json;
  history?: Json;
  /** Whole currency units; null for a listing without reserve. */
  reserve?: string | null;
  openingBid?: string;
}

/** A listing that has everything it needs and waits for review. */
export async function submittedListing(
  seller: Person,
  options: ListingOptions = {},
): Promise<{ id: string; photos: string[] }> {
  const folder = options.media ?? 'submission-submitted-picanto';
  const reserve = options.reserve === undefined ? '8400000' : options.reserve;
  const created = await seller.send<{ id: string; version: number }>('POST', '/v1/seller/listings');
  const url = `/v1/seller/listings/${created.id}`;
  const photos: string[] = [];
  for (const [slot, category, plate] of REQUIRED_PHOTOS) {
    photos.push(
      await seller.upload(
        { purpose: 'listing_photo', listing_id: created.id, category, slot },
        photograph(folder, plate),
      ),
    );
  }
  await seller.upload(
    { purpose: 'ownership_document', listing_id: created.id },
    { name: 'registration-book.pdf', type: 'application/pdf', data: PDF },
  );
  const saved = await seller.send<{ version: number }>('PATCH', url, {
    version: created.version,
    authority: {
      authority_to_sell: 'registered_owner',
      owners_count: 1,
      ownership_notes: 'Bought new by the seller in 2022.',
    },
    identification: {
      chassis_number: `E2E${randomUUID().replaceAll('-', '').slice(0, 14).toUpperCase()}`,
      registration_number: `LEB-${digits(4)}`,
      registration_region: 'Punjab',
      registration_year: 2022,
      registration_status: 'registered',
    },
    specification: {
      make: 'Honda',
      model: 'Civic',
      trim: 'RS',
      year: 2022,
      body_type: 'sedan',
      fuel_type: 'petrol',
      transmission: 'cvt',
      drivetrain: 'fwd',
      engine_cc: 1498,
      exterior_color: 'Meteoroid Grey',
      interior_color: 'Black',
      seats: 5,
      assembly: 'local',
      mileage_km: 38400,
      ...options.specification,
    },
    history: {
      accident_history: 'none_declared',
      lien_status: 'none_declared',
      service_history_summary: 'Serviced by the authorised dealer every 10,000 km.',
      seller_description: 'Used for the daily commute and garaged at night.',
      known_faults_summary: 'Stone chips on the front bumper and kerb rash on one wheel.',
      ...options.history,
    },
    collection: {
      pickup_city: 'Lahore',
      pickup_address: 'House 14, Street 7, Phase 5, Lahore',
      viewing_available: true,
      viewing_notes: 'Weekday evenings, by appointment.',
    },
    reserve: {
      reserve_choice: reserve === null ? 'no_reserve' : 'reserve',
      ...(reserve === null ? {} : { reserve }),
      proposed_opening_bid: options.openingBid ?? '7900000',
      proposed_duration_days: 7,
    },
  });
  const stated = await seller.send<{ version: number }>('PUT', `${url}/findings`, {
    version: saved.version,
    findings: [
      {
        area: 'Front bumper',
        finding: 'Stone chips',
        severity: 'minor',
        description: 'Several small chips along the lower edge.',
        closeup_asset_id: photos[0],
      },
    ],
  });
  const terms = await seller.get<{ terms: { current: { version: string } } }>(url);
  await seller.send('POST', `${url}/submit`, {
    version: stated.version,
    accept_seller_terms_version: terms.terms.current.version,
  });
  return { id: created.id, photos };
}

export async function clearPhotographs(reviewer: Person, photos: readonly string[]) {
  for (const photo of photos) {
    await reviewer.send('POST', `/v1/admin/media/${photo}/redaction`, {
      status: 'not_required',
      reason: 'No number plate or personal detail is visible.',
    });
  }
}

export async function approvedListing(
  seller: Person,
  reviewer: Person,
  options: ListingOptions = {},
): Promise<string> {
  const { id, photos } = await submittedListing(seller, options);
  await clearPhotographs(reviewer, photos);
  await reviewer.send('POST', `/v1/admin/listings/${id}/review`, {
    decision: 'approved',
    reason: REASON,
  });
  await eventually('publishing the photographs', async () => {
    const assets = await Promise.all(
      photos.map((photo) => seller.get<{ status: string }>(`/v1/media/${photo}`)),
    );
    return assets.every((asset) => asset.status === 'published');
  });
  return id;
}

export interface AuctionPlan {
  opening?: string;
  increment?: string;
  /** Must be what the seller recorded on the listing. */
  reserve?: string | null;
  startsInSeconds: number;
  runsForSeconds: number;
}

export async function draftAuction(
  manager: Person,
  listingId: string,
  plan: AuctionPlan,
): Promise<string> {
  const starts = Date.now() + plan.startsInSeconds * 1000;
  const draft = await manager.send<{ auction_id: string }>('POST', '/v1/admin/auctions', {
    listing_id: listingId,
    opening_bid: plan.opening ?? '7900000',
    increment: plan.increment ?? '25000',
    reserve: plan.reserve === undefined ? '8400000' : plan.reserve,
    starts_at: new Date(starts).toISOString(),
    ends_at: new Date(starts + plan.runsForSeconds * 1000).toISOString(),
    reason: REASON,
  });
  return draft.auction_id;
}

export async function publishAuction(manager: Person, auctionId: string): Promise<void> {
  await manager.send('POST', `/v1/admin/auctions/${auctionId}/publish`, { reason: REASON });
}

/**
 * Publishes an auction and waits until bidding has opened and the worker has recorded it:
 * a review made in the moment between the two is out of date once it has.
 */
export async function liveAuction(
  manager: Person,
  listingId: string,
  plan: Omit<AuctionPlan, 'startsInSeconds'>,
): Promise<string> {
  const id = await draftAuction(manager, listingId, { ...plan, startsInSeconds: 2 });
  await publishAuction(manager, id);
  await eventually('the start of the auction', async () => {
    const state = await manager.get<{ status: string }>(`/v1/auctions/${id}/state`);
    return state.status === 'live';
  });
  return id;
}

/** Reviews an amount and confirms it, accepting the buyer terms on the way. */
export async function placeBid(buyer: Person, auctionId: string, amount: string): Promise<void> {
  const url = `/v1/auctions/${auctionId}`;
  const me = await buyer.get<{ terms: { accepted: boolean; version: string } }>(`${url}/me`);
  const quote = await buyer.send<{ quote_id: string }>('POST', `${url}/bid-quotes`, {
    amount,
    ...(me.terms.accepted ? {} : { accept_terms_version: me.terms.version }),
  });
  await buyer.send(
    'POST',
    `${url}/bids`,
    { quote_id: quote.quote_id, amount },
    { 'Idempotency-Key': randomUUID() },
  );
}

/** Reports a lot as a visitor and returns the number of the case it opened. */
export async function reportedLot(base: string, auctionId: string): Promise<number> {
  const visitor = await Person.create(base);
  const receipt = await visitor.send<{ case_number: number }>(
    'POST',
    `/v1/auctions/${auctionId}/reports`,
    {
      reason_code: 'misleading_photos',
      details: 'The gallery shows alloy wheels, but the text says the car is on steel wheels.',
      reporter_email: 'visitor@demo.alder.example',
    },
  );
  await visitor.close();
  return receipt.case_number;
}

/** Sends a message through the support form and returns the number of its case. */
export async function supportRequest(base: string, message: string): Promise<number> {
  const visitor = await Person.create(base);
  const receipt = await visitor.send<{ case_number: number }>('POST', '/v1/support/requests', {
    name: 'Danish Rehman',
    email: 'visitor@demo.alder.example',
    topic: 'buying',
    message,
  });
  await visitor.close();
  return receipt.case_number;
}

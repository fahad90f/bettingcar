import type { Browser, Page } from '@playwright/test';
import {
  applyToSell,
  approvedBidder,
  approvedListing,
  clearPhotographs,
  draftAuction,
  liveAuction,
  newMember,
  placeBid,
  reportedLot,
  staffMember,
  submittedListing,
  verifiedSeller,
  type Person,
  type StaffRole,
} from './admin-data';
import {
  expect,
  expectAccessible,
  expectNoHorizontalOverflow,
  test as base,
  visit,
} from './fixtures';
import { signInAs } from './support/demo';

/*
 * The staff area against a running API with the demo data. What a test changes it makes
 * for itself first (see admin-data.ts), so the demo records stay as they were.
 */

const colleagues: Readonly<Record<StaffRole, string>> = {
  reviewer: 'Rabia (Review)',
  auction_manager: 'Imran (Auctions)',
  finance: 'Saad (Finance)',
  compliance: 'Mehwish (Compliance)',
  support: 'Ali (Support)',
  admin: 'Farah (Admin)',
};

/** What each role finds beside "Overview", in the order it is listed. */
const navigation: Readonly<Record<StaffRole, readonly string[]>> = {
  support: ['Listings', 'Auctions', 'Questions', 'Cases', 'Settlements', 'Search', 'Accounts'],
  reviewer: ['Sellers', 'Bidders', 'Listings'],
  auction_manager: ['Listings', 'Auctions', 'Approvals'],
  finance: ['Cases', 'Approvals', 'Payout destinations', 'Settlements', 'Reconciliation'],
  compliance: [
    'Listings',
    'Auctions',
    'Suspicious bidding',
    'Cases',
    'Approvals',
    'Payout destinations',
    'Settlements',
    'Search',
    'Accounts',
  ],
  admin: [
    'Sellers',
    'Bidders',
    'Listings',
    'Auctions',
    'Questions',
    'Suspicious bidding',
    'Cases',
    'Approvals',
    'Payout destinations',
    'Settlements',
    'Reconciliation',
    'Search',
    'Accounts',
    'Staff',
    'Audit log',
  ],
};

const addresses: Readonly<Record<string, string>> = {
  Sellers: '/admin/sellers',
  Bidders: '/admin/bidders',
  Listings: '/admin/listings',
  Auctions: '/admin/auctions',
  Questions: '/admin/questions',
  'Suspicious bidding': '/admin/flags',
  Cases: '/admin/cases',
  Approvals: '/admin/approvals',
  'Payout destinations': '/admin/payout-destinations',
  Settlements: '/admin/settlements',
  Reconciliation: '/admin/reconciliation',
  Search: '/admin/search',
  Accounts: '/admin/users',
  Staff: '/admin/staff',
  'Audit log': '/admin/audit',
};

const REASON = 'Checked for the end-to-end test.';

/** `api`: where the API answers through the web server, for the work done beforehand. */
const test = base.extend<{ api: string }>({
  api: async ({ baseURL }, provide) => provide(`${baseURL}/api`),
});

/** A second person in a browser of their own. */
async function colleague(browser: Browser, baseURL: string | undefined, role: StaffRole) {
  const context = await browser.newContext({ baseURL });
  const page = await context.newPage();
  await signInAs(page, colleagues[role], '/admin');
  return page;
}

/** Fills in the reason of the open dialog, confirms it and waits until it is done. */
async function decide(page: Page, confirm: string, reason = REASON) {
  const dialog = page.getByRole('dialog');
  await dialog.getByRole('textbox', { name: 'Reason' }).fill(reason);
  await dialog.getByRole('button', { name: confirm, exact: true }).click();
  await expect(dialog).toBeHidden();
}

test.describe('who gets in', () => {
  test('a visitor is asked to sign in and then sees the page', async ({ page }) => {
    await visit(page, '/admin/cases?status=all');
    await expect(page).toHaveURL(/\/sign-in\?next=/);
    expect(new URL(page.url()).searchParams.get('next')).toContain('/admin/cases');
  });

  test('a member finds no staff page', async ({ page }) => {
    await signInAs(page, 'Bilal Ahmed');
    for (const path of ['/admin', ...Object.values(addresses), '/admin/auctions/new']) {
      expect((await visit(page, path))?.status(), path).toBe(404);
    }
    await expect(page.getByRole('navigation', { name: 'Staff area' })).toHaveCount(0);
  });

  for (const role of Object.keys(colleagues) as StaffRole[]) {
    test(`${role} sees only the pages of the role`, async ({ page }) => {
      test.setTimeout(90_000);
      await signInAs(page, colleagues[role], '/admin');
      const links = page
        .getByRole('navigation', { name: 'Staff area' })
        .getByRole('link')
        .filter({ visible: true });
      const labels = (await links.allInnerTexts()).map((label) =>
        label
          .replace(/\s*\(?\d+\)?$/, '')
          .replace(/\s+/g, ' ')
          .trim(),
      );
      expect(labels).toEqual(['Overview', ...navigation[role]]);
      for (const [label, path] of Object.entries(addresses)) {
        const status = (await page.request.get(path)).status();
        expect(status, `${role} at ${path}`).toBe(navigation[role].includes(label) ? 200 : 404);
      }
    });
  }
});

test.describe('review', () => {
  test('a listing is reviewed and approved', async ({ page, api }) => {
    test.setTimeout(180_000);
    const reviewer = await staffMember(api, 'reviewer');
    const seller = await verifiedSeller(api, reviewer, 'Adeel Farooq');
    const listing = await submittedListing(seller);
    // One photograph is left for the browser; the others are cleared beforehand.
    await clearPhotographs(reviewer, listing.photos.slice(1));

    await signInAs(page, colleagues.reviewer, `/admin/listings/${listing.id}`);
    await expect(page.getByRole('heading', { level: 1 })).toContainText('Honda Civic');
    await expect(page.getByText('Used for the daily commute')).toBeVisible();

    // Something is still open, so the approval is refused and says what it is.
    const dialog = page.getByRole('dialog');
    await page.getByRole('button', { name: 'Approve', exact: true }).click();
    await dialog.getByRole('textbox', { name: 'Reason' }).fill(REASON);
    await dialog.getByRole('button', { name: 'Approve the listing' }).click();
    await expect(dialog.getByText('Not possible yet')).toBeVisible();
    await expect(dialog.getByRole('listitem')).toHaveCount(1);
    await expectAccessible(page);
    await dialog.getByRole('button', { name: 'Cancel' }).click();

    await page.getByRole('button', { name: 'Review the photograph that waits' }).click();
    await dialog.getByRole('button', { name: 'Add a region' }).click();
    await dialog.getByRole('spinbutton', { name: 'Region 1: width, percent' }).fill('22');
    await expect(dialog.getByText('1 of at most')).toBeVisible();
    await expect(dialog.getByRole('radio', { name: 'Cover the marked regions' })).toBeChecked();
    await expectAccessible(page);
    await dialog.getByRole('textbox', { name: 'Reason' }).fill('The number plate is covered.');
    await dialog.getByRole('button', { name: 'Save the review' }).click();
    await expect(dialog).toBeHidden();

    await page.getByRole('button', { name: 'Approve', exact: true }).click();
    // A decision without a reason goes nowhere.
    await dialog.getByRole('button', { name: 'Approve the listing' }).click();
    await expect(dialog.getByText('Give a reason of at least 10 characters.')).toBeVisible();
    await expectAccessible(page);
    await decide(page, 'Approve the listing');
    await expect(page.getByText('Approved, not in auction')).toBeVisible();
    await expect(page.getByRole('button', { name: 'Approve', exact: true })).toHaveCount(0);

    await Promise.all([reviewer, seller].map((person) => person.close()));
  });

  test('a seller is told what stops them when rejected', async ({ page, api }) => {
    const applicant = await newMember(api, 'Zubair Anjum');
    await applyToSell(applicant);
    await signInAs(page, colleagues.reviewer, `/admin/sellers/${applicant.id}`);
    await page.getByRole('button', { name: 'Reject', exact: true }).click();
    await decide(page, 'Reject the profile', 'The identity document cannot be read.');
    await expect(page.getByText('The identity document cannot be read.')).toBeVisible();
    const profile = await applicant.get<{ status: string }>('/v1/seller/profile');
    expect(profile.status).toBe('rejected');
    await applicant.close();
  });
});

test.describe('auctions', () => {
  test('an auction is drafted and published', async ({ page, api }) => {
    test.setTimeout(180_000);
    const reviewer = await staffMember(api, 'reviewer');
    const seller = await verifiedSeller(api, reviewer, 'Sadia Kamal');
    const listing = await approvedListing(seller, reviewer);

    await signInAs(page, colleagues.auction_manager, `/admin/listings/${listing}`);
    await page.getByRole('link', { name: 'Draft an auction' }).click();
    await expect(page.getByRole('heading', { level: 1 })).toContainText('Draft an auction');
    await expect(page.getByRole('textbox', { name: 'Opening bid' })).toHaveValue('7,900,000');
    await page.getByRole('textbox', { name: 'Reason' }).fill(REASON);

    // The reserve is the seller's: another figure than theirs is refused.
    await page.getByRole('radio', { name: 'The seller has set a reserve' }).click();
    const reserve = page.getByRole('textbox', { name: 'Amount of the reserve' });
    await reserve.fill('8000000');
    await page.getByRole('button', { name: 'Save the draft' }).click();
    await expect(reserve).toHaveAttribute('aria-invalid', 'true');
    await expectAccessible(page);
    await reserve.fill('8400000');
    await page.getByRole('button', { name: 'Save the draft' }).click();

    await expect(page.getByText('Draft, not published')).toBeVisible();
    await expect(page.getByText('Nothing stands in the way.')).toBeVisible();
    await expect(
      page.getByText('Bids, the deadline and the winner cannot be edited'),
    ).toBeVisible();
    await page.getByRole('button', { name: 'Publish', exact: true }).click();
    await decide(page, 'Publish the auction');
    await expect(page.getByText('Scheduled', { exact: true }).first()).toBeVisible();
    await expect(page.getByRole('button', { name: 'Publish', exact: true })).toHaveCount(0);
    await expect(page.getByRole('heading', { name: 'Bid ledger' })).toBeVisible();

    // Before bidding opens, one person can cancel.
    await page.getByRole('button', { name: 'Cancel the auction' }).click();
    await decide(page, 'Cancel the auction', 'The seller has sold the car elsewhere.');
    await expect(page.getByText('Cancelled', { exact: true }).first()).toBeVisible();
    await Promise.all([reviewer, seller].map((person) => person.close()));
  });

  test('a live lot is cancelled only by a second person', async ({
    page,
    browser,
    baseURL,
    api,
  }) => {
    test.setTimeout(240_000);
    const reviewer = await staffMember(api, 'reviewer');
    const manager = await staffMember(api, 'auction_manager');
    const seller = await verifiedSeller(api, reviewer, 'Farhan Siddiqui');
    const buyer = await approvedBidder(api, reviewer, 'Iqra Nadeem');
    const listing = await approvedListing(seller, reviewer);
    const auction = await liveAuction(manager, listing, { runsForSeconds: 6 * 3600 });
    await placeBid(buyer, auction, '7900000');

    await signInAs(page, colleagues.auction_manager, `/admin/auctions/${auction}`);
    await page.getByRole('button', { name: 'Request cancellation' }).click();
    await decide(page, 'Send the request', 'The chassis number does not match the papers.');
    await expect(page.getByText('It waits for a second authorised person')).toBeVisible();
    await expect(page.getByRole('button', { name: 'Request cancellation' })).toHaveCount(0);
    const status = () =>
      manager.get<{ status: string; bids: unknown[] }>(`/v1/admin/auctions/${auction}`);
    expect((await status()).status).toBe('live');

    // The person who asked is told why they cannot approve, and the API refuses them too.
    await page.getByRole('link', { name: 'Open the request' }).click();
    await expect(page.getByText('You made this request, so you cannot approve')).toBeVisible();
    await expect(page.getByRole('button', { name: 'Approve' })).toHaveCount(0);
    await expect(page.getByRole('button', { name: 'Withdraw the request' })).toBeVisible();
    await expectAccessible(page);
    const approval = new URL(page.url()).pathname.split('/').pop()!;
    await expect(
      manager.send('POST', `/v1/admin/approvals/${approval}/approve`, { reason: REASON }),
    ).rejects.toThrow(/: (403|409|422) /);
    expect((await status()).status).toBe('live');

    const second = await colleague(browser, baseURL, 'compliance');
    await visit(second, `/admin/approvals/${approval}`);
    await second.getByRole('button', { name: 'Approve', exact: true }).click();
    await decide(second, 'Approve and cancel the lot');
    await expect(second.getByText('Approved and carried out')).toBeVisible();

    await visit(page, `/admin/auctions/${auction}`);
    await expect(page.getByText('Cancelled', { exact: true }).first()).toBeVisible();
    // The bid that was accepted is still there.
    expect((await status()).bids).toHaveLength(1);
    await expect(page.getByText('PKR 7,900,000').first()).toBeVisible();
    await second.context().close();
    await Promise.all([reviewer, manager, seller, buyer].map((person: Person) => person.close()));
  });
});

test('a report is taken, noted and decided', async ({ page, api }) => {
  test.setTimeout(180_000);
  const reviewer = await staffMember(api, 'reviewer');
  const manager = await staffMember(api, 'auction_manager');
  const seller = await verifiedSeller(api, reviewer, 'Bushra Latif');
  const listing = await approvedListing(seller, reviewer);
  const auction = await draftAuction(manager, listing, {
    startsInSeconds: 3600,
    runsForSeconds: 6 * 3600,
  });
  await manager.send('POST', `/v1/admin/auctions/${auction}/publish`, { reason: REASON });
  const number = await reportedLot(api, auction);

  await signInAs(page, colleagues.support, `/admin/cases?type=report&q=${number}`);
  await page
    .getByRole('link', { name: /Report on|misleading|Lot/i })
    .first()
    .click();
  await expect(page.getByText('The gallery shows alloy wheels')).toBeVisible();
  await page.getByRole('button', { name: 'Take the case' }).click();
  await decide(page, 'Take the case');
  await expect(page.getByRole('button', { name: 'Give it back' })).toBeVisible();

  await page.getByRole('radio', { name: 'Only the staff' }).click();
  await page.getByRole('textbox', { name: 'Text' }).fill('The wheels are alloy.');
  await page.getByRole('button', { name: 'Add the note' }).click();
  await expect(page.getByText('The wheels are alloy.')).toBeVisible();
  await expect(page.getByText('Staff only').first()).toBeVisible();

  await page.getByRole('button', { name: 'Decide the case' }).click();
  const dialog = page.getByRole('dialog');
  // Only what a report can come to is offered: nothing here concerns money.
  await expect(dialog.getByRole('radio')).toHaveCount(3);
  await expectAccessible(page);
  await dialog.getByRole('radio', { name: 'The report did not show a problem' }).click();
  await decide(page, 'Close the case with this outcome');
  await expect(page.getByText('Resolved', { exact: true }).first()).toBeVisible();
  await expect(page.getByRole('button', { name: 'Decide the case' })).toHaveCount(0);
  await Promise.all([reviewer, manager, seller].map((person) => person.close()));
});

test('an account is suspended with a reason and reinstated', async ({ page, api }) => {
  const member = await newMember(api, 'Noman Riaz');
  await signInAs(page, colleagues.compliance, `/admin/users/${member.id}`);
  await page.getByRole('button', { name: 'Suspend the account' }).click();
  await decide(page, 'Suspend the account', 'Two accounts with the same identity number.');
  await expect(page.getByText('Two accounts with the same identity number.').first()).toBeVisible();
  const session = await member.get<{ authenticated: boolean }>('/v1/session');
  expect(session.authenticated).toBe(false);
  await page.getByRole('button', { name: 'Reinstate the account' }).click();
  await decide(page, 'Reinstate the account', 'The second account belongs to a relative.');
  await expect(page.getByRole('button', { name: 'Suspend the account' })).toBeVisible();
  await member.close();
});

test('staff roles are given by an administrator, and not to oneself', async ({ page, api }) => {
  const member = await newMember(api, 'Hafsa Jamil');
  await signInAs(page, colleagues.admin, `/admin/users/${member.id}`);
  await page.getByRole('button', { name: 'Give a staff role' }).click();
  const dialog = page.getByRole('dialog');
  await dialog.getByRole('checkbox', { name: 'Support' }).click();
  await expect(dialog.getByText('a staff account can never bid')).toBeVisible();
  await expectAccessible(page);
  await decide(page, 'Save the roles', 'Joins the support desk in January.');
  await expect(page.getByText('Granted by Farah (Admin)')).toBeVisible();

  await page.getByRole('button', { name: 'Change roles of Hafsa Jamil' }).click();
  await dialog.getByRole('checkbox', { name: 'Support' }).click();
  await decide(page, 'Save the roles', 'The start was put off.');
  await expect(page.getByText('This is not a staff account.')).toBeVisible();

  await visit(page, '/admin/staff');
  await expect(page.getByText('These are your own roles.')).toBeVisible();
  await expect(page.getByRole('button', { name: 'Change roles of Farah (Admin)' })).toHaveCount(0);
  await member.close();
});

test('records are found by lot number, and the log keeps what was typed out', async ({ page }) => {
  await signInAs(page, colleagues.admin, '/admin/search');
  await page
    .getByRole('searchbox')
    .or(page.getByRole('textbox', { name: 'Search' }))
    .fill('Lot 24');
  await page.getByRole('main').getByRole('button', { name: 'Search' }).click();
  await page
    .getByRole('region', { name: 'Auctions' })
    .getByRole('link', { name: /^Lot 024/ })
    .click();
  await expect(page.getByRole('heading', { level: 1 })).toContainText('Lot 024');

  await visit(page, '/admin/audit?action=records.searched');
  await expect(page.getByText('Records searched').first()).toBeVisible();
  await page
    .getByText(/^Details of entry/)
    .first()
    .click();
  await expect(page.getByRole('main')).not.toContainText('Lot 24');
  // The log is read here and changed nowhere.
  await expect(page.getByRole('main').getByRole('button')).toHaveText(['Show']);
});

test('every list and its first record are accessible and fit 320 pixels', async ({
  page,
  browserErrors,
}) => {
  test.setTimeout(300_000);
  await signInAs(page, colleagues.admin, '/admin');
  const paths = [
    '/admin',
    ...Object.values(addresses),
    '/admin/auctions/new',
    '/admin/search?q=honda',
    ...['sellers', 'bidders', 'listings', 'flags', 'approvals', 'payout-destinations'].map(
      (list) => `/admin/${list}?status=all`,
    ),
  ];
  const details = new Map<string, string>();
  const check = async (path: string) => {
    await visit(page, path);
    await expect(page.getByRole('heading', { level: 1 })).toHaveCount(1);
    await expectAccessible(page);
    await expectNoHorizontalOverflow(page, 320);
  };
  for (const path of paths) {
    await check(path);
    const links = await page
      .locator('main table a[href^="/admin/"]')
      .evaluateAll((found) => found.map((link) => link.getAttribute('href')!));
    for (const link of links) {
      const [, , kind, id] = link.split('/');
      if (id && /^[0-9a-f-]{36}$/.test(id) && !details.has(kind!)) details.set(kind!, link);
    }
  }
  expect([...details.keys()].sort()).toEqual([
    'approvals',
    'auctions',
    'bidders',
    'cases',
    'flags',
    'listings',
    'sellers',
    'settlements',
    'users',
  ]);
  for (const path of details.values()) await check(path);
  expect(browserErrors).toEqual([]);
});

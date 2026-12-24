import type { Browser, Page } from '@playwright/test';
import {
  approvedBidder,
  clearPhotographs,
  draftAuction,
  eventually,
  PASSWORD,
  staffMember,
  submittedListing,
  verifiedSeller,
} from './admin-data';
import { expect, test, visit } from './fixtures';
import { pkr, signInAs } from './support/demo';
import { photograph } from './support/people';

/*
 * One car from its submission to the seller's money, with everybody at a browser of
 * their own: a seller, a reviewer, an auction manager, two buyers and two more members
 * of staff for the payout. The forms a seller and a buyer fill in before this have
 * tests of their own; here they are sent through the API.
 *
 * The lot closes for real, so the test waits out the extension that the last bid
 * earns: it takes about four minutes.
 */

const REASON = 'Checked for the end-to-end test.';
const FIRST = 7_900_000;
const WINNING = 8_475_000;

test.use({ actionTimeout: 60_000 });

const panel = (page: Page) => page.getByRole('region', { name: /^Bidding on Lot/ });
const dialog = (page: Page) => page.getByRole('dialog');

async function someone(browser: Browser, baseURL: string | undefined): Promise<Page> {
  return (await browser.newContext({ baseURL })).newPage();
}

/** Signs in with an email address and a password, as a member does. */
async function signIn(page: Page, email: string, next: string) {
  await visit(page, `/sign-in?next=${encodeURIComponent(next)}`);
  await page.getByLabel('Email address').fill(email);
  await page.getByLabel('Password').fill(PASSWORD);
  await page.getByRole('button', { name: 'Sign in', exact: true }).click();
  await page.waitForURL((url) => url.pathname !== '/sign-in');
}

async function bid(page: Page, amount: number) {
  await panel(page)
    .getByRole('textbox', { name: /Your bid/ })
    .fill(String(amount));
  await panel(page).getByRole('button', { name: 'Review bid' }).click();
  const terms = dialog(page).getByRole('checkbox', { name: /I have read and accept/ });
  const final = dialog(page).getByRole('button', { name: `Place bid of ${pkr(amount)}` });
  await expect(terms.or(final)).toBeVisible();
  if (await terms.isVisible()) {
    await terms.click();
    await dialog(page).getByRole('button', { name: 'Accept and continue' }).click();
  }
  await expect(final).toBeVisible();
  const statement = await dialog(page).innerText();
  // The final button does not answer in the moment after it appears.
  await page.waitForTimeout(700);
  await final.click();
  await expect(dialog(page).getByText(`Your bid of ${pkr(amount)} was accepted`)).toBeVisible();
  await dialog(page).getByRole('button', { name: 'Done' }).click();
  return statement;
}

/** Records one step of the handover, with a photograph where the step takes one. */
async function confirmStep(page: Page, button: string, evidence?: string) {
  await page.reload();
  await page.getByRole('button', { name: button }).click();
  if (evidence) {
    const chooser = page.waitForEvent('filechooser');
    await dialog(page)
      .getByRole('button', { name: /Choose file/ })
      .click();
    await (
      await chooser
    ).setFiles({
      name: `${evidence}.jpg`,
      mimeType: 'image/jpeg',
      buffer: await photograph(page, evidence),
    });
    await expect(dialog(page).getByText(`${evidence}.jpg`)).toBeVisible({ timeout: 20_000 });
  }
  await dialog(page).getByRole('button', { name: 'Confirm', exact: true }).click();
  await expect(dialog(page)).toBeHidden({ timeout: 20_000 });
}

/** Gives the reason a staff decision needs and waits until it is done. */
async function decide(page: Page, confirm: string) {
  await dialog(page).getByRole('textbox', { name: 'Reason' }).fill(REASON);
  await dialog(page).getByRole('button', { name: confirm, exact: true }).click();
  await expect(dialog(page)).toBeHidden({ timeout: 20_000 });
}

test('one car goes from submission to handover and payout', async ({
  browser,
  baseURL,
  isMobile,
}) => {
  test.skip(isMobile, 'It closes a lot in real time, so it runs once');
  test.setTimeout(600_000);
  const api = `${baseURL}/api`;
  const staff = await staffMember(api, 'reviewer');
  const manager = await staffMember(api, 'auction_manager');
  const owner = await verifiedSeller(api, staff, 'Sehrish Anwar');
  const [ayesha, bilal] = [
    await approvedBidder(api, staff, 'Areeba Nasir'),
    await approvedBidder(api, staff, 'Daniyal Raza'),
  ];
  const { id: listing, photos } = await submittedListing(owner);
  await clearPhotographs(staff, photos);

  // The seller sees that the listing is with staff, and the reviewer approves it.
  const seller = await someone(browser, baseURL);
  await signIn(seller, owner.email, `/selling/listings/${listing}`);
  await expect(seller.getByRole('heading', { level: 1 })).toContainText('Honda Civic');
  await expect(seller.getByText('Submitted', { exact: true }).first()).toBeVisible();

  const reviewer = await someone(browser, baseURL);
  await signInAs(reviewer, 'Rabia (Review)', `/admin/listings/${listing}`);
  await reviewer.getByRole('button', { name: 'Approve', exact: true }).click();
  await decide(reviewer, 'Approve the listing');
  await expect(reviewer.getByText('Approved, not in auction')).toBeVisible();
  await eventually('publishing the photographs', async () => {
    const assets = await Promise.all(
      photos.map((photo) => owner.get<{ status: string }>(`/v1/media/${photo}`)),
    );
    return assets.every((asset) => asset.status === 'published');
  });

  // Another member of staff publishes the auction; the seller sees when it opens.
  const auction = await draftAuction(manager, listing, { startsInSeconds: 45, runsForSeconds: 60 });
  const publisher = await someone(browser, baseURL);
  await signInAs(publisher, 'Imran (Auctions)', `/admin/auctions/${auction}`);
  await publisher.getByRole('button', { name: 'Publish', exact: true }).click();
  await decide(publisher, 'Publish the auction');
  await expect(publisher.getByText('Scheduled', { exact: true }).first()).toBeVisible();
  await seller.reload();
  await expect(seller.getByText('Auction published')).toBeVisible();

  // Two buyers watch it open, in sessions of their own.
  const { lot_number: number } = await manager.get<{ lot_number: number }>(
    `/v1/admin/auctions/${auction}`,
  );
  const lot = await owner.get<{ slug: string }>(`/v1/lots/${number}`);
  const [first, second] = [await someone(browser, baseURL), await someone(browser, baseURL)];
  await signIn(first, ayesha.email, `/lots/${lot.slug}`);
  await signIn(second, bilal.email, `/lots/${lot.slug}`);
  for (const page of [first, second]) {
    await expect(panel(page).getByRole('textbox', { name: /Your bid/ })).toBeEnabled({
      timeout: 60_000,
    });
  }
  await bid(first, FIRST);
  await expect(panel(first)).toContainText('Reserve not met');
  await expect(panel(second)).toContainText(pkr(FIRST));
  const statement = await bid(second, WINNING);
  for (const figure of ['PKR 8,475,000', 'PKR 84,750', 'PKR 8,559,750', 'Not included']) {
    expect(statement).toContain(figure);
  }
  await expect(panel(first).getByText(/You.ve been outbid/)).toBeVisible();
  await expect(panel(first)).toContainText('Reserve met');
  await expect(
    panel(first)
      .getByText(/xtended/)
      .first(),
  ).toBeVisible();

  // Nobody reloads: the result arrives on every open page once it is settled.
  await expect(panel(second).getByText('You won this lot')).toBeVisible({ timeout: 180_000 });
  await expect(panel(first).getByText('You did not win this lot')).toBeVisible();
  await expect(panel(first)).toContainText('Nothing is owed');

  // The winner pays at the provider, and the sale changes when the provider says so.
  await visit(first, '/account/wins');
  await expect(first.getByRole('link', { name: /Honda Civic/ })).toHaveCount(0);
  await expect(async () => {
    await visit(second, '/account/wins');
    await second.getByRole('link', { name: /Honda Civic/ }).click({ timeout: 2_000 });
  }).toPass({ timeout: 30_000 });
  await expect(second.getByRole('heading', { level: 1 })).toContainText('Honda Civic');
  await expect(second.getByText('PKR 8,559,750').first()).toBeVisible();
  const sale = new URL(second.url()).pathname.split('/').pop()!;
  await second.getByRole('button', { name: /^Pay PKR/ }).click();
  await expect(second).toHaveURL(/\/dev\/sandbox-payments\//);
  await second.getByRole('radio', { name: 'The payment succeeds', exact: true }).click();
  await second.getByRole('button', { name: 'Finish and return' }).click();
  await expect(second.getByText('Received', { exact: true }).first()).toBeVisible({
    timeout: 30_000,
  });

  // They agree on a time and a place: one proposes it, the other accepts exactly that.
  await visit(seller, `/selling/sales/${sale}`);
  const inTwoDays = new Date(Date.now() + 48 * 3_600_000).toISOString().slice(0, 16);
  await seller.getByLabel('Date and time').fill(inTwoDays);
  await seller.getByLabel('Place').fill('Main gate, Liberty Market, Lahore');
  await seller.getByRole('button', { name: 'Send proposal' }).click();
  await expect(seller.getByText('Waiting for the buyer to accept')).toBeVisible();
  await second.reload();
  await second.getByRole('button', { name: 'Accept this arrangement' }).click();
  await expect(second.getByText('You have both agreed to this.')).toBeVisible();

  // The handover, each step confirmed by the person who did it.
  await confirmStep(seller, 'Documents are ready');
  await confirmStep(seller, 'Confirm collection');
  await confirmStep(second, 'Confirm collection', 'Handover receipt');
  await confirmStep(second, 'Application submitted');
  await confirmStep(second, 'Add transfer evidence', 'Transfer receipt');
  await confirmStep(second, 'Confirm the handover');
  await confirmStep(seller, 'Confirm the handover');
  await second.reload();
  await expect(second.getByText('Completed', { exact: true }).first()).toBeVisible();

  // The money leaves only for an account that two members of staff have approved.
  await visit(seller, '/selling/payout');
  await seller.getByLabel('Bank', { exact: true }).fill('Test Bank');
  await seller.getByLabel('Account held in the name of').fill('Sehrish Anwar');
  await seller.getByLabel('IBAN').fill('PK36 SCBL 0000 0011 2345 6702');
  await seller.getByRole('button', { name: 'Request this account' }).click();
  await expect(seller.getByText('Waiting for approval')).toBeVisible();
  const finance = await someone(browser, baseURL);
  await signInAs(finance, 'Saad (Finance)', `/admin/settlements/${sale}`);
  await expect(finance.getByRole('button', { name: 'Record the release' })).toHaveCount(0);
  await visit(finance, '/admin/payout-destinations');
  await finance
    .getByRole('button', { name: 'Request approval of the account of Sehrish Anwar' })
    .click();
  await decide(finance, 'Send the request');
  const compliance = await someone(browser, baseURL);
  await signInAs(compliance, 'Mehwish (Compliance)', '/admin/approvals');
  await compliance
    .getByRole('row', { name: /Sehrish Anwar/ })
    .getByRole('link')
    .click();
  await compliance.getByRole('button', { name: 'Approve', exact: true }).click();
  await decide(compliance, 'Approve and use this account');

  await visit(finance, `/admin/settlements/${sale}`);
  await finance.getByRole('button', { name: 'Record the release' }).click();
  await dialog(finance).getByLabel('Bank’s reference for the transfer').fill('E2E-2026-000417');
  await decide(finance, 'Record the release');
  await visit(seller, `/selling/sales/${sale}`);
  await expect(seller.getByText('Released', { exact: true })).toBeVisible();
  await expect(seller.getByText('E2E-2026-000417')).toBeVisible();
  await visit(seller, `/selling/listings/${listing}`);
  await expect(seller.getByText('Sold', { exact: true }).first()).toBeVisible();

  for (const page of [seller, reviewer, publisher, first, second, finance, compliance]) {
    await page.context().close();
  }
  await Promise.all([staff, manager, owner, ayesha, bilal].map((person) => person.close()));
});

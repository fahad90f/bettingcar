import type { Locator, Page } from '@playwright/test';
import { expect, expectAccessible, expectNoHorizontalOverflow, test, visit } from './fixtures';
import { signInAs } from './support/demo';
import { newMember, photograph } from './support/people';

const PDF = Buffer.from(
  '%PDF-1.4\n1 0 obj << /Type /Catalog /Pages 2 0 R >> endobj\n' +
    '2 0 obj << /Type /Pages /Kids [] /Count 0 >> endobj\ntrailer << /Root 1 0 R >>\n%%EOF\n',
);

/** Waits until the form says that everything entered is stored. */
async function saved(page: Page) {
  await expect(page.locator('[data-save-state]').first()).toHaveText(/^Saved \d/, {
    timeout: 20_000,
  });
}

/** Opens a step of the listing whose form is being filled in. */
async function openStep(page: Page, name: string, id: string) {
  const path = `${new URL(page.url()).pathname.replace(/\/edit\/.*$/, '')}/edit/${id}`;
  await visit(page, path);
  await expect(page.getByRole('heading', { level: 1, name })).toBeVisible();
}

async function checked(page: Page) {
  await expectAccessible(page);
  await expectNoHorizontalOverflow(page, 320);
}

async function choose(page: Page, label: string, option: string) {
  await page.getByRole('combobox', { name: label }).click();
  await page.getByRole('option', { name: option, exact: true }).click();
}

/** Uploads a photograph drawn for the test, showing its own name. */
const attach = async (target: Locator, page: Page, name: string) =>
  target.setInputFiles({
    name: `${name}.jpg`,
    mimeType: 'image/jpeg',
    buffer: await photograph(page, name),
  });

/** Fills in the seller profile and sends it, from the page itself. */
async function sendProfile(page: Page) {
  await page.getByLabel('Full legal name').fill('Test Seller');
  await page.getByLabel('Address', { exact: true }).fill('1 Test Road');
  await page.getByLabel('City').fill('Lahore');
  await page.getByLabel('National identity number').fill('35202-7654321-9');
  const chooser = page.waitForEvent('filechooser');
  await page.getByRole('button', { name: /Choose file/ }).click();
  await (
    await chooser
  ).setFiles({
    name: 'identity-card.jpg',
    mimeType: 'image/jpeg',
    buffer: await photograph(page, 'Identity document (test)'),
  });
  await expect(page.getByText('identity-card.jpg')).toBeVisible({ timeout: 20_000 });
  await page.getByRole('button', { name: 'Send for review' }).click();
}

/** Starts a draft and returns the address of its home. */
async function startDraft(page: Page): Promise<string> {
  await visit(page, '/selling/listings/new');
  await page.waitForURL(/\/selling\/listings\/[0-9a-f-]{36}\/edit\/authority$/);
  await expect(page.getByRole('heading', { level: 1, name: 'Authority to sell' })).toBeVisible();
  return new URL(page.url()).pathname.replace('/edit/authority', '');
}

test('visitors are sent to sign in and brought back', async ({ page }) => {
  await page.goto('/selling/listings');
  await expect(page).toHaveURL(/\/sign-in\?next=%2Fselling%2Flistings$/);
});

test('a new seller goes from signing up to a listing that is with staff', async ({
  page,
  browserErrors,
}) => {
  test.setTimeout(300_000);
  await newMember(page, 'seller');

  // The overview says what comes first.
  await visit(page, '/selling');
  await expect(page.getByRole('heading', { name: 'How to start' })).toBeVisible();
  await checked(page);
  await page.getByRole('link', { name: 'Fill in your profile' }).click();
  await expect(page.getByRole('heading', { level: 1, name: 'Seller profile' })).toBeVisible();
  await checked(page);
  await sendProfile(page);
  await expect(page.getByText('Staff are reviewing your details')).toBeVisible();
  await expect(page.getByText(/^Ending in /)).toBeVisible();
  expect(await page.content()).not.toContain('7654321');

  const home = await startDraft(page);

  // Authority. What is entered is stored without a button, and is there after a reload.
  await page.getByRole('radio', { name: 'I am the registered owner' }).click();
  await page.getByLabel('Number of owners so far').fill('1');
  await page.getByLabel('About the ownership').fill('Bought new by the seller in 2022.');
  await saved(page);
  await page.reload();
  await expect(page.getByRole('radio', { name: 'I am the registered owner' })).toBeChecked();
  await expect(page.getByLabel('Number of owners so far')).toHaveValue('1');
  await expect(page.getByLabel('About the ownership')).toHaveValue(
    'Bought new by the seller in 2022.',
  );
  await checked(page);

  await openStep(page, 'Identification', 'identification');
  await page.getByLabel('Chassis number').fill('NLHFE16A0TEST4021');
  await page.getByRole('radio', { name: 'Yes, it is registered' }).click();
  await page.getByLabel('Registration number').fill('LEB-4021');
  await page.getByLabel('Year of registration').fill('2022');
  await saved(page);
  await checked(page);
  await page.reload();
  // Numbers are never sent back in full.
  await expect(page.getByText(/ST4021/).first()).toBeVisible();
  expect(await page.content()).not.toContain('NLHFE16A0TEST4021');

  await openStep(page, 'Specification', 'specification');
  await page.getByLabel('Make').fill('Honda');
  await page.getByLabel('Model', { exact: true }).fill('Civic');
  await page.getByLabel('Model year').fill('2022');
  await page.getByLabel('Odometer reading').fill('38400');
  await choose(page, 'Body type', 'Saloon');
  await choose(page, 'Fuel', 'Petrol');
  await choose(page, 'Transmission', 'CVT');
  await page.getByLabel('Exterior colour').fill('Meteoroid Grey');
  await saved(page);
  await checked(page);

  // History. A text with a telephone number is kept for the seller to correct, but it is
  // refused at its field and the listing cannot be submitted with it.
  await openStep(page, 'History', 'history');
  await page.getByRole('radio', { name: 'Not that I know of' }).click();
  await page.getByRole('radio', { name: 'No', exact: true }).click();
  const description = page.getByLabel('Your description');
  await description.fill('One careful owner. Call me on 0301 2345678 to agree a price.');
  await saved(page);
  await expect(description).not.toHaveAttribute('aria-invalid', 'true');
  await description.blur();
  await expect(description).toHaveAttribute('aria-invalid', 'true');
  await expect(page.getByText(/Contact details cannot be published/)).toBeVisible();
  await checked(page);
  await description.fill('Used for the daily commute and garaged at night.');
  await saved(page);
  await expect(description).not.toHaveAttribute('aria-invalid', 'true');
  await page.reload();
  await expect(description).toHaveValue('Used for the daily commute and garaged at night.');
  await expect(page.getByRole('radio', { name: 'Not that I know of' })).toBeChecked();

  // A fault, with its place marked on a photograph by keyboard alone.
  await openStep(page, 'Known faults', 'faults');
  await page.getByRole('button', { name: 'Add a fault' }).click();
  const fault = page.getByRole('group', { name: 'Fault 1' });
  await expect(fault.getByLabel('Where on the car?')).toBeFocused();
  await fault.getByLabel('Where on the car?').fill('Left rear door');
  await fault.getByLabel('What is it?').fill('Paint scratch');
  await attach(
    fault.getByRole('group', { name: 'Wider photograph of fault 1' }).locator('input[type=file]'),
    page,
    'Left side',
  );
  await fault.getByRole('button', { name: 'Add a marker in the middle' }).click({
    timeout: 30_000,
  });
  const marker = fault.getByRole('button', { name: /^Marker of fault 01/ });
  await marker.focus();
  await page.keyboard.press('Shift+ArrowRight');
  await page.keyboard.press('ArrowDown');
  await expect(marker).toHaveAccessibleName(/5[1-9]%|6\d%/);
  await saved(page);
  const place = await marker.getAttribute('aria-label');
  await checked(page);
  await page.reload();
  await page.getByRole('button', { name: 'Edit fault 1' }).click();
  await expect(page.getByRole('button', { name: place!, exact: true })).toBeVisible();

  await openStep(page, 'Service records', 'service');
  await page.getByRole('button', { name: 'Add a service record' }).click();
  await page.getByLabel('What was done?').fill('Scheduled service with engine oil and filters.');
  await page.getByLabel('Workshop').fill('Authorised dealer, Lahore');
  await saved(page);
  await checked(page);

  // Every required photograph.
  await openStep(page, 'Photographs', 'photographs');
  const required = page
    .getByRole('main')
    .getByRole('listitem')
    .filter({ has: page.getByText('Required', { exact: true }) });
  const count = await required.count();
  expect(count).toBeGreaterThan(5);
  for (let index = 0; index < count; index += 1) {
    const slot = required.nth(index);
    const title = await slot.getByRole('heading', { level: 3 }).innerText();
    await attach(slot.locator('input[type=file]').first(), page, title);
  }
  await expect(page.getByText(`${count} of ${count} required photographs`)).toBeVisible({
    timeout: 60_000,
  });
  await checked(page);

  // A region to hide, marked by keyboard and kept.
  const details = required.first().getByRole('button', { name: /^Edit details/ });
  await details.click();
  const dialog = page.getByRole('dialog');
  await dialog.getByRole('button', { name: 'Add a region' }).click();
  const region = dialog.getByRole('button', { name: /^Region 1:/ });
  const before = await region.getAttribute('aria-label');
  await region.focus();
  await page.keyboard.press('ArrowRight');
  await page.keyboard.press('Shift+ArrowDown');
  await expect(region).not.toHaveAccessibleName(before!);
  await dialog.getByLabel('Description').fill('The front of the car from its left.');
  await expect(dialog.locator('[data-save-state]')).toHaveText(/^Saved/, { timeout: 20_000 });
  await expectAccessible(page);
  await dialog.getByRole('button', { name: 'Done' }).click();
  await expect(details).toBeFocused();
  await expect(required.first().getByText('1 region to hide')).toBeVisible();

  await openStep(page, 'Private documents', 'documents');
  const ownership = page.getByRole('region', { name: 'Ownership document' });
  await ownership.locator('input[type=file]').setInputFiles({
    name: 'registration-book.pdf',
    mimeType: 'application/pdf',
    buffer: PDF,
  });
  await expect(ownership.getByText('Received')).toBeVisible({ timeout: 30_000 });
  await checked(page);

  await openStep(page, 'Collection and viewing', 'collection');
  await page.getByLabel('City').fill('Lahore');
  await page.getByLabel('Pickup address').fill('House 27, Street 4, Phase 5');
  await saved(page);
  await checked(page);

  await openStep(page, 'Reserve and dates', 'reserve');
  await page.getByRole('radio', { name: 'Yes, there is a lowest price' }).click();
  await page.getByLabel('Reserve', { exact: true }).fill('8431000');
  await page.getByLabel('Sale price to calculate with').fill('8475000');
  await saved(page);
  await expect(page.getByText('You receive').first()).toBeVisible({ timeout: 20_000 });
  await checked(page);

  // The preview shows the car and keeps the reserve out.
  await openStep(page, 'Review and submit', 'review');
  await expect(page.getByText('Nothing required is missing')).toBeVisible();
  await checked(page);
  await visit(page, `${home}/preview`);
  await expect(page.getByRole('heading', { level: 1, name: /2022 Honda Civic/ })).toBeVisible();
  expect(await page.content()).not.toContain('8,431,000');
  await checked(page);

  // Submitting needs the terms.
  await visit(page, `${home}/edit/review`);
  await page.getByRole('button', { name: 'Submit for review' }).click();
  await expect(page.getByText('Accept the seller terms to continue.')).toBeVisible();
  await page.getByRole('checkbox', { name: /^I accept the / }).click();
  await page.getByRole('button', { name: 'Submit for review' }).click();
  await page.waitForURL((url) => url.pathname === home);
  await expect(page.getByText('With staff').first()).toBeVisible();
  await checked(page);

  // Nothing can be typed while staff read it.
  await visit(page, `${home}/edit/specification`);
  await expect(page.getByLabel('Make')).toHaveCount(0);
  await expect(page.getByText('Meteoroid Grey')).toBeVisible();
  await checked(page);

  await visit(page, '/selling/listings?view=review');
  await expect(page.getByRole('link', { name: '2022 Honda Civic' })).toBeVisible();

  // The seller can still end it, and list the car again from it.
  await visit(page, home);
  await page.getByRole('button', { name: 'Withdraw the listing' }).click();
  await page.getByRole('alertdialog').getByRole('button', { name: 'Withdraw' }).click();
  await expect(page.getByText('Withdrawn', { exact: true }).first()).toBeVisible();
  await page.getByRole('button', { name: 'List the car again' }).click();
  await page.waitForURL((url) => url.pathname !== home && url.pathname.startsWith('/selling/'));
  await expect(page.getByRole('button', { name: 'Delete the draft' })).toBeVisible();

  expect(browserErrors).toEqual([]);
});

test('two tabs that change the same listing never overwrite each other', async ({ page }) => {
  test.slow();
  await newMember(page, 'tabs');
  const home = await startDraft(page);
  await openStep(page, 'Specification', 'specification');
  const other = await page.context().newPage();
  await visit(other, `${home}/edit/specification`);

  await other.getByLabel('Make').fill('Honda');
  await saved(other);
  await page.getByLabel('Make').fill('Toyota');

  // Nothing is written before the person has chosen.
  const question = page.getByRole('alertdialog', { name: /changed somewhere else/ });
  await expect(question).toBeVisible({ timeout: 20_000 });
  const row = question.getByRole('row').filter({ hasText: 'Make' });
  await expect(row).toContainText('Toyota');
  await expect(row).toContainText('Honda');
  await expectAccessible(page);
  await expectNoHorizontalOverflow(page, 320);
  await question.getByRole('button', { name: 'Keep my changes' }).click();
  await saved(page);
  await page.reload();
  await expect(page.getByLabel('Make')).toHaveValue('Toyota');

  // The other way round.
  await other.getByLabel('Model', { exact: true }).fill('Civic');
  await other
    .getByRole('alertdialog', { name: /changed somewhere else/ })
    .getByRole('button', { name: 'Use the other version' })
    .click({ timeout: 20_000 });
  await expect(other.getByLabel('Make')).toHaveValue('Toyota');
  await expect(other.getByLabel('Model', { exact: true })).toHaveValue('');
});

test('leaving with input that could not be saved asks first', async ({ page, context }) => {
  test.slow();
  await newMember(page, 'leaving');
  await startDraft(page);
  await context.setOffline(true);
  await page.getByLabel('Number of owners so far').fill('2');
  await expect(page.locator('[data-save-state]').first()).toContainText('Not saved', {
    timeout: 30_000,
  });
  await page
    .getByRole('main')
    .getByRole('link', { name: 'Listings' })
    .or(page.getByRole('navigation', { name: 'Selling' }).getByRole('link', { name: 'Listings' }))
    .first()
    .click();
  const question = page.getByRole('alertdialog', { name: 'Leave without saving?' });
  await expect(question).toBeVisible();
  await question.getByRole('button', { name: 'Stay on this page' }).click();
  await expect(page.getByLabel('Number of owners so far')).toHaveValue('2');

  // Back online, what was typed is stored without being asked for.
  await context.setOffline(false);
  await saved(page);
  await page.reload();
  await expect(page.getByLabel('Number of owners so far')).toHaveValue('2');
});

test('a team member is added by email address and removed again', async ({ page, browser }) => {
  test.slow();
  const elsewhere = await browser.newContext({ baseURL: test.info().project.use.baseURL });
  const { email } = await newMember(await elsewhere.newPage(), 'agent');
  await elsewhere.close();

  await newMember(page, 'dealer');
  await visit(page, '/selling/team');
  await expect(page.getByText('They can never bid on your cars.')).toBeVisible();
  await page.getByLabel('Email address').fill('nobody@demo.alder.example');
  await page.getByRole('button', { name: 'Add to the team' }).click();
  await expect(page.getByLabel('Email address')).toHaveAttribute('aria-invalid', 'true');
  await page.getByLabel('Email address').fill(email);
  await page.getByRole('button', { name: 'Add to the team' }).click();
  const team = page.getByRole('list', { name: 'People linked to you' });
  await expect(team.getByText(email, { exact: true }).first()).toBeVisible();
  await checked(page);
  await page.getByRole('button', { name: `Remove ${email}` }).click();
  await page.getByRole('alertdialog').getByRole('button', { name: 'Remove' }).click();
  await expect(page.getByText('Nobody is linked to you')).toBeVisible();
});

test('a payout account is requested and only its last characters come back', async ({ page }) => {
  test.slow();
  await newMember(page, 'payout');
  await visit(page, '/selling/payout');
  await page.getByRole('link', { name: 'Go to your profile' }).click();
  await expect(page.getByRole('heading', { level: 1, name: 'Seller profile' })).toBeVisible();
  await sendProfile(page);
  await expect(page.getByText('Your profile has been sent')).toBeVisible();

  await visit(page, '/selling/payout');
  await checked(page);
  await page.getByLabel('Bank', { exact: true }).fill('Test Bank');
  await page.getByLabel('Account held in the name of').fill('Test Seller');
  await page.getByLabel('IBAN').fill('PK00 TEST 0000 0000 0000 0000');
  await page.getByRole('button', { name: 'Request this account' }).click();
  await expect(page.getByLabel('IBAN')).toHaveAttribute('aria-invalid', 'true');
  await page.getByLabel('IBAN').fill('PK36 SCBL 0000 0011 2345 6702');
  await page.getByRole('button', { name: 'Request this account' }).click();
  await expect(page.getByText('Waiting for approval')).toBeVisible();
  await expect(page.getByText('Ending in 6702')).toBeVisible();
  expect(await page.content()).not.toContain('0000001123456702');
  await checked(page);
});

test('a seller answers a question and replies to a viewing request', async ({ page, browser }) => {
  test.slow();
  const stamp = `${test.info().project.name} ${Date.now()}`;
  const baseURL = test.info().project.use.baseURL!;

  /** Sends a request as the person signed in on `someone`, the way the application does. */
  const post = async (someone: Page, path: string, data: object) => {
    const session = await someone.request.get('/api/v1/session');
    const { csrf_token } = (await session.json()) as { csrf_token: string };
    const response = await someone.request.post(`/api${path}`, {
      data,
      headers: { 'X-CSRF-Token': csrf_token, Origin: new URL(baseURL).origin },
    });
    expect(response.status(), `${path}: ${await response.text()}`).toBeLessThan(300);
    return (await response.json()) as { id: string };
  };

  // Lot 24 is live, offers viewings and belongs to Sana Javed. One request at a time is
  // open per person, so each run of this test has a buyer of its own.
  const buyerContext = await browser.newContext({ baseURL });
  const buyer = await buyerContext.newPage();
  await signInAs(buyer, test.info().project.name === 'mobile' ? 'Omar Farooq' : 'Bilal Ahmed');
  const lot = await buyer.request.get('/api/v1/lots/24');
  const { state } = (await lot.json()) as { state: { auction_id: string } };
  const question = await post(buyer, `/v1/auctions/${state.auction_id}/questions`, {
    body: `Has the gearbox oil been changed? (${stamp})`,
  });
  await post(buyer, `/v1/auctions/${state.auction_id}/viewing-requests`, {
    preferred_window: `Saturday morning (${stamp})`,
  });
  const staffContext = await browser.newContext({ baseURL });
  const staff = await staffContext.newPage();
  await signInAs(staff, 'Ali (Support)');
  await post(staff, `/v1/admin/questions/${question.id}/moderate`, {
    target: 'question',
    decision: 'publish',
    reason: 'The question is about the vehicle.',
  });
  await buyerContext.close();
  await staffContext.close();

  await signInAs(page, 'Sana Javed', '/selling');
  await page
    .getByRole('link', { name: /^Answer \d+ question/ })
    .first()
    .click();
  await expect(page.getByRole('heading', { level: 1, name: 'Questions' })).toBeVisible();
  await expectNoHorizontalOverflow(page, 320);
  const entry = page.getByRole('listitem').filter({ hasText: stamp });
  await entry.getByRole('button', { name: /^Answer/ }).click();
  const dialog = page.getByRole('dialog', { name: 'Answer the question' });
  await dialog.getByLabel('Your answer').fill('Yes. Write to me at seller@example.com.');
  await dialog.getByRole('button', { name: 'Send the answer' }).click();
  await expect(dialog.getByLabel('Your answer')).toHaveAttribute('aria-invalid', 'true');
  await expectAccessible(page);
  await dialog.getByLabel('Your answer').fill('Yes, at the last service.');
  await dialog.getByRole('button', { name: 'Send the answer' }).click();
  await expect(entry.getByText('With staff, not published yet')).toBeVisible();
  await expect(entry.getByRole('button', { name: /^Answer/ })).toHaveCount(0);
  await checked(page);

  await visit(page, new URL(page.url()).pathname.replace('/questions', '/viewing-requests'));
  const request = page.getByRole('listitem').filter({ hasText: stamp });
  await request.getByRole('button', { name: /^Confirm/ }).click();
  const reply = page.getByRole('dialog');
  await reply.getByRole('button', { name: 'Confirm the viewing' }).click();
  await expect(reply.getByText('Say when and where to meet.')).toBeVisible();
  await reply.getByLabel('When and where to meet').fill('Saturday at 10:30, at the main gate.');
  await expectAccessible(page);
  await reply.getByRole('button', { name: 'Confirm the viewing' }).click();
  await expect(request.getByText('Confirmed', { exact: true })).toBeVisible();
  await expect(request.getByText('Saturday at 10:30, at the main gate.')).toBeVisible();
  await checked(page);
  await request.getByRole('button', { name: /^Cancel the viewing/ }).click();
  await reply.getByRole('button', { name: 'Cancel the viewing' }).click();
  await expect(request.getByText('Cancelled', { exact: true })).toBeVisible();
});

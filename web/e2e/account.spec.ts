import { expect, expectAccessible, expectNoHorizontalOverflow, test } from './fixtures';
import { newMember, PASSWORD, photograph, totp } from './support/people';

const pages = [
  '/account',
  '/account/bids',
  '/account/bids?filter=past',
  '/account/wins',
  '/account/saved-searches',
  '/account/viewings',
  '/account/notifications',
  '/account/settings',
  '/account/security',
  '/account/bidder-approval',
  '/watchlist',
];

test.describe('the account area', () => {
  test('sends visitors to sign in and brings them back', async ({ page }) => {
    await page.goto('/account/security');
    await expect(page).toHaveURL(/\/sign-in\?next=%2Faccount%2Fsecurity$/);
  });

  test('every page is accessible and fits a small screen', async ({ page, visit }) => {
    test.slow();
    await newMember(page);
    for (const path of pages) {
      await visit(path);
      await expectAccessible(page);
      await expectNoHorizontalOverflow(page, 320);
    }
  });

  test('sends bidder details with a private document', async ({ page, visit }) => {
    await newMember(page, 'bidder');
    await visit('/account/bidder-approval');
    await page.getByRole('button', { name: 'Send for approval' }).click();
    await expect(page.getByRole('alert').first()).toBeVisible();

    await page.getByLabel('Full legal name').fill('Test Person');
    await page.getByLabel('Address').fill('1 Test Road');
    await page.getByLabel('City').fill('Lahore');
    await page.getByLabel('National identity number').fill('35202-1234567-1');
    const chooser = page.waitForEvent('filechooser');
    await page.getByRole('button', { name: /Choose file/ }).click();
    await (
      await chooser
    ).setFiles({
      name: 'cnic-front.jpg',
      mimeType: 'image/jpeg',
      buffer: await photograph(page, 'Identity document (test)'),
    });
    await expect(page.getByText('cnic-front.jpg')).toBeVisible({ timeout: 20_000 });
    await page.getByRole('button', { name: 'Send for approval' }).click();
    await expect(page.getByText('Staff are reviewing your details')).toBeVisible();
    // Only the last characters of the number ever come back.
    await expect(
      page.getByText('Ending in 67-1').or(page.getByText('Ending in 5671')),
    ).toBeVisible();
    expect(await page.content()).not.toContain('1234567');
  });

  test('adds an authenticator app and asks for it at the next sign-in', async ({ page, visit }) => {
    const { email } = await newMember(page, 'totp');
    await visit('/account/security');
    await page.getByRole('button', { name: 'Set up an authenticator app' }).click();
    // Signed in moments ago, so no second proof is asked for; the key is offered as text too.
    const key = await page
      .getByText(/^([A-Z2-7]{4} )+[A-Z2-7]{1,4}$/)
      .first()
      .innerText();
    await expectAccessible(page);
    await page.getByLabel('Code from the app').fill(totp(key));
    await page.getByRole('button', { name: 'Turn it on' }).click();
    await expect(page.getByText('Save these recovery codes now.')).toBeVisible();
    const codes = await page
      .locator('ul')
      .filter({ hasText: /-/ })
      .last()
      .getByRole('listitem')
      .allInnerTexts();
    await page.getByRole('button', { name: 'I have saved them' }).click();
    await expect(page.getByText(/recovery codes are left/)).toBeVisible();

    await page.context().clearCookies();
    await visit('/sign-in');
    await page.getByLabel('Email address').fill(email);
    await page.getByLabel('Password').fill(PASSWORD);
    await page.getByRole('button', { name: 'Sign in', exact: true }).click();
    await expect(page.getByLabel('Code')).toBeFocused();
    await page.getByRole('button', { name: 'Use a recovery code' }).click();
    await page.getByLabel('Recovery code').fill(codes[0]!);
    await page.getByRole('button', { name: 'Continue' }).click();
    await expect(page).toHaveURL(/\/account$/);
  });

  test('adds a passkey and signs in with it', async ({ page, visit, browserName }) => {
    test.skip(browserName !== 'chromium', 'The virtual authenticator is a Chromium feature');
    const client = await page.context().newCDPSession(page);
    await client.send('WebAuthn.enable');
    await client.send('WebAuthn.addVirtualAuthenticator', {
      options: {
        protocol: 'ctap2',
        transport: 'internal',
        hasResidentKey: true,
        hasUserVerification: true,
        isUserVerified: true,
        automaticPresenceSimulation: true,
      },
    });
    await newMember(page, 'passkey');
    await visit('/account/security');
    await page.getByLabel('Name for a new passkey').fill('Test key');
    await page.getByRole('button', { name: 'Add a passkey' }).click();
    await expect(page.getByText('Test key')).toBeVisible();

    await page.context().clearCookies();
    await visit('/sign-in?next=%2Faccount%2Fsecurity');
    await page.getByRole('button', { name: 'Sign in with a passkey' }).click();
    await expect(page).toHaveURL(/\/account\/security$/);
    await expect(page.getByText(/^Passkey with a second step/)).toBeVisible();
  });
});

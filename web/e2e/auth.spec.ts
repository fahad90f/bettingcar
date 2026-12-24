import { expect, expectAccessible, expectNoHorizontalOverflow, test } from './fixtures';

/*
 * Creating an account from a lot page and coming back to it, with the messages read
 * from the local mailbox. Needs the API with the demo facilities on.
 */
const PASSWORD = 'correct-horse-battery-9';

test.describe('an account from scratch', () => {
  test('signs up, verifies email and phone, and signs in again', async ({
    page,
    visit,
    request,
  }) => {
    const stamp = `${Date.now()}${Math.floor(Math.random() * 1000)}`;
    const email = `e2e-${stamp}@demo.alder.example`;
    const phone = `+92300${stamp.slice(-7)}`;

    await visit('/sign-up?next=%2Fauctions');
    await expectAccessible(page);
    await page.getByRole('button', { name: 'Create account' }).click();
    await expect(page.getByText('Use at least 12 characters.')).toBeVisible();

    await page.getByLabel('Your name').fill('Test Person');
    await page.getByLabel('Email address').fill(email);
    await page.getByLabel('Password').fill('password1234');
    await page.getByRole('button', { name: 'Create account' }).click();
    await expect(page.getByLabel('Password')).toHaveAttribute('aria-invalid', 'true');
    await page.getByLabel('Password').fill(PASSWORD);
    await page.getByRole('button', { name: 'Create account' }).click();

    await expect(page.getByRole('heading', { name: 'Verify your contact details' })).toBeVisible();
    await expectAccessible(page);
    await expectNoHorizontalOverflow(page, 320);

    // The address is confirmed by a click on the page the link leads to.
    const mailbox = await request.get(`/api/v1/dev/mailbox?to=${encodeURIComponent(email)}`);
    const { items } = (await mailbox.json()) as { items: { template: string; links: string[] }[] };
    const link = new URL(items.find((item) => item.template === 'email_verify')!.links[0]!);
    await page.goto(`${link.pathname}${link.search}`);
    await page.getByRole('button', { name: 'Confirm this address' }).click();
    await expect(page.getByText(`${email} is confirmed.`)).toBeVisible();
    await page.getByRole('link', { name: 'Continue' }).click();

    await page.getByLabel('Mobile number').fill(phone);
    await page.getByRole('button', { name: 'Send code' }).click();
    await expect(page.getByLabel('Code', { exact: true })).toBeFocused();
    await page.getByLabel('Code', { exact: true }).fill('000000');
    await page.getByRole('button', { name: 'Verify number' }).click();
    await expect(page.getByRole('alert').filter({ hasText: /code/i })).toBeVisible();
    const texts = await request.get(`/api/v1/dev/mailbox?to=${encodeURIComponent(phone)}`);
    const { items: sms } = (await texts.json()) as { items: { codes: string[] }[] };
    await page.getByLabel('Code', { exact: true }).fill(sms[0]!.codes[0]!);
    await page.getByRole('button', { name: 'Verify number' }).click();
    await expect(page.getByRole('link', { name: 'Continue to bidder approval' })).toBeVisible();

    // A second browser signs in with the password; a wrong one says nothing about the account.
    await page.context().clearCookies();
    await visit('/sign-in?next=%2Fresults');
    await expectAccessible(page);
    await page.getByLabel('Email address').fill(email);
    await page.getByLabel('Password').fill('not-the-password');
    await page.getByRole('button', { name: 'Sign in', exact: true }).click();
    await expect(page.getByRole('alert').first()).toBeVisible();
    await page.getByLabel('Password').fill(PASSWORD);
    await page.getByRole('button', { name: 'Sign in', exact: true }).click();
    await expect(page).toHaveURL(/\/results$/);
  });

  test('recovers with a link that works once', async ({ page, visit, request }) => {
    const email = `e2e-recover-${Date.now()}@demo.alder.example`;
    await visit('/sign-up');
    await page.getByLabel('Your name').fill('Test Person');
    await page.getByLabel('Email address').fill(email);
    await page.getByLabel('Password').fill(PASSWORD);
    await page.getByRole('button', { name: 'Create account' }).click();
    await expect(page.getByRole('heading', { name: 'Verify your contact details' })).toBeVisible();
    await page.context().clearCookies();

    await visit('/recover');
    await expectAccessible(page);
    await page.getByLabel('Email address').fill(email);
    await page.getByRole('button', { name: 'Send recovery link' }).click();
    await expect(page.getByText('Check your email')).toBeVisible();

    const mailbox = await request.get(`/api/v1/dev/mailbox?to=${encodeURIComponent(email)}`);
    const { items } = (await mailbox.json()) as { items: { template: string; links: string[] }[] };
    const link = new URL(items.find((item) => item.template === 'password_reset')!.links[0]!);
    const path = `${link.pathname}${link.search}`;
    await page.goto(path);
    await page.getByLabel('New password').fill('another-good-passphrase');
    await page.getByRole('button', { name: 'Save password and sign in' }).click();
    await expect(page).toHaveURL(/\/account$/);

    await page.context().clearCookies();
    await page.goto(path);
    await page.getByLabel('New password').fill('yet-another-passphrase');
    await page.getByRole('button', { name: 'Save password and sign in' }).click();
    await expect(page.getByRole('alert').first()).toBeVisible();
  });
});

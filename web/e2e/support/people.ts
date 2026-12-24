import { createHmac } from 'node:crypto';
import type { APIRequestContext, Page } from '@playwright/test';
import { expect } from '@playwright/test';

export const PASSWORD = 'correct-horse-battery-9';

interface Message {
  template: string;
  links: string[];
  codes: string[];
}

/** The newest captured message to an address or number. */
export async function message(
  request: APIRequestContext,
  to: string,
  template: string,
): Promise<Message> {
  const response = await request.get(`/api/v1/dev/mailbox?to=${encodeURIComponent(to)}`);
  const { items } = (await response.json()) as { items: Message[] };
  const found = items.find((item) => item.template === template);
  if (!found) throw new Error(`No ${template} message to ${to}`);
  return found;
}

/** The path of the first link in a message, on whatever host the test runs. */
export function linkPath(found: Message): string {
  const link = new URL(found.links[0]!);
  return `${link.pathname}${link.search}`;
}

let counter = 0;

/** A new account, signed in, with its email address and mobile number verified. */
export async function newMember(page: Page, prefix = 'member') {
  counter += 1;
  const stamp = `${Date.now()}${process.pid}${counter}`;
  const email = `e2e-${prefix}-${stamp}@demo.alder.example`;
  const phone = `+92301${stamp.slice(-7)}`;
  await page.goto('/sign-up');
  await page.getByLabel('Your name').fill('Test Person');
  await page.getByLabel('Email address').fill(email);
  await page.getByLabel('Password').fill(PASSWORD);
  await page.getByRole('button', { name: 'Create account' }).click();
  await expect(page.getByRole('heading', { name: 'Verify your contact details' })).toBeVisible();
  await page.goto(linkPath(await message(page.request, email, 'email_verify')));
  await page.getByRole('button', { name: 'Confirm this address' }).click();
  await page.getByRole('link', { name: 'Continue' }).click();
  await page.getByLabel('Mobile number').fill(phone);
  await page.getByRole('button', { name: 'Send code' }).click();
  await expect(page.getByLabel('Code', { exact: true })).toBeVisible();
  const { codes } = await message(page.request, phone, 'phone_otp');
  await page.getByLabel('Code', { exact: true }).fill(codes[0]!);
  await page.getByRole('button', { name: 'Verify number' }).click();
  await expect(page.getByRole('link', { name: 'Continue to bidder approval' })).toBeVisible();
  return { email, phone };
}

/** The six-digit code an authenticator app shows for a secret (RFC 6238). */
export function totp(secret: string, at = Date.now()): string {
  const alphabet = 'ABCDEFGHIJKLMNOPQRSTUVWXYZ234567';
  const bits = [...secret.replace(/\s|=/g, '')]
    .map((char) => alphabet.indexOf(char).toString(2).padStart(5, '0'))
    .join('');
  const key = Buffer.from(bits.match(/.{8}/g)!.map((byte) => Number.parseInt(byte, 2)));
  const step = Buffer.alloc(8);
  step.writeBigUInt64BE(BigInt(Math.floor(at / 30_000)));
  const digest = createHmac('sha1', key).update(step).digest();
  const offset = digest.at(-1)! & 15;
  return String((digest.readUInt32BE(offset) & 0x7fffffff) % 1_000_000).padStart(6, '0');
}

/** A small photograph drawn in the browser, as a JPEG file. */
export async function photograph(page: Page, text = 'Test photograph'): Promise<Buffer> {
  const data = await page.evaluate((words) => {
    const canvas = document.createElement('canvas');
    canvas.width = 1280;
    canvas.height = 960;
    const context = canvas.getContext('2d')!;
    const wash = context.createLinearGradient(0, 0, 1280, 960);
    wash.addColorStop(0, '#8a9a93');
    wash.addColorStop(1, '#3c4a45');
    context.fillStyle = wash;
    context.fillRect(0, 0, 1280, 960);
    context.fillStyle = '#ffffff';
    context.font = '64px sans-serif';
    context.fillText(words, 80, 480);
    return canvas.toDataURL('image/jpeg', 0.9).split(',')[1]!;
  }, text);
  return Buffer.from(data, 'base64');
}

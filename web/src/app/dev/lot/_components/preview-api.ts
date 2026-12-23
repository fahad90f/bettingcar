/*
 * The preview has no API behind it. These helpers let its stand-in requests answer
 * the way the contract says the API does: after a moment, and with a problem that
 * names the field when the text contains contact details.
 */
import { ApiError } from '@/lib/api/errors';

const LATENCY_MS = 600;
const CONTACT_DETAILS = /@|https?:|www\.|\d{7,}/i;

export const pause = () => new Promise((resolve) => setTimeout(resolve, LATENCY_MS));

/** Rejects text with a phone number, an email address or a link, as moderation would. */
export function refuseContactDetails(field: string, text: string): void {
  if (!CONTACT_DETAILS.test(text)) return;
  throw new ApiError(400, {
    code: 'validation_failed',
    title: 'The request is not valid',
    errors: [
      {
        field,
        code: 'contact_details',
        message:
          'Remove the phone number, email address or link. Contact details are not published',
      },
    ],
  });
}

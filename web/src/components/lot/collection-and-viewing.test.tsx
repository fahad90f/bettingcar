import { render, screen, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { describe, expect, it, vi } from 'vitest';
import { ApiError } from '@/lib/api/errors';
import type { Schema } from '@/lib/api/types';
import { lot024 } from '@/test/fixtures/lot-024';
import { CollectionAndViewing } from './collection-and-viewing';
import type { LotViewer } from './lot-viewer';
import type { RequestViewing } from './submissions';

const TITLE = '2022 Honda Civic RS';

const stored = (input: Schema<'ViewingRequestInput'>): Schema<'ViewingRequest'> => ({
  id: 'e1f2a3b4-c5d6-4e7f-8a9b-0c1d2e3f4a5b',
  lot: { auction_id: lot024.auction_id, lot_number: 24, slug: lot024.slug, title: TITLE },
  preferred_window: input.preferred_window,
  message: input.message ?? null,
  status: 'requested',
  response_note: null,
  responded_at: null,
  created_at: '2026-12-23T11:00:00Z',
});

function renderSection(
  options: {
    viewing?: Schema<'LotViewing'>;
    viewer?: LotViewer;
    open?: boolean;
    onRequestViewing?: RequestViewing;
  } = {},
) {
  const onRequestViewing =
    options.onRequestViewing ?? vi.fn<RequestViewing>(async (input) => stored(input));
  const user = userEvent.setup();
  const view = render(
    <CollectionAndViewing
      pickupCity="Lahore"
      viewing={options.viewing ?? lot024.viewing}
      lotTitle={TITLE}
      viewer={options.viewer ?? 'verified'}
      open={options.open ?? true}
      returnTo="/lots/024-2022-honda-civic-rs#collection"
      onRequestViewing={onRequestViewing}
    />,
  );
  return { user, onRequestViewing, ...view };
}

function value(label: string): HTMLElement {
  return screen.getByText(label, { selector: 'dt' }).nextElementSibling as HTMLElement;
}

const trigger = () => screen.getByRole('button', { name: 'Request a viewing' });

describe('CollectionAndViewing', () => {
  it('names the collection city and never an address', () => {
    const { container } = renderSection();

    expect(value('Collection city')).toHaveTextContent(/^Lahore/);
    expect(value('Collection city')).toHaveTextContent('It is never published.');
    expect(container).not.toHaveTextContent(/street|road|house|block|phase/i);
  });

  it('says that viewing is offered, with the seller’s notes as a seller statement', () => {
    renderSection();

    expect(value('Viewing before the auction ends')).toHaveTextContent('Offered by the seller');
    expect(value('When')).toHaveTextContent('Weekday evenings in Lahore, by appointment.');
    expect(within(value('When')).getByText('Seller statement')).toHaveAttribute(
      'data-source',
      'seller_statement',
    );
    expect(trigger()).toBeInTheDocument();
  });

  it('prints "Unknown" when the seller gave no times', () => {
    renderSection({ viewing: { available: true, notes: null } });

    expect(value('When')).toHaveTextContent(/^Unknown/);
    expect(value('When')).toHaveTextContent('Suggest a time in your request.');
    expect(trigger()).toBeInTheDocument();
  });

  it('says so, and offers no request, when the seller does not offer viewings', () => {
    renderSection({ viewing: { available: false, notes: null } });

    expect(value('Viewing before the auction ends')).toHaveTextContent('Not offered');
    expect(screen.queryByText('When')).toBeNull();
    expect(screen.queryByRole('button', { name: 'Request a viewing' })).toBeNull();
    expect(
      screen.getByText(/The seller does not offer viewings for this lot\./),
    ).toBeInTheDocument();
  });

  it('stops taking requests when the auction has ended', () => {
    renderSection({ open: false });

    expect(screen.queryByRole('button', { name: 'Request a viewing' })).toBeNull();
    expect(
      screen.getByText('Viewings could be requested until the auction ended.'),
    ).toBeInTheDocument();
  });

  it('asks a visitor to sign in, returning to this section', () => {
    renderSection({ viewer: 'visitor' });

    expect(screen.queryByRole('button', { name: 'Request a viewing' })).toBeNull();
    expect(screen.getByRole('link', { name: 'Sign in to request a viewing' })).toHaveAttribute(
      'href',
      `/sign-in?next=${encodeURIComponent('/lots/024-2022-honda-civic-rs#collection')}`,
    );
  });

  it('asks an unverified member to verify an email address', () => {
    renderSection({ viewer: 'unverified' });

    expect(screen.queryByRole('button', { name: 'Request a viewing' })).toBeNull();
    expect(screen.getByRole('link', { name: 'Verify your email address' })).toHaveAttribute(
      'href',
      '/verify/email',
    );
  });

  describe('requesting a viewing', () => {
    it('opens a dialog that says it is a request, not a booking', async () => {
      const { user } = renderSection();

      await user.click(trigger());

      const dialog = screen.getByRole('dialog', { name: 'Request a viewing' });
      expect(dialog).toHaveAccessibleDescription(
        `Ask the seller of the ${TITLE} for a time to see the car. This is a request, not a booking.`,
      );
      expect(within(dialog).getByRole('textbox', { name: 'When could you come?' })).toBeRequired();
      const message = within(dialog).getByRole('textbox', { name: /^Message to the seller/ });
      expect(message).not.toBeRequired();
      expect(message).toHaveAccessibleName(/\(optional\)$/);
    });

    it('sends what was entered to the handler and confirms what happens next', async () => {
      const { user, onRequestViewing } = renderSection();

      await user.click(trigger());
      await user.type(
        screen.getByRole('textbox', { name: 'When could you come?' }),
        'Saturday morning, before noon',
      );
      await user.type(
        screen.getByRole('textbox', { name: /Message to the seller/ }),
        'I would like to bring my own mechanic.',
      );
      await user.click(screen.getByRole('button', { name: 'Send request' }));

      expect(onRequestViewing).toHaveBeenCalledExactlyOnceWith({
        preferred_window: 'Saturday morning, before noon',
        message: 'I would like to bring my own mechanic.',
      });
      const confirmation = await screen.findByRole('status');
      expect(confirmation).toHaveTextContent('Viewing requested');
      expect(confirmation).toHaveTextContent('It is a request, not a booking');
      expect(confirmation).toHaveTextContent('“Saturday morning, before noon”');
      expect(screen.queryByRole('dialog')).toBeNull();
      expect(screen.queryByRole('button', { name: 'Request a viewing' })).toBeNull();
      // The button is gone, so focus moves to what replaced it.
      expect(confirmation.parentElement).toHaveFocus();
    });

    it('leaves an empty message out of the request', async () => {
      const { user, onRequestViewing } = renderSection();

      await user.click(trigger());
      await user.type(screen.getByRole('textbox', { name: 'When could you come?' }), 'Any weekday');
      await user.click(screen.getByRole('button', { name: 'Send request' }));

      expect(onRequestViewing).toHaveBeenCalledExactlyOnceWith({ preferred_window: 'Any weekday' });
    });

    it('asks when the person could come before anything is sent', async () => {
      const { user, onRequestViewing } = renderSection();

      await user.click(trigger());
      await user.click(screen.getByRole('button', { name: 'Send request' }));

      expect(onRequestViewing).not.toHaveBeenCalled();
      const summary = screen.getByRole('alert');
      expect(summary).toHaveFocus();
      expect(summary).toHaveTextContent('Say when you could come to see the car');
      expect(screen.getByRole('textbox', { name: 'When could you come?' })).toBeInvalid();
      expect(screen.getByRole('dialog')).toBeInTheDocument();
    });

    it('shows a refusal from the API in the dialog and keeps what was typed', async () => {
      const onRequestViewing = vi.fn<RequestViewing>().mockRejectedValue(
        new ApiError(409, {
          code: 'viewing_request_exists',
          detail: 'You already have a viewing request for this lot.',
        }),
      );
      const { user } = renderSection({ onRequestViewing });

      await user.click(trigger());
      const when = screen.getByRole('textbox', { name: 'When could you come?' });
      await user.type(when, 'Sunday afternoon');
      await user.click(screen.getByRole('button', { name: 'Send request' }));

      const alert = await screen.findByRole('alert');
      expect(alert).toHaveTextContent('Your request was not sent');
      expect(alert).toHaveTextContent('You already have a viewing request for this lot.');
      expect(when).toHaveValue('Sunday afternoon');
      expect(screen.getByRole('dialog')).toBeInTheDocument();
    });

    it('returns focus to the button when the dialog is cancelled', async () => {
      const { user, onRequestViewing } = renderSection();

      await user.click(trigger());
      await user.click(screen.getByRole('button', { name: 'Cancel' }));

      expect(screen.queryByRole('dialog')).toBeNull();
      expect(trigger()).toHaveFocus();
      expect(onRequestViewing).not.toHaveBeenCalled();
    });
  });
});

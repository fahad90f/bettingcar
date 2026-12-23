import { render, screen, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { describe, expect, it, vi } from 'vitest';
import { ApiError } from '@/lib/api/errors';
import type { Schema } from '@/lib/api/types';
import { lot024, lot024Questions } from '@/test/fixtures/lot-024';
import type { LotViewer } from './lot-viewer';
import { Questions } from './questions';
import type { AskQuestion } from './submissions';

const stored = (body: string): Schema<'SubmittedQuestion'> => ({
  id: '5f0c2a9e-1b3d-4e6f-8a7b-9c0d1e2f3a4b',
  auction_id: lot024.auction_id,
  body,
  status: 'pending',
  asked_at: '2026-12-23T11:00:00Z',
});

function renderQuestions(
  options: {
    viewer?: LotViewer;
    open?: boolean;
    questions?: Schema<'PublicQuestion'>[];
    total?: number;
    onAsk?: AskQuestion;
  } = {},
) {
  const onAsk = options.onAsk ?? vi.fn<AskQuestion>(async ({ body }) => stored(body));
  const questions = options.questions ?? lot024Questions;
  const user = userEvent.setup();
  render(
    <Questions
      questions={questions}
      total={options.total ?? questions.length}
      viewer={options.viewer ?? 'verified'}
      open={options.open ?? true}
      returnTo="/lots/024-2022-honda-civic-rs#questions"
      onAsk={onAsk}
    />,
  );
  return { user, onAsk };
}

const box = () => screen.getByRole('textbox', { name: 'Your question' });
const send = () => screen.getByRole('button', { name: 'Send question' });

describe('Questions', () => {
  it('lists the published questions with their answers, newest first', () => {
    renderQuestions();

    const items = within(screen.getByRole('list')).getAllByRole('listitem');
    expect(items).toHaveLength(4);
    expect(items[3]).toHaveTextContent('Has the timing chain ever been inspected or replaced?');
    expect(items[3]).toHaveTextContent('Asked by Bidder 2');
    expect(items[3]).toHaveTextContent('19 Dec 2026, 20:04');
    expect(items[3]).toHaveTextContent('It was checked at the 30,000 km service');
    expect(screen.getByText('4 published questions')).toBeInTheDocument();
  });

  it('says whether the seller or staff wrote each answer, with the same source labels', () => {
    renderQuestions();
    const [unanswered, byStaff, bySeller] = within(screen.getByRole('list')).getAllByRole(
      'listitem',
    );

    expect(within(bySeller!).getByText('Seller statement')).toHaveAttribute(
      'data-source',
      'seller_statement',
    );
    expect(bySeller).toHaveTextContent('Answered by the seller');
    expect(within(byStaff!).getByText('Auction staff')).toHaveAttribute('data-source', 'staff');
    expect(byStaff).toHaveTextContent('Answered by staff');
    expect(unanswered).toHaveTextContent('No answer has been published yet.');
    expect(unanswered!.querySelector('[data-source]')).toBeNull();
  });

  it('names nobody who asked', () => {
    renderQuestions();
    for (const item of within(screen.getByRole('list')).getAllByRole('listitem')) {
      expect(item).toHaveTextContent(/Asked by (Bidder( \d+)?|Member) ·/);
    }
  });

  it('says how many more questions there are than it shows', () => {
    renderQuestions({ questions: lot024Questions.slice(0, 2), total: 12 });
    expect(screen.getByText('The latest 2 of 12 published questions')).toBeInTheDocument();
  });

  it('says so when no question has been published', () => {
    renderQuestions({ questions: [], total: 0 });
    expect(screen.getByText('No questions have been published for this lot.')).toBeInTheDocument();
    expect(screen.queryByRole('list')).toBeNull();
  });

  it('always carries the moderation note', () => {
    for (const viewer of ['visitor', 'unverified', 'verified'] as const) {
      const { unmount } = render(
        <Questions
          questions={[]}
          total={0}
          viewer={viewer}
          open
          returnTo="/lots/x"
          onAsk={vi.fn()}
        />,
      );
      expect(
        screen.getByText(/Staff read every question, and every answer, before it is published\./),
      ).toHaveTextContent('a question that contains contact details is not published');
      unmount();
    }
  });

  describe('for a visitor', () => {
    it('offers sign-in, returning to the questions, in place of the form', () => {
      renderQuestions({ viewer: 'visitor' });

      expect(screen.queryByRole('textbox')).toBeNull();
      expect(screen.getByRole('link', { name: 'Sign in to ask a question' })).toHaveAttribute(
        'href',
        `/sign-in?next=${encodeURIComponent('/lots/024-2022-honda-civic-rs#questions')}`,
      );
      // The published questions are public.
      expect(screen.getAllByRole('listitem').length).toBeGreaterThan(0);
    });
  });

  describe('for someone who has not verified an email address', () => {
    it('explains what is needed and links to verification', () => {
      renderQuestions({ viewer: 'unverified' });

      expect(screen.queryByRole('textbox')).toBeNull();
      expect(screen.getByText(/Verify your email address to ask a question\./)).toBeInTheDocument();
      expect(screen.getByRole('link', { name: 'Verify your email address' })).toHaveAttribute(
        'href',
        '/verify/email',
      );
    });
  });

  it('closes with the auction, for everyone', () => {
    renderQuestions({ open: false });

    expect(screen.getByText('Questions closed when the auction ended.')).toBeInTheDocument();
    expect(screen.queryByRole('textbox')).toBeNull();
    expect(screen.queryByRole('link', { name: /Sign in/ })).toBeNull();
  });

  describe('the form', () => {
    it('sends the question to the handler and says that it awaits review', async () => {
      const { user, onAsk } = renderQuestions();

      await user.type(box(), '  Is the spare wheel the original one?  ');
      await user.click(send());

      expect(onAsk).toHaveBeenCalledExactlyOnceWith({
        body: 'Is the spare wheel the original one?',
      });
      const notice = await screen.findByRole('status');
      expect(notice).toHaveTextContent('Question sent for review');
      expect(notice).toHaveTextContent('Until then nobody else can see it.');
      expect(notice).toHaveTextContent('You asked: “Is the spare wheel the original one?”');
      expect(box()).toHaveValue('');
      // Nothing is added to the published list by the browser.
      expect(within(screen.getByRole('list')).getAllByRole('listitem')).toHaveLength(4);
    });

    it('asks for at least five characters before anything is sent', async () => {
      const { user, onAsk } = renderQuestions();

      await user.type(box(), 'Why?');
      await user.click(send());

      expect(onAsk).not.toHaveBeenCalled();
      const summary = screen.getByRole('alert');
      expect(summary).toHaveFocus();
      expect(within(summary).getByRole('link')).toHaveTextContent(
        'Write your question in at least 5 characters',
      );
      expect(box()).toBeInvalid();
      expect(box()).toHaveAccessibleDescription(/Write your question in at least 5 characters/);
    });

    it('refuses a question longer than the contract allows', async () => {
      const { user, onAsk } = renderQuestions();

      await user.click(box());
      await user.paste('a'.repeat(1001));
      await user.click(send());

      expect(onAsk).not.toHaveBeenCalled();
      expect(box()).toHaveAccessibleDescription(/1,000 characters or fewer/);
    });

    it('shows the message the API gives for the field', async () => {
      const onAsk = vi.fn<AskQuestion>().mockRejectedValue(
        new ApiError(400, {
          code: 'validation_failed',
          errors: [{ field: 'body', code: 'contact_details', message: 'Remove the phone number' }],
        }),
      );
      const { user } = renderQuestions({ onAsk });

      await user.type(box(), 'Call me on my number please');
      await user.click(send());

      expect(await screen.findByRole('alert')).toHaveTextContent('Remove the phone number');
      expect(box()).toBeInvalid();
      expect(box()).toHaveValue('Call me on my number please');
      expect(screen.queryByText('Question sent for review')).toBeNull();
    });

    it('shows a refusal that has no field, such as closed questions, in the page', async () => {
      const onAsk = vi.fn<AskQuestion>().mockRejectedValue(
        new ApiError(409, {
          code: 'questions_closed',
          detail: 'Questions can no longer be asked about this lot.',
        }),
      );
      const { user } = renderQuestions({ onAsk });

      await user.type(box(), 'Is there still time to ask?');
      await user.click(send());

      const alert = await screen.findByRole('alert');
      expect(alert).toHaveTextContent('Your question was not sent');
      expect(alert).toHaveTextContent('Questions can no longer be asked about this lot.');
      expect(box()).toBeValid();
    });

    it('does not show the text of an unexpected failure', async () => {
      const onAsk = vi
        .fn<AskQuestion>()
        .mockRejectedValue(new TypeError('fetch failed: ECONNRESET'));
      const { user } = renderQuestions({ onAsk });

      await user.type(box(), 'Is the service book stamped?');
      await user.click(send());

      const alert = await screen.findByRole('alert');
      expect(alert).toHaveTextContent('Your question could not be sent. Try again in a moment.');
      expect(alert).not.toHaveTextContent('ECONNRESET');
    });

    it('is busy while the question is sent, and sends it once', async () => {
      let finish: (question: Schema<'SubmittedQuestion'>) => void = () => undefined;
      const onAsk = vi.fn<AskQuestion>(
        () =>
          new Promise((resolve) => {
            finish = resolve;
          }),
      );
      const { user } = renderQuestions({ onAsk });

      await user.type(box(), 'Has the windscreen been replaced?');
      await user.click(send());
      expect(send()).toHaveAttribute('aria-busy', 'true');
      await user.click(send());
      expect(onAsk).toHaveBeenCalledOnce();

      finish(stored('Has the windscreen been replaced?'));
      expect(await screen.findByText('Question sent for review')).toBeInTheDocument();
      expect(send()).not.toHaveAttribute('aria-busy');
    });
  });
});

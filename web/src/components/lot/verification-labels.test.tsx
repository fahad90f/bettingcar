import { render, screen, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { describe, expect, it } from 'vitest';
import { lot024, verificationLabelDefinitions } from '@/test/fixtures/lot-024';
import { VerificationLabels } from './verification-labels';

function renderLabels(labels = lot024.verification_labels) {
  const user = userEvent.setup();
  render(<VerificationLabels labels={labels} definitions={verificationLabelDefinitions} />);
  return user;
}

const label = (name: RegExp) => screen.getByRole('button', { name });

describe('VerificationLabels', () => {
  it('lists every label there is: the checks done for this lot first, then the ones not done', () => {
    renderLabels();

    const buttons = screen.getAllByRole('button');
    expect(buttons.map((button) => button.textContent)).toEqual([
      expect.stringMatching(/^Seller identity checked\s*Checked\s*12 Dec 2026$/),
      expect.stringMatching(/^Independent inspection\s*Checked\s*11 Dec 2026$/),
      expect.stringMatching(/^Ownership document seen\s*Not done for this lot$/),
      expect.stringMatching(/^Chassis number matched to document\s*Not done for this lot$/),
      expect.stringMatching(/^Registration record checked\s*Not done for this lot$/),
    ]);
    expect(screen.getByText(/2 of 5 checks were completed for this lot\./)).toBeInTheDocument();
  });

  it('keeps each explanation closed until it is asked for', () => {
    renderLabels();

    for (const button of screen.getAllByRole('button')) {
      expect(button).toHaveAttribute('aria-expanded', 'false');
    }
    expect(screen.queryByText('What it covers')).toBeNull();
  });

  it('opens a label to say what it covers and what it does not', async () => {
    const user = renderLabels();
    const identity = label(/^Seller identity checked/);

    await user.click(identity);

    expect(identity).toHaveAttribute('aria-expanded', 'true');
    const panel = screen.getByRole('region', { name: /^Seller identity checked/ });
    expect(within(panel).getByText('What it covers').nextElementSibling).toHaveTextContent(
      "A member of staff compared the seller's identity document with the name on the seller account.",
    );
    expect(within(panel).getByText('What it does not cover').nextElementSibling).toHaveTextContent(
      'It does not confirm that the seller owns the vehicle.',
    );
    expect(within(panel).queryByText('For this lot')).toBeNull();
  });

  it('opens with the keyboard, and several can be open at once', async () => {
    const user = renderLabels();

    label(/^Seller identity checked/).focus();
    await user.keyboard('{Enter}');
    await user.tab();
    expect(label(/^Independent inspection/)).toHaveFocus();
    await user.keyboard(' ');

    expect(label(/^Seller identity checked/)).toHaveAttribute('aria-expanded', 'true');
    expect(label(/^Independent inspection/)).toHaveAttribute('aria-expanded', 'true');
    expect(screen.getAllByText('What it does not cover')).toHaveLength(2);
  });

  it('explains a check that was not done, and says that nothing it covers is confirmed', async () => {
    const user = renderLabels();

    await user.click(label(/^Registration record checked/));

    const panel = screen.getByRole('region', { name: /^Registration record checked/ });
    expect(within(panel).getByText('What it does not cover').nextElementSibling).toHaveTextContent(
      'It does not confirm unpaid token tax, challans or liens.',
    );
    expect(within(panel).getByText('For this lot').nextElementSibling).toHaveTextContent(
      'This check was not done, so nothing it would cover has been confirmed.',
    );
  });

  it('says so when no check was completed', () => {
    renderLabels([]);

    expect(screen.getByText(/No check has been completed for this lot\./)).toBeInTheDocument();
    expect(screen.queryByText('Checked')).toBeNull();
    expect(screen.getAllByText('Not done for this lot')).toHaveLength(5);
  });

  it('is headed as a staff check and links to how verification works', () => {
    renderLabels();

    const section = screen.getByRole('region', { name: 'Verification' });
    expect(within(section).getByText('Staff check')).toHaveAttribute('data-source', 'staff');
    expect(screen.getByRole('link', { name: 'How verification works' })).toHaveAttribute(
      'href',
      '/help/verification-labels',
    );
  });

  it('uses the wording a label was published with for this lot', async () => {
    const published = {
      ...lot024.verification_labels[0]!,
      covers: 'Wording frozen when the lot was published.',
    };
    const user = renderLabels([published]);

    await user.click(label(/^Seller identity checked/));

    expect(screen.getByText('Wording frozen when the lot was published.')).toBeInTheDocument();
  });
});

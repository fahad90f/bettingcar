import { render, screen } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { describe, expect, it, vi } from 'vitest';
import { ErrorView } from './error-view';

describe('ErrorView', () => {
  it('explains the failure without showing the error message, and offers to try again', async () => {
    vi.spyOn(console, 'error').mockImplementation(() => undefined);
    const retry = vi.fn();
    const error = Object.assign(new Error('connection to 10.0.0.12:5432 refused'), {
      digest: '1839204771',
    });

    render(<ErrorView error={error} retry={retry} />);

    expect(screen.getByRole('heading', { level: 1 })).toHaveTextContent(
      'We could not load this page',
    );
    expect(screen.queryByText(/10\.0\.0\.12/)).toBeNull();
    expect(screen.getByText('1839204771')).toBeInTheDocument();

    await userEvent.click(screen.getByRole('button', { name: 'Try again' }));
    expect(retry).toHaveBeenCalledOnce();
  });

  it('omits the reference when the error has none', () => {
    vi.spyOn(console, 'error').mockImplementation(() => undefined);
    render(<ErrorView error="boom" retry={() => undefined} />);
    expect(screen.queryByText(/Reference for support/)).toBeNull();
  });
});

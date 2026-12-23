import { render, screen } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { useState } from 'react';
import { describe, expect, it, vi } from 'vitest';
import { Announcer } from './announcer';
import { Button } from './button';
import { IconButton } from './icon-button';

describe('Button', () => {
  it('is a plain button by default, never an accidental submit', () => {
    render(<Button>Place bid</Button>);
    expect(screen.getByRole('button', { name: 'Place bid' })).toHaveAttribute('type', 'button');
  });

  it('calls its handler', async () => {
    const onClick = vi.fn();
    render(<Button onClick={onClick}>Place bid</Button>);
    await userEvent.click(screen.getByRole('button'));
    expect(onClick).toHaveBeenCalledOnce();
  });

  it('while loading keeps its name, reports busy and ignores clicks', async () => {
    const onClick = vi.fn();
    render(
      <Button loading onClick={onClick}>
        Place bid
      </Button>,
    );
    const button = screen.getByRole('button', { name: 'Place bid' });
    expect(button).toHaveAttribute('aria-busy', 'true');
    expect(button).toHaveAttribute('aria-disabled', 'true');
    expect(button).not.toBeDisabled();

    await userEvent.click(button);
    expect(onClick).not.toHaveBeenCalled();
  });

  it('announces when work starts', async () => {
    function Example() {
      const [loading, setLoading] = useState(false);
      return (
        <>
          <Button
            loading={loading}
            loadingLabel="Placing your bid"
            onClick={() => setLoading(true)}
          >
            Place bid
          </Button>
          <Announcer />
        </>
      );
    }
    const { container } = render(<Example />);
    const liveRegion = container.querySelector('[aria-live="polite"]');
    expect(liveRegion).toHaveTextContent('');

    await userEvent.click(screen.getByRole('button'));
    expect(liveRegion).toHaveTextContent('Placing your bid');
  });
});

describe('IconButton', () => {
  it('is named by its label', () => {
    render(
      <IconButton label="Add to watchlist">
        <svg aria-hidden="true" />
      </IconButton>,
    );
    expect(screen.getByRole('button', { name: 'Add to watchlist' })).toBeInTheDocument();
  });
});

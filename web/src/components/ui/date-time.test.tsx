import { render, screen } from '@testing-library/react';
import { renderToString } from 'react-dom/server';
import { describe, expect, it } from 'vitest';
import { DateTime } from './date-time';

const instant = '2026-12-24T13:00:00Z';

describe('DateTime', () => {
  it('shows the market time with its label', () => {
    render(<DateTime value={instant} />);
    const time = screen.getByText((_, element) => element?.tagName === 'TIME');
    expect(time).toHaveTextContent('Thu 24 Dec 2026, 18:00 PKT');
    expect(time).toHaveAttribute('datetime', '2026-12-24T13:00:00.000Z');
  });

  it('supports date-only and time-only formats', () => {
    const { rerender, container } = render(<DateTime value={instant} format="date" />);
    expect(container).toHaveTextContent('Thu 24 Dec 2026');
    expect(container).not.toHaveTextContent('PKT');

    rerender(<DateTime value={instant} format="time" seconds />);
    expect(container).toHaveTextContent('18:00:00 PKT');

    rerender(<DateTime value={instant} hideWeekday />);
    expect(container).toHaveTextContent('24 Dec 2026, 18:00 PKT');
  });

  it('can break between the date and the time but not inside either', () => {
    const { container } = render(<DateTime value={instant} />);
    const parts = [...container.querySelectorAll('time > span')].map((span) => span.textContent);
    expect(parts).toEqual(['Thu 24 Dec 2026,', '18:00 PKT']);
  });

  it('renders the same markup on the server, without the local-time title', () => {
    const html = renderToString(<DateTime value={instant} />);
    expect(html).toContain('18:00 PKT');
    expect(html).not.toContain('title=');
  });

  it('adds the viewer local time as a title once hydrated', () => {
    render(<DateTime value={instant} />);
    const time = screen.getByText((_, element) => element?.tagName === 'TIME');
    expect(time.getAttribute('title')).toMatch(/^Your local time: .*2026/);
  });
});

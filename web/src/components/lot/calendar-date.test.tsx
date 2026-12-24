import { render, screen } from '@testing-library/react';
import { describe, expect, it } from 'vitest';
import { CalendarDate } from './calendar-date';

describe('CalendarDate', () => {
  it('prints the day as written, without shifting it into a time zone', () => {
    render(<CalendarDate value="2026-12-10" />);
    const time = screen.getByText('10 Dec 2026');
    expect(time.tagName).toBe('TIME');
    expect(time).toHaveAttribute('datetime', '2026-12-10');
  });

  it('keeps the first and the last day of a year in that year', () => {
    render(
      <>
        <CalendarDate value="2026-01-01" />
        <CalendarDate value="2026-12-31" />
      </>,
    );
    expect(screen.getByText('1 Jan 2026')).toBeInTheDocument();
    expect(screen.getByText('31 Dec 2026')).toBeInTheDocument();
  });

  it('prints "Unknown" for a missing date', () => {
    render(<CalendarDate value={null} />);
    expect(screen.getByText('Unknown')).toBeInTheDocument();
  });

  it('prints a value it cannot read as it is, never a guess', () => {
    render(<CalendarDate value="early 2024" />);
    expect(screen.getByText('early 2024')).toBeInTheDocument();
  });
});

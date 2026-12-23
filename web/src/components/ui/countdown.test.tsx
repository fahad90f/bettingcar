import { act, render, screen } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { resetClock, serverNow, syncServerClock } from '@/lib/clock';
import { Countdown } from './countdown';

const START = Date.parse('2026-12-24T12:59:50.000Z');
const DEADLINE = '2026-12-24T13:00:00.000Z';

/** The ticking text; the sibling next to it is the fixed label for screen readers. */
const face = () => document.querySelector('[aria-hidden="true"]')?.textContent;

const advance = (milliseconds: number) =>
  act(() => {
    vi.advanceTimersByTime(milliseconds);
  });

beforeEach(() => {
  vi.useFakeTimers();
  vi.setSystemTime(START);
  resetClock();
});

afterEach(() => {
  resetClock();
  vi.useRealTimers();
});

describe('Countdown', () => {
  it('shows the time remaining and turns over once per second', () => {
    render(<Countdown endsAt={DEADLINE} />);
    expect(face()).toBe('00m 10s');

    // The tick lands a few milliseconds after each whole second.
    advance(990);
    expect(face()).toBe('00m 10s');
    advance(20);
    expect(face()).toBe('00m 09s');

    advance(3000);
    expect(face()).toBe('00m 06s');
  });

  it('shows hours and days when the deadline is further away', () => {
    render(<Countdown endsAt="2026-12-26T17:15:00.000Z" />);
    expect(face()).toBe('2d 04h 15m 10s');
  });

  it('gives screen readers the fixed end time instead of the ticking digits', () => {
    render(<Countdown endsAt={DEADLINE} />);
    expect(screen.getByText('Ends Thu 24 Dec 2026, 18:00 PKT')).toBeInTheDocument();
    expect(screen.queryByRole('timer')).toBeNull();
    expect(document.querySelector('[aria-live]')).toBeNull();
  });

  it('accepts a custom label', () => {
    render(<Countdown endsAt={DEADLINE} label="Bidding closes at 18:00" />);
    expect(screen.getByText('Bidding closes at 18:00')).toBeInTheDocument();
  });

  it('calls onZero exactly once when the deadline is reached', () => {
    const onZero = vi.fn();
    render(<Countdown endsAt={DEADLINE} onZero={onZero} />);

    advance(9000);
    expect(onZero).not.toHaveBeenCalled();
    expect(face()).toBe('00m 01s');

    advance(1100);
    expect(face()).toBe('00m 00s');
    expect(onZero).toHaveBeenCalledOnce();

    advance(10_000);
    expect(onZero).toHaveBeenCalledOnce();
    expect(face()).toBe('00m 00s');
  });

  it('reaches zero at the deadline even when it does not fall on a whole second', () => {
    const onZero = vi.fn();
    render(<Countdown endsAt="2026-12-24T12:59:52.300Z" onZero={onZero} />);
    expect(face()).toBe('00m 03s');

    advance(2200);
    expect(onZero).not.toHaveBeenCalled();

    advance(150);
    expect(face()).toBe('00m 00s');
    expect(onZero).toHaveBeenCalledOnce();
  });

  it('counts again, and reports zero again, when the deadline is extended', () => {
    const onZero = vi.fn();
    const { rerender } = render(<Countdown endsAt={DEADLINE} onZero={onZero} />);
    advance(10_100);
    expect(onZero).toHaveBeenCalledTimes(1);

    // A late bid moved the deadline two minutes on; it is now 13:00:00.1.
    rerender(<Countdown endsAt="2026-12-24T13:02:00.000Z" onZero={onZero} />);
    expect(face()).toBe('02m 00s');

    advance(60_000);
    expect(face()).toBe('01m 00s');
    expect(onZero).toHaveBeenCalledTimes(1);

    advance(60_000);
    expect(face()).toBe('00m 00s');
    expect(onZero).toHaveBeenCalledTimes(2);
  });

  it('is already at zero for a deadline in the past', () => {
    const onZero = vi.fn();
    render(<Countdown endsAt="2026-12-24T12:00:00.000Z" onZero={onZero} />);
    expect(face()).toBe('00m 00s');
    expect(onZero).toHaveBeenCalledOnce();
  });

  it('follows the server clock rather than the device clock', () => {
    // The device is 30 seconds behind the server.
    syncServerClock(START + 30_000, START);
    expect(serverNow()).toBe(START + 30_000);

    render(<Countdown endsAt="2026-12-24T13:01:00.000Z" />);
    expect(face()).toBe('00m 40s');
  });

  it('updates at once when the clock is corrected', () => {
    render(<Countdown endsAt="2026-12-24T13:01:00.000Z" />);
    expect(face()).toBe('01m 10s');

    act(() => syncServerClock(START + 30_000, START));
    expect(face()).toBe('00m 40s');
  });

  it('renders each unit separately in the segments variant', () => {
    render(<Countdown endsAt="2026-12-24T17:15:00.000Z" variant="segments" />);
    expect(face()).toBe('04hrs15mins10secs');
  });

  it('stops its timer when unmounted', () => {
    const { unmount } = render(<Countdown endsAt={DEADLINE} />);
    expect(vi.getTimerCount()).toBeGreaterThan(0);
    unmount();
    expect(vi.getTimerCount()).toBe(0);
  });
});

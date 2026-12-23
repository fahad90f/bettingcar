import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { clockOffset, resetClock, serverNow, subscribeToSeconds, syncServerClock } from './clock';

const START = Date.parse('2026-12-24T12:00:00.250Z');

beforeEach(() => {
  vi.useFakeTimers();
  vi.setSystemTime(START);
  resetClock();
});

afterEach(() => {
  resetClock();
  vi.useRealTimers();
});

describe('server clock', () => {
  it('equals the device clock until it is synchronised', () => {
    expect(serverNow()).toBe(START);
    expect(clockOffset()).toBe(0);
  });

  it('applies the difference between the server time and when it was received', () => {
    // The server said 12:00:05.000 in a response that arrived 100ms ago.
    syncServerClock('2026-12-24T12:00:05.000Z', START - 100);
    expect(clockOffset()).toBe(4850);
    expect(serverNow()).toBe(START + 4850);
  });

  it('accepts timestamps and dates, and ignores nonsense', () => {
    syncServerClock(START + 1000);
    expect(clockOffset()).toBe(1000);
    syncServerClock(new Date(START - 2000));
    expect(clockOffset()).toBe(-2000);
    syncServerClock('not a date');
    expect(clockOffset()).toBe(-2000);
  });

  it('ticks just after each whole second of server time', () => {
    const listener = vi.fn();
    subscribeToSeconds(listener);

    vi.advanceTimersByTime(740);
    expect(listener).not.toHaveBeenCalled();
    vi.advanceTimersByTime(20);
    expect(listener).toHaveBeenCalledTimes(1);

    vi.advanceTimersByTime(3000);
    expect(listener).toHaveBeenCalledTimes(4);
  });

  it('notifies subscribers at once when the clock is corrected', () => {
    const listener = vi.fn();
    subscribeToSeconds(listener);
    syncServerClock(START + 30_000);
    expect(listener).toHaveBeenCalledTimes(1);
  });

  it('runs one timer for any number of subscribers and none when they are gone', () => {
    const unsubscribeA = subscribeToSeconds(() => undefined);
    const unsubscribeB = subscribeToSeconds(() => undefined);
    expect(vi.getTimerCount()).toBe(1);

    unsubscribeA();
    expect(vi.getTimerCount()).toBe(1);
    unsubscribeB();
    expect(vi.getTimerCount()).toBe(0);
  });
});

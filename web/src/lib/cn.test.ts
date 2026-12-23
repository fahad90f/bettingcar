import { describe, expect, it } from 'vitest';
import { cn } from './cn';

describe('cn', () => {
  it('joins class names and skips falsy values', () => {
    expect(cn('flex', false, undefined, null, 'gap-2')).toBe('flex gap-2');
  });

  it('lets a later utility override an earlier one', () => {
    expect(cn('px-4 py-2', 'px-6')).toBe('py-2 px-6');
    expect(cn('bg-surface', 'bg-sunken')).toBe('bg-sunken');
  });

  it('knows that a type-scale size is not a text colour', () => {
    expect(cn('text-ink', 'text-body')).toBe('text-ink text-body');
    expect(cn('text-body text-graphite', 'text-small')).toBe('text-graphite text-small');
    expect(cn('text-title-1', 'text-display')).toBe('text-display');
  });

  it('resolves conflicts between the named spacing tokens', () => {
    expect(cn('px-margin', 'px-4')).toBe('px-4');
    expect(cn('gap-x-gutter', 'gap-x-2')).toBe('gap-x-2');
    expect(cn('py-section', 'py-0')).toBe('py-0');
  });

  it('resolves conflicts between custom radius, shadow, layer and duration utilities', () => {
    expect(cn('rounded-lg', 'rounded-sm')).toBe('rounded-sm');
    expect(cn('z-header', 'z-dialog')).toBe('z-dialog');
    expect(cn('duration-fast', 'duration-slow')).toBe('duration-slow');
    expect(cn('max-w-page', 'max-w-reading')).toBe('max-w-reading');
  });
});

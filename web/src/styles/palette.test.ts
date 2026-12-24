import { readFileSync } from 'node:fs';
import path from 'node:path';
import { describe, expect, it } from 'vitest';
import { contrastRatio, relativeLuminance } from '@/lib/contrast';
import { AA_BOUNDARY, AA_TEXT, contrastPairs, palette, swatchGroups } from './palette';

describe('contrastRatio', () => {
  it('matches the reference values of WCAG', () => {
    expect(contrastRatio('#000000', '#ffffff')).toBeCloseTo(21, 5);
    expect(contrastRatio('#ffffff', '#ffffff')).toBe(1);
    expect(contrastRatio('#777777', '#ffffff')).toBeCloseTo(4.48, 2);
    expect(relativeLuminance('#ffffff')).toBe(1);
  });

  it('is symmetric', () => {
    expect(contrastRatio('#134c3f', '#f8f8f5')).toBe(contrastRatio('#f8f8f5', '#134c3f'));
  });

  it('rejects anything but #rrggbb', () => {
    expect(() => contrastRatio('green', '#ffffff')).toThrow(TypeError);
    expect(() => contrastRatio('#fff', '#ffffff')).toThrow(TypeError);
  });
});

describe('palette', () => {
  it.each(contrastPairs.map((pair) => [pair.use, pair] as const))(
    '%s meets WCAG 2.2 AA',
    (_, pair) => {
      const ratio = contrastRatio(palette[pair.foreground], palette[pair.background]);
      expect(
        ratio,
        `${pair.foreground} on ${pair.background} is ${ratio.toFixed(2)}:1`,
      ).toBeGreaterThanOrEqual(pair.minimum);
    },
  );

  it('checks text at 4.5:1 and boundaries at 3:1', () => {
    expect(AA_TEXT).toBe(4.5);
    expect(AA_BOUNDARY).toBe(3);
    expect(
      contrastPairs.every((pair) => pair.minimum === AA_TEXT || pair.minimum === AA_BOUNDARY),
    ).toBe(true);
  });

  it('keeps the decorative divider out of every required pairing', () => {
    // Mineral is for decoration only; nothing a person must find may depend on it.
    expect(contrastPairs.some((pair) => pair.foreground === 'mineral')).toBe(false);
  });

  it('matches the colour tokens in tokens.css exactly', () => {
    const css = readFileSync(path.join(import.meta.dirname, 'tokens.css'), 'utf8');
    const tokens = new Map<string, string>();
    for (const [, name, value] of css.matchAll(/--color-([a-z-]+):\s*(#[0-9a-f]{6})\b/gi)) {
      if (name && value) tokens.set(name, value.toLowerCase());
    }
    expect(Object.fromEntries(tokens)).toEqual(palette);
  });

  it('shows every colour in the styleguide swatches', () => {
    const shown = new Set(
      swatchGroups.flatMap((group) => group.swatches.map((swatch) => swatch.token)),
    );
    const structural = ['white', 'on-inverse', 'on-inverse-muted', 'inverse-rule'];
    for (const token of Object.keys(palette)) {
      if (!structural.includes(token))
        expect(shown.has(token as keyof typeof palette), token).toBe(true);
    }
  });
});

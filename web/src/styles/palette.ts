/*
 * The palette as data, with every text/background and boundary/background pair the
 * design system relies on. palette.test.ts measures each pair against its minimum
 * and checks that these values match tokens.css; the styleguide prints the ratios.
 */

export const palette = {
  page: '#f8f8f5',
  surface: '#ffffff',
  sunken: '#f1f3ef',
  ink: '#18211f',
  graphite: '#53615c',
  subtle: '#5f6d68',
  disabled: '#8a9591',
  mineral: '#dde2de',
  control: '#74827c',
  green: '#134c3f',
  'green-hover': '#0e3b31',
  'green-active': '#0a2e26',
  'green-border': '#3f7a6a',
  'green-tint': '#e7efeb',
  amber: '#7a4b00',
  'amber-border': '#b26f00',
  'amber-tint': '#faf1dd',
  red: '#a1261c',
  'red-hover': '#861f17',
  'red-border': '#c4392d',
  'red-tint': '#fbece9',
  inverse: '#18211f',
  'on-inverse': '#f8f8f5',
  'on-inverse-muted': '#b9c4bf',
  'inverse-rule': '#3a4643',
  white: '#ffffff',
} as const;

export type PaletteColor = keyof typeof palette;

export interface Swatch {
  token: PaletteColor;
  role: string;
}

export const swatchGroups: readonly { title: string; swatches: readonly Swatch[] }[] = [
  {
    title: 'Surfaces',
    swatches: [
      { token: 'page', role: 'Page background' },
      { token: 'surface', role: 'Cards, panels, controls' },
      { token: 'sunken', role: 'Quiet tinted panels' },
      { token: 'inverse', role: 'Dark surfaces' },
    ],
  },
  {
    title: 'Text',
    swatches: [
      { token: 'ink', role: 'Primary text' },
      { token: 'graphite', role: 'Secondary text' },
      { token: 'subtle', role: 'Placeholders' },
      { token: 'disabled', role: 'Disabled text' },
    ],
  },
  {
    title: 'Lines',
    swatches: [
      { token: 'mineral', role: 'Decorative dividers' },
      { token: 'control', role: 'Control boundaries' },
    ],
  },
  {
    title: 'Action',
    swatches: [
      { token: 'green', role: 'Primary actions, links, focus' },
      { token: 'green-hover', role: 'Hover' },
      { token: 'green-active', role: 'Pressed' },
      { token: 'green-border', role: 'Success boundary' },
      { token: 'green-tint', role: 'Selected, success tint' },
    ],
  },
  {
    title: 'Attention',
    swatches: [
      { token: 'amber', role: 'Attention text' },
      { token: 'amber-border', role: 'Attention boundary' },
      { token: 'amber-tint', role: 'Attention tint' },
    ],
  },
  {
    title: 'Error',
    swatches: [
      { token: 'red', role: 'Error text, destructive fill' },
      { token: 'red-hover', role: 'Destructive hover' },
      { token: 'red-border', role: 'Error boundary' },
      { token: 'red-tint', role: 'Error tint' },
    ],
  },
];

/** WCAG 2.2 AA minimums. */
export const AA_TEXT = 4.5;
export const AA_BOUNDARY = 3;

export interface ContrastPair {
  foreground: PaletteColor;
  background: PaletteColor;
  minimum: number;
  use: string;
}

const text = (foreground: PaletteColor, background: PaletteColor, use: string): ContrastPair => ({
  foreground,
  background,
  minimum: AA_TEXT,
  use,
});

const boundary = (
  foreground: PaletteColor,
  background: PaletteColor,
  use: string,
): ContrastPair => ({ foreground, background, minimum: AA_BOUNDARY, use });

export const contrastPairs: readonly ContrastPair[] = [
  text('ink', 'page', 'Body text on the page'),
  text('ink', 'surface', 'Body text on cards'),
  text('ink', 'sunken', 'Body text on tinted panels'),
  text('graphite', 'page', 'Secondary text on the page'),
  text('graphite', 'surface', 'Secondary text on cards'),
  text('graphite', 'sunken', 'Secondary text on tinted panels'),
  text('graphite', 'green-tint', 'Secondary text on a selected row'),
  text('subtle', 'surface', 'Placeholder text in inputs'),
  text('subtle', 'page', 'Tertiary text on the page'),
  text('green', 'page', 'Links on the page'),
  text('green', 'surface', 'Links and quiet buttons on cards'),
  text('green', 'green-tint', 'Success text on its tint'),
  text('green', 'sunken', 'Links on tinted panels'),
  text('on-inverse', 'green', 'Primary button label'),
  text('on-inverse', 'green-hover', 'Primary button label, hover'),
  text('on-inverse', 'green-active', 'Primary button label, pressed'),
  text('amber', 'surface', 'Attention text on cards'),
  text('amber', 'page', 'Attention text on the page'),
  text('amber', 'amber-tint', 'Attention text on its tint'),
  text('ink', 'amber-tint', 'Body text inside an attention notice'),
  text('red', 'surface', 'Error text on cards'),
  text('red', 'page', 'Error text on the page'),
  text('red', 'red-tint', 'Error text on its tint'),
  text('ink', 'red-tint', 'Body text inside an error notice'),
  text('white', 'red', 'Destructive button label'),
  text('white', 'red-hover', 'Destructive button label, hover'),
  text('ink', 'green-tint', 'Body text inside a success notice'),
  text('on-inverse', 'inverse', 'Text on dark surfaces'),
  text('on-inverse-muted', 'inverse', 'Secondary text on dark surfaces'),
  boundary('control', 'surface', 'Input and button outline on cards'),
  boundary('control', 'page', 'Input and button outline on the page'),
  boundary('control', 'sunken', 'Outline on tinted panels'),
  boundary('control', 'green-tint', 'Outline on a selected row'),
  boundary('green', 'surface', 'Focus ring, checked controls'),
  boundary('green', 'page', 'Focus ring on the page'),
  boundary('on-inverse', 'inverse', 'Focus ring on dark surfaces'),
  boundary('green-border', 'green-tint', 'Success notice edge'),
  boundary('amber-border', 'amber-tint', 'Attention notice edge and marker'),
  boundary('amber-border', 'surface', 'Attention marker on cards'),
  boundary('red-border', 'red-tint', 'Error notice edge'),
  boundary('red-border', 'surface', 'Invalid input outline'),
];

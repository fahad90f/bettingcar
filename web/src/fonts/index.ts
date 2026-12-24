import localFont from 'next/font/local';

// next/font reads these options at build time, so every value must be a literal.
// The unicode ranges are the ones the font packages publish for each subset file.
//
// next/font names the generated family after the exported constant and points the CSS
// variable at that name. The explicit font-family declarations repeat it so that the
// extended-latin faces below can join the same family.

export const uiSans = localFont({
  src: './inter-latin-wght-normal.woff2',
  weight: '100 900',
  style: 'normal',
  display: 'swap',
  variable: '--font-ui-sans',
  adjustFontFallback: 'Arial',
  declarations: [
    { prop: 'font-family', value: 'uiSans' },
    {
      prop: 'unicode-range',
      value:
        'U+0000-00FF, U+0131, U+0152-0153, U+02BB-02BC, U+02C6, U+02DA, U+02DC, U+0304, U+0308, U+0329, U+2000-206F, U+20AC, U+2122, U+2191, U+2193, U+2212, U+2215, U+FEFF, U+FFFD',
    },
  ],
});

export const titleSerif = localFont({
  src: './source-serif-4-latin-opsz-normal.woff2',
  weight: '200 900',
  style: 'normal',
  display: 'swap',
  variable: '--font-title-serif',
  adjustFontFallback: 'Times New Roman',
  declarations: [
    { prop: 'font-family', value: 'titleSerif' },
    {
      prop: 'unicode-range',
      value:
        'U+0000-00FF, U+0131, U+0152-0153, U+02BB-02BC, U+02C6, U+02DA, U+02DC, U+0304, U+0308, U+0329, U+2000-206F, U+20AC, U+2122, U+2191, U+2193, U+2212, U+2215, U+FEFF, U+FFFD',
    },
  ],
});

// The extended-latin files register under the same family names, so the browser
// fetches them only when a page contains a character outside the basic range
// (for example the S-caron in a marque name). They are never preloaded, and their
// own class names and variables are unused.

export const uiSansLatinExt = localFont({
  src: './inter-latin-ext-wght-normal.woff2',
  weight: '100 900',
  style: 'normal',
  display: 'swap',
  preload: false,
  adjustFontFallback: false,
  declarations: [
    { prop: 'font-family', value: 'uiSans' },
    {
      prop: 'unicode-range',
      value:
        'U+0100-02BA, U+02BD-02C5, U+02C7-02CC, U+02CE-02D7, U+02DD-02FF, U+0304, U+0308, U+0329, U+1D00-1DBF, U+1E00-1E9F, U+1EF2-1EFF, U+2020, U+20A0-20AB, U+20AD-20C4, U+2113, U+2C60-2C7F, U+A720-A7FF',
    },
  ],
});

export const titleSerifLatinExt = localFont({
  src: './source-serif-4-latin-ext-opsz-normal.woff2',
  weight: '200 900',
  style: 'normal',
  display: 'swap',
  preload: false,
  adjustFontFallback: false,
  declarations: [
    { prop: 'font-family', value: 'titleSerif' },
    {
      prop: 'unicode-range',
      value:
        'U+0100-02BA, U+02BD-02C5, U+02C7-02CC, U+02CE-02D7, U+02DD-02FF, U+0304, U+0308, U+0329, U+1D00-1DBF, U+1E00-1E9F, U+1EF2-1EFF, U+2020, U+20A0-20AB, U+20AD-20C4, U+2113, U+2C60-2C7F, U+A720-A7FF',
    },
  ],
});

/** Class names that expose the font CSS variables; set on the root element. */
export const fontVariables = `${uiSans.variable} ${titleSerif.variable}`;

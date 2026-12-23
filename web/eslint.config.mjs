import { defineConfig, globalIgnores } from 'eslint/config';
import nextVitals from 'eslint-config-next/core-web-vitals';
import nextTs from 'eslint-config-next/typescript';
import prettier from 'eslint-config-prettier/flat';
import jsxA11y from 'eslint-plugin-jsx-a11y';

// Brand, currency and time zone come from config/market.json through src/config/market.ts.
// A literal in source would survive a rebrand or a new market unnoticed.
const HARD_CODED_MARKET = String.raw`\b(Alder|PKR|PKT)\b|Asia\/Karachi`;
const marketMessage =
  'Do not hard-code the brand, currency or time zone. Read them from @/config/market.';

const eslintConfig = defineConfig([
  ...nextVitals,
  ...nextTs,
  {
    // eslint-config-next registers the jsx-a11y plugin with a handful of rules; this
    // turns on the plugin's full strict set.
    rules: jsxA11y.flatConfigs.strict.rules,
  },
  {
    rules: {
      '@typescript-eslint/consistent-type-imports': ['error', { fixStyle: 'inline-type-imports' }],
      '@typescript-eslint/no-unused-vars': [
        'error',
        { argsIgnorePattern: '^_', varsIgnorePattern: '^_', caughtErrors: 'none' },
      ],
      'no-console': ['error', { allow: ['warn', 'error'] }],
      'react/no-array-index-key': 'error',
      'react/jsx-no-useless-fragment': ['error', { allowExpressions: true }],
    },
  },
  {
    files: ['src/**/*.{ts,tsx}'],
    ignores: ['src/**/*.test.{ts,tsx}', 'src/test/**', 'src/components/brand/brand-paths.ts'],
    rules: {
      'no-restricted-syntax': [
        'error',
        { selector: `Literal[value=/${HARD_CODED_MARKET}/]`, message: marketMessage },
        { selector: `TemplateElement[value.raw=/${HARD_CODED_MARKET}/]`, message: marketMessage },
        { selector: `JSXText[value=/${HARD_CODED_MARKET}/]`, message: marketMessage },
        // One palette: colours come from the tokens, never from a literal in a class.
        {
          selector: String.raw`Literal[value=/\[#[0-9a-fA-F]{3,8}\]/]`,
          message: 'Use a colour token (bg-surface, text-graphite ...) instead of a hex value.',
        },
        {
          selector: String.raw`TemplateElement[value.raw=/\[#[0-9a-fA-F]{3,8}\]/]`,
          message: 'Use a colour token (bg-surface, text-graphite ...) instead of a hex value.',
        },
      ],
    },
  },
  {
    // Formatting has one home, so that money, dates and numbers read the same everywhere.
    files: ['src/**/*.{ts,tsx}'],
    ignores: ['src/lib/format/**', 'src/**/*.test.{ts,tsx}'],
    rules: {
      'no-restricted-properties': [
        'error',
        { object: 'Intl', message: 'Format through @/lib/format.' },
        { property: 'toLocaleString', message: 'Format through @/lib/format.' },
        { property: 'toLocaleDateString', message: 'Format through @/lib/format.' },
        { property: 'toLocaleTimeString', message: 'Format through @/lib/format.' },
        { property: 'toFixed', message: 'Format through @/lib/format; never round money.' },
      ],
    },
  },
  {
    files: ['src/**/*.{ts,tsx}'],
    rules: {
      'no-restricted-imports': [
        'error',
        {
          paths: [
            {
              name: 'next/router',
              message: 'This is an App Router project: import from next/navigation.',
            },
          ],
        },
      ],
    },
  },
  {
    files: ['scripts/**/*.mjs', 'e2e/**/*.ts', '*.config.{ts,mjs}'],
    rules: { 'no-console': 'off' },
  },
  prettier,
  globalIgnores([
    '.next/**',
    'next-env.d.ts',
    'node_modules/**',
    'coverage/**',
    'test-results/**',
    'playwright-report/**',
    'blob-report/**',
    // Generated from the API contract; regenerate with `pnpm api:types`.
    'src/lib/api/schema.d.ts',
  ]),
]);

export default eslintConfig;

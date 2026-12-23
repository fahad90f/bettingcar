'use client';

// Replaces the root layout when it fails, so it brings its own document, fonts and styles.
import { ErrorView, type ErrorViewProps } from '@/components/layout/error-view';
import { market } from '@/config/market';
import { fontVariables } from '@/fonts';
import '@/styles/globals.css';

export default function GlobalError(props: ErrorViewProps) {
  return (
    <html lang={market.locale} className={fontVariables}>
      <body>
        <title>Something went wrong</title>
        <main>
          <ErrorView {...props} />
        </main>
      </body>
    </html>
  );
}

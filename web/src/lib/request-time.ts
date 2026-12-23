import 'server-only';

import { cache } from 'react';

/**
 * The server's clock when rendering of the current request began, in milliseconds.
 * Every server component in the request gets the same instant, so countdowns and
 * relative times on one page agree with each other:
 *
 *   <Countdown endsAt={lot.ends_at} now={requestTime()} />
 */
export const requestTime = cache((): number => Date.now());

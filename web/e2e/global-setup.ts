import { request, type FullConfig } from '@playwright/test';

/*
 * Many tests sign in through the demo accounts or use the previews below /dev, which
 * exist only with APP_ENV=local and DEMO_MODE=true. Without them those tests would step
 * aside one by one and the suite would look as if it had passed, so it does not start.
 */
export default async function globalSetup(config: FullConfig) {
  const baseURL = config.projects[0]?.use.baseURL;
  const context = await request.newContext({ baseURL });
  try {
    for (const path of ['/dev', '/dev/accounts', '/dev/bidding', '/dev/lot', '/dev/styleguide']) {
      const response = await context.get(path);
      if (response.status() !== 200) {
        throw new Error(
          `${baseURL}${path} answered ${response.status()}. The suite needs the application ` +
            'with APP_ENV=local and DEMO_MODE=true, for the web and the API: see scripts/e2e.sh.',
        );
      }
    }
  } finally {
    await context.dispose();
  }
}

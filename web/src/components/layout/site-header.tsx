import NextLink from 'next/link';
import { Wordmark } from '@/components/brand/wordmark';
import { Container } from '@/components/ui/container';
import { LinkButton } from '@/components/ui/link';
import { brand } from '@/config/market';
import { routes } from '@/lib/routes';
import type { Session } from '@/lib/session';
import { AccountMenu } from './account-menu';
import { MobileNav } from './mobile-nav';
import { primaryNav } from './navigation';
import { PrimaryNav } from './primary-nav';

/**
 * The slim site header: wordmark, primary navigation, and sign-in or the account
 * menu. Below 768px the navigation moves into a sheet, and "Sell a car" stays in
 * the bar. If the API is down the header renders as signed out and says so quietly.
 */
export function SiteHeader({ session }: { session: Session }) {
  const user =
    session.state === 'signed_in'
      ? { displayName: session.user.display_name, isStaff: session.is_staff }
      : null;

  return (
    <header data-chrome className="border-b border-mineral bg-page">
      <Container className="flex h-header items-center">
        <div className="flex w-full items-center justify-between gap-2 md:gap-4">
          {/* One baseline for the wordmark and the text beside it, centred with the controls. */}
          <div className="flex flex-1 items-baseline justify-between md:justify-start">
            <NextLink
              href={routes.home}
              aria-label={`${brand.name} home`}
              className="-mx-1 flex shrink-0 items-baseline rounded-sm px-1"
            >
              <Wordmark variant="compact" height={26} alignBaseline className="xl:hidden" />
              <Wordmark variant="full" height={30} alignBaseline className="hidden xl:block" />
            </NextLink>

            <PrimaryNav items={primaryNav} className="ml-8 hidden md:block lg:ml-12" />
            <NextLink
              href={routes.sell}
              className="inline-flex h-10 items-center rounded-md px-2 text-small font-medium text-green transition-colors duration-fast hover:text-green-hover md:hidden"
            >
              Sell a car
            </NextLink>
          </div>

          <div className="flex items-center gap-2">
            <div className="hidden md:block">
              {user ? (
                <AccountMenu user={user} />
              ) : (
                <LinkButton href={routes.signIn} variant="secondary">
                  Sign in
                </LinkButton>
              )}
            </div>
            <MobileNav items={primaryNav} user={user} className="md:hidden" />
          </div>
        </div>
      </Container>

      {session.state === 'unavailable' && (
        <div role="status" className="border-t border-mineral bg-sunken">
          <Container className="py-2 text-small text-graphite">
            Sign-in and live prices are temporarily unavailable. Please try again shortly.
          </Container>
        </div>
      )}
    </header>
  );
}

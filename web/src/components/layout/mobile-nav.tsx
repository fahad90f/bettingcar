'use client';

import NextLink from 'next/link';
import { Menu } from 'lucide-react';
import { usePathname } from 'next/navigation';
import { useState } from 'react';
import { Button } from '@/components/ui/button';
import { DialogBody } from '@/components/ui/dialog';
import { Icon } from '@/components/ui/icon';
import { IconButton } from '@/components/ui/icon-button';
import { LinkButton } from '@/components/ui/link';
import { Sheet, SheetContent, SheetTrigger } from '@/components/ui/sheet';
import { cn } from '@/lib/cn';
import { signInPath } from '@/lib/routes';
import { accountLinks, useSignOut, type AccountMenuUser } from './account-menu';
import { isCurrentSection, type NavItem } from './navigation';

const rowClasses =
  'flex min-h-12 items-center border-b border-mineral text-body font-medium text-ink';

/** The navigation sheet behind the menu button, below 768px. */
export function MobileNav({
  items,
  user,
  className,
}: {
  items: readonly NavItem[];
  user: AccountMenuUser | null;
  className?: string;
}) {
  const [open, setOpen] = useState(false);
  const pathname = usePathname();
  const { signOut, pending } = useSignOut();
  const close = () => setOpen(false);

  return (
    <Sheet open={open} onOpenChange={setOpen}>
      <SheetTrigger asChild>
        <IconButton label="Menu" variant="secondary" className={className}>
          <Icon icon={Menu} />
        </IconButton>
      </SheetTrigger>
      <SheetContent title="Menu">
        <DialogBody className="pt-2">
          <nav aria-label="Primary">
            <ul>
              {items.map((item) => (
                <li key={item.href}>
                  <NextLink
                    href={item.href}
                    aria-current={isCurrentSection(pathname, item.href) ? 'page' : undefined}
                    onClick={close}
                    className={cn(rowClasses, 'aria-[current=page]:text-green')}
                  >
                    {item.label}
                  </NextLink>
                </li>
              ))}
            </ul>
          </nav>

          {user ? (
            <nav aria-label="Account" className="mt-6">
              <p className="text-small text-graphite">Signed in as {user.displayName}</p>
              <ul className="mt-1">
                {accountLinks(user).map((link) => (
                  <li key={link.href}>
                    <NextLink href={link.href} onClick={close} className={rowClasses}>
                      {link.label}
                    </NextLink>
                  </li>
                ))}
              </ul>
              <Button
                variant="secondary"
                size="lg"
                fullWidth
                loading={pending}
                className="mt-6"
                onClick={() => void signOut().then(close)}
              >
                Sign out
              </Button>
            </nav>
          ) : (
            <LinkButton
              href={signInPath(pathname)}
              variant="secondary"
              size="lg"
              fullWidth
              className="mt-6"
              onClick={close}
            >
              Sign in
            </LinkButton>
          )}
        </DialogBody>
      </SheetContent>
    </Sheet>
  );
}

'use client';

import { ChevronDown, UserRound } from 'lucide-react';
import { useRouter } from 'next/navigation';
import { useState } from 'react';
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuLabel,
  DropdownMenuSeparator,
  DropdownMenuTrigger,
} from '@/components/ui/dropdown-menu';
import { Icon } from '@/components/ui/icon';
import { toast } from '@/components/ui/toast';
import { routes } from '@/lib/routes';
import { signOut } from './sign-out';

export interface AccountMenuUser {
  displayName: string;
  isStaff: boolean;
}

/** Links for a signed-in account. Shared with the mobile navigation sheet. */
export function accountLinks(user: AccountMenuUser) {
  return [
    { label: 'Account', href: routes.account },
    { label: 'Selling', href: routes.selling },
    ...(user.isStaff ? [{ label: 'Staff', href: routes.admin }] : []),
  ];
}

/** Signs out, then reloads server-rendered content as a signed-out visitor. */
export function useSignOut() {
  const router = useRouter();
  const [pending, setPending] = useState(false);

  const run = async () => {
    setPending(true);
    try {
      await signOut();
      router.push(routes.home);
      router.refresh();
    } catch {
      toast({
        tone: 'attention',
        title: 'You are still signed in',
        description: 'Signing out did not go through. Please try again.',
      });
    } finally {
      setPending(false);
    }
  };

  return { signOut: run, pending };
}

/** The account menu in the header bar. */
export function AccountMenu({ user }: { user: AccountMenuUser }) {
  const { signOut: handleSignOut, pending } = useSignOut();
  return (
    <DropdownMenu>
      <DropdownMenuTrigger className="inline-flex h-10 max-w-40 items-center gap-2 rounded-md border border-control bg-surface px-3 text-small font-medium text-ink transition-colors duration-fast hover:border-ink hover:bg-sunken lg:max-w-52 pointer-coarse:h-11">
        <Icon icon={UserRound} size="sm" />
        <span className="truncate">
          <span className="sr-only">Account menu for</span> {user.displayName}
        </span>
        <Icon icon={ChevronDown} size="sm" className="text-graphite" />
      </DropdownMenuTrigger>
      <DropdownMenuContent>
        <DropdownMenuLabel>Signed in as {user.displayName}</DropdownMenuLabel>
        {accountLinks(user).map((link) => (
          <DropdownMenuItem key={link.href} href={link.href}>
            {link.label}
          </DropdownMenuItem>
        ))}
        <DropdownMenuSeparator />
        <DropdownMenuItem disabled={pending} onSelect={() => void handleSignOut()}>
          Sign out
        </DropdownMenuItem>
      </DropdownMenuContent>
    </DropdownMenu>
  );
}

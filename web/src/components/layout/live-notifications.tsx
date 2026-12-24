'use client';

import { usePathname, useRouter } from 'next/navigation';
import { useEffect, useRef } from 'react';
import { TextLink } from '@/components/ui/link';
import { toast } from '@/components/ui/toast';
import type { Schema } from '@/lib/api/types';
import { safeNextPath } from '@/lib/routes';

/**
 * Shows a notification the moment it is sent, on whatever page the person is. The
 * stream only brings news forward: everything it says is also kept in the account.
 * On the page a notification is about nothing is shown, because that page says it
 * itself.
 */
export function LiveNotifications() {
  const router = useRouter();
  const pathname = usePathname();
  const here = useRef(pathname);
  useEffect(() => {
    here.current = pathname;
  }, [pathname]);

  useEffect(() => {
    if (typeof EventSource === 'undefined') return undefined;
    const stream = new EventSource('/api/v1/me/events');
    stream.addEventListener('notification', (event) => {
      const { notification } = JSON.parse(
        (event as MessageEvent<string>).data,
      ) as Schema<'UserStreamNotification'>;
      const href = notification.link_path ? safeNextPath(notification.link_path, '') : '';
      if (!href || href.split(/[?#]/)[0] !== here.current) {
        toast({
          tone: 'info',
          title: notification.title,
          description: href ? (
            <>
              {notification.body} <TextLink href={href}>Open</TextLink>
            </>
          ) : (
            notification.body
          ),
        });
      }
      // The unread count in the menu is rendered by the server.
      router.refresh();
    });
    return () => stream.close();
  }, [router]);
  return null;
}

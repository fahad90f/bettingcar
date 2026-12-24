'use client';

import NextLink from 'next/link';
import { useRouter } from 'next/navigation';
import { useState } from 'react';
import { Button } from '@/components/ui/button';
import { Checkbox } from '@/components/ui/choice';
import { DateTime } from '@/components/ui/date-time';
import { Notice } from '@/components/ui/notice';
import { toast } from '@/components/ui/toast';
import { Heading, Text } from '@/components/ui/typography';
import { VisuallyHidden } from '@/components/ui/visually-hidden';
import { api, isApiError, unwrap } from '@/lib/api/client';
import type { Schema } from '@/lib/api/types';
import { cn } from '@/lib/cn';
import { safeNextPath } from '@/lib/routes';

export function NotificationItems({ items }: { items: readonly Schema<'Notification'>[] }) {
  return (
    <ul className="border-t border-mineral">
      {items.map((item) => {
        const unread = item.read_at === null;
        const href = item.link_path ? safeNextPath(item.link_path, '') : '';
        const body = (
          <>
            <span className="flex flex-wrap items-baseline justify-between gap-x-6 gap-y-1">
              <span className={cn('text-ink', unread && 'font-semibold')}>
                {unread && <VisuallyHidden>Unread: </VisuallyHidden>}
                {item.title}
              </span>
              <span className="text-small text-graphite">
                <DateTime value={item.created_at} hideWeekday />
              </span>
            </span>
            <span className="mt-1 block text-graphite">{item.body}</span>
          </>
        );
        const frame = cn(
          'block border-l-2 py-4 pl-4',
          unread ? 'border-green' : 'border-transparent',
        );
        return (
          <li key={item.id} className="border-b border-mineral">
            {href ? (
              <NextLink
                href={href}
                className={cn(frame, 'hover:bg-sunken')}
                onClick={() => {
                  if (unread) {
                    // Following the link is what matters; an unmarked item is shown again.
                    void unwrap(
                      api.POST('/v1/me/notifications/{id}/read', {
                        params: { path: { id: item.id } },
                      }),
                    ).catch(() => undefined);
                  }
                }}
              >
                {body}
              </NextLink>
            ) : (
              <div className={frame}>{body}</div>
            )}
          </li>
        );
      })}
    </ul>
  );
}

export function MarkAllRead() {
  const router = useRouter();
  const [busy, setBusy] = useState(false);
  return (
    <Button
      variant="secondary"
      size="sm"
      loading={busy}
      onClick={async () => {
        setBusy(true);
        try {
          await unwrap(api.POST('/v1/me/notifications/read-all'));
          router.refresh();
        } catch (error) {
          toast({
            tone: 'attention',
            title: 'Not changed',
            description: (isApiError(error) && error.detail) || 'Try again in a moment.',
          });
        } finally {
          setBusy(false);
        }
      }}
    >
      Mark all as read
    </Button>
  );
}

const groupTitles: Record<Schema<'NotificationGroup'>, string> = {
  bidding: 'Bidding',
  selling: 'Selling',
  sales: 'Sales and payments',
  account: 'Your account',
};

type Preference = Schema<'NotificationPreference'>;

/** Which notifications arrive where. Each change is saved as it is made. */
export function NotificationPreferences({
  preferences: initial,
}: {
  preferences: readonly Preference[];
}) {
  const [preferences, setPreferences] = useState(initial);
  const [state, setState] = useState<'idle' | 'saving' | 'saved' | 'failed'>('idle');

  async function set(
    preference: Preference,
    change: Partial<Pick<Preference, 'in_app' | 'email'>>,
  ) {
    const next = { ...preference, ...change };
    const replace = (value: Preference) =>
      setPreferences((list) => list.map((item) => (item.type === value.type ? value : item)));
    replace(next);
    setState('saving');
    try {
      await unwrap(
        api.PUT('/v1/me/notification-preferences', {
          body: { preferences: [{ type: next.type, in_app: next.in_app, email: next.email }] },
        }),
      );
      setState('saved');
    } catch {
      replace(preference);
      setState('failed');
    }
  }

  const groups = [...new Set(preferences.map((item) => item.group))];
  return (
    <div>
      <p role="status" className="mb-4 min-h-6 text-small text-graphite">
        {state === 'saving' && 'Saving'}
        {state === 'saved' && 'Saved'}
      </p>
      {state === 'failed' && (
        <Notice tone="error" live="assertive" className="mb-4">
          The change was not saved and has been undone. Try again.
        </Notice>
      )}
      {groups.map((group) => (
        <section key={group} className="mb-8">
          <Heading level={3} size="title-3" className="mb-2">
            {groupTitles[group]}
          </Heading>
          <ul className="border-t border-mineral">
            {preferences
              .filter((item) => item.group === group)
              .map((item) => (
                <li
                  key={item.type}
                  className="flex flex-wrap items-start justify-between gap-x-8 gap-y-3 border-b border-mineral py-4"
                >
                  <div className="max-w-lg min-w-0">
                    <p className="font-medium" id={`pref-${item.type}`}>
                      {item.label}
                    </p>
                    <Text size="small" tone="muted">
                      {item.description}
                      {item.locked && ' Always sent.'}
                    </Text>
                  </div>
                  <div className="flex gap-6" role="group" aria-labelledby={`pref-${item.type}`}>
                    <Checkbox
                      checked={item.in_app}
                      disabled={item.locked}
                      onCheckedChange={(on) => set(item, { in_app: on === true })}
                    >
                      Here
                    </Checkbox>
                    <Checkbox
                      checked={item.email}
                      disabled={item.locked}
                      onCheckedChange={(on) => set(item, { email: on === true })}
                    >
                      Email
                    </Checkbox>
                  </div>
                </li>
              ))}
          </ul>
        </section>
      ))}
    </div>
  );
}

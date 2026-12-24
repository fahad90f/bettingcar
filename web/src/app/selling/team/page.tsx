import { AreaHeading } from '@/components/layout/area-heading';
import { AddTeamMember, TeamMembers } from '@/components/selling/team-manager';
import { EmptyState } from '@/components/ui/empty-state';
import { LinkButton } from '@/components/ui/link';
import { Notice } from '@/components/ui/notice';
import { Heading, Text } from '@/components/ui/typography';
import { serverApi, unwrap } from '@/lib/api/server';
import { pageMetadata } from '@/lib/metadata';
import { routes, withNextPath } from '@/lib/routes';
import { requireUser } from '@/lib/session';

export const metadata = pageMetadata({ title: 'Team', path: routes.sellingTeam, noindex: true });

export default async function TeamPage() {
  const session = await requireUser();
  const api = await serverApi();
  const { items: members } = await unwrap(
    // The number of people who can be linked is far below one page.
    api.GET('/v1/seller/team', { params: { query: { page: 1, page_size: 60 } } }),
  );
  return (
    <>
      <AreaHeading
        title="Team"
        lead="People who sell with you: an agent, or the staff of your dealership."
      />
      <section aria-labelledby="rules-title" className="mb-10 max-w-2xl">
        <Heading level={2} size="title-3" id="rules-title">
          What linking somebody means
        </Heading>
        <ul className="mt-3 border-t border-mineral">
          {[
            [
              'They can never bid on your cars.',
              'This is why they have to be named here. It holds on every one of your lots, from the moment you add them.',
            ],
            [
              'They can answer for you.',
              'Once you send them the link to the questions or viewing requests of a lot, they can read them and reply. Your listings do not appear in their account.',
            ],
            [
              'They cannot decide for you.',
              'They do not see your reserve, your pickup address, your sales or your payout account, and they cannot submit or withdraw a listing.',
            ],
          ].map(([title, text]) => (
            <li key={title} className="border-b border-mineral py-3">
              <p className="font-medium">{title}</p>
              <Text size="small" tone="muted" className="mt-0.5">
                {text}
              </Text>
            </li>
          ))}
        </ul>
      </section>
      <section aria-labelledby="members-title" className="max-w-2xl">
        <Heading level={2} size="title-3" id="members-title" className="mb-4">
          Your team
        </Heading>
        {members.length > 0 ? (
          <TeamMembers members={members} />
        ) : (
          <EmptyState title="Nobody is linked to you" headingLevel={3}>
            If anybody helps you sell, add them. Bids by people around a seller damage trust in
            every auction.
          </EmptyState>
        )}
      </section>
      <section aria-labelledby="add-title" className="mt-10">
        <Heading level={2} size="title-3" id="add-title" className="mb-4">
          Add somebody
        </Heading>
        {session.email_verified ? (
          <AddTeamMember />
        ) : (
          <Notice
            tone="attention"
            title="Verify your email address first"
            className="max-w-2xl"
            actions={
              <LinkButton size="sm" href={withNextPath(routes.verifyContact, routes.sellingTeam)}>
                Verify now
              </LinkButton>
            }
          />
        )}
      </section>
    </>
  );
}

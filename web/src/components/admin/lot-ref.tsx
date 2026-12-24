import { TextLink } from '@/components/ui/link';
import type { Schema } from '@/lib/api/types';
import { formatLot } from '@/lib/format';
import { can } from '@/lib/permissions';
import { adminRecordPath } from '@/lib/routes';
import { getSession } from '@/lib/session';

/** A lot by number and vehicle, linked to its staff page for the roles that may open it. */
export async function LotRef({
  auction,
}: {
  auction: Pick<Schema<'AdminAuctionRef'>, 'auction_id' | 'lot_number' | 'title'>;
}) {
  const session = await getSession();
  const linked =
    session.state === 'signed_in' &&
    can(session, 'auctions.manage', 'bidding.review_suspicious', 'records.view');
  const lot = formatLot(auction.lot_number);
  return (
    <span className="inline-flex min-w-0 flex-col">
      {linked ? (
        <TextLink href={adminRecordPath('auction', auction.auction_id)} className="tabular">
          {lot}
        </TextLink>
      ) : (
        <span className="tabular">{lot}</span>
      )}
      <span className="text-small text-graphite">{auction.title}</span>
    </span>
  );
}

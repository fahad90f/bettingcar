import { StatusLabel } from '@/components/ui/status-label';
import type { Schema } from '@/lib/api/types';
import { compareAccountTitle, nameMatchWords } from './payout-name.logic';

/** The name a bank account is held in, compared in words with the names on the profile. */
export function AccountTitle({ destination }: { destination: Schema<'AdminPayoutDestination'> }) {
  const match = compareAccountTitle(destination.account_title, {
    legalName: destination.seller_legal_name,
    businessName: destination.seller_business_name,
  });
  const same = match === 'legal_name' || match === 'business_name';
  return (
    <span className="inline-flex min-w-0 flex-col gap-1">
      <span className="wrap-anywhere">{destination.account_title}</span>
      {same ? (
        <span className="text-small text-graphite">{nameMatchWords[match]}</span>
      ) : (
        <StatusLabel tone="attention">{nameMatchWords[match]}</StatusLabel>
      )}
    </span>
  );
}

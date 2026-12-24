'use client';

import { api, unwrap } from '@/lib/api/client';
import { StaffAction } from './staff-action';

/** The first of the two seats that make a seller's bank account the one we pay to. */
export function RequestPayoutApproval({
  destinationId,
  seller,
}: {
  destinationId: string;
  seller: string;
}) {
  return (
    <StaffAction
      label="Request approval"
      labelFor={`Request approval of the account of ${seller}`}
      size="sm"
      variant="primary"
      title="Ask for this account to be activated?"
      description="It says that you compared the name on the account with the seller’s verified profile. The account is not used until a different member of staff has approved your request."
      confirm="Send the request"
      done="Request sent to the second person"
      send={(reason) =>
        unwrap(
          api.POST('/v1/admin/payout-destinations/{id}/request-approval', {
            params: { path: { id: destinationId } },
            body: { reason },
          }),
        )
      }
    />
  );
}

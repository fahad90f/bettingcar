'use client';

import { useState } from 'react';
import { Checkbox } from '@/components/ui/choice';
import { Fieldset } from '@/components/ui/field';
import { api, unwrap } from '@/lib/api/client';
import type { Schema } from '@/lib/api/types';
import { describeRoleChange, roleChange, staffRoles } from './account.logic';
import { roleLabels, roleSummaries } from './labels';
import { StaffAction } from './staff-action';

type Role = Schema<'StaffRole'>;

export function SuspendAccount({ userId, name }: { userId: string; name: string }) {
  return (
    <StaffAction
      label="Suspend the account"
      title={`Suspend ${name}?`}
      description={
        <>
          <p>
            Every session ends now, and the account can no longer sign in, bid, list or act on a
            settlement.
          </p>
          <p className="mt-2">
            Nothing is taken back. Accepted bids stay in the ledger, a lot the account is leading
            can still close in its favour, and what it owes under a settlement stays due.
          </p>
        </>
      }
      reasonHint="The account holder is shown this. Write it for them."
      confirm="Suspend the account"
      done="Account suspended"
      send={(reason) =>
        unwrap(
          api.POST('/v1/admin/users/{user_id}/suspend', {
            params: { path: { user_id: userId } },
            body: { reason },
          }),
        )
      }
    />
  );
}

export function ReinstateAccount({ userId, name }: { userId: string; name: string }) {
  return (
    <StaffAction
      label="Reinstate the account"
      title={`Reinstate ${name}?`}
      description="The account can sign in again. Its standing as a bidder and as a seller is as it was: a bidder or seller profile that was suspended separately stays suspended."
      confirm="Reinstate the account"
      done="Account reinstated"
      send={(reason) =>
        unwrap(
          api.POST('/v1/admin/users/{user_id}/reinstate', {
            params: { path: { user_id: userId } },
            body: { reason },
          }),
        )
      }
    />
  );
}

/** Sets which staff roles an account holds. The whole set is sent, so the whole set is shown. */
export function ChangeRoles({
  userId,
  name,
  held,
  size,
}: {
  userId: string;
  name: string;
  held: readonly Role[];
  size?: 'sm' | 'md';
}) {
  const [roles, setRoles] = useState<readonly Role[]>(held);
  const change = describeRoleChange(held, roles);
  return (
    <StaffAction
      label={held.length > 0 ? 'Change roles' : 'Give a staff role'}
      labelFor={held.length > 0 ? `Change the roles of ${name}` : undefined}
      size={size}
      dialogSize="lg"
      title={`Staff roles of ${name}`}
      description="A role is what somebody may do here. Give only what the work needs. The change applies from their next request."
      confirm="Save the roles"
      done="Roles saved"
      onOpen={() => setRoles(held)}
      check={() => {
        const { granted, revoked } = roleChange(held, roles);
        return {
          roles:
            granted.length + revoked.length === 0
              ? 'These are the roles it has already.'
              : undefined,
        };
      }}
      send={(reason) =>
        unwrap(
          api.PUT('/v1/admin/staff/{user_id}/roles', {
            params: { path: { user_id: userId } },
            body: { roles: [...roles], reason },
          }),
        )
      }
    >
      {(errors) => (
        <div>
          <Fieldset legend="Roles" error={errors.roles}>
            <div className="flex flex-col gap-3">
              {staffRoles.map((role) => (
                <Checkbox
                  key={role}
                  checked={roles.includes(role)}
                  description={roleSummaries[role]}
                  onCheckedChange={(on) =>
                    setRoles((now) =>
                      on === true ? [...now, role] : now.filter((other) => other !== role),
                    )
                  }
                >
                  {roleLabels[role]}
                </Checkbox>
              ))}
            </div>
          </Fieldset>
          <p role="status" className="mt-4 text-small font-semibold empty:hidden">
            {change.join(' ')}
          </p>
        </div>
      )}
    </StaffAction>
  );
}

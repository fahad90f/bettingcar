'use client';

import { useRouter } from 'next/navigation';
import { useRef, useState } from 'react';
import { FormProblem } from '@/components/auth/form-problem';
import { useSubmission } from '@/components/auth/use-submission';
import { announce } from '@/components/ui/announcer';
import { Button } from '@/components/ui/button';
import { DateTime } from '@/components/ui/date-time';
import { Field } from '@/components/ui/field';
import { Form } from '@/components/ui/form';
import { Input } from '@/components/ui/input';
import { Select, SelectItem } from '@/components/ui/select';
import { api, unwrap } from '@/lib/api/client';
import type { Schema } from '@/lib/api/types';
import { ConfirmButton } from './confirm-button';

type Role = Schema<'SellerTeamRole'>;

const roles: Record<Role, string> = { agent: 'Agent', staff: 'Dealership staff' };

/** Refusals that belong to the address that was entered. */
const ABOUT_THE_ADDRESS = ['team_member_not_found', 'cannot_add_self', 'team_member_exists'];

/** The accounts linked to the seller, each with the way to unlink it. */
export function TeamMembers({ members }: { members: readonly Schema<'SellerTeamMember'>[] }) {
  const router = useRouter();
  return (
    <ul aria-label="People linked to you" className="border-t border-mineral">
      {members.map((member) => (
        <li
          key={member.email}
          className="flex flex-wrap items-center justify-between gap-x-4 gap-y-2 border-b border-mineral py-4"
        >
          <div className="min-w-0">
            <p className="font-medium break-all">{member.email}</p>
            <p className="mt-0.5 text-small text-graphite">
              {roles[member.role]}, added <DateTime value={member.added_at} format="date" />
            </p>
          </div>
          <ConfirmButton
            size="sm"
            title={`Remove ${member.email}?`}
            description="They can no longer act for you. From then on they are treated like any other bidder on your cars."
            confirm="Remove"
            onConfirm={async () => {
              await unwrap(
                api.DELETE('/v1/seller/team', { params: { query: { email: member.email } } }),
              );
              announce(`${member.email} is no longer in your team`);
              router.refresh();
            }}
          >
            Remove<span className="sr-only"> {member.email}</span>
          </ConfirmButton>
        </li>
      ))}
    </ul>
  );
}

/** Links an account to the seller by its email address. */
export function AddTeamMember() {
  const router = useRouter();
  const form = useSubmission();
  const email = useRef<HTMLInputElement>(null);
  const [role, setRole] = useState<Role>('agent');

  async function add() {
    const address = email.current?.value.trim() ?? '';
    if (!address) {
      form.reject({ email: 'Enter the email address of their account.' });
      return;
    }
    const member = await form.run(
      () => unwrap(api.POST('/v1/seller/team', { body: { email: address, role } })),
      (error) => {
        if (!ABOUT_THE_ADDRESS.includes(error.code) || !error.detail) return undefined;
        form.reject({ email: error.detail });
        return 'Check the email address.';
      },
    );
    if (!member) return;
    announce(`${member.email} is in your team`);
    if (email.current) {
      email.current.value = '';
      email.current.focus();
    }
    router.refresh();
  }

  return (
    <Form onSubmit={add} className="flex max-w-lg flex-col gap-5">
      <FormProblem message={form.message} />
      <Field
        label="Email address"
        hint="The address they signed up with. They need an account first."
        error={form.fields.email}
      >
        <Input ref={email} name="email" type="email" autoComplete="off" maxLength={254} />
      </Field>
      <Field label="They are" error={form.fields.role}>
        <Select
          value={role}
          valueLabel={roles[role]}
          onValueChange={(value) => setRole(value as Role)}
        >
          <SelectItem value="agent">{roles.agent}</SelectItem>
          <SelectItem value="staff">{roles.staff}</SelectItem>
        </Select>
      </Field>
      <div>
        <Button type="submit" loading={form.busy} loadingLabel="Adding">
          Add to the team
        </Button>
      </div>
    </Form>
  );
}

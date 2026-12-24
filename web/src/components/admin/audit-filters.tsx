'use client';

import { useRouter } from 'next/navigation';
import { useId, useState, useTransition } from 'react';
import { Button } from '@/components/ui/button';
import { Field } from '@/components/ui/field';
import { Form } from '@/components/ui/form';
import { Input } from '@/components/ui/input';
import { Select, SelectItem } from '@/components/ui/select';
import { routes, withQuery } from '@/lib/routes';
import { auditActions, auditTargets, type AuditQuery } from './audit.logic';

const ANY = 'any';

/** Narrows the log. The address keeps the filters, so that a view can be sent on. */
export function AuditFilters({
  filters,
  typed,
  problems,
}: {
  filters: AuditQuery['filters'];
  /** What was typed, including what could not be used. */
  typed: { action: string; target_id: string };
  problems: AuditQuery['problems'];
}) {
  const router = useRouter();
  const suggestions = useId();
  const [target, setTarget] = useState(filters.target_type ?? ANY);
  const [pending, startTransition] = useTransition();

  return (
    <Form
      className="mb-6 flex flex-wrap items-end gap-x-4 gap-y-3"
      onSubmit={(data) =>
        startTransition(() =>
          router.push(
            withQuery(routes.adminAudit, {
              target_type: target === ANY ? '' : target,
              target_id: String(data.get('target_id') ?? '').trim(),
              action: String(data.get('action') ?? '').trim(),
              actor: filters.actor,
            }),
            { scroll: false },
          ),
        )
      }
    >
      <Field label="Kind of record" className="w-full sm:w-52">
        <Select value={target} onValueChange={setTarget}>
          <SelectItem value={ANY}>Every kind</SelectItem>
          {Object.entries(auditTargets).map(([value, label]) => (
            <SelectItem key={value} value={value}>
              {label}
            </SelectItem>
          ))}
        </Select>
      </Field>
      <Field label="Record’s identifier" className="w-full sm:w-72" error={problems.target_id}>
        <Input name="target_id" autoComplete="off" maxLength={64} defaultValue={typed.target_id} />
      </Field>
      <Field label="Action" className="w-full sm:w-64" error={problems.action}>
        <Input
          name="action"
          autoComplete="off"
          maxLength={80}
          list={suggestions}
          placeholder="auction.cancelled"
          defaultValue={typed.action}
        />
      </Field>
      <datalist id={suggestions}>
        {auditActions.map((action) => (
          <option key={action} value={action} />
        ))}
      </datalist>
      <Button type="submit" variant="secondary" loading={pending} loadingLabel="Reading the log">
        Show
      </Button>
    </Form>
  );
}

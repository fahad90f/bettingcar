'use client';

import { useState } from 'react';
import { Button } from '@/components/ui/button';
import { AlertDialog, AlertDialogContent, DialogBody, DialogFooter } from '@/components/ui/dialog';
import { Notice } from '@/components/ui/notice';
import { isApiError } from '@/lib/api/client';
import { formatDateTime } from '@/lib/format';
import { differences } from './conflict.logic';
import { useDraft } from './draft-context';

/**
 * The listing was saved somewhere else since this page read it: another tab, another
 * device, or a member of staff. Nothing is written until the person has chosen.
 */
export function ConflictDialog() {
  const { draft, state } = useDraft();
  const [busy, setBusy] = useState<'mine' | 'theirs' | null>(null);
  const [failure, setFailure] = useState<string | null>(null);
  const { conflict } = state;
  const changes = conflict ? differences(state, draft.waiting, conflict) : [];

  async function choose(choice: 'mine' | 'theirs') {
    setBusy(choice);
    setFailure(null);
    try {
      await draft.resolve(choice);
    } catch (error) {
      setFailure(
        (isApiError(error) && error.detail) || 'That did not work. Check your connection.',
      );
    } finally {
      setBusy(null);
    }
  }

  return (
    <AlertDialog open={state.phase === 'conflict'}>
      <AlertDialogContent
        size="md"
        title="This listing was changed somewhere else"
        description={
          conflict
            ? `Another tab or device saved it ${formatDateTime(conflict.updated_at)}. Your last changes are not saved yet. Which version do you want to keep?`
            : 'Your last changes are not saved yet. Which version do you want to keep?'
        }
      >
        <DialogBody className="flex flex-col gap-4">
          {failure && (
            <Notice tone="error" live="assertive">
              {failure}
            </Notice>
          )}
          {changes.length > 0 && (
            <table className="w-full table-fixed border-collapse text-left text-small">
              <caption className="sr-only">Your unsaved changes</caption>
              <thead>
                <tr className="border-b border-control text-graphite">
                  <th scope="col" className="py-2 pr-3 font-semibold">
                    Changed
                  </th>
                  <th scope="col" className="py-2 pr-3 font-semibold">
                    Here
                  </th>
                  <th scope="col" className="py-2 font-semibold">
                    Saved elsewhere
                  </th>
                </tr>
              </thead>
              <tbody>
                {changes.map((change) => (
                  <tr key={change.path} className="border-b border-mineral align-top">
                    <th scope="row" className="py-2 pr-3 font-medium break-words">
                      {change.label}
                    </th>
                    <td className="py-2 pr-3 break-words">{change.mine}</td>
                    <td className="py-2 break-words">{change.theirs}</td>
                  </tr>
                ))}
              </tbody>
            </table>
          )}
          <p className="text-small text-graphite">
            Keeping your changes stores them over the other version. Everything you did not touch
            here stays as it was saved elsewhere.
          </p>
        </DialogBody>
        <DialogFooter>
          <Button
            variant="secondary"
            loading={busy === 'theirs'}
            disabled={busy === 'mine'}
            onClick={() => choose('theirs')}
          >
            Use the other version
          </Button>
          <Button
            loading={busy === 'mine'}
            disabled={busy === 'theirs'}
            onClick={() => choose('mine')}
          >
            Keep my changes
          </Button>
        </DialogFooter>
      </AlertDialogContent>
    </AlertDialog>
  );
}

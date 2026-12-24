'use client';

import { useRouter } from 'next/navigation';
import { useId, useRef, useState, useTransition, type ReactNode } from 'react';
import { FreshAuthCancelled, useFreshAuth } from '@/components/auth/use-fresh-auth';
import { Button, type ButtonSize, type ButtonVariant } from '@/components/ui/button';
import {
  Dialog,
  DialogBody,
  DialogClose,
  DialogContent,
  DialogFooter,
  DialogTrigger,
  type DialogSize,
} from '@/components/ui/dialog';
import { Field } from '@/components/ui/field';
import { Form } from '@/components/ui/form';
import { Textarea } from '@/components/ui/input';
import { toast } from '@/components/ui/toast';
import { isApiError } from '@/lib/api/client';
import { ActionNotice } from './action-notice';
import {
  describeProblem,
  reasonProblem,
  REASON_MAX,
  type ActionProblem,
} from './action-problem.logic';

export interface StaffActionProps {
  /** The button that starts it: "Approve". */
  label: string;
  variant?: ButtonVariant;
  size?: ButtonSize;
  /** Accessible name of the button when several on a page say the same. */
  labelFor?: string;
  /** The question being decided: "Approve this seller?" */
  title: string;
  /** What will happen, and what will not. The decision is made on this text. */
  description: ReactNode;
  /** States that it cannot be undone and colours the confirming button as a warning. */
  irreversible?: boolean;
  dialogSize?: DialogSize;
  /** Who reads the reason besides the audit log: "The seller reads this." */
  reasonHint?: string;
  /** A reason to start from, which can be changed. */
  defaultReason?: string;
  /** The confirming button, naming the act: "Approve the seller". */
  confirm: string;
  /** What is said once it is done: "Seller approved". */
  done: string;
  /** Further fields, above the reason. Receives the messages for them. */
  children?: (errors: Readonly<Record<string, string>>) => ReactNode;
  /** Checks the further fields before anything is sent. No messages when they are fine. */
  check?: () => Readonly<Record<string, string | undefined>>;
  /** Carries it out. Rejects with an ApiError when the API refuses. */
  send: (reason: string) => Promise<unknown>;
  onOpen?: () => void;
  onDone?: () => void;
}

/**
 * A decision by a member of staff: a button, a dialog that restates the consequence,
 * the reason every decision needs, and the API's answer in full when it refuses. When
 * the API asks for a fresh verification, that comes first and the decision follows.
 */
export function StaffAction({
  label,
  labelFor,
  variant = 'secondary',
  size = 'md',
  title,
  description,
  irreversible = false,
  dialogSize = 'md',
  reasonHint,
  defaultReason,
  confirm,
  done,
  children,
  check,
  send,
  onOpen,
  onDone,
}: StaffActionProps) {
  const router = useRouter();
  const descriptionId = useId();
  const { dialog, withFreshAuth } = useFreshAuth();
  const [open, setOpen] = useState(false);
  const [busy, setBusy] = useState(false);
  const [problem, setProblem] = useState<ActionProblem | null>(null);
  const [errors, setErrors] = useState<Readonly<Record<string, string>>>({});
  const [, startTransition] = useTransition();
  const finished = useRef(false);

  const reload = () => {
    finished.current = true;
    setOpen(false);
    startTransition(() => router.refresh());
  };

  async function submit(data: FormData) {
    const reason = String(data.get('reason') ?? '').trim();
    const missing = reasonProblem(reason);
    const found: Record<string, string> = missing ? { reason: missing } : {};
    for (const [field, message] of Object.entries(check?.() ?? {})) {
      if (message) found[field] = message;
    }
    setErrors(found);
    setProblem(null);
    if (Object.keys(found).length > 0) {
      // The first message is on the field; focus takes the person to it.
      requestAnimationFrame(() =>
        document.querySelector<HTMLElement>('[role="dialog"] [aria-invalid="true"]')?.focus(),
      );
      return;
    }
    setBusy(true);
    try {
      await withFreshAuth(() => send(reason));
      toast({ title: done });
      onDone?.();
      reload();
    } catch (error) {
      if (error instanceof FreshAuthCancelled) {
        setProblem({
          kind: 'refused',
          title: 'Nothing was changed',
          message: 'This needs a fresh verification, and it was closed before it was complete.',
          blockers: [],
          fields: [],
        });
      } else if (isApiError(error)) {
        setErrors(error.fieldErrorMap());
        setProblem(describeProblem(error));
      } else {
        throw error;
      }
    } finally {
      setBusy(false);
    }
  }

  return (
    <>
      <Dialog
        open={open}
        onOpenChange={(next) => {
          if (busy) return;
          if (next) {
            finished.current = false;
            setProblem(null);
            setErrors({});
            onOpen?.();
          }
          setOpen(next);
        }}
      >
        <DialogTrigger asChild>
          <Button variant={variant} size={size} aria-label={labelFor}>
            {label}
          </Button>
        </DialogTrigger>
        <DialogContent
          title={title}
          size={dialogSize}
          aria-describedby={descriptionId}
          // A click beside the dialog must not throw away what was written.
          onInteractOutside={(event) => event.preventDefault()}
          onCloseAutoFocus={(event) => {
            // The button that opened the dialog is often gone once its work is done.
            if (!finished.current) return;
            event.preventDefault();
            document.getElementById('main')?.focus({ preventScroll: true });
          }}
        >
          <Form onSubmit={submit} className="flex min-h-0 flex-1 flex-col">
            <DialogBody className="flex flex-col gap-5">
              {problem && <ActionNotice problem={problem} onReload={reload} />}
              <div id={descriptionId} className="text-body text-ink">
                {description}
                {irreversible && <p className="mt-2 font-semibold">This cannot be undone.</p>}
              </div>
              {children?.(errors)}
              <Field
                label="Reason"
                hint={`${reasonHint ? `${reasonHint} ` : ''}Stored in the audit log with your name.`}
                error={errors.reason}
              >
                <Textarea
                  name="reason"
                  rows={3}
                  maxLength={REASON_MAX}
                  defaultValue={defaultReason}
                />
              </Field>
            </DialogBody>
            <DialogFooter>
              <DialogClose asChild>
                <Button variant="secondary">Cancel</Button>
              </DialogClose>
              <Button
                type="submit"
                variant={irreversible ? 'danger' : 'primary'}
                loading={busy}
                loadingLabel="Saving the decision"
              >
                {confirm}
              </Button>
            </DialogFooter>
          </Form>
        </DialogContent>
      </Dialog>
      {dialog}
    </>
  );
}

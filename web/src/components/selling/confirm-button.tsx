'use client';

import { useState, type ReactNode } from 'react';
import { Button, type ButtonProps } from '@/components/ui/button';
import {
  AlertDialog,
  AlertDialogCancel,
  AlertDialogContent,
  AlertDialogTrigger,
  DialogBody,
  DialogFooter,
} from '@/components/ui/dialog';
import { Notice } from '@/components/ui/notice';
import { isApiError } from '@/lib/api/client';

export interface ConfirmButtonProps extends Pick<ButtonProps, 'variant' | 'size'> {
  /** The words on the button that opens the question. */
  children: ReactNode;
  /** The question: "Withdraw this listing?" */
  title: string;
  /** What will happen, in plain words. */
  description: string;
  /** The words on the button that does it. */
  confirm: string;
  cancel?: string;
  confirmVariant?: ButtonProps['variant'];
  /** Rejects with an ApiError when it did not work; the question then stays open. */
  onConfirm: () => Promise<unknown> | void;
}

/** A button for something that cannot be undone: it asks first and says what follows. */
export function ConfirmButton({
  children,
  title,
  description,
  confirm,
  cancel = 'Cancel',
  confirmVariant = 'danger',
  onConfirm,
  variant = 'secondary',
  size,
}: ConfirmButtonProps) {
  const [open, setOpen] = useState(false);
  const [busy, setBusy] = useState(false);
  const [failure, setFailure] = useState<string | null>(null);

  async function run() {
    setBusy(true);
    setFailure(null);
    try {
      await onConfirm();
      setOpen(false);
    } catch (error) {
      setFailure((isApiError(error) && error.detail) || 'That did not work. Try again.');
    } finally {
      setBusy(false);
    }
  }

  return (
    <AlertDialog
      open={open}
      onOpenChange={(next) => {
        if (busy) return;
        setOpen(next);
        setFailure(null);
      }}
    >
      <AlertDialogTrigger asChild>
        <Button variant={variant} size={size}>
          {children}
        </Button>
      </AlertDialogTrigger>
      <AlertDialogContent title={title} description={description}>
        {failure && (
          <DialogBody>
            <Notice tone="error" live="assertive">
              {failure}
            </Notice>
          </DialogBody>
        )}
        <DialogFooter>
          <AlertDialogCancel asChild>
            <Button variant="secondary">{cancel}</Button>
          </AlertDialogCancel>
          <Button variant={confirmVariant} loading={busy} onClick={() => void run()}>
            {confirm}
          </Button>
        </DialogFooter>
      </AlertDialogContent>
    </AlertDialog>
  );
}

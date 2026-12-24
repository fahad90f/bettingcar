'use client';

import { useRouter } from 'next/navigation';
import { useId, useRef, useState, useTransition } from 'react';
import { announce } from '@/components/ui/announcer';
import { Button } from '@/components/ui/button';
import { Radio, RadioGroup } from '@/components/ui/choice';
import {
  Dialog,
  DialogBody,
  DialogClose,
  DialogContent,
  DialogFooter,
} from '@/components/ui/dialog';
import { Field, Fieldset } from '@/components/ui/field';
import { Form } from '@/components/ui/form';
import { Textarea } from '@/components/ui/input';
import { Text } from '@/components/ui/typography';
import { VehicleImage } from '@/components/ui/vehicle-image';
import { api, isApiError, unwrap } from '@/lib/api/client';
import type { Schema } from '@/lib/api/types';
import { ActionNotice } from './action-notice';
import {
  describeProblem,
  reasonProblem,
  REASON_MAX,
  type ActionProblem,
} from './action-problem.logic';
import { photographAnchor } from './blocker-list';
import { RecordStatus } from './record-status';
import { RedactionCanvas } from './redaction-canvas';
import {
  MAX_BOXES,
  newBox,
  redactionProblem,
  type Box,
  type RedactionChoice,
} from './redaction.logic';
import { RegionFields } from './region-fields';
import { StaffAction } from './staff-action';

export interface ReviewedPhotograph {
  id: string;
  name: string;
  status: Schema<'MediaAssetStatus'>;
  redactionStatus: Schema<'MediaRedactionStatus'>;
  boxes: readonly Box[];
  image: Schema<'MediaImage'> | null;
  caption: string | null;
  /** Why it was refused or taken down, if it was. */
  reason: string | null;
  /** Still waits for its review. */
  waiting: boolean;
}

/**
 * The photographs of a listing with the review each one needs: is there a number plate
 * or a personal detail in it, and if so, which regions are to be covered.
 */
export function PhotographReview({
  photographs,
  mode,
}: {
  photographs: readonly ReviewedPhotograph[];
  /**
   * `review`: every decision is open. `frozen`: the auction is published, so a
   * photograph can only be taken down. `read`: this person's role does not review.
   */
  mode: 'review' | 'frozen' | 'read';
}) {
  const [openId, setOpenId] = useState<string | null>(null);
  // The reason carries over from one photograph to the next, where it can be changed.
  const [reason, setReason] = useState('');
  const opener = useRef<HTMLElement | null>(null);
  const current = photographs.find(({ id }) => id === openId) ?? null;
  const waiting = photographs.filter((photograph) => photograph.waiting);

  return (
    <>
      {mode === 'review' && waiting.length > 0 && (
        <div className="mb-5">
          <Button
            onClick={(event) => {
              opener.current = event.currentTarget;
              setOpenId(waiting[0]?.id ?? null);
            }}
          >
            {waiting.length === 1
              ? 'Review the photograph that waits'
              : `Review the ${waiting.length} photographs that wait`}
          </Button>
        </div>
      )}
      <ul className="grid gap-x-gutter gap-y-8 sm:grid-cols-2">
        {photographs.map((photograph) => (
          <li
            key={photograph.id}
            id={photographAnchor(photograph.id)}
            className="flex scroll-mt-20 flex-col gap-2"
          >
            <VehicleImage
              image={photograph.image}
              sizes="(min-width: 1280px) 24rem, (min-width: 640px) 45vw, 100vw"
            />
            <h3 className="text-body font-semibold">{photograph.name}</h3>
            <div className="flex flex-wrap gap-x-4 gap-y-1">
              <RecordStatus kind="redaction" value={photograph.redactionStatus} />
              <RecordStatus kind="media" value={photograph.status} />
            </div>
            {photograph.caption && (
              <Text size="small" tone="muted">
                {photograph.caption}
              </Text>
            )}
            {photograph.reason && (
              <Text size="small" tone="muted">
                Reason: {photograph.reason}
              </Text>
            )}
            <div className="flex flex-wrap gap-2">
              {mode === 'review' && photograph.status === 'ready' && photograph.image && (
                <Button
                  variant="secondary"
                  size="sm"
                  aria-label={`Review: ${photograph.name}`}
                  onClick={(event) => {
                    opener.current = event.currentTarget;
                    setOpenId(photograph.id);
                  }}
                >
                  Review
                </Button>
              )}
              {mode !== 'read' &&
                photograph.status !== 'rejected' &&
                photograph.status !== 'removed' &&
                photograph.status !== 'pending_upload' && (
                  <RejectPhotograph photograph={photograph} frozen={mode === 'frozen'} />
                )}
            </div>
          </li>
        ))}
      </ul>

      <Dialog open={current !== null} onOpenChange={(open) => !open && setOpenId(null)}>
        {current?.image && (
          <DialogContent
            title={current.name}
            description="Look for number plates, faces, addresses and papers. What you cover is burned into every public copy of the picture."
            size="lg"
            onInteractOutside={(event) => event.preventDefault()}
            onCloseAutoFocus={(event) => {
              event.preventDefault();
              if (opener.current?.isConnected) opener.current.focus();
              else document.getElementById('main')?.focus({ preventScroll: true });
            }}
          >
            <RedactionForm
              key={current.id}
              photograph={current}
              image={current.image}
              reason={reason}
              onReason={setReason}
              remaining={waiting.filter(({ id }) => id !== current.id).length}
              onSaved={() => {
                const next = waiting.find(({ id }) => id !== current.id);
                announce(
                  next ? `${current.name} saved. Next: ${next.name}` : `${current.name} saved`,
                );
                setOpenId(next?.id ?? null);
              }}
            />
          </DialogContent>
        )}
      </Dialog>
    </>
  );
}

function RejectPhotograph({
  photograph,
  frozen,
}: {
  photograph: ReviewedPhotograph;
  frozen: boolean;
}) {
  return (
    <StaffAction
      label={frozen ? 'Take down' : 'Reject'}
      labelFor={`${frozen ? 'Take down' : 'Reject'}: ${photograph.name}`}
      variant="quiet"
      size="sm"
      title={frozen ? 'Take this photograph down?' : 'Reject this photograph?'}
      description={
        frozen
          ? 'It disappears from the lot page for good. The auction is published, so nothing can take its place. Use it when a picture turns out to show something private.'
          : 'It will not be used, and the seller is asked to replace it.'
      }
      irreversible
      reasonHint={frozen ? undefined : 'The seller reads this, so write it for them.'}
      confirm={frozen ? 'Take it down' : 'Reject the photograph'}
      done={frozen ? 'Photograph taken down' : 'Photograph rejected'}
      send={(reason) =>
        unwrap(
          api.POST('/v1/admin/media/{asset_id}/reject', {
            params: { path: { asset_id: photograph.id } },
            body: { reason },
          }),
        )
      }
    />
  );
}

function RedactionForm({
  photograph,
  image,
  reason,
  onReason,
  remaining,
  onSaved,
}: {
  photograph: ReviewedPhotograph;
  image: Schema<'MediaImage'>;
  reason: string;
  onReason: (reason: string) => void;
  /** Photographs that will still wait after this one. */
  remaining: number;
  onSaved: () => void;
}) {
  const router = useRouter();
  const canvasLabel = useId();
  const [, startTransition] = useTransition();
  const [boxes, setBoxes] = useState<readonly Box[]>(photograph.boxes);
  const [choice, setChoice] = useState<RedactionChoice | null>(
    photograph.redactionStatus === 'not_reviewed' ? null : photograph.redactionStatus,
  );
  const [busy, setBusy] = useState(false);
  const [errors, setErrors] = useState<{ choice?: string; reason?: string }>({});
  const [problem, setProblem] = useState<ActionProblem | null>(null);
  const full = boxes.length >= MAX_BOXES;

  const change = (next: readonly Box[]) => {
    setBoxes(next);
    // Marking a region says what it is for; the choice can still be changed.
    if (next.length > 0 && (choice === null || choice === 'not_required')) setChoice('redacted');
  };

  async function save() {
    const wrongChoice = redactionProblem(choice, boxes);
    const wrongReason = reasonProblem(reason);
    setProblem(null);
    setErrors({
      ...(wrongChoice ? { choice: wrongChoice } : {}),
      ...(wrongReason ? { reason: wrongReason } : {}),
    });
    if (!choice || wrongChoice || wrongReason) return;
    setBusy(true);
    try {
      await unwrap(
        api.POST('/v1/admin/media/{asset_id}/redaction', {
          params: { path: { asset_id: photograph.id } },
          body: {
            status: choice,
            reason: reason.trim(),
            ...(choice === 'not_required' ? {} : { boxes: [...boxes] }),
          },
        }),
      );
      startTransition(() => router.refresh());
      onSaved();
    } catch (error) {
      if (!isApiError(error)) throw error;
      setProblem(describeProblem(error));
    } finally {
      setBusy(false);
    }
  }

  return (
    <Form onSubmit={save} className="flex min-h-0 flex-1 flex-col">
      <DialogBody className="flex flex-col gap-5">
        {problem && <ActionNotice problem={problem} />}
        <div>
          <p id={canvasLabel} className="mb-2 text-small text-graphite">
            Drag across the picture to mark a region, or add one and move it with the arrow keys.
            {image.is_illustrative && ' This is an illustrative demo image.'}
          </p>
          <RedactionCanvas
            image={image}
            boxes={boxes}
            onChange={change}
            full={full}
            labelledBy={canvasLabel}
          />
          <div className="mt-3 flex flex-wrap items-center gap-3">
            <Button
              variant="secondary"
              size="sm"
              disabled={full}
              onClick={() => change([...boxes, newBox()])}
            >
              Add a region
            </Button>
            <Text size="small" tone="muted" role="status">
              {boxes.length === 0
                ? 'No region is marked.'
                : `${boxes.length} of at most ${MAX_BOXES} regions marked.`}
            </Text>
          </div>
        </div>
        {boxes.length > 0 && <RegionFields boxes={boxes} onChange={change} />}
        <Fieldset legend="What does the picture need?" error={errors.choice}>
          <RadioGroup
            value={choice ?? ''}
            onValueChange={(value) => {
              setChoice(value as RedactionChoice);
              if (value === 'not_required') setBoxes([]);
            }}
          >
            <Radio value="not_required">Nothing needs hiding</Radio>
            <Radio
              value="redacted"
              description="The marked regions are final. New public copies are made with each one covered."
            >
              Cover the marked regions
            </Radio>
            <Radio
              value="required"
              description="The picture stays unpublished and the regions are kept as a draft."
            >
              Something must be hidden, and I have not finished
            </Radio>
          </RadioGroup>
        </Fieldset>
        <Field
          label="Reason"
          hint="Stored in the audit log with your name. It carries over to the next photograph."
          error={errors.reason}
        >
          <Textarea
            name="reason"
            rows={2}
            maxLength={REASON_MAX}
            value={reason}
            onChange={(event) => onReason(event.target.value)}
          />
        </Field>
      </DialogBody>
      <DialogFooter>
        <DialogClose asChild>
          <Button variant="secondary">Close</Button>
        </DialogClose>
        <Button type="submit" loading={busy} loadingLabel="Saving the review">
          {remaining > 0 ? 'Save and show the next' : 'Save the review'}
        </Button>
      </DialogFooter>
    </Form>
  );
}

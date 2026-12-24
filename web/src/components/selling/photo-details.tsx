'use client';

import { useState } from 'react';
import type { MediaAsset } from '@/components/uploads/upload';
import { Button } from '@/components/ui/button';
import {
  Dialog,
  DialogBody,
  DialogClose,
  DialogContent,
  DialogFooter,
  DialogTrigger,
} from '@/components/ui/dialog';
import { Field } from '@/components/ui/field';
import { Input } from '@/components/ui/input';
import { Notice } from '@/components/ui/notice';
import { Heading } from '@/components/ui/typography';
import { AnnotatedImage } from './annotated-image';
import { useDraft, useProblem } from './draft-context';
import { SaveState } from './form-bar';
import type { Box } from './image-geometry.logic';
import { RedactionEditor } from './redaction-editor';

function AssetTextField({
  asset,
  name,
  label,
  hint,
}: {
  asset: MediaAsset;
  name: 'alt_text' | 'caption';
  label: string;
  hint: string;
}) {
  const { draft, state } = useDraft();
  const path = `asset.${asset.id}.${name}`;
  const typed = state.inputs[path];
  const { error, ...focus } = useProblem(path, state.errors[path]);
  return (
    <Field label={label} hint={hint} error={error} optional>
      <Input
        value={typeof typed === 'string' ? typed : (asset[name] ?? '')}
        maxLength={300}
        onChange={(event) =>
          draft.describe(
            asset.id,
            { [name]: event.target.value.trim() || null },
            { [name]: event.target.value },
          )
        }
        {...focus}
      />
    </Field>
  );
}

/** The regions marked on a photograph, also while they are on their way to the server. */
export function useRegions(asset: MediaAsset): Box[] {
  const { state } = useDraft();
  const typed = state.inputs[`asset.${asset.id}.redaction_boxes`];
  return (typed as Box[] | undefined) ?? asset.redaction_boxes;
}

/** Description, caption and hidden regions of one photograph, saved as they are changed. */
export function PhotoDetails({ asset, title }: { asset: MediaAsset; title: string }) {
  const { draft, state } = useDraft();
  const [open, setOpen] = useState(false);
  const boxes = useRegions(asset);
  const reviewed = asset.redaction_status === 'redacted' || asset.status === 'published';
  const regionError = state.errors[`asset.${asset.id}.redaction_boxes`];
  return (
    <Dialog open={open} onOpenChange={setOpen}>
      <DialogTrigger asChild>
        <Button variant="secondary" size="sm">
          Describe and hide<span className="sr-only">: {title}</span>
        </Button>
      </DialogTrigger>
      <DialogContent
        size="lg"
        title={title}
        description="Buyers read the description when they cannot see the picture, and the caption beneath it."
      >
        <DialogBody className="flex flex-col gap-6">
          <section>
            <Heading level={3} size="heading">
              Hide number plates and personal details
            </Heading>
            <p className="mt-1 mb-3 text-small text-graphite">
              {reviewed
                ? 'Staff have reviewed this photograph. Replace it to change what is hidden.'
                : 'Staff check every photograph and hide what you mark here before it is published.'}
            </p>
            {regionError && (
              <Notice tone="error" className="mb-3">
                {regionError}
              </Notice>
            )}
            {reviewed ? (
              <AnnotatedImage asset={asset} sizes="(min-width: 768px) 44rem, 90vw" />
            ) : (
              <RedactionEditor
                asset={asset}
                boxes={boxes}
                onChange={(next) =>
                  draft.describe(asset.id, { redaction_boxes: next }, { redaction_boxes: next })
                }
              />
            )}
          </section>
          <AssetTextField
            asset={asset}
            name="alt_text"
            label="Description"
            hint="What the picture shows, in one sentence: “Left side of the car, full length”."
          />
          <AssetTextField
            asset={asset}
            name="caption"
            label="Caption"
            hint="Anything a buyer should know about this picture. No contact details."
          />
        </DialogBody>
        <DialogFooter className="sm:items-center sm:justify-between">
          <SaveState />
          <DialogClose asChild>
            <Button variant="secondary">Done</Button>
          </DialogClose>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}

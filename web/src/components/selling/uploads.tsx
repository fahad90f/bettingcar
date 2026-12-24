'use client';

import { Upload, X } from 'lucide-react';
import { useRef } from 'react';
import type { MediaAsset, UploadTarget } from '@/components/uploads/upload';
import { announce } from '@/components/ui/announcer';
import { Button, type ButtonProps } from '@/components/ui/button';
import { FieldError } from '@/components/ui/field';
import { Icon } from '@/components/ui/icon';
import { IconButton } from '@/components/ui/icon-button';
import { Spinner } from '@/components/ui/spinner';
import { useDraft } from './draft-context';

export const IMAGE_TYPES = 'image/jpeg,image/png,image/webp';
export const DOCUMENT_TYPES = `${IMAGE_TYPES},application/pdf`;

const stageWords = { sending: 'Sending', checking: 'Checking' } as const;

export interface UploadButtonProps extends Pick<ButtonProps, 'variant' | 'size'> {
  /** Where on the page the file belongs. Its progress and problems are shown there. */
  place: string;
  target: UploadTarget;
  /** The words on the button. */
  children: string;
  /** What the file is, for a screen reader: "Odometer". */
  subject: string;
  accept?: string;
  multiple?: boolean;
  /** An upload to withdraw once the new one has been accepted. */
  replaces?: string;
  onUploaded?: (asset: MediaAsset) => void;
}

/** Chooses files and hands them to the draft, which sends them while work goes on. */
export function UploadButton({
  place,
  target,
  children,
  subject,
  accept = IMAGE_TYPES,
  multiple = false,
  replaces,
  onUploaded,
  variant = 'secondary',
  size,
}: UploadButtonProps) {
  const { draft, state } = useDraft();
  const input = useRef<HTMLInputElement>(null);
  const waiting =
    !multiple && state.uploads.some((upload) => upload.place === place && upload.error === null);

  async function send(file: File) {
    const asset = await draft.upload(file, target, place, { replaces });
    announce(asset ? `${subject}: ${file.name} accepted` : `${subject}: ${file.name} not accepted`);
    if (asset) onUploaded?.(asset);
  }

  return (
    <>
      <input
        ref={input}
        type="file"
        accept={accept}
        multiple={multiple}
        data-upload={place}
        className="sr-only"
        tabIndex={-1}
        aria-hidden="true"
        onChange={(event) => {
          const files = [...(event.target.files ?? [])];
          event.target.value = '';
          for (const file of files) void send(file);
        }}
      />
      <Button
        variant={variant}
        size={size}
        iconStart={<Icon icon={Upload} size="sm" />}
        // Not `disabled`: while the file is sent the button keeps the keyboard focus.
        aria-disabled={waiting || undefined}
        className={waiting ? 'cursor-progress opacity-50' : undefined}
        onClick={() => !waiting && input.current?.click()}
      >
        {children}
        <span className="sr-only">: {subject}</span>
      </Button>
    </>
  );
}

/** Each file on its way to `place`, and each that was not accepted, with the reason. */
export function UploadProgress({ place, className }: { place: string; className?: string }) {
  const { draft, state } = useDraft();
  const uploads = state.uploads.filter((upload) => upload.place === place);
  if (uploads.length === 0) return null;
  return (
    <ul className={className}>
      {uploads.map((upload) => (
        <li key={upload.id} className="flex items-start gap-2 py-1 text-small">
          {upload.error === null ? (
            <>
              <Spinner className="mt-0.5 shrink-0" />
              <span className="min-w-0 break-words text-graphite">
                {stageWords[upload.stage]} {upload.name}
              </span>
            </>
          ) : (
            <>
              <div className="min-w-0 flex-1 break-words">
                <FieldError>
                  {upload.name}: {upload.error}
                </FieldError>
              </div>
              <IconButton
                label={`Dismiss the message about ${upload.name}`}
                size="sm"
                onClick={() => draft.dismissUpload(upload.id)}
              >
                <Icon icon={X} size="sm" />
              </IconButton>
            </>
          )}
        </li>
      ))}
    </ul>
  );
}

'use client';

import { FileCheck2, Upload } from 'lucide-react';
import { useEffect, useId, useRef, useState } from 'react';
import { announce } from '@/components/ui/announcer';
import { Button } from '@/components/ui/button';
import { FieldError } from '@/components/ui/field';
import { Icon } from '@/components/ui/icon';
import { Text } from '@/components/ui/typography';
import { isApiError } from '@/lib/api/client';
import { uploadFile, type MediaAsset, type UploadStage, type UploadTarget } from './upload';

export interface FileUploadProps {
  /** What the file is: "Identity document". */
  label: string;
  hint?: string;
  target: UploadTarget;
  /** MIME types offered by the file chooser. Default: images and PDF. */
  accept?: string;
  /** The file already stored, if any. */
  current?: { name: string | null } | null;
  disabled?: boolean;
  error?: string | null;
  onUploaded: (asset: MediaAsset) => void;
}

const stageWords: Record<UploadStage, string> = {
  sending: 'Sending the file',
  checking: 'Checking the file',
};

/**
 * Chooses one file, sends it and waits until it has been checked. Private by nature:
 * it shows the file's name, never a link to it.
 */
export function FileUpload({
  label,
  hint,
  target,
  accept = 'image/jpeg,image/png,image/webp,application/pdf',
  current = null,
  disabled = false,
  error = null,
  onUploaded,
}: FileUploadProps) {
  const id = useId();
  const input = useRef<HTMLInputElement>(null);
  const abort = useRef<AbortController | null>(null);
  const [stage, setStage] = useState<UploadStage | null>(null);
  const [failure, setFailure] = useState<string | null>(null);
  const [uploaded, setUploaded] = useState<string | null>(null);

  useEffect(() => () => abort.current?.abort(), []);

  async function send(file: File) {
    const controller = new AbortController();
    abort.current = controller;
    setFailure(null);
    try {
      const asset = await uploadFile(file, target, {
        signal: controller.signal,
        onStage: setStage,
      });
      setUploaded(asset.original_filename ?? file.name);
      announce(`${label}: file accepted`);
      onUploaded(asset);
    } catch (reason) {
      if (controller.signal.aborted) return;
      setFailure(
        (isApiError(reason) && reason.detail) || 'The file was not sent. Check your connection.',
      );
    } finally {
      if (!controller.signal.aborted) setStage(null);
      if (input.current) input.current.value = '';
    }
  }

  const name = uploaded ?? current?.name ?? null;
  const stored = uploaded !== null || current !== null;
  const problem = failure ?? error;
  return (
    <div>
      <p id={`${id}-label`} className="text-small font-semibold text-ink">
        {label}
      </p>
      {hint && (
        <Text size="small" tone="muted" id={`${id}-hint`} className="mt-1">
          {hint}
        </Text>
      )}
      <div className="mt-3 flex flex-wrap items-center gap-3">
        <input
          ref={input}
          id={id}
          type="file"
          accept={accept}
          className="sr-only"
          tabIndex={-1}
          aria-hidden="true"
          disabled={disabled || stage !== null}
          onChange={(event) => {
            const file = event.target.files?.[0];
            if (file) void send(file);
          }}
        />
        <Button
          variant="secondary"
          iconStart={<Icon icon={Upload} />}
          disabled={disabled}
          loading={stage !== null}
          loadingLabel={stage ? stageWords[stage] : undefined}
          aria-labelledby={`${id}-button ${id}-label`}
          aria-describedby={problem ? `${id}-error` : hint ? `${id}-hint` : undefined}
          onClick={() => input.current?.click()}
        >
          <span id={`${id}-button`}>{stored ? 'Replace file' : 'Choose file'}</span>
        </Button>
        <span aria-live="polite" className="text-small text-graphite">
          {stage ? (
            `${stageWords[stage]}…`
          ) : stored ? (
            <span className="inline-flex items-center gap-1.5 break-all">
              <Icon icon={FileCheck2} size="sm" />
              {name ?? 'File received'}
            </span>
          ) : null}
        </span>
      </div>
      {problem && <FieldError id={`${id}-error`}>{problem}</FieldError>}
    </div>
  );
}

'use client';

import { CircleAlert } from 'lucide-react';
import { createContext, use, useId, type ReactNode } from 'react';
import { cn } from '@/lib/cn';
import { Icon } from './icon';

interface FieldContextValue {
  controlId: string;
  hintId: string | undefined;
  errorId: string | undefined;
  invalid: boolean;
  required: boolean;
  disabled: boolean;
}

const FieldContext = createContext<FieldContextValue | null>(null);

interface ControlProps {
  id?: string | undefined;
  disabled?: boolean | undefined;
  'aria-describedby'?: string | undefined;
  'aria-invalid'?: boolean | 'true' | 'false' | 'grammar' | 'spelling' | undefined;
  'aria-required'?: boolean | 'true' | 'false' | undefined;
}

/**
 * Connects a form control to the `<Field>` around it: the label's `htmlFor`, the
 * hint and error through `aria-describedby`, and the invalid and required states.
 * Props passed to the control itself win. Outside a Field it returns them unchanged.
 */
export function useFieldControl<P extends ControlProps>(props: P): P & ControlProps {
  const field = use(FieldContext);
  if (!field) return props;
  const describedBy = [props['aria-describedby'], field.errorId, field.hintId]
    .filter(Boolean)
    .join(' ');
  return {
    ...props,
    id: props.id ?? field.controlId,
    disabled: props.disabled ?? (field.disabled || undefined),
    'aria-describedby': describedBy || undefined,
    'aria-invalid': props['aria-invalid'] ?? (field.invalid || undefined),
    'aria-required': props['aria-required'] ?? (field.required || undefined),
  };
}

export function FieldHint({ id, children }: { id?: string; children: ReactNode }) {
  return (
    <p id={id} className="text-small text-graphite">
      {children}
    </p>
  );
}

export function FieldError({ id, children }: { id?: string; children: ReactNode }) {
  return (
    <p id={id} className="flex items-start gap-1.5 text-small font-medium text-red">
      <Icon icon={CircleAlert} size="sm" className="mt-0.5" />
      <span>
        <span className="sr-only">Error:</span> {children}
      </span>
    </p>
  );
}

export interface FieldProps {
  label: ReactNode;
  /** Help that is always visible, shown between the label and the control. */
  hint?: ReactNode;
  /** A validation message. Its presence marks the control invalid. */
  error?: ReactNode;
  /** Marks the control as required for assistive technology. */
  required?: boolean;
  /** Adds "(optional)" to the label. Prefer this to marking every required field. */
  optional?: boolean;
  disabled?: boolean;
  /** Overrides the generated id of the control. */
  id?: string;
  className?: string;
  /** One form control: Input, Textarea, Select, MoneyInput. */
  children: ReactNode;
}

/**
 * Label, hint, control and error for one form control, wired together for
 * assistive technology. For a group of radios or checkboxes use `<Fieldset>`.
 */
export function Field({
  label,
  hint,
  error,
  required = false,
  optional = false,
  disabled = false,
  id,
  className,
  children,
}: FieldProps) {
  const generatedId = useId();
  const controlId = id ?? `${generatedId}-control`;
  const hintId = hint ? `${controlId}-hint` : undefined;
  const errorId = error ? `${controlId}-error` : undefined;

  return (
    <FieldContext
      value={{ controlId, hintId, errorId, invalid: Boolean(error), required, disabled }}
    >
      <div className={cn('flex flex-col gap-1.5', className)}>
        <label htmlFor={controlId} className="text-small font-medium text-ink">
          {label}
          {optional && <span className="font-normal text-graphite"> (optional)</span>}
        </label>
        {hint && <FieldHint id={hintId}>{hint}</FieldHint>}
        {children}
        {error && <FieldError id={errorId}>{error}</FieldError>}
      </div>
    </FieldContext>
  );
}

export interface FieldsetProps {
  legend: ReactNode;
  hint?: ReactNode;
  error?: ReactNode;
  optional?: boolean;
  className?: string;
  /** A RadioGroup, or several Checkbox or Switch controls. */
  children: ReactNode;
}

/** Groups related controls under one legend, with a shared hint and error. */
export function Fieldset({
  legend,
  hint,
  error,
  optional = false,
  className,
  children,
}: FieldsetProps) {
  const id = useId();
  const hintId = hint ? `${id}-hint` : undefined;
  const errorId = error ? `${id}-error` : undefined;
  return (
    <fieldset
      aria-describedby={[errorId, hintId].filter(Boolean).join(' ') || undefined}
      aria-invalid={error ? true : undefined}
      className={cn('flex min-w-0 flex-col gap-2', className)}
    >
      <legend className="mb-2 text-small font-medium text-ink">
        {legend}
        {optional && <span className="font-normal text-graphite"> (optional)</span>}
      </legend>
      {hint && <FieldHint id={hintId}>{hint}</FieldHint>}
      {children}
      {error && <FieldError id={errorId}>{error}</FieldError>}
    </fieldset>
  );
}

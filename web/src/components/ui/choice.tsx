'use client';

import { Check } from 'lucide-react';
import {
  Checkbox as CheckboxPrimitive,
  RadioGroup as RadioGroupPrimitive,
  Switch as SwitchPrimitive,
} from 'radix-ui';
import { useId, type ComponentPropsWithoutRef, type ReactNode } from 'react';
import { cn } from '@/lib/cn';
import { Icon } from './icon';

/*
 * Checkbox, radio and switch share one layout: the control, then its label and an
 * optional description. The whole row is the click target.
 */

interface ChoiceTextProps {
  /** The label. */
  children: ReactNode;
  /** A second line of supporting text, announced as the control's description. */
  description?: ReactNode;
}

function ChoiceRow({
  control,
  controlId,
  descriptionId,
  description,
  disabled,
  className,
  children,
}: ChoiceTextProps & {
  control: ReactNode;
  controlId: string;
  descriptionId: string;
  disabled?: boolean | undefined;
  className?: string | undefined;
}) {
  return (
    <div className={cn('flex items-start gap-3', className)}>
      {/* Centres the control on the first line of the label, whatever its height. */}
      <span className="flex h-6 shrink-0 items-center">{control}</span>
      <span className="flex min-w-0 flex-col">
        <label
          htmlFor={controlId}
          className={cn(
            'cursor-pointer text-body text-ink',
            disabled && 'cursor-not-allowed text-disabled',
          )}
        >
          {children}
        </label>
        {description && (
          <span id={descriptionId} className="text-small text-graphite">
            {description}
          </span>
        )}
      </span>
    </div>
  );
}

// The 20px control gets a 28px hit area; a larger one would overlap the row below.
const hitArea = "relative after:absolute after:-inset-1 after:content-['']";

const boxClasses = cn(
  hitArea,
  'grid size-5 place-items-center border border-control bg-surface text-on-inverse',
  'transition-colors duration-fast hover:border-ink',
  'aria-invalid:border-red-border',
  'disabled:cursor-not-allowed disabled:border-mineral disabled:bg-sunken',
);

export interface CheckboxProps
  extends
    Omit<ComponentPropsWithoutRef<typeof CheckboxPrimitive.Root>, 'children'>,
    ChoiceTextProps {}

export function Checkbox({ children, description, id, className, ...props }: CheckboxProps) {
  const generatedId = useId();
  const controlId = id ?? generatedId;
  const descriptionId = `${controlId}-description`;
  return (
    <ChoiceRow
      controlId={controlId}
      descriptionId={descriptionId}
      description={description}
      disabled={props.disabled}
      className={className}
      control={
        <CheckboxPrimitive.Root
          id={controlId}
          aria-describedby={description ? descriptionId : undefined}
          className={cn(
            boxClasses,
            'rounded-sm data-[state=checked]:border-green data-[state=checked]:bg-green',
            'data-[state=indeterminate]:border-green data-[state=indeterminate]:bg-green',
          )}
          {...props}
        >
          <CheckboxPrimitive.Indicator className="grid place-items-center">
            {props.checked === 'indeterminate' ? (
              <span className="h-0.5 w-2.5 rounded-full bg-current" />
            ) : (
              <Icon icon={Check} size="sm" />
            )}
          </CheckboxPrimitive.Indicator>
        </CheckboxPrimitive.Root>
      }
    >
      {children}
    </ChoiceRow>
  );
}

export interface RadioGroupProps extends ComponentPropsWithoutRef<typeof RadioGroupPrimitive.Root> {
  /** `<Radio>`s. Label the group with a `<Fieldset>` around it, or with `aria-label`. */
  children: ReactNode;
}

export function RadioGroup({ className, ...props }: RadioGroupProps) {
  return <RadioGroupPrimitive.Root className={cn('flex flex-col gap-3', className)} {...props} />;
}

export interface RadioProps
  extends
    Omit<ComponentPropsWithoutRef<typeof RadioGroupPrimitive.Item>, 'children'>,
    ChoiceTextProps {}

export function Radio({ children, description, id, className, ...props }: RadioProps) {
  const generatedId = useId();
  const controlId = id ?? generatedId;
  const descriptionId = `${controlId}-description`;
  return (
    <ChoiceRow
      controlId={controlId}
      descriptionId={descriptionId}
      description={description}
      disabled={props.disabled}
      className={className}
      control={
        <RadioGroupPrimitive.Item
          id={controlId}
          aria-describedby={description ? descriptionId : undefined}
          className={cn(boxClasses, 'rounded-full data-[state=checked]:border-green')}
          {...props}
        >
          <RadioGroupPrimitive.Indicator className="size-2.5 rounded-full bg-green" />
        </RadioGroupPrimitive.Item>
      }
    >
      {children}
    </ChoiceRow>
  );
}

export interface SwitchProps
  extends
    Omit<ComponentPropsWithoutRef<typeof SwitchPrimitive.Root>, 'children'>,
    ChoiceTextProps {}

/** An on/off setting that takes effect immediately. For a choice submitted with a form, use Checkbox. */
export function Switch({ children, description, id, className, ...props }: SwitchProps) {
  const generatedId = useId();
  const controlId = id ?? generatedId;
  const descriptionId = `${controlId}-description`;
  return (
    <ChoiceRow
      controlId={controlId}
      descriptionId={descriptionId}
      description={description}
      disabled={props.disabled}
      className={className}
      control={
        <SwitchPrimitive.Root
          id={controlId}
          aria-describedby={description ? descriptionId : undefined}
          className={cn(
            hitArea,
            'inline-flex h-6 w-10 shrink-0 items-center rounded-full bg-control p-0.5',
            'transition-colors duration-base hover:bg-graphite',
            'data-[state=checked]:bg-green data-[state=checked]:hover:bg-green-hover',
            'disabled:cursor-not-allowed disabled:bg-mineral',
          )}
          {...props}
        >
          <SwitchPrimitive.Thumb className="block size-5 rounded-full bg-surface transition-transform duration-base data-[state=checked]:translate-x-4" />
        </SwitchPrimitive.Root>
      }
    >
      {children}
    </ChoiceRow>
  );
}

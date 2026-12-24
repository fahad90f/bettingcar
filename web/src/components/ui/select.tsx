'use client';

import { Check, ChevronDown } from 'lucide-react';
import { Select as SelectPrimitive } from 'radix-ui';
import type { ComponentPropsWithoutRef, ReactNode, Ref } from 'react';
import { cn } from '@/lib/cn';
import { documentNonce } from '@/lib/nonce';
import { useFieldControl } from './field';
import { Icon } from './icon';
import { controlClasses } from './input';

export interface SelectProps extends ComponentPropsWithoutRef<typeof SelectPrimitive.Root> {
  /** Shown while nothing is selected. */
  placeholder?: string;
  /**
   * The label of the selected item. The list only exists in the browser, so without
   * this a select with a value is blank until the page has become interactive.
   */
  valueLabel?: string;
  /** `<SelectItem>`s, optionally inside `<SelectGroup>`s. */
  children: ReactNode;
  id?: string;
  className?: string;
  'aria-label'?: string;
  'aria-describedby'?: string;
  'aria-invalid'?: boolean;
  ref?: Ref<HTMLButtonElement>;
}

/**
 * A single-choice menu. Inside a `<Field>` the trigger picks up the label, hint and
 * error. Give it a `name` to take part in a form. Item values cannot be empty
 * strings; use the placeholder for "nothing selected".
 */
export function Select({
  placeholder,
  valueLabel,
  children,
  id,
  className,
  ref,
  'aria-label': ariaLabel,
  'aria-describedby': describedBy,
  'aria-invalid': invalid,
  disabled,
  ...rootProps
}: SelectProps) {
  const control = useFieldControl({
    id,
    disabled,
    'aria-describedby': describedBy,
    'aria-invalid': invalid,
  });
  const { 'aria-required': required, disabled: controlDisabled, ...triggerProps } = control;

  return (
    <SelectPrimitive.Root
      disabled={controlDisabled}
      required={required === true || required === 'true'}
      {...rootProps}
    >
      <SelectPrimitive.Trigger
        ref={ref}
        aria-label={ariaLabel}
        className={cn(
          controlClasses,
          'flex h-10 items-center justify-between gap-2 px-3 text-left pointer-coarse:h-11',
          'data-placeholder:text-subtle',
          className,
        )}
        {...triggerProps}
      >
        <span className="min-w-0 truncate">
          <SelectPrimitive.Value placeholder={placeholder}>{valueLabel}</SelectPrimitive.Value>
        </span>
        <SelectPrimitive.Icon className="text-graphite">
          <Icon icon={ChevronDown} size="sm" />
        </SelectPrimitive.Icon>
      </SelectPrimitive.Trigger>
      <SelectPrimitive.Portal>
        <SelectPrimitive.Content
          position="popper"
          sideOffset={4}
          className={cn(
            'z-popover max-h-(--radix-select-content-available-height) min-w-(--radix-select-trigger-width)',
            'overflow-hidden rounded-md border border-mineral bg-surface shadow-overlay',
            'data-[state=open]:animate-pop-in',
          )}
        >
          <SelectPrimitive.Viewport nonce={documentNonce()} className="p-1">
            {children}
          </SelectPrimitive.Viewport>
        </SelectPrimitive.Content>
      </SelectPrimitive.Portal>
    </SelectPrimitive.Root>
  );
}

export function SelectItem({
  className,
  children,
  ...props
}: ComponentPropsWithoutRef<typeof SelectPrimitive.Item>) {
  return (
    <SelectPrimitive.Item
      className={cn(
        'relative flex min-h-9 cursor-pointer items-center rounded-sm py-1.5 pr-9 pl-3 text-small text-ink select-none',
        'pointer-coarse:min-h-11',
        // Keyboard focus keeps the global ring, drawn inside so the list edge does not clip it.
        'focus-visible:-outline-offset-2 data-highlighted:bg-sunken data-[state=checked]:font-medium',
        'data-disabled:cursor-not-allowed data-disabled:text-disabled',
        className,
      )}
      {...props}
    >
      <SelectPrimitive.ItemText>{children}</SelectPrimitive.ItemText>
      <SelectPrimitive.ItemIndicator className="absolute right-3 text-green">
        <Icon icon={Check} size="sm" />
      </SelectPrimitive.ItemIndicator>
    </SelectPrimitive.Item>
  );
}

export function SelectGroup({
  label,
  children,
  ...props
}: ComponentPropsWithoutRef<typeof SelectPrimitive.Group> & { label: string }) {
  return (
    <SelectPrimitive.Group {...props}>
      <SelectPrimitive.Label className="px-3 pt-3 pb-1 eyebrow text-graphite">
        {label}
      </SelectPrimitive.Label>
      {children}
    </SelectPrimitive.Group>
  );
}

import type { ComponentPropsWithoutRef } from 'react';
import { cn } from '@/lib/cn';

interface RuleProps extends ComponentPropsWithoutRef<'hr'> {
  /** `strong` uses the control tone, for separating a total from its line items. */
  tone?: 'default' | 'strong' | 'inverse';
  orientation?: 'horizontal' | 'vertical';
}

const tones = {
  default: 'border-mineral',
  strong: 'border-control',
  inverse: 'border-inverse-rule',
} as const;

/** A fine 1px divider. Decorative by default; pass `role="separator"` when it has meaning. */
export function Rule({
  tone = 'default',
  orientation = 'horizontal',
  className,
  ...props
}: RuleProps) {
  if (orientation === 'vertical') {
    return (
      <span
        aria-hidden="true"
        className={cn('inline-block w-0 self-stretch border-l', tones[tone], className)}
      />
    );
  }
  return (
    <hr
      aria-hidden={props.role ? undefined : true}
      className={cn('w-full border-t', tones[tone], className)}
      {...props}
    />
  );
}

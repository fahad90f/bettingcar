import type { ReactNode } from 'react';
import { cn } from '@/lib/cn';
import { UNKNOWN, formatMoney, type Money as MoneyValue } from '@/lib/format';

export interface MoneyProps {
  /** The API's Money shape. */
  value: MoneyValue | null | undefined;
  /** Shown when there is no value. Default "Unknown". */
  fallback?: ReactNode;
  className?: string;
}

/**
 * An amount of money, formatted for the market ("PKR 8,475,000"), in tabular digits
 * and never broken across lines. Size and weight come from `className`.
 */
export function Money({ value, fallback = UNKNOWN, className }: MoneyProps) {
  if (!value) return <span className={className}>{fallback}</span>;
  return <span className={cn('whitespace-nowrap tabular', className)}>{formatMoney(value)}</span>;
}

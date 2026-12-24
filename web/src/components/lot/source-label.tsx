import {
  BadgeCheck,
  ClipboardCheck,
  FileCheck,
  FileText,
  MessageSquareQuote,
  type LucideIcon,
} from 'lucide-react';
import { Icon } from '@/components/ui/icon';
import type { Schema } from '@/lib/api/types';
import { cn } from '@/lib/cn';

/**
 * Who stands behind a fact on the vehicle page.
 *
 * - `seller_statement`: the seller said so, and nobody checked.
 * - `independent_inspection`: a third-party inspector observed it.
 * - `document_seen`: staff viewed an invoice or other document for it.
 * - `seller_report`: an inspection report the seller supplied.
 * - `staff`: a member of staff checked or wrote it.
 */
export type SourceKind =
  'seller_statement' | 'independent_inspection' | 'document_seen' | 'seller_report' | 'staff';

interface SourceStyle {
  label: string;
  icon: LucideIcon;
  className: string;
}

/*
 * Unchecked statements are outlined and hollow; anything a third party or staff
 * looked at is filled. The word and the icon say the same thing as the fill, so the
 * difference never depends on colour.
 */
const sources: Record<SourceKind, SourceStyle> = {
  seller_statement: {
    label: 'Seller statement',
    icon: MessageSquareQuote,
    className: 'border border-control text-ink',
  },
  independent_inspection: {
    label: 'Independent inspection',
    icon: ClipboardCheck,
    className: 'bg-green-tint text-green',
  },
  document_seen: {
    label: 'Document seen',
    icon: FileCheck,
    className: 'bg-sunken text-ink',
  },
  seller_report: {
    label: 'Seller-provided report',
    icon: FileText,
    className: 'border border-control text-ink',
  },
  staff: {
    label: 'Staff check',
    icon: BadgeCheck,
    className: 'bg-sunken text-ink',
  },
};

/** The words printed for a source, for sentences and accessible names. */
export function sourceName(kind: SourceKind): string {
  return sources[kind].label;
}

/** The source of an inspection report, as a source kind. */
export function inspectionSourceKind(source: Schema<'InspectionSource'>): SourceKind {
  return source === 'independent' ? 'independent_inspection' : 'seller_report';
}

/** Who wrote a published answer, as a source kind. */
export function answerSourceKind(role: Schema<'QuestionAnswerRole'>): SourceKind {
  return role === 'seller' ? 'seller_statement' : 'staff';
}

export interface SourceLabelProps {
  kind: SourceKind;
  /** Replaces the default wording where the context needs other words: "Staff answer". */
  children?: string;
  className?: string;
}

/**
 * The small label that says where a fact comes from. It is the same everywhere on
 * the vehicle page, so that "the seller says" and "independently inspected" can be
 * told apart at a glance.
 */
export function SourceLabel({ kind, children, className }: SourceLabelProps) {
  const source = sources[kind];
  return (
    <span
      data-source={kind}
      className={cn(
        'inline-flex min-h-6 max-w-full items-center gap-1.5 rounded-sm px-2 py-0.5 text-micro font-semibold',
        source.className,
        className,
      )}
    >
      <Icon icon={source.icon} size="sm" />
      {children ?? source.label}
    </span>
  );
}

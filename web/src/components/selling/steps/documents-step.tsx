'use client';

import type { ReactNode } from 'react';
import { Heading, Text } from '@/components/ui/typography';
import { DocumentFiles } from '../documents';
import { useDraft, useField } from '../draft-context';

function DocumentSection({
  purpose,
  title,
  need,
  children,
}: {
  purpose: 'ownership_document' | 'authority_document' | 'inspection_report';
  title: string;
  /** "Required", or when it is. */
  need: string;
  children: ReactNode;
}) {
  const { state } = useDraft();
  const assets = state.media.documents.filter((asset) => asset.purpose === purpose);
  return (
    <section aria-labelledby={`authority-${purpose}`} className="border-t border-mineral pt-5 pb-8">
      <div className="flex flex-wrap items-baseline justify-between gap-x-4">
        <Heading level={2} size="heading" id={`authority-${purpose}`} tabIndex={-1}>
          {title}
        </Heading>
        <span className="text-small text-graphite">{need}</span>
      </div>
      <Text tone="muted" className="mt-1">
        {children}
      </Text>
      <DocumentFiles
        assets={assets}
        place={purpose}
        subject={title}
        target={{ purpose, listing_id: state.listing.id }}
      />
    </section>
  );
}

export function DocumentsStep() {
  const { state } = useDraft();
  const authority = useField('authority', 'authority_to_sell').text;
  const agent = authority === 'authorised_agent';
  const hasAuthority = state.media.documents.some(
    (asset) => asset.purpose === 'authority_document',
  );
  return (
    <div>
      <DocumentSection purpose="ownership_document" title="Ownership document" need="Required">
        The registration book, smart card or transfer letter. A clear photograph or a PDF, every
        page that names the owner or the car.
      </DocumentSection>
      {(agent || hasAuthority) && (
        <DocumentSection
          purpose="authority_document"
          title="The owner’s written authority"
          need={agent ? 'Required' : 'Not needed for your answer about who sells'}
        >
          Signed by the registered owner, naming you and this car.
        </DocumentSection>
      )}
      <DocumentSection purpose="inspection_report" title="Inspection report" need="Optional">
        A report you already have. Staff read it; it is shown to buyers only as a report supplied by
        the seller, never as an independent inspection.
      </DocumentSection>
    </div>
  );
}

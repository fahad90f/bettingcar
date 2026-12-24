import { DescriptionItem, DescriptionList } from '@/components/ui/description-list';
import { LinkButton } from '@/components/ui/link';
import { StatusLabel } from '@/components/ui/status-label';
import { Text } from '@/components/ui/typography';
import type { Schema } from '@/lib/api/types';
import { routes, signInPath } from '@/lib/routes';
import { LotSection } from './lot-section';
import type { LotViewer } from './lot-viewer';
import { SourceLabel } from './source-label';
import type { RequestViewing } from './submissions';
import { ViewingRequest } from './viewing-request';

export interface CollectionAndViewingProps {
  /** `VehicleSpecs.pickup_city`. Only the city is ever public. */
  pickupCity: string;
  viewing: Schema<'LotViewing'>;
  /** The vehicle's name, for the request dialog. */
  lotTitle: string;
  viewer: LotViewer;
  /** Whether the lot still takes viewing requests: it does while upcoming or live. */
  open: boolean;
  /** This page's path, to come back to after signing in. */
  returnTo: string;
  /** Sends a viewing request to the seller. Left out in a preview, where nothing can be sent. */
  onRequestViewing?: RequestViewing;
  id?: string;
  headingLevel?: 2 | 3;
  className?: string;
}

/**
 * Where the car is collected from and whether it can be seen before the auction
 * ends, with the way to ask for a viewing. No address appears here: the place is
 * agreed in the seller's reply to a request.
 */
export function CollectionAndViewing({
  pickupCity,
  viewing,
  lotTitle,
  viewer,
  open,
  returnTo,
  onRequestViewing,
  id = 'collection',
  headingLevel = 2,
  className,
}: CollectionAndViewingProps) {
  return (
    <LotSection id={id} title="Collection and viewing" level={headingLevel} className={className}>
      <DescriptionList>
        <DescriptionItem
          label="Collection city"
          note="The address is given to the buyer once the car has been paid for. It is never published."
        >
          {pickupCity}
        </DescriptionItem>
        <DescriptionItem label="Viewing before the auction ends">
          <StatusLabel tone={viewing.available ? 'positive' : 'inactive'}>
            {viewing.available ? 'Offered by the seller' : 'Not offered'}
          </StatusLabel>
        </DescriptionItem>
        {viewing.available && (
          <DescriptionItem
            label="When"
            note={
              <>
                {!viewing.notes && (
                  <span className="mb-1.5 block">
                    The seller did not say when. Suggest a time in your request.
                  </span>
                )}
                <SourceLabel kind="seller_statement" />
              </>
            }
          >
            {viewing.notes && <span className="whitespace-pre-line">{viewing.notes}</span>}
          </DescriptionItem>
        )}
      </DescriptionList>

      <div className="mt-6 flex flex-col items-start gap-3">
        {!viewing.available ? (
          <Text tone="muted" className="max-w-2xl">
            The seller does not offer viewings for this lot. What this page shows is what there is
            to go on; you can still ask the seller a question.
          </Text>
        ) : !onRequestViewing ? (
          <Text tone="muted">
            Bidders ask for a viewing here, from publication until the auction ends.
          </Text>
        ) : !open ? (
          <Text tone="muted">Viewings could be requested until the auction ended.</Text>
        ) : viewer === 'visitor' ? (
          <>
            <Text>
              Sign in to request a viewing. You need an account with a verified email address.
            </Text>
            <LinkButton href={signInPath(returnTo)} variant="secondary">
              Sign in to request a viewing
            </LinkButton>
          </>
        ) : viewer === 'unverified' ? (
          <>
            <Text>
              Verify your email address to request a viewing. We send a link to the address on your
              account.
            </Text>
            <LinkButton href={routes.verifyEmail} variant="secondary">
              Verify your email address
            </LinkButton>
          </>
        ) : (
          <>
            <ViewingRequest lotTitle={lotTitle} onRequest={onRequestViewing} />
            <Text size="small" tone="muted" className="max-w-2xl">
              The seller replies with a time and a place to meet. Neither is published.
            </Text>
          </>
        )}
      </div>
    </LotSection>
  );
}

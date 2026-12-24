'use client';

import { useEffect, useState } from 'react';
import { CostSummary } from '@/components/bidding/cost-summary';
import { useBuyerEstimate } from '@/components/bidding/use-buyer-estimate';
import { DescriptionItem, DescriptionList } from '@/components/ui/description-list';
import { Field } from '@/components/ui/field';
import { Money } from '@/components/ui/money';
import { MoneyInput } from '@/components/ui/money-input';
import { Notice } from '@/components/ui/notice';
import { SkeletonText } from '@/components/ui/skeleton';
import { Heading, Text } from '@/components/ui/typography';
import { type ApiError, api, isApiError, unwrap } from '@/lib/api/client';
import type { Schema } from '@/lib/api/types';

const DEBOUNCE_MS = 350;
const positive = (amount: string) => /[1-9]/.test(amount);

function problem(error: ApiError | null): string {
  if (error?.code === 'rate_limited') return 'Too many estimates in a short time. Wait a moment.';
  return 'The estimate could not be fetched. Check your connection and try another amount.';
}

/** What a winning bid costs the buyer, from POST /v1/fees/buyer-estimate. */
export function BuyerCostCalculator({ initialAmount }: { initialAmount: string }) {
  const [amount, setAmount] = useState(initialAmount);
  const estimate = useBuyerEstimate(null, positive(amount) ? amount : null, {
    debounceMs: DEBOUNCE_MS,
  });
  return (
    <section
      aria-labelledby="buyer-costs"
      className="min-w-0 rounded-lg border border-mineral bg-surface p-5 sm:p-6"
    >
      <Heading level={3} id="buyer-costs">
        If you win a bid
      </Heading>
      <Field label="Winning bid" className="mt-4 max-w-xs">
        <MoneyInput value={amount} onValueChange={setAmount} />
      </Field>
      <div className="mt-5" aria-live="polite">
        {!positive(amount) ? (
          <Text tone="muted">Enter an amount to see the total.</Text>
        ) : estimate.breakdown ? (
          <CostSummary
            costs={estimate.breakdown}
            bidLabel="Winning bid"
            density="comfortable"
            superseded={estimate.refreshing}
          />
        ) : estimate.failed ? (
          <Notice tone="attention">{problem(null)}</Notice>
        ) : (
          <SkeletonText lines={4} />
        )}
      </div>
    </section>
  );
}

type Proceeds = Schema<'SellerProceedsBreakdown'>;

/** What a sale leaves the seller, from POST /v1/fees/seller-estimate. */
export function SellerProceedsCalculator({ initialAmount }: { initialAmount: string }) {
  const [amount, setAmount] = useState(initialAmount);
  const [proceeds, setProceeds] = useState<Proceeds | null>(null);
  const [failure, setFailure] = useState<string | null>(null);

  useEffect(() => {
    if (!positive(amount)) return;
    const abort = new AbortController();
    const timer = setTimeout(async () => {
      try {
        const result = await unwrap(
          api.POST('/v1/fees/seller-estimate', {
            body: { sale_price: amount },
            signal: abort.signal,
          }),
        );
        setProceeds(result);
        setFailure(null);
      } catch (error) {
        if (!abort.signal.aborted) setFailure(problem(isApiError(error) ? error : null));
      }
    }, DEBOUNCE_MS);
    return () => {
      clearTimeout(timer);
      abort.abort();
    };
  }, [amount]);

  return (
    <section
      aria-labelledby="seller-proceeds"
      className="min-w-0 rounded-lg border border-mineral bg-surface p-5 sm:p-6"
    >
      <Heading level={3} id="seller-proceeds">
        If you sell a car
      </Heading>
      <Field label="Sale price" className="mt-4 max-w-xs">
        <MoneyInput value={amount} onValueChange={setAmount} />
      </Field>
      <div className="mt-5" aria-live="polite">
        {failure && <Notice tone="attention">{failure}</Notice>}
        {!positive(amount) ? (
          <Text tone="muted">Enter an amount to see what you would receive.</Text>
        ) : !proceeds ? (
          !failure && <SkeletonText lines={4} />
        ) : (
          <SellerProceeds proceeds={proceeds} />
        )}
      </div>
    </section>
  );
}

/** The itemised proceeds of a sale, as the seller statement will list them. */
export function SellerProceeds({
  proceeds,
  totalLabel = 'You receive',
}: {
  proceeds: Proceeds;
  /** How the last line reads when somebody other than the seller looks at it. */
  totalLabel?: string;
}) {
  return (
    <DescriptionList>
      {proceeds.lines.map((line) => (
        <DescriptionItem key={line.code} label={line.label} note={line.detail ?? undefined}>
          <span className="tabular">
            {line.direction === 'subtract' && '− '}
            <Money value={line.amount} />
          </span>
        </DescriptionItem>
      ))}
      <DescriptionItem label={totalLabel}>
        <Money value={proceeds.net_proceeds} className="font-semibold" />
      </DescriptionItem>
    </DescriptionList>
  );
}

'use client';

import { Radio, RadioGroup } from '@/components/ui/choice';
import { Field, Fieldset } from '@/components/ui/field';
import { Input } from '@/components/ui/input';
import { MoneyInput } from '@/components/ui/money-input';
import { bidding, market } from '@/config/market';
import { formatDuration, formatMoney, fromMarketInput } from '@/lib/format';
import { suggestedIncrement, type AuctionTermsValues } from './auction-terms.logic';

/** The fields of a draft's terms, for drafting one and for changing it. */
export function AuctionTermsFields({
  values,
  onChange,
  errors,
}: {
  values: AuctionTermsValues;
  onChange: (values: AuctionTermsValues) => void;
  errors: Readonly<Record<string, string>>;
}) {
  const set = (changes: Partial<AuctionTermsValues>) => onChange({ ...values, ...changes });
  const suggestion = suggestedIncrement(values.opening, bidding.default_increment_ladder);
  const starts = fromMarketInput(values.starts);
  const ends = fromMarketInput(values.ends);
  const length = starts && ends ? Date.parse(ends) - Date.parse(starts) : 0;

  return (
    <div className="flex flex-col gap-6">
      <div className="grid gap-6 sm:grid-cols-2">
        <Field label="Opening bid" hint="The lowest first bid." error={errors.opening}>
          <MoneyInput
            value={values.opening}
            onValueChange={(opening) =>
              // The step follows the opening bid until somebody has chosen another one.
              set({
                opening,
                ...(values.increment === '' || values.increment === suggestion
                  ? { increment: suggestedIncrement(opening, bidding.default_increment_ladder) }
                  : {}),
              })
            }
          />
        </Field>
        <Field
          label="Least step between bids"
          hint={
            suggestion
              ? `Usual for this opening bid: ${formatMoney({ amount: suggestion, currency: market.currency })}.`
              : 'Suggested once there is an opening bid.'
          }
          error={errors.increment}
        >
          <MoneyInput value={values.increment} onValueChange={(increment) => set({ increment })} />
        </Field>
      </div>

      <Fieldset
        legend="Reserve"
        hint="The seller’s decision. Repeat what is recorded on the listing: a different figure is refused. Buyers see whether it has been met, never the amount."
        error={errors.reserveChoice}
      >
        <RadioGroup
          value={values.reserveChoice}
          onValueChange={(choice) =>
            set({ reserveChoice: choice as AuctionTermsValues['reserveChoice'] })
          }
        >
          <Radio value="reserve">The seller has set a reserve</Radio>
          <Radio value="no_reserve">No reserve: the highest bid wins</Radio>
        </RadioGroup>
      </Fieldset>
      {values.reserveChoice === 'reserve' && (
        <Field label="Amount of the reserve" error={errors.reserve} className="sm:max-w-xs">
          <MoneyInput value={values.reserve} onValueChange={(reserve) => set({ reserve })} />
        </Field>
      )}

      <div className="grid gap-6 sm:grid-cols-2">
        <Field
          label="Bidding opens"
          hint={`${market.country} time (${market.time_zone_label}), wherever you are.`}
          error={errors.starts}
        >
          <Input
            type="datetime-local"
            value={values.starts}
            onChange={(event) => set({ starts: event.target.value })}
          />
        </Field>
        <Field
          label="Scheduled end"
          hint={length > 0 ? `Open for ${formatDuration(length)}.` : 'After the start.'}
          error={errors.ends}
        >
          <Input
            type="datetime-local"
            value={values.ends}
            onChange={(event) => set({ ends: event.target.value })}
          />
        </Field>
      </div>
    </div>
  );
}

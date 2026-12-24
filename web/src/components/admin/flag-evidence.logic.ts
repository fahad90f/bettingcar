/*
 * A suspicious-bidding flag in plain words. The checks are described at the rule codes of
 * internal/bidding/flags.go, which also fixes the shape of each one's evidence. A flag is
 * a prompt to look, so every rule says what it does not prove.
 */
import { formatCount, formatNumber } from '@/lib/format';
import { humanise } from './status';

export interface EvidenceFact {
  label: string;
  /** A value in words, or a moment to be shown in the market's time. */
  value: { text: string } | { at: string };
}

interface Rule {
  title: string;
  /** What the check found. */
  meaning: string;
  /** What it does not prove, so that nobody is judged on the flag alone. */
  caution: string;
}

const rules: Readonly<Record<string, Rule>> = {
  shared_address: {
    title: 'Two bidders, one network address',
    meaning: 'Two accounts placed bids on this lot from the same network address.',
    caution:
      'People in one household, office or showroom share an address, and mobile networks give one address to many customers.',
  },
  shared_device: {
    title: 'Two bidders, one kind of device',
    meaning:
      'Two accounts placed bids on this lot from a browser with the same description, and few other accounts use it.',
    caution: 'Two phones of the same model with the same software look alike to this check.',
  },
  seller_shared_address: {
    title: 'A bid from the seller’s network address',
    meaning:
      'A bid came from a network address from which the seller, or somebody on the seller’s team, has signed in.',
    caution:
      'A visitor to the seller’s showroom, or a neighbour on the same mobile network, can have the same address.',
  },
  seller_shared_device: {
    title: 'A bid from a device like the seller’s',
    meaning:
      'A bid came from a browser with the same description as one with which the seller, or somebody on the seller’s team, has signed in.',
    caution: 'Two phones of the same model with the same software look alike to this check.',
  },
  alternating_bidders: {
    title: 'Two accounts bidding in turn',
    meaning: 'Two accounts traded the lead bid for bid, with nobody else in between.',
    caution:
      'Two people who both want the car do the same. Look at whether the price would have moved without them.',
  },
  new_account_burst: {
    title: 'Many bids from new accounts',
    meaning:
      'Accounts opened within the last days placed several bids on this lot in a short time.',
    caution: 'A lot that is shared widely brings new people who bid at once.',
  },
  shared_identity: {
    title: 'The same identity number on two accounts',
    meaning: 'The bidder and another account on this lot gave the same national identity number.',
    caution:
      'One person may have opened a second account by mistake. The number itself is not shown here.',
  },
  shared_payout: {
    title: 'The same bank account on two accounts',
    meaning: 'The bidder and another account on this lot are paid into the same bank account.',
    caution: 'Families and business partners share accounts. The number itself is not shown here.',
  },
};

export const flagRules = Object.keys(rules);

/** What a check looks for, as the heading of its flag. */
export const flagRuleTitle = (code: string): string => rules[code]?.title ?? humanise(code);

export function describeRule(code: string): Rule {
  return (
    rules[code] ?? {
      title: humanise(code),
      meaning: 'A check raised this flag. What it recorded is listed below as it was stored.',
      caution: 'A flag is a prompt to look, not a finding.',
    }
  );
}

const text = (value: string) => ({ text: value });
const roles: Readonly<Record<string, string>> = {
  seller: 'The seller',
  seller_team: 'Somebody on the seller’s team',
  bidder: 'Another bidder',
};

/** How each piece of evidence reads. `null` leaves out one that says nothing by itself. */
const facts: Readonly<Record<string, (value: string | number | boolean) => EvidenceFact | null>> = {
  bids_from_same_address: (n) => count('Bids from that address', n, 'bid'),
  bids_from_same_device: (n) => count('Bids from such a device', n, 'bid'),
  first_seen_together_at: (at) => ({ label: 'First seen together', value: { at: String(at) } }),
  accounts_using_this_browser: (n) => count('Accounts using that browser', n, 'account'),
  triggering_bid_sequence: (n) => ({
    label: 'Noticed at',
    value: text(`Bid ${n} of the ledger`),
  }),
  bid_address_matches_sign_in_of: (who) => ({
    label: 'Who signed in from there',
    value: text(roles[String(who)] ?? humanise(String(who))),
  }),
  bid_device_matches_sign_in_of: (who) => ({
    label: 'Who signed in with it',
    value: text(roles[String(who)] ?? humanise(String(who))),
  }),
  same_device_description: (same) => ({
    label: 'Device',
    value: text(same === true ? 'The same description too' : 'A different description'),
  }),
  alternating_bids: (n) => count('Bids in turn', n, 'bid'),
  first_bid_at: (at) => ({ label: 'First of them', value: { at: String(at) } }),
  last_bid_at: (at) => ({ label: 'Last of them', value: { at: String(at) } }),
  bids_in_window: (n) => count('Bids', n, 'bid'),
  window_minutes: (n) => ({ label: 'Within', value: text(formatCount(Number(n), 'minute')) }),
  new_accounts: (n) => count('New accounts', n, 'account'),
  account_age_max_days: (n) => ({
    label: 'New means',
    value: text(`Opened less than ${formatCount(Number(n), 'day')} before`),
  }),
  shared: (what) => ({ label: 'What is the same', value: text(humanise(String(what))) }),
  other_account_role: (who) => ({
    label: 'The other account',
    value: text(roles[String(who)] ?? humanise(String(who))),
  }),
};

function count(label: string, value: string | number | boolean, noun: string): EvidenceFact {
  return { label, value: text(formatCount(Number(value), noun)) };
}

/**
 * The evidence as labelled facts, in the order in which it was recorded. Anything a newer
 * check records is shown too, under its own name, so that nothing is kept from the reviewer.
 */
export function describeEvidence(evidence: Readonly<Record<string, unknown>>): EvidenceFact[] {
  const known = Object.keys(facts).filter((key) => key in evidence);
  const unknown = Object.keys(evidence).filter((key) => !(key in facts));
  return [...known, ...unknown].flatMap((key) => {
    const value = evidence[key];
    if (value === null || value === undefined) return [];
    if (typeof value === 'string' || typeof value === 'number' || typeof value === 'boolean') {
      const fact = facts[key]?.(value);
      if (fact) return [fact];
      return [
        {
          label: humanise(key),
          value: text(typeof value === 'number' ? formatNumber(value) : String(value)),
        },
      ];
    }
    return [{ label: humanise(key), value: text(JSON.stringify(value)) }];
  });
}

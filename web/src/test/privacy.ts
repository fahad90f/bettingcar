/*
 * What must never reach a public vehicle page: a reserve amount, a full chassis or
 * registration number, and anybody's contact details. Used by the unit tests on the
 * lot fixtures and by the end-to-end test on the rendered preview. It imports
 * nothing, so both can load it.
 */

export interface PrivacyFinding {
  rule: string;
  /** The offending text with a little of what surrounds it. */
  excerpt: string;
}

interface Rule {
  name: string;
  pattern: RegExp;
}

const rules: readonly Rule[] = [
  // "Reserve: 8,400,000", "reserve of PKR 8400000": a reserve stated as an amount.
  // "Reserve met" and links to the page about reserves are fine.
  {
    name: 'reserve amount',
    pattern: /reserve[\w\s"':=_-]{0,24}?(?:[A-Z]{3}\s?)?\d{1,3}(?:[,\s]?\d{3}){1,}/gi,
  },
  // A 17-character vehicle identification number.
  { name: 'full chassis number', pattern: /\b(?=[A-HJ-NPR-Z0-9]*\d{4})[A-HJ-NPR-Z0-9]{17}\b/g },
  // A frame number in the form many imported cars carry: FC1-1204531.
  { name: 'full frame number', pattern: /\b[A-Z]{1,4}\d{0,3}[A-Z]?-\d{6,7}\b/g },
  // A registration plate: LEA-1234, ABC 123.
  { name: 'registration number', pattern: /\b[A-Z]{2,4}[- ]\d{3,4}\b(?![-\d])/g },
  { name: 'email address', pattern: /[\w.+-]+@[\w-]+(?:\.[\w-]+)*\.[a-z]{2,}\b/gi },
  // A mobile or landline number as written in the market, with or without the country code.
  { name: 'phone number', pattern: /(?:\+92|0092|\b0)[\s-]?3\d{2}[\s-]?\d{7}\b/g },
  { name: 'phone number', pattern: /\b0\d{2,3}[\s-]\d{7,8}\b/g },
  { name: 'contact link', pattern: /\b(?:tel|mailto|sms):|wa\.me\/|whatsapp/gi },
];

/** Everything in `text` that looks like one of the things above. Empty when it is clean. */
export function privacyFindings(text: string): PrivacyFinding[] {
  const findings: PrivacyFinding[] = [];
  for (const rule of rules) {
    for (const match of text.matchAll(rule.pattern)) {
      const start = Math.max(match.index - 24, 0);
      findings.push({
        rule: rule.name,
        excerpt: text.slice(start, match.index + match[0].length + 24),
      });
    }
  }
  return findings;
}

/**
 * True when every appearance of the chassis digits follows the fixed six-character
 * mask, which is the only form in which a chassis number may be published.
 */
export function chassisAlwaysMasked(text: string, lastCharacters: string): boolean {
  let from = 0;
  for (;;) {
    const at = text.indexOf(lastCharacters, from);
    if (at < 0) return true;
    if (text.slice(Math.max(at - 6, 0), at) !== '******') return false;
    from = at + lastCharacters.length;
  }
}

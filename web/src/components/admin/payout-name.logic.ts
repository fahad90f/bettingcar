/** Words that say what kind of business it is, not whose it is. */
const FORMS = new Set([
  'pvt',
  'private',
  'ltd',
  'limited',
  'llp',
  'co',
  'company',
  'demo',
  'm',
  's',
]);

function words(name: string): string[] {
  return name
    .normalize('NFKD')
    .toLowerCase()
    .replaceAll(/\p{M}/gu, '')
    .split(/[^\p{L}\p{N}]+/u)
    .filter((word) => word && !FORMS.has(word))
    .sort();
}

export type NameMatch = 'legal_name' | 'business_name' | 'different' | 'nothing_to_compare';

/**
 * Compares the name an account is held in with the names on the seller's profile. Order,
 * letter case, punctuation and the legal form are ignored. It helps a person compare: two
 * names that look alike here still have to be read.
 */
export function compareAccountTitle(
  title: string,
  profile: { legalName: string | null; businessName: string | null },
): NameMatch {
  const wanted = words(title).join(' ');
  if (!profile.legalName && !profile.businessName) return 'nothing_to_compare';
  if (profile.legalName && words(profile.legalName).join(' ') === wanted) return 'legal_name';
  if (profile.businessName && words(profile.businessName).join(' ') === wanted) {
    return 'business_name';
  }
  return 'different';
}

export const nameMatchWords: Readonly<Record<NameMatch, string>> = {
  legal_name: 'Same as the legal name on the profile',
  business_name: 'Same as the business name on the profile',
  different: 'Differs from the names on the profile',
  nothing_to_compare: 'The profile gives no name to compare it with',
};

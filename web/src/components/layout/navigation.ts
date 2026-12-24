import { legalDocuments } from '@/config/market';
import { legalPath, routes } from '@/lib/routes';

export interface NavItem {
  label: string;
  href: string;
}

/** The primary navigation, in order. Shared by the header and the mobile sheet. */
export const primaryNav: readonly NavItem[] = [
  { label: 'Auctions', href: routes.auctions },
  { label: 'Results', href: routes.results },
  { label: 'Sell a car', href: routes.sell },
  { label: 'How it works', href: routes.howItWorks },
  { label: 'Watchlist', href: routes.watchlist },
];

export interface NavGroup {
  title: string;
  items: readonly NavItem[];
}

export const footerNav: readonly NavGroup[] = [
  {
    title: 'Buying',
    items: [
      { label: 'Live auctions', href: routes.auctions },
      { label: 'Upcoming auctions', href: routes.upcoming },
      { label: 'Results', href: routes.results },
      { label: 'How it works', href: routes.howItWorks },
      { label: 'Fees', href: routes.helpFees },
    ],
  },
  {
    title: 'Selling',
    items: [
      { label: 'Sell a car', href: routes.sell },
      { label: 'Selling guide', href: routes.helpSelling },
      { label: 'Reserves and extensions', href: routes.helpReserves },
      { label: 'Your listings', href: routes.selling },
    ],
  },
  {
    title: 'Help',
    items: [
      { label: 'Help centre', href: routes.help },
      { label: 'Buying guide', href: routes.helpBuying },
      { label: 'Inspections', href: routes.helpInspections },
      { label: 'Verification labels', href: routes.helpVerificationLabels },
      { label: 'Disputes', href: routes.helpDisputes },
      { label: 'Contact us', href: routes.helpContact },
    ],
  },
  {
    title: 'Legal',
    items: [
      ...legalDocuments.map((document) => ({
        label: document.title,
        href: legalPath(document.kind),
      })),
      { label: 'Photo credits', href: routes.photoCredits },
    ],
  },
];

/** True when `pathname` is `href` or a page beneath it. */
export function isCurrentSection(pathname: string, href: string): boolean {
  return pathname === href || pathname.startsWith(`${href}/`);
}

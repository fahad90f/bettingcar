/*
 * Decides whether a click starts a navigation to another page of this site, so that
 * the shell can show progress while that page is prepared.
 */

type Click = Pick<MouseEvent, 'button' | 'metaKey' | 'ctrlKey' | 'shiftKey' | 'altKey'>;
type CurrentLocation = Pick<Location, 'origin' | 'pathname' | 'search'>;

/** The browser handles these itself: an API response is a download or a document, not a page. */
const NOT_A_PAGE = /^\/api\//;

export function startsPageNavigation(
  click: Click,
  anchor: HTMLAnchorElement,
  current: CurrentLocation,
): boolean {
  // Anything but a plain primary click opens the link somewhere else.
  if (click.button !== 0 || click.metaKey || click.ctrlKey || click.shiftKey || click.altKey) {
    return false;
  }
  if (anchor.hasAttribute('download')) return false;
  const target = anchor.getAttribute('target');
  if (target && target !== '_self') return false;

  let destination: URL;
  try {
    destination = new URL(anchor.href);
  } catch {
    return false;
  }
  if (destination.origin !== current.origin || NOT_A_PAGE.test(destination.pathname)) return false;
  // The same address, or another place on the same page: nothing is fetched.
  return destination.pathname !== current.pathname || destination.search !== current.search;
}

import type { Blocker } from './action-problem.logic';

/** The id of a photograph's entry on the listing page, for links from a blocker to it. */
export const photographAnchor = (assetId: string) => `photograph-${assetId}`;

/**
 * Everything that stands in the way, one line each, in the API's own words. A blocker
 * about one photograph links to it when `linkPhotographs` says it is on the same page.
 */
export function BlockerList({
  blockers,
  linkPhotographs = false,
}: {
  blockers: readonly Blocker[];
  linkPhotographs?: boolean;
}) {
  return (
    <ul className="flex list-disc flex-col gap-1.5 pl-5">
      {blockers.map((blocker) => (
        <li key={`${blocker.code}:${blocker.asset_id ?? ''}:${blocker.message}`}>
          {blocker.message}
          {linkPhotographs && blocker.asset_id && (
            <>
              {' '}
              <a
                href={`#${photographAnchor(blocker.asset_id)}`}
                className="rounded-sm text-green underline decoration-1 underline-offset-[0.2em] hover:decoration-2"
              >
                Show the photograph
              </a>
            </>
          )}
        </li>
      ))}
    </ul>
  );
}

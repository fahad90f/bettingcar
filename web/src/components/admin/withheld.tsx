/**
 * Stands where the API left a value out for this session (`withheld`). It is not the
 * same as a value that does not exist, and it is never shown as a blank.
 */
export function Withheld() {
  return <span className="text-graphite">Not visible to your role</span>;
}

/**
 * The name of a vehicle, never broken inside a model code: "MX-5" and "Mercedes-Benz"
 * stay on one line, and the name wraps between words only.
 */
export function VehicleTitle({ children }: { children: string }) {
  return children.split(' ').map((word, index) => (
    // The words of a title never reorder.
    // eslint-disable-next-line react/no-array-index-key
    <span key={index}>
      {index > 0 && ' '}
      {word.includes('-') ? <span className="whitespace-nowrap">{word}</span> : word}
    </span>
  ));
}

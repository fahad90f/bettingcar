/** An email address that wraps before the @ when it has to, rather than inside a word. */
export function Email({ address }: { address: string }) {
  const at = address.lastIndexOf('@');
  return (
    <span className="text-small wrap-break-word text-graphite">
      {address.slice(0, at)}
      <wbr />
      {address.slice(at)}
    </span>
  );
}

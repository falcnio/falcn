// A TON address that keeps its start and end and drops the middle when it does
// not fit, as Fragment writes it. It goes inside an `.address-link`. The whole
// address stays in the page, so selecting it copies every character.
export default function AddressText({ address }: { address: string }) {
  const half = Math.ceil(address.length / 2);
  return (
    <span className="ton-address" title={address}>
      <span>{address.slice(0, half)}</span>
      <span>{address.slice(half)}</span>
    </span>
  );
}

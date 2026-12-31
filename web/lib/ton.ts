// TON's user-friendly address form (base64url of tag, workchain, account id
// and CRC16), as wallets and explorers show it. NFT items are contracts, so
// the default is the bounceable "EQ" form.
export function friendlyAddress(raw: string | null | undefined, bounceable = true): string | null {
  const match = /^(-1|0):([0-9a-fA-F]{64})$/.exec(raw ?? "");
  if (!match) return null;
  const bytes = [bounceable ? 0x11 : 0x51, match[1] === "-1" ? 0xff : 0];
  for (let i = 0; i < 64; i += 2) bytes.push(parseInt(match[2].slice(i, i + 2), 16));
  let crc = 0;
  for (const byte of bytes) {
    crc ^= byte << 8;
    for (let bit = 0; bit < 8; bit++) crc = (crc & 0x8000 ? (crc << 1) ^ 0x1021 : crc << 1) & 0xffff;
  }
  bytes.push(crc >> 8, crc & 0xff);
  return btoa(String.fromCharCode(...bytes)).replaceAll("+", "-").replaceAll("/", "_");
}

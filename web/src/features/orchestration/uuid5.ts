// RFC 4122 name-based UUID v5 (SHA-1), same as uuid.v5(url, uuid.v5.URL) used by the official serving effects.
const URL_NAMESPACE = '6ba7b811-9dad-11d1-80b4-00c04fd430c8';

/* eslint-disable no-restricted-syntax -- SHA-1 is a word-level state machine; mutable registers are the algorithm. */
function sha1(bytes: number[]): number[] {
  const words: number[] = [];
  const length = bytes.length;
  for (let i = 0; i < length; i += 1) words[i >> 2] = (words[i >> 2] ?? 0) | (bytes[i] << (24 - (i % 4) * 8));
  words[length >> 2] = (words[length >> 2] ?? 0) | (0x80 << (24 - (length % 4) * 8));
  const total = (((length + 8) >> 6) + 1) << 4;
  for (let i = 0; i < total; i += 1) words[i] = words[i] ?? 0;
  words[total - 1] = length * 8;
  let h0 = 0x67452301;
  let h1 = 0xefcdab89;
  let h2 = 0x98badcfe;
  let h3 = 0x10325476;
  let h4 = 0xc3d2e1f0;
  const rol = (n: number, s: number) => (n << s) | (n >>> (32 - s));
  for (let block = 0; block < total; block += 16) {
    const w: number[] = [];
    for (let t = 0; t < 80; t += 1) w[t] = t < 16 ? words[block + t] : rol(w[t - 3] ^ w[t - 8] ^ w[t - 14] ^ w[t - 16], 1);
    let [a, b, c, d, e] = [h0, h1, h2, h3, h4];
    for (let t = 0; t < 80; t += 1) {
      let f: number;
      let k: number;
      if (t < 20) { f = (b & c) | (~b & d); k = 0x5a827999; }
      else if (t < 40) { f = b ^ c ^ d; k = 0x6ed9eba1; }
      else if (t < 60) { f = (b & c) | (b & d) | (c & d); k = 0x8f1bbcdc; }
      else { f = b ^ c ^ d; k = 0xca62c1d6; }
      const temp = (rol(a, 5) + f + e + k + w[t]) | 0;
      e = d; d = c; c = rol(b, 30); b = a; a = temp;
    }
    h0 = (h0 + a) | 0; h1 = (h1 + b) | 0; h2 = (h2 + c) | 0; h3 = (h3 + d) | 0; h4 = (h4 + e) | 0;
  }
  const out: number[] = [];
  [h0, h1, h2, h3, h4].forEach((h) => { for (let s = 24; s >= 0; s -= 8) out.push((h >>> s) & 0xff); });
  return out;
}
/* eslint-enable no-restricted-syntax */

/** RFC 4122 name-based UUID v5 of a URL. */
export function uuidV5Url(name: string): string {
  const namespace = URL_NAMESPACE.replace(/-/g, '').match(/../g)?.map((hex) => parseInt(hex, 16)) ?? [];
  const hash = sha1([...namespace, ...new TextEncoder().encode(name)]).slice(0, 16);
  hash[6] = (hash[6] & 0x0f) | 0x50;
  hash[8] = (hash[8] & 0x3f) | 0x80;
  const hex = hash.map((b) => b.toString(16).padStart(2, '0')).join('');
  return `${hex.slice(0, 8)}-${hex.slice(8, 12)}-${hex.slice(12, 16)}-${hex.slice(16, 20)}-${hex.slice(20)}`;
}

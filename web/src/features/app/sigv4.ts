// SigV4 query presign for GET object (replaces @aws-sdk/s3-request-presigner); no app imports so it runs in Node.
const encoder = new TextEncoder();
const hex = (buffer: ArrayBuffer) => [...new Uint8Array(buffer)].map((b) => b.toString(16).padStart(2, '0')).join('');
/** Percent-encodes text as AWS Signature V4 requires. */
export const rfc3986 = (value: string) => encodeURIComponent(value).replace(/[!'()*]/g, (c) => `%${c.charCodeAt(0).toString(16).toUpperCase()}`);

async function sha256Hex(text: string) {
  return hex(await crypto.subtle.digest('SHA-256', encoder.encode(text)));
}

async function hmac(key: ArrayBuffer | string, data: string): Promise<ArrayBuffer> {
  const raw = typeof key === 'string' ? encoder.encode(key) : key;
  const imported = await crypto.subtle.importKey('raw', raw, { name: 'HMAC', hash: 'SHA-256' }, false, ['sign']);
  return crypto.subtle.sign('HMAC', imported, encoder.encode(data));
}

export type PresignInput = { host: string; protocol: string; path: string; region: string; accessKey: string; secret: string; token?: string; expiresIn: number; now?: Date };

/** Builds an AWS Signature V4 presigned GET URL. */
export async function presignGet(input: PresignInput): Promise<string> {
  const iso = (input.now ?? new Date()).toISOString().replace(/[-:]/g, '').replace(/\.\d{3}/, '');
  const day = iso.slice(0, 8);
  const scope = `${day}/${input.region}/s3/aws4_request`;
  const query: Record<string, string> = {
    'X-Amz-Algorithm': 'AWS4-HMAC-SHA256',
    'X-Amz-Credential': `${input.accessKey}/${scope}`,
    'X-Amz-Date': iso,
    'X-Amz-Expires': String(input.expiresIn),
    'X-Amz-SignedHeaders': 'host',
    ...(input.token ? { 'X-Amz-Security-Token': input.token } : {}),
  };
  const canonicalQuery = Object.keys(query).sort().map((k) => `${rfc3986(k)}=${rfc3986(query[k])}`).join('&');
  const canonicalRequest = ['GET', input.path, canonicalQuery, `host:${input.host}\n`, 'host', 'UNSIGNED-PAYLOAD'].join('\n');
  const toSign = ['AWS4-HMAC-SHA256', iso, scope, await sha256Hex(canonicalRequest)].join('\n');
  const dateKey = await hmac(`AWS4${input.secret}`, day);
  const regionKey = await hmac(dateKey, input.region);
  const serviceKey = await hmac(regionKey, 's3');
  const key = await hmac(serviceKey, 'aws4_request');
  const signature = hex(await hmac(key, toSign));
  return `${input.protocol}//${input.host}${input.path}?${canonicalQuery}&X-Amz-Signature=${signature}`;
}

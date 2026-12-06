import { loadPreferences, savePreferences, type S3Credential } from '../../lib/preferences';

// Port of webapp-common settings/admin/base-admin(-utils): bucket parsing, URL signing and the credential popup queue.
export type Provider = 's3' | 'gcs' | 'azure';
export type BucketRef = { Bucket: string; Endpoint: string | null; Key?: string; Region?: string };
export type PopupRequest = { bucket: BucketRef; provider: Provider; error: string | null };

const DEFAULT_REGION = 'us-east-1';
const FOUR_DAYS = 60 * 60 * 24 * 4;
const HTTP_REGEX = /^https?:\/\//;
const ENDPOINT_PATTERN = /^(.+\.)?s3[.-]([a-z0-9-]+)\./;

export const isS3Url = (src?: string | null) => !!src?.startsWith('s3://');
export const isGoogleCloudUrl = (src?: string | null) => !!src?.startsWith('gs://');
export const isAzureUrl = (src?: string | null) => !!src?.startsWith('azure://');
export const isSignable = (src?: string | null) => isS3Url(src) || isGoogleCloudUrl(src) || isAzureUrl(src);

function encodeSpecialCharacters(src: string) {
  return src.replaceAll('%', '%25').replaceAll('#', '%23').replaceAll('\\', '%5C').replaceAll('^', '%5E');
}

function parseAmazonUri(uri: string): { bucket: string | null; key: string | null; region: string | null } | null {
  let url: URL;
  try { url = new URL(uri); } catch { return null; }
  if (url.protocol === 's3:') {
    if (!url.host) return null;
    const key = url.pathname.length > 1 ? decodeURIComponent(url.pathname.slice(1)) : null;
    return { bucket: url.host, key, region: null };
  }
  const matches = url.host.match(ENDPOINT_PATTERN);
  if (!matches) return null;
  const region = matches[2] === 'amazonaws' ? null : matches[2];
  if (!matches[1]) {
    if (url.pathname === '/') return { bucket: null, key: null, region };
    const index = url.pathname.indexOf('/', 1);
    return index === -1
      ? { bucket: decodeURIComponent(url.pathname.slice(1)), key: null, region }
      : { bucket: decodeURIComponent(url.pathname.slice(1, index)), key: decodeURIComponent(url.pathname.slice(index + 1)), region };
  }
  return { bucket: matches[1].slice(0, -1), key: url.pathname.length > 1 ? decodeURIComponent(url.pathname.slice(1)) : null, region };
}

export function getBucketAndKeyFromSrc(src: string): BucketRef | null {
  if (src.includes('azure://')) return { Bucket: 'azure', Endpoint: 'azure', Key: 'azure' };
  const parts = src.split('/');
  if (isGoogleCloudUrl(src)) return { Bucket: parts[2], Endpoint: 'https://storage.googleapis.com', Key: parts.slice(3).join('/') };
  if (!isS3Url(src)) return null;
  if (parts[2].includes(':')) return { Bucket: parts[3], Endpoint: parts[2], Key: parts.slice(4).join('/') };
  const parsed = parseAmazonUri(encodeSpecialCharacters(src));
  if (!parsed?.bucket) return null;
  return { Bucket: parsed.bucket, Key: parsed.key ?? '', Region: parsed.region ?? undefined, Endpoint: null };
}

// --- credential store (backed by the user preferences shown in Settings > Web App Cloud Access)
let credentials: S3Credential[] = [];
let credentialsLoaded: Promise<void> | null = null;
const dontAskAgain = new Set<string>();

export function loadCredentials(force = false): Promise<void> {
  if (!credentialsLoaded || force) {
    credentialsLoaded = loadPreferences().then((prefs) => { credentials = prefs.s3Credentials ?? []; }).catch(() => undefined);
  }
  return credentialsLoaded;
}

export async function saveCredential(credential: S3Credential) {
  const next = [...credentials.filter((row) => !(row.Bucket === credential.Bucket && stripScheme(row.Endpoint) === stripScheme(credential.Endpoint))), credential];
  credentials = next;
  s3Cache.clear();
  await savePreferences({ s3Credentials: next });
}

const stripScheme = (endpoint?: string | null) => (endpoint ?? '').replace(HTTP_REGEX, '');
const findCredential = (ref: BucketRef) =>
  credentials.find((row) => row?.Bucket === ref.Bucket && stripScheme(row.Endpoint) === stripScheme(ref.Endpoint));

// --- SigV4 query presign for GET object (replaces @aws-sdk/s3-request-presigner)
const s3Cache = new Map<string, true>();
const encoder = new TextEncoder();
const hex = (buffer: ArrayBuffer) => [...new Uint8Array(buffer)].map((b) => b.toString(16).padStart(2, '0')).join('');
const rfc3986 = (value: string) => encodeURIComponent(value).replace(/[!'()*]/g, (c) => `%${c.charCodeAt(0).toString(16).toUpperCase()}`);

async function sha256Hex(text: string) {
  return hex(await crypto.subtle.digest('SHA-256', encoder.encode(text)));
}

async function hmac(key: ArrayBuffer | string, data: string): Promise<ArrayBuffer> {
  const raw = typeof key === 'string' ? encoder.encode(key) : key;
  const imported = await crypto.subtle.importKey('raw', raw, { name: 'HMAC', hash: 'SHA-256' }, false, ['sign']);
  return crypto.subtle.sign('HMAC', imported, encoder.encode(data));
}

export type PresignInput = { host: string; protocol: string; path: string; region: string; accessKey: string; secret: string; token?: string; expiresIn: number; now?: Date };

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
  let key = await hmac(`AWS4${input.secret}`, day);
  for (const part of [input.region, 's3', 'aws4_request']) key = await hmac(key, part);
  const signature = hex(await hmac(key, toSign));
  return `${input.protocol}//${input.host}${input.path}?${canonicalQuery}&X-Amz-Signature=${signature}`;
}

const encodePath = (key: string) => key.split('/').map(rfc3986).join('/');

async function signS3(ref: BucketRef, set: S3Credential): Promise<string> {
  const region = set.Region || DEFAULT_REGION;
  const common = { region, accessKey: set.Key, secret: set.Secret, token: set.Token || undefined, expiresIn: FOUR_DAYS };
  const key = ref.Key ?? '';
  if (set.Endpoint) {
    const host = stripScheme(set.Endpoint).replace(/\/+$/, '');
    const protocol = set.Endpoint.startsWith('https') ? 'https:' : 'http:';
    const cleanHost = host.replace(/:(80|443)$/, '');
    return presignGet({ ...common, host: cleanHost, protocol, path: `/${rfc3986(ref.Bucket)}/${encodePath(key)}` });
  }
  const host = region === DEFAULT_REGION ? `${ref.Bucket}.s3.amazonaws.com` : `${ref.Bucket}.s3.${region}.amazonaws.com`;
  return presignGet({ ...common, host, protocol: 'https:', path: `/${encodePath(key)}` });
}

const signGoogleCloudUrl = (url: string) => {
  let result = url.slice(5);
  if (result.search(/[ !"#$&'()*+,;<=>?@[\\\]^]/) > -1) result = result.split('/').map(encodeURIComponent).join('/');
  return `https://storage.cloud.google.com/${result}`;
};

function signAzureUrl(url: string, sasSecret: string) {
  const sas = sasSecret.startsWith('?') ? sasSecret : `?${sasSecret}`;
  return url.replace('azure://', 'https://').concat(url.includes('?') ? sas.replace('?', '&') : sas);
}

export type SignResult = { type: 'sign'; signed: string } | { type: 'popup'; request: PopupRequest };

export async function signUrl(url: string, options: { previousSigned?: string } = {}): Promise<SignResult> {
  await loadCredentials();
  if (isAzureUrl(url)) {
    const azure = credentials.find((row) => row.Bucket?.toLowerCase() === 'azure');
    return azure
      ? { type: 'sign', signed: signAzureUrl(url, azure.Secret) }
      : { type: 'popup', request: { bucket: { Bucket: 'azure', Endpoint: 'azure', Key: 'azure' }, provider: 'azure', error: null } };
  }
  const ref = getBucketAndKeyFromSrc(url);
  if (!ref) return { type: 'sign', signed: url };
  const set = findCredential(ref);
  if (set && set.Key && set.Secret) return { type: 'sign', signed: await signS3(ref, set) };
  if (isGoogleCloudUrl(url) && !options.previousSigned) return { type: 'sign', signed: signGoogleCloudUrl(url) };
  const { Key: _key, ...bucket } = ref;
  return { type: 'popup', request: { bucket, provider: isGoogleCloudUrl(url) ? 'gcs' : 's3', error: null } };
}

// --- popup queue consumed by S3AccessHost
type Listener = () => void;
const listeners = new Set<Listener>();
let current: PopupRequest | null = null;
let lastShown = 0;
const open = new Set<string>();
const retry: (() => void)[] = [];

export const subscribePopup = (listener: Listener) => { listeners.add(listener); return () => { listeners.delete(listener); }; };
export const getPopup = () => current;
const emit = () => listeners.forEach((listener) => listener());

// Mirrors the s3popup effect: throttled, once per bucket, and skipped for buckets the user dismissed or marked "don't show again".
export function showS3Popup(request: PopupRequest, onResolved?: () => void) {
  if (onResolved) retry.push(onResolved);
  const now = Date.now();
  if (now - lastShown < 500 && current) return;
  const id = request.bucket.Bucket + (request.bucket.Endpoint ?? '');
  if (dontAskAgain.has(id) || open.has(request.bucket.Bucket) || current) return;
  const existing = credentials.find((row) => row.Bucket === request.bucket.Bucket);
  if (existing && (existing.Key === '' || existing.Secret === '')) return;
  lastShown = now;
  open.add(request.bucket.Bucket);
  current = request;
  emit();
}

export async function resolvePopup(result: { success: true; credential: S3Credential } | { success: false }) {
  const request = current;
  if (!request) return;
  current = null;
  open.delete(request.bucket.Bucket);
  emit();
  if (result.success) {
    await saveCredential(result.credential);
    const callbacks = retry.splice(0);
    callbacks.forEach((callback) => callback());
    return;
  }
  retry.length = 0;
  if (findCredential(request.bucket)) dontAskAgain.add(request.bucket.Bucket + (request.bucket.Endpoint ?? ''));
}

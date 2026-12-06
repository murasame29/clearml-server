import { loadPreferences, savePreferences, type S3Credential } from '../../lib/preferences';
import { presignGet, rfc3986 } from './sigv4';

export { presignGet, type PresignInput } from './sigv4';

// Port of webapp-common settings/admin/base-admin(-utils): bucket parsing, URL signing and the credential popup queue.
export type Provider = 's3' | 'gcs' | 'azure';
export type BucketRef = { Bucket: string; Endpoint: string | null; Key?: string; Region?: string };
export type PopupRequest = { bucket: BucketRef; provider: Provider; error: string | null };

const DEFAULT_REGION = 'us-east-1';
const FOUR_DAYS = 60 * 60 * 24 * 4;
const HTTP_REGEX = /^https?:\/\//;
const ENDPOINT_PATTERN = /^(.+\.)?s3[.-]([a-z0-9-]+)\./;

/** True for s3:// URLs. */
export const isS3Url = (src?: string | null) => !!src?.startsWith('s3://');
/** True for gs:// URLs. */
export const isGoogleCloudUrl = (src?: string | null) => !!src?.startsWith('gs://');
/** True for azure:// URLs. */
export const isAzureUrl = (src?: string | null) => !!src?.startsWith('azure://');
/** True for URLs the web app can sign with stored credentials. */
export const isSignable = (src?: string | null): src is string => isS3Url(src) || isGoogleCloudUrl(src) || isAzureUrl(src);

function encodeSpecialCharacters(src: string) {
  return src.replaceAll('%', '%25').replaceAll('#', '%23').replaceAll('\\', '%5C').replaceAll('^', '%5E');
}

function parseAmazonUri(uri: string): { bucket: string | null; key: string | null; region: string | null } | null {
  const url = URL.canParse(uri) ? new URL(uri) : null;
  if (!url) return null;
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

/** Splits a storage URL into bucket, key and endpoint. */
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
const store: { credentials: S3Credential[]; loaded: Promise<void> | null } = { credentials: [], loaded: null };
const dontAskAgain = new Set<string>();

async function readCredentials(): Promise<void> {
  try {
    store.credentials = (await loadPreferences()).s3Credentials ?? [];
  } catch {
    // Without stored credentials every bucket asks again.
  }
}

/** Loads the stored cloud access credentials once. */
export function loadCredentials(force = false): Promise<void> {
  if (!store.loaded || force) {
    store.loaded = readCredentials();
  }
  return store.loaded;
}

/** Stores credentials for a bucket. */
export async function saveCredential(credential: S3Credential) {
  const next = [...store.credentials.filter((row) => !(row.Bucket === credential.Bucket && stripScheme(row.Endpoint) === stripScheme(credential.Endpoint))), credential];
  store.credentials = next;
  s3Cache.clear();
  await savePreferences({ s3Credentials: next });
}

const stripScheme = (endpoint?: string | null) => (endpoint ?? '').replace(HTTP_REGEX, '');
const findCredential = (ref: BucketRef) =>
  store.credentials.find((row) => row?.Bucket === ref.Bucket && stripScheme(row.Endpoint) === stripScheme(ref.Endpoint));

const s3Cache = new Map<string, true>();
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
  const path = url.slice(5);
  const result = path.search(/[ !"#$&'()*+,;<=>?@[\\\]^]/) > -1 ? path.split('/').map(encodeURIComponent).join('/') : path;
  return `https://storage.cloud.google.com/${result}`;
};

function signAzureUrl(url: string, sasSecret: string) {
  const sas = sasSecret.startsWith('?') ? sasSecret : `?${sasSecret}`;
  return url.replace('azure://', 'https://').concat(url.includes('?') ? sas.replace('?', '&') : sas);
}

export type SignResult = { type: 'sign'; signed: string } | { type: 'popup'; request: PopupRequest };

/** Returns a presigned URL, or asks for credentials when none match the bucket. */
export async function signUrl(url: string, options: { previousSigned?: string } = {}): Promise<SignResult> {
  await loadCredentials();
  if (isAzureUrl(url)) {
    const azure = store.credentials.find((row) => row.Bucket?.toLowerCase() === 'azure');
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
const popup: { current: PopupRequest | null; lastShown: number; retry: (() => void)[] } = { current: null, lastShown: 0, retry: [] };
const open = new Set<string>();

/** Subscribes to the credentials popup state. */
export const subscribePopup = (listener: Listener) => { listeners.add(listener); return () => { listeners.delete(listener); }; };
/** Current credentials popup request. */
export const getPopup = () => popup.current;
const emit = () => listeners.forEach((listener) => listener());

// Mirrors the s3popup effect: throttled, once per bucket, and skipped for buckets the user dismissed or marked "don't show again".
/** Asks the user for credentials of a bucket. */
export function showS3Popup(request: PopupRequest, onResolved?: () => void) {
  if (onResolved) popup.retry = [...popup.retry, onResolved];
  const now = Date.now();
  if (now - popup.lastShown < 500 && popup.current) return;
  const id = request.bucket.Bucket + (request.bucket.Endpoint ?? '');
  if (dontAskAgain.has(id) || open.has(request.bucket.Bucket) || popup.current) return;
  const existing = store.credentials.find((row) => row.Bucket === request.bucket.Bucket);
  if (existing && (existing.Key === '' || existing.Secret === '')) return;
  popup.lastShown = now;
  open.add(request.bucket.Bucket);
  popup.current = request;
  emit();
}

/** Closes the credentials popup with the entered credentials, or none. */
export async function resolvePopup(result: { success: true; credential: S3Credential } | { success: false }) {
  const request = popup.current;
  if (!request) return;
  popup.current = null;
  open.delete(request.bucket.Bucket);
  emit();
  if (result.success) {
    await saveCredential(result.credential);
    const callbacks = popup.retry;
    popup.retry = [];
    callbacks.forEach((callback) => callback());
    return;
  }
  popup.retry = [];
  if (findCredential(request.bucket)) dontAskAgain.add(request.bucket.Bucket + (request.bucket.Endpoint ?? ''));
}

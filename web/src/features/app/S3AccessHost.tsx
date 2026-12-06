import { useEffect, useState, useSyncExternalStore } from 'react';
import type { S3Credential } from '../../lib/preferences';
import { Modal } from '../../components/ui';
import { getPopup, isGoogleCloudUrl, isSignable, loadCredentials, resolvePopup, showS3Popup, signUrl, subscribePopup, type PopupRequest } from './s3';
import './app-shell.css';
import { fireAndForget } from '../../lib/async';

const TITLES = { s3: 'S3 Credentials', gcs: 'GCS Credentials', azure: 'Azure Credentials' } as const;

function S3Form({ request, onSave, onCancel }: { request: PopupRequest; onSave: (value: S3Credential) => void; onCancel: () => void }) {
  const { bucket, provider } = request;
  const isAzure = provider === 'azure';
  const isGcs = provider === 'gcs';
  const endpoint = bucket.Endpoint && !bucket.Endpoint.startsWith('http') ? `http${bucket.Endpoint.endsWith('443') ? 's' : ''}://${bucket.Endpoint}` : bucket.Endpoint;
  const [form, setForm] = useState<S3Credential>({ Bucket: bucket.Bucket, Key: isAzure ? 'azure' : '', Secret: '', Token: '', Region: bucket.Region ?? '', Endpoint: endpoint ?? '' });
  const [submitted, setSubmitted] = useState(false);
  const invalid = (!isAzure && !form.Key) || !form.Secret;
  const set = (key: keyof S3Credential, value: string) => setForm({ ...form, [key]: value });
  const submit = () => { setSubmitted(true); if (!invalid) onSave(form); };
  const header = request.error
    ? `${request.error}, please check credentials for bucket <b>${bucket.Bucket}</b>.`
    : isGcs ? '' : `Please provide credentials for bucket <b>${bucket.Bucket}</b>.`;
  const secured = window.location.protocol === 'https:';
  const field = (key: keyof S3Credential, label: string, placeholder: string, required = false, disabled = false) => (
    <label className="app-outline" key={key}>
      <span className="app-outline__label">{label}</span>
      <input className="app-outline__input" name={key} placeholder={placeholder} autoComplete="off" disabled={disabled} value={form[key]} onChange={(event) => set(key, event.target.value)} />
      {required && submitted && !form[key] ? <span className="app-outline__error">*Required</span> : null}
      {key === 'Endpoint' && form.Endpoint.startsWith('http://') && secured ? <span className="al-icon sm al-ico-alert app-outline__suffix" title="Embedding images through a non-secure transport (HTTP) in a secure web application might require special configuration of your browser" /> : null}
    </label>
  );
  return (
    <form className="s3-form" onSubmit={(event) => { event.preventDefault(); submit(); }}>
      {header ? <div className="s3-sub-header" dangerouslySetInnerHTML={{ __html: header }} /> : null}
      {!isAzure ? field('Key', 'Key', 'Key', true) : null}
      {field('Secret', 'Secret', isAzure ? 'Shared access signature (SAS)' : 'Secret', true)}
      {!isAzure ? field('Token', 'Token', 'Token') : null}
      {!isAzure && !isGcs ? field('Region', 'Region', 'AWS Region (e.g. us-east-2)') : null}
      {!isAzure && endpoint ? field('Endpoint', 'Endpoint', 'Host (Endpoint)', false, isGcs) : null}
      <div className="s3-form__actions">
        <button type="submit" className="btn btn--primary btn--flat" disabled={submitted && invalid}>SAVE CREDENTIALS</button>
        <button type="button" className="btn btn--text" onClick={onCancel}>CANCEL</button>
      </div>
    </form>
  );
}

function S3AccessDialog({ request }: { request: PopupRequest }) {
  const { bucket, provider } = request;
  const [useHmac, setUseHmac] = useState(false);
  const [dontShow, setDontShow] = useState(false);
  const cancel = () => { void resolvePopup({ success: false }); };
  const save = (credential: S3Credential) => { void resolvePopup({ success: true, credential }); };
  return (
    <Modal title={TITLES[provider]} iconClass="al-ico-access-key" onClose={cancel} width={700}>
      <div className="s3-access">
        {provider === 'gcs' ? (
          <>
            <div className="gcs-note"><a href="https://accounts.google.com/AccountChooser?prompt=select_account" target="_blank" rel="noreferrer">signing in</a> with your google account to view <b>{bucket.Bucket}</b> bucket content, and <a href="#reload" onClick={(event) => { event.preventDefault(); window.location.reload(); }}>reload</a> the page.</div>
            <label className="app-check"><input type="checkbox" checked={useHmac} onChange={(event) => { setUseHmac(event.target.checked); setDontShow(false); }} /> Use <a href="https://cloud.google.com/storage/docs/authentication/managing-hmackeys#create" target="_blank" rel="noreferrer">HMAC</a> instead</label>
            {!useHmac ? <label className="app-check"><input type="checkbox" checked={dontShow} onChange={(event) => setDontShow(event.target.checked)} /> Don’t show again for <span className="bucket-name">{bucket.Bucket}</span> bucket</label> : null}
          </>
        ) : null}
        {provider !== 'gcs' || useHmac ? <S3Form request={request} onSave={save} onCancel={cancel} /> : null}
        {dontShow && !useHmac ? (
          <div className="s3-form__actions"><button type="button" className="btn btn--primary btn--flat" onClick={() => save({ Bucket: bucket.Bucket, Key: '', Secret: '', Token: '', Region: '', Endpoint: bucket.Endpoint ?? '' })}>SAVE</button></div>
        ) : null}
      </div>
    </Modal>
  );
}

// Signs s3:// gs:// azure:// media that the browser cannot load, and asks for credentials when none are stored.
function useMediaSigner() {
  useEffect(() => {
    void loadCredentials();
    const handle = (el: HTMLMediaElement | HTMLImageElement | HTMLSourceElement) => {
      const attr = el.getAttribute('src');
      const original = el.dataset.signSrc ?? attr;
      if (!isSignable(original)) return;
      const alreadySigned = el.dataset.signed !== undefined && el.dataset.signed === attr;
      if (alreadySigned && !isGoogleCloudUrl(original)) return;
      const apply = () => {
        fireAndForget(async () => {
          const result = await signUrl(original as string, { previousSigned: alreadySigned ? el.dataset.signed : undefined });
          if (result.type === 'sign') {
            el.dataset.signSrc = original as string;
            el.dataset.signed = result.signed;
            el.setAttribute('src', result.signed);
          } else {
            showS3Popup(result.request, apply);
          }
        });
      };
      apply();
    };
    const onError = (event: Event) => {
      const target = event.target;
      if (target instanceof HTMLImageElement || target instanceof HTMLMediaElement || target instanceof HTMLSourceElement) handle(target);
    };
    document.addEventListener('error', onError, true);
    return () => document.removeEventListener('error', onError, true);
  }, []);
}

/** Signs cloud storage URLs in the page and asks for credentials when needed. */
export function S3AccessHost() {
  useMediaSigner();
  const request = useSyncExternalStore(subscribePopup, getPopup);
  return request ? <S3AccessDialog request={request} /> : null;
}

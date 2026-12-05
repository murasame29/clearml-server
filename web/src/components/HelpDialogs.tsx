import { useEffect, useState } from 'react';
import { useQueryClient } from '@tanstack/react-query';
import { api } from '../lib/api';
import { Modal } from './ui';

type Tip = { title: string; content: string; image: string };

// Tips come from the official onboarding.json shipped under public/.
export function ProTipsDialog({ onClose }: { onClose: () => void }) {
  const [tips, setTips] = useState<Tip[]>([]);
  const [index, setIndex] = useState(0);
  const [error, setError] = useState('');
  useEffect(() => {
    fetch('/onboarding.json')
      .then((response) => response.json() as Promise<{ onboarding: Tip[] }>)
      .then((data) => setTips(data.onboarding ?? []))
      .catch((caught: unknown) => setError(String(caught)));
  }, []);
  const tip = tips[index];
  const light = document.documentElement.dataset.theme === 'light';
  const image = tip ? (light ? tip.image.replace(/\.png$/, '-light.png') : tip.image) : '';
  return (
    <Modal title={tip?.title ?? 'Pro Tips'} iconClass="al-ico-tips" onClose={onClose} width={710}>
      {error ? <div className="error-banner" role="alert">{error}</div> : null}
      {tip ? (
        <div className="tips">
          <div className="tips__content">
            <img className="tips__image" src={image} alt="" onError={(event) => { event.currentTarget.src = tip.image; }} />
            {/* Official tip content is trusted static HTML (only <br/> markup). */}
            <div className="tips__text" dangerouslySetInnerHTML={{ __html: tip.content }} />
          </div>
          <div className="tips__footer">
            <div className="tips__nav">
              <button type="button" className="tips__arrow" aria-label="Previous tip" onClick={() => setIndex((index - 1 + tips.length) % tips.length)}><span className="al-icon al-ico-arrow-left" /></button>
              <button type="button" className="tips__arrow" aria-label="Next tip" onClick={() => setIndex((index + 1) % tips.length)}><span className="al-icon al-ico-arrow-right" /></button>
            </div>
            <span className="tips__count">{`${index + 1} / ${tips.length}`}</span>
          </div>
        </div>
      ) : null}
    </Modal>
  );
}

type NewCredential = { access_key: string; secret_key: string };

const integrateCode = 'from clearml import Task\ntask = Task.init(project_name="my project", task_name="my task")';

function CodeStep({ code }: { code: string }) {
  const [copied, setCopied] = useState(false);
  return (
    <div className="code-step">
      <pre>{code}</pre>
      <button type="button" className="icon-only code-step__copy" aria-label="Copy to clipboard" title={copied ? 'Copied' : 'Copy to clipboard'} onClick={() => { void navigator.clipboard?.writeText(code).then(() => setCopied(true)); }}>
        <span className="al-icon al-ico-copy-to-clipboard" />
      </button>
    </div>
  );
}

export function GettingStartedDialog({ onClose }: { onClose: () => void }) {
  const queryClient = useQueryClient();
  const [target, setTarget] = useState<'python' | 'jupyter'>('python');
  const [credential, setCredential] = useState<NewCredential | null>(null);
  const [error, setError] = useState('');
  const origin = window.location.origin;
  const createCredentials = async () => {
    try {
      const data = await api<{ credentials: NewCredential }>('auth.create_credentials', {});
      setCredential(data.credentials);
      await queryClient.invalidateQueries({ queryKey: ['credentials'] });
    } catch (caught) {
      setError(caught instanceof Error ? caught.message : String(caught));
    }
  };
  const configure = target === 'python'
    ? 'clearml-init'
    : `%env CLEARML_WEB_HOST=${origin}\n%env CLEARML_API_HOST=${origin}/api\n%env CLEARML_FILES_HOST=${origin}/files\n%env CLEARML_API_ACCESS_KEY=${credential?.access_key ?? '<Your API access key>'}\n%env CLEARML_API_SECRET_KEY=${credential?.secret_key ?? '<Your API secret key>'}`;
  const credentialsText = credential
    ? `api {\n  web_server: ${origin}\n  api_server: ${origin}/api\n  files_server: ${origin}/files\n  credentials {\n    "access_key" = "${credential.access_key}"\n    "secret_key" = "${credential.secret_key}"\n  }\n}`
    : '';

  return (
    <Modal title="Getting Started" iconClass="i-welcome-researcher" onClose={onClose} width={608}>
      <div className="getting-started">
        {error ? <div className="error-banner" role="alert">{error}</div> : null}
        <div className="getting-started__intro">Get started in a jiffy:</div>
        <div className="getting-started__step">1. Install</div>
        <div className="getting-started__note">Run the ClearML setup script</div>
        <CodeStep code="pip install clearml" />
        <div className="getting-started__step">2. Configure</div>
        <nav className="getting-started__tabs" role="tablist">
          <button type="button" role="tab" aria-selected={target === 'python'} className={target === 'python' ? 'active' : ''} onClick={() => setTarget('python')}>LOCAL PYTHON</button>
          <button type="button" role="tab" aria-selected={target === 'jupyter'} className={target === 'jupyter' ? 'active' : ''} onClick={() => setTarget('jupyter')}>JUPYTER NOTEBOOK</button>
        </nav>
        <div className="getting-started__note">{target === 'python' ? 'Run the ClearML setup script' : 'Add the following to your notebook'}</div>
        <CodeStep code={configure} />
        <div className="getting-started__note">
          {target === 'python' ? 'Complete the clearml configuration information as prompted.' : 'Fill in your API credentials (if you don’t have any, create new credentials)'}
        </div>
        {credential ? (
          <>
            <div className="getting-started__note">Copy the configuration below when prompted by clearml-init. The secret key will not be shown again.</div>
            {target === 'python' ? <CodeStep code={credentialsText} /> : null}
          </>
        ) : (
          <button type="button" className="btn btn--primary btn--flat getting-started__create" onClick={() => void createCredentials()}>CREATE NEW CREDENTIALS</button>
        )}
        <div className="getting-started__step">3. Integrate</div>
        <div className="getting-started__note">Add ClearML to your code. For example:</div>
        <CodeStep code={integrateCode} />
      </div>
    </Modal>
  );
}

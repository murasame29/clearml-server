import { useState } from 'react';
import { useQueryClient } from '@tanstack/react-query';
import { api } from '../lib/api';
import { Modal } from './ui';
import '../features/app/app-shell.css';
import { errorMessage } from '../lib/json';

export { ProTipsDialog } from '../features/app/tips';

type NewCredential = { access_key: string; secret_key: string };

const integrateCode = 'from clearml import Task\ntask = Task.init(project_name="my project", task_name="my task")';

function CodeStep({ code }: { code: string }) {
  const [copied, setCopied] = useState(false);
  const copy = async () => {
    await navigator.clipboard?.writeText(code);
    setCopied(true);
  };
  return (
    <div className="code-step">
      <pre>{code}</pre>
      <button type="button" className="icon-only code-step__copy" aria-label="Copy to clipboard" title={copied ? 'Copied' : 'Copy to clipboard'} onClick={() => { void copy(); }}>
        <span className="al-icon al-ico-copy-to-clipboard" />
      </button>
    </div>
  );
}

/** "Getting started" dialog with the SDK setup steps. */
export function GettingStartedDialog({ onClose, initialStep = 2 }: { onClose: () => void; initialStep?: 1 | 2 }) {
  const [step, setStep] = useState<1 | 2>(initialStep);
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
      setError(errorMessage(caught));
    }
  };
  const configure = target === 'python'
    ? 'clearml-init'
    : `%env CLEARML_WEB_HOST=${origin}\n%env CLEARML_API_HOST=${origin}/api\n%env CLEARML_FILES_HOST=${origin}/files\n%env CLEARML_API_ACCESS_KEY=${credential?.access_key ?? '<Your API access key>'}\n%env CLEARML_API_SECRET_KEY=${credential?.secret_key ?? '<Your API secret key>'}`;
  const credentialsText = credential
    ? `api {\n  web_server: ${origin}\n  api_server: ${origin}/api\n  files_server: ${origin}/files\n  credentials {\n    "access_key" = "${credential.access_key}"\n    "secret_key" = "${credential.secret_key}"\n  }\n}`
    : '';

  return (
    <Modal title={step === 1 ? 'Welcome to ClearML' : 'Getting Started'} iconClass="i-welcome-researcher" onClose={onClose} width={608}>
      {step === 1 ? (
        <div className="welcome-content">
          <div className="welcome-content__body">
            <div className="welcome-info">
              <span className="welcome-info__icon"><span className="welcome-info__bg" /><span className="al-icon al-ico-card-example" /></span>
              <div>See the pre-loaded examples to quickly get familiar with ClearML’s various capabilities.</div>
            </div>
            <div className="welcome-info">
              <span className="welcome-info__icon"><span className="al-icon al-ico-help-outlined" /></span>
              <div>Browse "Pro Tips" in the Help menu to jump start your work flow.</div>
            </div>
            <div className="welcome-info">
              <span className="welcome-info__icon"><span className="al-icon al-ico-documentation" /></span>
              <div>Check out the <a target="_blank" rel="noreferrer" href="https://clear.ml/docs">ClearML docs</a> for advanced information and in depth how-to’s.</div>
            </div>
          </div>
          <div className="welcome-content__separator" />
          <div className="welcome-content__actions">
            <button type="button" className="btn btn--primary btn--flat" onClick={(event) => { event.preventDefault(); setStep(2); }}>GET STARTED</button>
          </div>
        </div>
      ) : (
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
      )}
    </Modal>
  );
}

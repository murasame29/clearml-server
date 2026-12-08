import { Fragment, Suspense, useEffect, useMemo, useState } from 'react';
import { lazyNamed } from '../../lib/lazy';
import { Loading, Modal } from '../../components/ui';
import { useRowKeys } from '../../lib/uid';
import { fetchQueues, type CreateTaskData, type QueueRef } from './api';
import type { ReactNode } from 'react';
import { Autocomplete, DialogButtons, FlatButton, StrokedButton } from './dialogs';
import { TASK_TYPES, TYPE_LABELS } from './model';
import { fireAndForget } from '../../lib/async';
import { optionOf } from '../../lib/json';

const AceEditor = lazyNamed(async () => (await import('./AceEditor')).AceEditor);

function OutlineField({ label, children, error }: { label: string; children: ReactNode; error?: string | null; focused?: boolean }) {
  return (
    <div className={`tk-top${error ? ' invalid' : ''}`}>
      <label className="tk-top__label">{label}</label>
      <div className="tk-top__box">{children}</div>
      {error ? <div className="tk-top__error">{error}</div> : null}
    </div>
  );
}

type KeyValue = { key: string; value: string };
type Action = 'save' | 'run';

const GIT_TYPES = ['branch', 'commit', 'tag'] as const;
const SCRIPT_TYPES = ['script', 'module', 'custom_code'] as const;
const STEPS = ['Code', 'Arguments', 'Environment', 'Container', 'Run'] as const;
const SHELL_BINARY = /(^|\/)(ba|z|k|da|a|c|tc|fi)?sh$/;

const createDiff = (script: string, file: string) => {
  const lines = file?.split('\n') ?? [];
  return `diff --git a/${script} b/${script}\nnew file mode 100644\nindex 000000000..ff86f39a4\n--- /dev/null\n+++ b/${script}\n@@ -0,0 +1,${lines.length} @@\n${lines.map((line) => `+${line}`).join('\n')}`;
};

function ListEditor({ items, onChange, keyLabel, addLabel }: { items: KeyValue[]; onChange: (items: KeyValue[]) => void; keyLabel: string; addLabel: string }) {
  const rowKeys = useRowKeys(items.length);
  return (
    <>
      <section className="tk-new__section">
        {items.map((item, index) => (
          <div className="tk-new__args" key={rowKeys.keys[index]}>
            <OutlineField label={keyLabel}>
              <input className="tk-outline__input" value={item.key} onKeyDown={(event) => event.key === 'Enter' && event.preventDefault()} onChange={(event) => onChange(items.map((entry, i) => (i === index ? { ...entry, key: event.target.value } : entry)))} />
            </OutlineField>
            <OutlineField label="Value">
              <input className="tk-outline__input" value={item.value} onKeyDown={(event) => event.key === 'Enter' && event.preventDefault()} onChange={(event) => onChange(items.map((entry, i) => (i === index ? { ...entry, value: event.target.value } : entry)))} />
            </OutlineField>
            <button type="button" className="tk-icon-button" aria-label="Remove" onClick={() => { rowKeys.remove(index); onChange(items.filter((_, i) => i !== index)); }}><span className="al-icon al-ico-trash" /></button>
          </div>
        ))}
      </section>
      <button type="button" className="tk-text-button" onClick={() => onChange([...items, { key: '', value: '' }])}><span className="al-icon al-ico-plus" />{addLabel}</button>
    </>
  );
}

/** Step-by-step dialog that creates a task from code, arguments, environment and container settings. */
export function NewTaskDialog({ onResult }: { onResult: (result: { action: Action; data: CreateTaskData } | null) => void }) {
  const [step, setStep] = useState(0);
  const [name, setName] = useState('');
  const [taskType, setTaskType] = useState('training');
  const [repo, setRepo] = useState('');
  const [gitType, setGitType] = useState<'branch' | 'commit' | 'tag'>('branch');
  const [branch, setBranch] = useState('main');
  const [commit, setCommit] = useState('');
  const [tag, setTag] = useState('');
  const [gitOpen, setGitOpen] = useState(false);
  const [directory, setDirectory] = useState('.');
  const [binaryType, setBinaryType] = useState<'python' | 'shell'>('python');
  const [binary, setBinary] = useState('python3');
  const [scriptType, setScriptType] = useState<'script' | 'module' | 'custom_code'>('script');
  const [script, setScript] = useState('');
  const [uncommited, setUncommited] = useState('');
  const [editing, setEditing] = useState(false);
  const [editorText, setEditorText] = useState('');
  const [taskInit, setTaskInit] = useState(true);
  const [args, setArgs] = useState<KeyValue[]>([]);
  const [poetry, setPoetry] = useState(false);
  const [venvType, setVenvType] = useState<'discover' | 'manual'>('discover');
  const [venv, setVenv] = useState('');
  const [requirements, setRequirements] = useState<'skip' | 'text' | 'manual'>('text');
  const [pip, setPip] = useState('');
  const [vars, setVars] = useState<KeyValue[]>([]);
  const [image, setImage] = useState('');
  const [dockerArgs, setDockerArgs] = useState('');
  const [dockerScript, setDockerScript] = useState('');
  const [queues, setQueues] = useState<QueueRef[]>([]);
  const [queueText, setQueueText] = useState('');
  const [queue, setQueue] = useState<QueueRef | null>(null);
  const [output, setOutput] = useState('');
  const [typeOpen, setTypeOpen] = useState(false);
  const shell = binaryType === 'shell';

  useEffect(() => { fireAndForget(async () => { setQueues(await fetchQueues()); }, () => setQueues([])); }, []);
  useEffect(() => { setBinary(shell ? '/bin/bash' : 'python3'); if (shell && scriptType === 'module') setScriptType('script'); }, [shell, scriptType]);

  const filteredQueues = useMemo(() => queues.filter((item) => !queueText || item.name.toLowerCase().includes(queueText.toLowerCase()) || item.display_name?.toLowerCase().includes(queueText.toLowerCase())), [queues, queueText]);
  const nameError = name.length === 0 ? 'Name is required' : name.trim().length < 3 ? 'Name should be at least 3 characters long' : null;
  const binaryError = shell && !SHELL_BINARY.test(binary) ? 'Please specify a valid shell binary' : null;
  const gitValid = !repo || (gitType === 'branch' ? Boolean(branch) : gitType === 'commit' ? Boolean(commit) : Boolean(tag));
  const codeValid = !nameError && Boolean(directory) && Boolean(binary) && !binaryError && Boolean(script) && gitValid;
  const dockerValid = true;
  const queueValid = Boolean(queue);

  const result = (action: Action): CreateTaskData => ({
    name: name.trim(),
    taskType,
    repo,
    type: gitType,
    branch, commit, tag,
    directory,
    binary,
    script: scriptType === 'module' ? `-m ${script}` : shell && scriptType === 'script' ? `-c ${script}` : script,
    ...(scriptType === 'custom_code' && repo ? { uncommited: createDiff(script, uncommited) } : scriptType === 'custom_code' ? { uncommited } : {}),
    taskInit,
    args,
    poetry,
    venvType,
    venv,
    requirements,
    pip,
    vars,
    docker: { image, args: dockerArgs, script: dockerScript },
    output,
    queue: action === 'run' ? queue : null,
  });

  const submit = (action: Action) => onResult({ action, data: result(action) });
  const loadFile = (file?: File | null) => {
    if (!file) return;
    const reader = new FileReader();
    reader.onload = () => { setUncommited(typeof reader.result === 'string' ? reader.result : ''); if (!script) setScript(file.name || 'main.py'); };
    reader.readAsText(file);
  };

  if (editing) {
    return (
      <Modal title="Create Task" iconClass="al-ico-training" width={800} onClose={() => setEditing(false)}>
        <div className="tk-new__edit">
          <Suspense fallback={<Loading />}><AceEditor code={editorText} mode={shell ? 'sh' : 'python'} onChange={setEditorText} /></Suspense>
          <DialogButtons>
            <StrokedButton onClick={() => setEditing(false)}>CANCEL</StrokedButton>
            <FlatButton onClick={() => { setUncommited(editorText); if (!script) setScript(`custom_code.${shell ? 'sh' : 'py'}`); setEditing(false); }}>OK</FlatButton>
          </DialogButtons>
        </div>
      </Modal>
    );
  }

  const saveButton = <FlatButton onClick={() => submit('save')} disabled={!codeValid || !dockerValid} testId="SaveAsDraft">SAVE AS DRAFT</FlatButton>;
  const next = <StrokedButton onClick={() => setStep(step + 1)} testId="Next">NEXT</StrokedButton>;
  const back = <StrokedButton onClick={() => setStep(step - 1)} testId="Back">BACK</StrokedButton>;

  return (
    <Modal title="Create Task" iconClass="al-ico-training" width={800} onClose={() => onResult(null)}>
      <div className="tk-stepper">
        <div className="tk-stepper__header">
          {STEPS.map((label, index) => (
            <Fragment key={label}>
              {index > 0 ? <span className="tk-stepper__line" /> : null}
              <button type="button" className={`tk-stepper__step${index === step ? ' active' : ''}${index < step ? ' done' : ''}`} onClick={() => setStep(index)}>
                <span className="tk-stepper__icon">{index < step ? <span className="al-icon al-ico-success sm" /> : index + 1}</span>
                <span className="tk-stepper__label">{label}</span>
              </button>
            </Fragment>
          ))}
        </div>
        <div className="tk-stepper__content">
          {step === 0 ? (
            <form className="tk-new__form" onSubmit={(event) => event.preventDefault()}>
              <div className="tk-new__row">
                <OutlineField label="Task Name*" error={name && nameError ? nameError : null}>
                  <input className="tk-outline__input" placeholder="my task" value={name} onChange={(event) => setName(event.target.value)} data-id="taskNameField" autoFocus />
                </OutlineField>
                <div className="tk-autocomplete" style={{ width: 300 }}>
                  <OutlineField label="Task type">
                    <button type="button" className="tk-outline__input tk-select" data-id="taskTypeDropdown" onClick={() => setTypeOpen(!typeOpen)}>
                      <span className={`al-icon al-ico-type-${taskType.replace('_', '-')}`} />{TYPE_LABELS[taskType]}
                      <span className="al-icon al-ico-caret-down tk-select__arrow" />
                    </button>
                  </OutlineField>
                  {typeOpen ? (
                    <div className="tk-autocomplete__panel" role="listbox">
                      {TASK_TYPES.filter((type) => !['custom', 'qc', 'service'].includes(type) || true).map((type) => (
                        <button type="button" key={type} className="tk-autocomplete__item tk-with-icon" data-id="taskTypeOption" onClick={() => { setTaskType(type); setTypeOpen(false); }}>
                          <span className={`al-icon al-ico-type-${type.replace('_', '-')}`} />{TYPE_LABELS[type]}
                        </button>
                      ))}
                    </div>
                  ) : null}
                </div>
              </div>
              <div className="tk-expansion">
                <button type="button" className="tk-expansion__header" data-id="gitExpansionPanel" onClick={() => setGitOpen(!gitOpen)}>Git<span className={`al-icon al-ico-caret-down tk-expansion__arrow${gitOpen ? ' open' : ''}`} /></button>
                {gitOpen ? (
                  <section className="tk-new__section">
                    <OutlineField label="Repository URL"><input className="tk-outline__input" placeholder="git@github.com:clearml/clearml.git" value={repo} onChange={(event) => setRepo(event.target.value)} /></OutlineField>
                    <div className="tk-new__row">
                      <OutlineField label="Type">
                        <select className="tk-outline__input" value={gitType} data-id="gitTypeDropdown" onChange={(event) => setGitType(optionOf(GIT_TYPES, event.target.value, 'branch'))}>
                          {GIT_TYPES.map((type) => <option key={type} value={type}>{type[0].toUpperCase()}{type.slice(1)}</option>)}
                        </select>
                      </OutlineField>
                      {gitType === 'branch' ? <OutlineField label="Branch"><input className="tk-outline__input" placeholder="main" value={branch} onChange={(event) => setBranch(event.target.value)} /></OutlineField> : null}
                      {gitType === 'commit' ? <OutlineField label="Commit"><input className="tk-outline__input" placeholder="d4f9424589f320ec503db873799f451582174d90" value={commit} onChange={(event) => setCommit(event.target.value)} /></OutlineField> : null}
                      {gitType === 'tag' ? <OutlineField label="Tag"><input className="tk-outline__input" placeholder="version-1" value={tag} onChange={(event) => setTag(event.target.value)} /></OutlineField> : null}
                    </div>
                  </section>
                ) : null}
              </div>
              <h5>Entry Point</h5>
              <section className="tk-new__section">
                <OutlineField label="Working Directory*"><input className="tk-outline__input" placeholder="src" value={directory} onChange={(event) => setDirectory(event.target.value)} /></OutlineField>
                <div className="tk-radio-group">
                  <label className="tk-radio"><input type="radio" name="binaryType" checked={!shell} data-id="pythonRadioButton" onChange={() => setBinaryType('python')} /><span>Python</span></label>
                  <label className="tk-radio"><input type="radio" name="binaryType" checked={shell} data-id="shellRadioButton" onChange={() => setBinaryType('shell')} /><span>Shell</span></label>
                </div>
                <OutlineField label="Binary*" error={binaryError}><input className="tk-outline__input" placeholder={shell ? '/bin/bash' : 'python3'} value={binary} onChange={(event) => setBinary(event.target.value)} /></OutlineField>
                <div className="tk-new__row">
                  <OutlineField label="Type">
                    <select className="tk-outline__input" value={scriptType} data-id="scriptTypeDrodown" onChange={(event) => setScriptType(optionOf(SCRIPT_TYPES, event.target.value, 'script'))}>
                      {(shell ? ['script', 'custom_code'] : ['script', 'module', 'custom_code']).map((type) => <option key={type} value={type}>{type[0].toUpperCase()}{type.slice(1).replace('_', ' ')}</option>)}
                    </select>
                  </OutlineField>
                  {scriptType === 'script' ? <OutlineField label="Script*"><input className="tk-outline__input" placeholder={shell ? 'entry_point.sh' : 'entry_point.py'} value={script} onChange={(event) => setScript(event.target.value)} /></OutlineField> : null}
                  {scriptType === 'module' ? <OutlineField label="Module*"><input className="tk-outline__input" placeholder="cmd" value={script} onChange={(event) => setScript(event.target.value)} /></OutlineField> : null}
                </div>
                {scriptType === 'custom_code' ? (
                  <div>
                    <OutlineField label="File name">
                      <input className="tk-outline__input" value={script} onChange={(event) => setScript(event.target.value)} />
                      {!uncommited ? (
                        <label className="tk-text-button tk-suffix">UPLOAD<input type="file" className="hidden" accept={shell ? '.sh,.zsh,.bash' : '.py'} onChange={(event) => { loadFile(event.target.files?.[0]); event.target.value = ''; }} /></label>
                      ) : <button type="button" className="tk-text-button tk-suffix" onClick={() => { setScript(''); setUncommited(''); }}>CLEAR</button>}
                    </OutlineField>
                    <OutlineField label="Content">
                      <textarea className="tk-outline__input tk-outline__textarea" rows={1} readOnly value={uncommited} />
                      <button type="button" className="tk-text-button tk-suffix" onClick={() => { setEditorText(uncommited); setEditing(true); }}>EDIT</button>
                    </OutlineField>
                  </div>
                ) : null}
                {!shell ? <label className="tk-checkbox"><input type="checkbox" checked={taskInit} onChange={(event) => setTaskInit(event.target.checked)} /><span>Add <code>Task.init</code> call</span></label> : null}
              </section>
            </form>
          ) : null}
          {step === 1 ? (
            <form className="tk-new__form" onSubmit={(event) => event.preventDefault()}>
              <h5>Configuration Hyperparameters Args</h5>
              <ListEditor items={args} onChange={setArgs} keyLabel="Key" addLabel="Add argument" />
            </form>
          ) : null}
          {step === 2 ? (
            <form className="tk-new__form" onSubmit={(event) => event.preventDefault()}>
              <h5>Python</h5>
              <section className="tk-new__section">
                <h6>Package Manager</h6>
                <label className="tk-checkbox"><input type="checkbox" checked={poetry} onChange={(event) => setPoetry(event.target.checked)} /><span>Use Poetry</span></label>
                <h6 className={poetry ? 'disabled' : ''}>Use Existing Virtual Environment</h6>
                <div className="tk-new__venv">
                  <div className="tk-button-toggle">
                    {(['discover', 'manual'] as const).map((type) => (
                      <button type="button" key={type} disabled={poetry} className={venvType === type ? 'checked' : ''} onClick={() => setVenvType(type)}>{type === 'discover' ? 'Discover' : 'Manual'}</button>
                    ))}
                  </div>
                  {venvType === 'manual' ? <OutlineField label="Preinstalled venv"><input className="tk-outline__input" placeholder="clearml" value={venv} disabled={poetry} onChange={(event) => setVenv(event.target.value)} /></OutlineField> : null}
                </div>
                <h6 className={poetry ? 'disabled' : ''}>Additional Packages</h6>
                <div className="tk-radio-group">
                  {([['skip', 'Skip'], ['text', 'Use requirements.txt'], ['manual', 'Specify packages']] as const).map(([value, label]) => (
                    <label className="tk-radio" key={value}><input type="radio" name="requirements" disabled={poetry} checked={requirements === value} onChange={() => setRequirements(value)} /><span>{label}</span></label>
                  ))}
                </div>
                {requirements === 'manual' ? (
                  <OutlineField label="Requirements"><textarea className="tk-outline__input tk-outline__textarea terminal" rows={8} value={pip} placeholder={'e.g.\n\nbokeh>=1.4.0\nclearml\nmatplotlib >= 3.1.1 ; python_version >= \'3.6\''} onChange={(event) => setPip(event.target.value)} /></OutlineField>
                ) : null}
              </section>
              <h5>Environment Variables</h5>
              <ListEditor items={vars} onChange={setVars} keyLabel="Variable" addLabel="Add Variable" />
            </form>
          ) : null}
          {step === 3 ? (
            <form className="tk-new__form" onSubmit={(event) => event.preventDefault()}>
              <OutlineField label="Image"><input className="tk-outline__input" value={image} onChange={(event) => setImage(event.target.value)} /></OutlineField>
              <OutlineField label="Arguments"><input className="tk-outline__input" placeholder="-e env1=true" value={dockerArgs} onChange={(event) => setDockerArgs(event.target.value)} /></OutlineField>
              <OutlineField label="Startup Script"><textarea className="tk-outline__input tk-outline__textarea terminal" rows={8} value={dockerScript} onChange={(event) => setDockerScript(event.target.value)} /></OutlineField>
            </form>
          ) : null}
          {step === 4 ? (
            <form className="tk-new__form" onSubmit={(event) => event.preventDefault()}>
              <h5>Enqueue task to</h5>
              <section className="tk-new__section">
                <Autocomplete
                  label="Queue"
                  value={queueText}
                  options={filteredQueues}
                  display={(item) => item.caption ?? item.name}
                  onChange={(value) => { setQueueText(value); setQueue(null); }}
                  onSelect={(item) => { setQueue(item); setQueueText(item.caption ?? item.name); }}
                  error={queueText && !queue ? 'Please select a queue from the list' : null}
                />
              </section>
              <h5>Output</h5>
              <section className="tk-new__section">
                <OutlineField label="Destination"><input className="tk-outline__input" placeholder="s3://my_bucket/my_folder" value={output} onChange={(event) => setOutput(event.target.value)} /></OutlineField>
              </section>
            </form>
          ) : null}
        </div>
        <DialogButtons align="start">
          {step > 0 ? back : null}
          {step < STEPS.length - 1 ? next : null}
          {saveButton}
          {step === 0 || step === STEPS.length - 1 ? (
            <button type="button" className="btn btn--flat tk-btn-flat tk-btn-tertiary" disabled={!codeValid || !dockerValid || (step === STEPS.length - 1 && !queueValid) || (step === 0 && false)} data-id="RunButton"
              onClick={() => (step === STEPS.length - 1 ? submit('run') : setStep(STEPS.length - 1))}>RUN</button>
          ) : null}
        </DialogButtons>
      </div>
    </Modal>
  );
}

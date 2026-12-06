import { useState } from 'react';
import { useTaskDetailContext } from './context';
import { ClearPackagesModal, TextEditModal } from './dialogs';
import type { ClearChoice } from './dialogs';
import { isEditable, requirementText, tasksEdit, useTaskMutation } from './api';
import type { TaskFull } from './api';
import { ConfirmModal, EditableSection, Icon, LabeledRow, ScrollTextarea, SectionHeader } from './widgets';
import { errorMessage, optionOf } from '../../lib/json';

type ScriptType = 'version_num' | 'tag' | 'branch';
type SectionName = 'source' | 'container' | 'output' | null;

const LINKS = ['details', 'uncommitted changes', 'python packages', 'container'] as const;
const REQ_KEYS = ['pip', 'org_pip', 'conda', 'org_conda'] as const;
const REQ_LABELS: Record<(typeof REQ_KEYS)[number], string> = { pip: 'PIP', org_pip: 'Original PIP', conda: 'Conda', org_conda: 'Original Conda' };
const SCRIPT_TYPES: ScriptType[] = ['version_num', 'tag', 'branch'];
const FLAG_NAMES: Record<ScriptType, string> = { version_num: 'COMMIT ID', tag: 'TAG NAME', branch: 'BRANCH NAME' };
const PLACEHOLDERS: Record<ScriptType, string> = { version_num: 'Insert commit id', tag: 'Insert tag name', branch: 'Insert branch name' };
const BINARY_RE = /(^python.*)|(^sh$)|(^bash$)|(^zsh$)/;

function scriptTypeOf(script: TaskFull['script']): ScriptType {
  if (script?.version_num) return 'version_num';
  if (script?.tag) return 'tag';
  return 'branch';
}

function repoInfo(repository?: string) {
  if (!repository) return { type: '', url: '' };
  const match = /^(?:https?:\/\/|git@|ssh:\/\/git@)([^/:]+)[/:](.+?)(?:\.git)?$/.exec(repository);
  if (!match) return { type: '', url: '' };
  const host = match[1];
  const type = host.includes('github') ? 'github' : host.includes('gitlab') ? 'gitlab' : host.includes('bitbucket') ? 'bitbucket' : '';
  return { type, url: `https://${host}/${match[2]}` };
}

/** Task execution tab: source, packages and container. */
export function ExecutionTab({ task }: { task: TaskFull }) {
  const { minimized } = useTaskDetailContext();
  const editable = isEditable(task);
  const [link, setLink] = useState<(typeof LINKS)[number]>('details');
  const [editing, setEditing] = useState<SectionName>(null);
  const [requirement, setRequirement] = useState('pip');
  const [dialog, setDialog] = useState<null | 'diff' | 'packages' | 'shell' | 'discard' | 'clear-shell' | 'reset-packages'>(null);
  const [error, setError] = useState('');

  const script = task.script ?? {};
  const requirements = script.requirements ?? {};
  const requirementOptions = REQ_KEYS.filter((key) => Object.hasOwn(requirements, key));
  const activeRequirement = optionOf(requirementOptions, requirement, 'pip');
  const requirementValue = requirementText(requirements[activeRequirement]);

  const [source, setSource] = useState({ repository: '', entry_point: '', working_dir: '', binary: '', scriptType: SCRIPT_TYPES[2], branch: '', tag: '', version_num: '' });
  const [container, setContainer] = useState({ image: '', arguments: '' });
  const [destination, setDestination] = useState('');

  const save = useTaskMutation(task.id, (changes: Record<string, unknown>) => tasksEdit(task.id, changes));
  const run = (changes: Record<string, unknown>, after?: () => void) => {
    setError('');
    save.mutate(changes, { onSuccess: () => { setEditing(null); after?.(); }, onError: (err) => { setError(errorMessage(err)); } });
  };

  const startSource = () => {
    setSource({ repository: script.repository ?? '', entry_point: script.entry_point ?? '', working_dir: script.working_dir ?? '', binary: script.binary ?? '', scriptType: scriptTypeOf(script), branch: script.branch ?? '', tag: script.tag ?? '', version_num: script.version_num ?? '' });
    setEditing('source');
  };
  const saveSource = () => {
    const scriptChanges: Record<string, unknown> = {
      repository: source.repository, entry_point: source.entry_point, working_dir: source.working_dir, binary: source.binary.trim(),
    };
    if (source.scriptType === 'branch') Object.assign(scriptChanges, { branch: source.branch, tag: '', version_num: '' });
    if (source.scriptType === 'tag') Object.assign(scriptChanges, { branch: source.branch, tag: source.tag, version_num: '' });
    if (source.scriptType === 'version_num') Object.assign(scriptChanges, { branch: source.branch, tag: source.tag, version_num: source.version_num });
    run({ script: scriptChanges });
  };

  const repo = repoInfo(script.repository);
  const type = scriptTypeOf(script);
  const showAll = minimized;
  const show = (name: (typeof LINKS)[number]) => showAll || link === name;
  const inEdit = (name: SectionName) => editing === name;
  const binaryName = (script.binary ?? '').substring((script.binary ?? '').lastIndexOf('/') + 1);

  const content = (
    <div className={`td-exec ${minimized ? '' : 'td-exec--max'}`}>
      {error ? <div className="td-error">{error}</div> : null}
      {show('details') ? (
        <EditableSection
          className="td-limit"
          editable={editable}
          editing={inEdit('source')}
          saving={save.isPending}
          onEdit={startSource}
          onCancel={() => setEditing(null)}
          onSave={saveSource}
        >
          <SectionHeader label="SOURCE CODE" />
          <div className={inEdit('source') ? 'td-source-edit' : ''}>
            <LabeledRow label="REPOSITORY">
              {inEdit('source') ? (
                <input className="td-input" data-id="repositoryField" value={source.repository} onChange={(e) => setSource({ ...source, repository: e.target.value })} />
              ) : repo.url ? (
                <a className="td-repo-link" href={repo.url} target="_blank" rel="noreferrer">{repo.type ? <Icon name={repo.type === 'github' ? 'github' : 'link'} className="td-repo-icon" /> : null}{script.repository}</a>
              ) : script.repository}
            </LabeledRow>
            <LabeledRow label={inEdit('source') ? 'COMMIT' : FLAG_NAMES[type]}>
              {inEdit('source') ? (
                <div className="td-commit-edit">
                  <select className="td-select" data-id="commitDropdownButton" value={source.scriptType} onChange={(e) => setSource({ ...source, scriptType: optionOf(SCRIPT_TYPES, e.target.value, 'branch') })}>
                    <option value="version_num">Commit Id</option>
                    <option value="tag">Tag name</option>
                    <option value="branch">Branch</option>
                  </select>
                  <input
                    className="td-input"
                    placeholder={PLACEHOLDERS[source.scriptType]}
                    value={source[source.scriptType]}
                    onChange={(e) => setSource({ ...source, [source.scriptType]: e.target.value })}
                  />
                </div>
              ) : (
                <>
                  {type === 'version_num' ? <>{script.version_num}{script.branch ? ` (in branch ${script.branch})` : ''}</> : null}
                  {type === 'branch' && script.branch ? `Latest in branch ${script.branch}` : null}
                  {type === 'tag' ? <>{script.tag}{script.version_num ? ` (commit id ${script.version_num})` : ''}</> : null}
                </>
              )}
            </LabeledRow>
            <LabeledRow label="SCRIPT PATH">
              {inEdit('source') ? <input className="td-input" data-id="scriptPathField" value={source.entry_point} onChange={(e) => setSource({ ...source, entry_point: e.target.value })} /> : script.entry_point}
            </LabeledRow>
            <LabeledRow label="WORKING DIRECTORY">
              {inEdit('source') ? <input className="td-input" data-id="workingDirField" value={source.working_dir} onChange={(e) => setSource({ ...source, working_dir: e.target.value })} /> : script.working_dir}
            </LabeledRow>
            <LabeledRow label="BINARY">
              {inEdit('source') ? <input className="td-input" data-id="binaryField" value={source.binary} onChange={(e) => setSource({ ...source, binary: e.target.value })} /> : (
                <span className="td-binary">
                  {script.binary}
                  {script.binary && !BINARY_RE.test(binaryName) ? <Icon name="alert-outline" className="td-warn" /> : null}
                </span>
              )}
            </LabeledRow>
          </div>
        </EditableSection>
      ) : null}

      {show('uncommitted changes') ? (
        <EditableSection
          className="td-grow"
          editable={editable}
          editing={false}
          hideEditButton={Boolean(script.diff)}
          onEdit={() => setDialog('diff')}
          onCancel={() => undefined}
          onSave={() => undefined}
          extraButtons={script.diff ? (
            <>
              <button type="button" className="td-btn td-btn--stroked" data-id="edit uncommitted changes" onClick={() => setDialog('diff')}>EDIT</button>
              <button type="button" className="td-btn td-btn--stroked" data-id="Discard Diffs" onClick={() => setDialog('discard')}>DISCARD DIFFS</button>
            </>
          ) : null}
        >
          {minimized ? <SectionHeader label="UNCOMMITTED CHANGES" /> : null}
          <ScrollTextarea value={script.diff} emptyMessage="No changes logged" />
        </EditableSection>
      ) : null}

      {show('python packages') ? (
        <EditableSection
          className="td-grow"
          editable={editable}
          editing={false}
          hideEditButton={requirementValue.trim().length > 0}
          onEdit={() => setDialog('packages')}
          onCancel={() => undefined}
          onSave={() => undefined}
          extraButtons={(
            <>
              {requirementValue.trim() && activeRequirement === 'pip' ? <button type="button" className="td-btn td-btn--stroked" data-id="Edit Installed Packages" onClick={() => setDialog('packages')}>EDIT</button> : null}
              <button type="button" className="td-btn td-btn--flat td-ms-auto" title="Reset python packages" data-id="Reset Python Packages" onClick={() => setDialog('reset-packages')}>
                RESET{requirementOptions.length > 1 ? ' ALL' : ''}
              </button>
            </>
          )}
        >
          <div className="td-requirements-header">
            {minimized ? <SectionHeader label="PYTHON PACKAGES" /> : null}
            {requirementOptions.length > 1 ? (
              <select className="td-select td-requirements-select" value={activeRequirement} onChange={(e) => setRequirement(e.target.value)}>
                {requirementOptions.map((key) => <option key={key} value={key}>{REQ_LABELS[key]}</option>)}
              </select>
            ) : null}
          </div>
          <ScrollTextarea
            value={requirementValue}
            emptyMessage={requirements.pip === '' || (Array.isArray(requirements.pip) && !requirements.pip.length) ? 'No packages will be installed' : 'Packages will be installed from repository requirements.txt'}
          />
        </EditableSection>
      ) : null}

      {show('container') ? (
        <EditableSection
          className="td-limit"
          editable={editable}
          editing={inEdit('container')}
          saving={save.isPending}
          onEdit={() => { setContainer({ image: task.container?.image ?? '', arguments: task.container?.arguments ?? '' }); setEditing('container'); }}
          onCancel={() => setEditing(null)}
          onSave={() => run({ container: { ...(task.container ?? {}), ...container } })}
        >
          <SectionHeader label="CONTAINER" />
          <LabeledRow label="IMAGE">
            {inEdit('container') ? <input className="td-input" data-id="imageFieldId" value={container.image} onChange={(e) => setContainer({ ...container, image: e.target.value })} /> : task.container?.image}
          </LabeledRow>
          <LabeledRow label="ARGUMENTS">
            {inEdit('container') ? <input className="td-input" data-id="argumentsFieldId" value={container.arguments} onChange={(e) => setContainer({ ...container, arguments: e.target.value })} /> : task.container?.arguments}
          </LabeledRow>
        </EditableSection>
      ) : null}

      {show('container') ? (
        <EditableSection
          className="td-grow td-shell"
          editable={editable && !task.container?.setup_shell_script}
          editing={false}
          onEdit={() => setDialog('shell')}
          onCancel={() => undefined}
          onSave={() => undefined}
          extraButtons={editable && task.container?.setup_shell_script ? (
            <>
              <button type="button" className="td-btn td-btn--stroked" onClick={() => setDialog('shell')}>EDIT</button>
              <button type="button" className="td-btn td-btn--stroked" onClick={() => setDialog('clear-shell')}>CLEAR</button>
            </>
          ) : null}
        >
          <SectionHeader label="SETUP SHELL SCRIPT" />
          <ScrollTextarea value={task.container?.setup_shell_script} emptyMessage="No changes logged" />
        </EditableSection>
      ) : null}

      {show('details') ? (
        <EditableSection
          className="td-limit"
          editable={editable}
          editing={inEdit('output')}
          saving={save.isPending}
          onEdit={() => { setDestination(task.output?.destination ?? ''); setEditing('output'); }}
          onCancel={() => setEditing(null)}
          onSave={() => run({ output_dest: destination })}
        >
          <SectionHeader label="OUTPUT" />
          <LabeledRow label="DESTINATION">
            {inEdit('output') ? <input className="td-input" data-id="destinationFieldId" value={destination} onChange={(e) => setDestination(e.target.value)} /> : task.output?.destination}
          </LabeledRow>
          <LabeledRow label="LOG LEVEL">INFO</LabeledRow>
        </EditableSection>
      ) : null}

      {dialog === 'diff' ? <TextEditModal title="EDIT UNCOMMITTED CHANGES" value={script.diff ?? ''} onClose={() => setDialog(null)} onSave={(diff) => run({ script: { diff } })} /> : null}
      {dialog === 'packages' ? (
        <TextEditModal
          title="EDIT PYTHON PACKAGES"
          value={requirementText(requirements.pip)}
          onClose={() => setDialog(null)}
          onSave={(pip) => run({ script: { requirements: { ...requirements, pip } } })}
        />
      ) : null}
      {dialog === 'shell' ? (
        <TextEditModal
          title="EDIT SETUP SHELL SCRIPT"
          value={task.container?.setup_shell_script ?? ''}
          onClose={() => setDialog(null)}
          onSave={(setup) => run({ container: { ...(task.container ?? {}), setup_shell_script: setup } })}
        />
      ) : null}
      {dialog === 'discard' ? (
        <ConfirmModal title="Discard diff" body="Uncommitted changes will be discarded" yes="Discard" no="Cancel" icon="al-ico-trash" onClose={() => setDialog(null)} onYes={() => run({ script: { diff: '' } })} />
      ) : null}
      {dialog === 'clear-shell' ? (
        <ConfirmModal title="Clear setup shell script" body="Are you sure you want to clear the entire contents of Setup shell script?" yes="Clear" no="Keep" icon="al-ico-trash" onClose={() => setDialog(null)} onYes={() => run({ container: { ...(task.container ?? {}), setup_shell_script: null } })} />
      ) : null}
      {dialog === 'reset-packages' ? (
        <ClearPackagesModal
          canReset={Boolean(requirements.org_pip || requirements.org_conda) && activeRequirement === 'pip'}
          onClose={() => setDialog(null)}
          onConfirm={(choice: ClearChoice) => {
            if (choice === 'reset') run({ script: { requirements: { ...requirements, ...(requirements.pip && requirements.org_pip ? { pip: requirements.org_pip } : {}) } } });
            else run({ script: { requirements: choice === 'dontInstall' ? { [activeRequirement]: '' } : {} } });
          }}
        />
      ) : null}
    </div>
  );

  if (minimized) return content;
  return (
    <div className="td-exec-side">
      <nav className="td-exec-side__nav">
        {LINKS.map((item) => (
          <button type="button" key={item} className={`td-exec-side__link ${item === link ? 'is-selected' : ''}`} onClick={() => setLink(item)}>{item.toUpperCase()}</button>
        ))}
      </nav>
      <div className="td-exec-side__content">{content}</div>
    </div>
  );
}

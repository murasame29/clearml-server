import { useState } from 'react';
import { Link } from 'react-router-dom';
import { routes } from '../../lib/routes';
import { formatRunTime, formatTime, isExample, tasksEdit, useTaskMutation } from './api';
import type { TaskFull } from './api';
import { EditableSection, LabeledRow, SectionHeader } from './widgets';

const NA = ({ children }: { children?: React.ReactNode }) => (children === undefined || children === null || children === '' ? <span className="td-na">N/A</span> : <>{children}</>);

/** Task info tab. */
export function InfoTab({ task }: { task: TaskFull }) {
  const example = isExample(task);
  const [editing, setEditing] = useState(false);
  const [text, setText] = useState('');
  const mutation = useTaskMutation(task.id, (comment: string) => tasksEdit(task.id, { comment }));
  const queue = task.execution?.queue;
  const runtime = Object.entries(task.runtime ?? {}).filter(([, value]) => typeof value !== 'object');

  return (
    <div className="td-info">
      <EditableSection
        className="td-grow"
        editable={!example}
        editing={editing}
        saving={mutation.isPending}
        onEdit={() => { setText(task.comment ?? ''); setEditing(true); }}
        onCancel={() => setEditing(false)}
        onSave={() => mutation.mutate(text, { onSuccess: () => setEditing(false) })}
      >
        <SectionHeader label="DESCRIPTION:" />
        <textarea
          rows={4}
          className="td-description"
          data-id="descriptionTextField"
          readOnly={!editing}
          value={editing ? text : task.comment ?? ''}
          onChange={(event) => setText(event.target.value)}
        />
      </EditableSection>
      <EditableSection className="td-section" editable={false} editing={false} onEdit={() => undefined} onCancel={() => undefined} onSave={() => undefined}>
        <SectionHeader label="TASK DETAILS" />
        <LabeledRow label="ARCHIVED:">{task.system_tags?.includes('archived') ? 'Yes' : 'No'}</LabeledRow>
        <LabeledRow label="CHANGED AT:"><NA>{formatTime(task.status_changed)}</NA></LabeledRow>
        <LabeledRow label="LAST ITERATION:"><NA>{task.last_iteration}</NA></LabeledRow>
        <LabeledRow label="STATUS MESSAGE:"><NA>{task.status_message}</NA></LabeledRow>
        <LabeledRow label="STATUS REASON:"><NA>{task.status_reason}</NA></LabeledRow>
        <LabeledRow label="CREATED AT:"><NA>{formatTime(task.created)}</NA></LabeledRow>
        <LabeledRow label="STARTED AT:"><NA>{formatTime(task.started)}</NA></LabeledRow>
        <LabeledRow label="LAST UPDATED AT:"><NA>{formatTime(task.last_update)}</NA></LabeledRow>
        <LabeledRow label="COMPLETED AT:"><NA>{formatTime(task.completed)}</NA></LabeledRow>
        <LabeledRow label="RUN TIME:"><NA>{formatRunTime(task.active_duration)}</NA></LabeledRow>
        <LabeledRow label="QUEUE:">
          {queue?.name ? <Link to={`${routes.queues()}?id=${queue.id}`}>{queue.display_name || queue.name}</Link> : <NA />}
        </LabeledRow>
        <LabeledRow label="WORKER:">
          {task.last_worker ? <Link to={`${routes.workers()}?id=${encodeURIComponent(task.last_worker)}`}>{task.last_worker}</Link> : <NA />}
        </LabeledRow>
        <LabeledRow label="CREATED BY:"><NA>{task.user?.name}</NA></LabeledRow>
        <LabeledRow label="PARENT TASK:">
          {task.parent?.id ? (
            <span className="td-parent">
              <Link to={routes.task(task.parent.id, '*')} target="_blank">{task.parent.name ?? task.parent.id}</Link>
              <button type="button" className="td-icon-btn td-icon-btn--sm" title="Copy parent task ID to clipboard" onClick={() => void navigator.clipboard?.writeText(task.parent?.id ?? '')}><i className="al-icon al-ico-copy-to-clipboard" /></button>
            </span>
          ) : <NA />}
        </LabeledRow>
        <LabeledRow label="PROJECT:"><NA>{task.project?.name}</NA></LabeledRow>
        <LabeledRow label="ID:"><NA>{task.id}</NA></LabeledRow>
        {runtime.map(([key, value]) => <LabeledRow key={key} label={key}>{String(value)}</LabeledRow>)}
      </EditableSection>
    </div>
  );
}

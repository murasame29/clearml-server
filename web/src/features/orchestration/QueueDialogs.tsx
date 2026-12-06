import { useEffect, useMemo, useRef, useState, useTransition } from 'react';
import { useQuery } from '@tanstack/react-query';
import { Button, Modal } from '../../components/ui';
import { api } from '../../lib/api';
import { fetchQueueNames, type QueueRow } from './model';
import { errorMessage, showToast } from './toast';
import { containsTarget } from '../../lib/dom';

const trimmedLength = (value: string) => value.trim().length;

/** Dialog to create or rename a queue. */
export function QueueFormDialog({ queue, onClose, onDone }: { queue?: QueueRow; onClose: () => void; onDone: () => void }) {
  const isEdit = !!queue;
  const [name, setName] = useState(queue?.name ?? '');
  const [displayName, setDisplayName] = useState(queue?.display_name ?? '');
  const [touched, setTouched] = useState({ name: false, display: false });
  const [dirty, setDirty] = useState(false);
  const [saving, startSaving] = useTransition();
  const queues = useQuery({ queryKey: ['orch-queue-names'], queryFn: fetchQueueNames });
  const names = useMemo(() => (queues.data ?? []).map((q) => q.name).filter((n) => n !== queue?.name), [queues.data, queue]);

  const nameError = !name
    ? 'Required'
    : trimmedLength(name) < 3
      ? (name.length > 0 && trimmedLength(name) === 0 ? "Queue name can't contain only spaces" : 'Name should contain at least 3 characters')
      : names.includes(name) ? 'Name should be unique' : '';
  const displayError = displayName && trimmedLength(displayName) < 3
    ? 'Display name should contain at least 3 characters'
    : displayName && names.includes(displayName) ? "Display name shouldn't use an existing queue name" : '';
  const invalid = !!nameError || !!displayError;

  const submit = () => startSaving(async () => {
    if (invalid || saving) return;
    try {
      if (isEdit) await api('queues.update', { queue: queue.id, name, display_name: displayName || null });
      else await api('queues.create', { name, display_name: displayName || null });
      showToast('success', isEdit ? 'Queue Updated Successfully' : 'Queue Created Successfully');
      onDone();
    } catch (error) {
      showToast('error', `${isEdit ? 'Queue Update Failed' : 'Queue Created Failed'}: ${errorMessage(error)}`);
    }
  });

  return (
    <Modal
      title={isEdit ? 'UPDATE QUEUE' : 'NEW QUEUE'}
      iconClass="al-ico-queues"
      onClose={onClose}
      width={530}
      actions={(
        <div className="orch-dialog-buttons">
          <Button className="btn--flat" variant="primary" disabled={invalid || saving || (isEdit && !dirty)} onClick={() => void submit()}>{isEdit ? 'UPDATE' : 'CREATE'}</Button>
        </div>
      )}
    >
      <form className="orch-form" onSubmit={(event) => { event.preventDefault(); void submit(); }}>
        <label className={`orch-field${touched.name && nameError ? ' invalid' : ''}`}>
          <span>Name*</span>
          <input autoFocus value={name} onChange={(event) => { setName(event.target.value); setDirty(true); setTouched((t) => ({ ...t, name: true })); }} onBlur={() => setTouched((t) => ({ ...t, name: true }))} />
          {touched.name && nameError ? <em className="orch-field__error">{nameError}</em> : null}
        </label>
        <label className={`orch-field${touched.display && displayError ? ' invalid' : ''}`}>
          <span>Display Name</span>
          <input value={displayName} onChange={(event) => { setDisplayName(event.target.value); setDirty(true); setTouched((t) => ({ ...t, display: true })); }} onBlur={() => setTouched((t) => ({ ...t, display: true }))} />
          {touched.display && displayError ? <em className="orch-field__error">{displayError}</em> : null}
        </label>
      </form>
    </Modal>
  );
}

/** Dialog to choose the queue a task is moved to. */
export function SelectQueueDialog({ taskName, excludeQueueId, onClose, onSelect }: { taskName?: string; excludeQueueId?: string; onClose: () => void; onSelect: (queue: QueueRow) => void }) {
  const queues = useQuery({ queryKey: ['orch-queue-select'], queryFn: fetchQueueNames });
  const [text, setText] = useState('');
  const [selected, setSelected] = useState<QueueRow | null>(null);
  const [open, setOpen] = useState(false);
  const wrapRef = useRef<HTMLDivElement>(null);
  const options = useMemo(() => {
    const query = text.trim().toLowerCase();
    return (queues.data ?? []).filter((q) => q.id !== excludeQueueId && (!query || q.caption.toLowerCase().includes(query) || q.name.toLowerCase().includes(query)));
  }, [queues.data, text, excludeQueueId]);

  useEffect(() => {
    const close = (event: Event) => { if (!containsTarget(wrapRef.current, event.target)) setOpen(false); };
    document.addEventListener('pointerdown', close);
    return () => document.removeEventListener('pointerdown', close);
  }, []);

  const short = taskName && taskName.length > 80 ? `${taskName.slice(0, 77)}...` : taskName;
  return (
    <Modal
      title="Enqueue Task"
      iconClass="al-ico-enqueue"
      onClose={onClose}
      width={500}
      actions={(
        <div className="orch-dialog-buttons">
          <Button className="btn--stroked" variant="outlined" onClick={onClose}>CANCEL</Button>
          <Button className="btn--flat" variant="primary" disabled={!selected} onClick={() => selected && onSelect(selected)}>ENQUEUE</Button>
        </div>
      )}
    >
      <div className="orch-form">
        {short ? <p><b title={taskName}>{short}</b> will be scheduled for execution through the selected queue.</p> : null}
        <div className="orch-field-wrap" ref={wrapRef}>
          <label className="orch-field">
            <span>Queue</span>
            <input
              autoFocus
              role="combobox"
              aria-expanded={open}
              value={text}
              onFocus={() => setOpen(true)}
              onChange={(event) => { setText(event.target.value); setSelected(null); setOpen(true); }}
            />
          </label>
          {open && options.length > 0 ? (
            <ul className="orch-autocomplete" role="listbox">
              {options.map((option) => (
                <li key={option.id} role="option" aria-selected={selected?.id === option.id} title={option.display_name ? `${option.display_name} (${option.name})` : option.name}
                  onClick={() => { setSelected(option); setText(option.caption); setOpen(false); }}>{option.caption}</li>
              ))}
            </ul>
          ) : null}
        </div>
      </div>
    </Modal>
  );
}

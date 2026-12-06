import { useEffect, useRef, useState } from 'react';
import type { ReactNode } from 'react';
import { Modal } from '../../components/ui';
import { useUnsavedChangesGuard } from '../app/leaveGuard';

/** Icon from the official icon font. */
export function Icon({ name, className = '' }: { name: string; className?: string }) {
  return <i className={`al-icon al-ico-${name} ${className}`} aria-hidden="true" />;
}

/** Icon-only button. */
export function IconButton({ icon, title, onClick, className = '', disabled, dataId }: {
  icon: string; title?: string; onClick?: () => void; className?: string; disabled?: boolean; dataId?: string;
}) {
  return (
    <button type="button" className={`td-icon-btn ${className}`} title={title} aria-label={title} onClick={onClick} disabled={disabled} data-id={dataId}>
      <Icon name={icon} />
    </button>
  );
}

/** Section title with optional actions. */
export function SectionHeader({ label }: { label: string }) {
  return <div className="td-section-header">{label}</div>;
}

/** Label and value row. */
export function LabeledRow({ label, children }: { label: string; children?: ReactNode }) {
  return (
    <div className="td-row">
      <div className="td-row__label">{label}</div>
      <div className="td-row__content">{children}</div>
    </div>
  );
}

/** Shortened id that copies the full id on click. */
export function IdBadge({ id }: { id: string }) {
  const [copied, setCopied] = useState(false);
  return (
    <button
      type="button"
      className="td-id-badge"
      title={copied ? 'Copied to clipboard' : `ID: ${id} (click to copy)`}
      onClick={() => {
        void navigator.clipboard?.writeText(id);
        setCopied(true);
        window.setTimeout(() => setCopied(false), 1500);
      }}
    >
      <svg width="22" height="18" viewBox="0 0 22 18" aria-hidden="true">
        <rect width="22" height="18" rx="4" fill="#0060a7" />
        <path d="M6 5h1.6v8H6zM9.4 5h2.4c2 0 3.2 1.4 3.2 4s-1.2 4-3.2 4H9.4zm1.6 1.4v5.2h.7c1 0 1.7-.8 1.7-2.6s-.7-2.6-1.7-2.6z" fill="#fff" />
      </svg>
      <span className="td-id-badge__hash">{id.slice(0, 8)}<span>...</span></span>
    </button>
  );
}

type EditableProps = {
  editable?: boolean;
  editing: boolean;
  onEdit: () => void;
  onCancel: () => void;
  onSave: () => void;
  saving?: boolean;
  disableSave?: boolean;
  hideEditButton?: boolean;
  extraButtons?: ReactNode;
  className?: string;
  children: ReactNode;
};

/** Mirrors sm-editable-section: hover EDIT button, dashed edit mode with CANCEL / SAVE. */
export function EditableSection({ editable = true, editing, onEdit, onCancel, onSave, saving, disableSave, hideEditButton, extraButtons, className = '', children }: EditableProps) {
  useUnsavedChangesGuard(editing, onCancel);
  return (
    <div
      className={`td-editable ${editing ? 'td-editable--edit' : ''} ${className}`}
      onDoubleClick={() => { if (editable && !editing && !hideEditButton) onEdit(); }}
    >
      {editable && !editing ? (
        <div className="td-editable__tools">
          {!hideEditButton ? <button type="button" className="td-btn td-btn--flat" data-id="editSectionButton" onClick={onEdit}>EDIT</button> : null}
          {extraButtons}
        </div>
      ) : null}
      {children}
      {editing ? (
        <div className="td-editable__actions">
          <button type="button" className="td-btn td-btn--stroked" data-id="CancelButton" onClick={onCancel}>CANCEL</button>
          <button type="button" className="td-btn td-btn--flat" data-id="SaveButton" disabled={disableSave || saving} onClick={onSave}>SAVE</button>
        </div>
      ) : null}
    </div>
  );
}

/** Read-only scrollable text block. */
export function ScrollTextarea({ value, editable, onChange, emptyMessage = 'No changes logged', children }: {
  value?: string; editable?: boolean; onChange?: (value: string) => void; emptyMessage?: string; children?: ReactNode;
}) {
  const hasValue = Boolean(value);
  return (
    <div className="td-scroll-textarea">
      {children ? <div className="td-scroll-textarea__buttons">{children}</div> : null}
      {hasValue || editable ? (
        <textarea
          className="td-code-textarea"
          readOnly={!editable}
          spellCheck={false}
          value={value ?? ''}
          onChange={(event) => onChange?.(event.target.value)}
        />
      ) : <div className="td-no-changes">{emptyMessage}</div>}
    </div>
  );
}

/** Confirmation dialog. */
export function ConfirmModal({ title, body, yes, no = 'Cancel', icon, onYes, onClose }: {
  title: string; body: ReactNode; yes: string; no?: string; icon?: string; onYes: () => void; onClose: () => void;
}) {
  return (
    <Modal title={title} onClose={onClose} iconClass={icon} actions={(
      <>
        <button type="button" className="td-btn td-btn--stroked" onClick={onClose}>{no}</button>
        <button type="button" className="td-btn td-btn--flat" onClick={() => { onYes(); onClose(); }}>{yes}</button>
      </>
    )}>
      <div className="td-confirm">{icon ? <Icon name={icon} className="td-confirm__icon" /> : null}<div>{body}</div></div>
    </Modal>
  );
}

/** Ref that always holds the latest value. */
export function useStable<T>(value: T) {
  const ref = useRef(value);
  useEffect(() => { ref.current = value; });
  return ref;
}

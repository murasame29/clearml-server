import { useState } from 'react';
import { Modal } from '../../components/ui';

/** Dialog to edit a text field. */
export function TextEditModal({ title, value, readOnly, onSave, onClose }: {
  title: string; value: string; readOnly?: boolean; onSave?: (value: string) => void; onClose: () => void;
}) {
  const [text, setText] = useState(value);
  return (
    <Modal
      title={title}
      onClose={onClose}
      width={900}
      actions={readOnly ? (
        <button type="button" className="td-btn td-btn--flat" onClick={onClose}>CLOSE</button>
      ) : (
        <>
          <button type="button" className="td-btn td-btn--stroked" onClick={onClose}>CANCEL</button>
          <button type="button" className="td-btn td-btn--flat" data-id="SaveButton" onClick={() => { onSave?.(text); onClose(); }}>SAVE</button>
        </>
      )}
    >
      <textarea className="td-code-textarea td-code-textarea--modal" readOnly={readOnly} spellCheck={false} value={text} onChange={(event) => setText(event.target.value)} />
    </Modal>
  );
}

export type ClearChoice = 'reset' | 'dontInstall' | 'repoRequirements';

/** Confirmation to clear the installed packages. */
export function ClearPackagesModal({ canReset, onConfirm, onClose }: { canReset: boolean; onConfirm: (choice: ClearChoice) => void; onClose: () => void }) {
  const [choice, setChoice] = useState<ClearChoice>(canReset ? 'reset' : 'dontInstall');
  const options: { value: ClearChoice; label: string; hidden?: boolean }[] = [
    { value: 'reset', label: 'Reset to the originally recorded packages', hidden: !canReset },
    { value: 'dontInstall', label: "Don't install any packages" },
    { value: 'repoRequirements', label: "Install packages from the repository's requirements.txt" },
  ];
  return (
    <Modal
      title="Reset python packages"
      iconClass="al-ico-reset"
      onClose={onClose}
      actions={(
        <>
          <button type="button" className="td-btn td-btn--stroked" onClick={onClose}>CANCEL</button>
          <button type="button" className="td-btn td-btn--flat" onClick={() => { onConfirm(choice); onClose(); }}>RESET</button>
        </>
      )}
    >
      <div className="td-radio-list">
        {options.filter((option) => !option.hidden).map((option) => (
          <label key={option.value}><input type="radio" name="clear-packages" checked={choice === option.value} onChange={() => setChoice(option.value)} />{option.label}</label>
        ))}
      </div>
    </Modal>
  );
}

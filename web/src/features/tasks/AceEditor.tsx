import ace from 'ace-builds';
import 'ace-builds/src-noconflict/mode-python';
import 'ace-builds/src-noconflict/mode-sh';
import 'ace-builds/src-noconflict/theme-github_light_default';
import 'ace-builds/src-noconflict/theme-github_dark';
import 'ace-builds/src-noconflict/ext-language_tools';
import 'ace-builds/src-noconflict/snippets/python';
import 'ace-builds/src-noconflict/snippets/sh';
import 'ace-builds/src-noconflict/ext-searchbox';
import { useEffect, useEffectEvent, useRef } from 'react';
import type { Ace } from 'ace-builds';

type Props = {
  code: string;
  mode: 'python' | 'sh';
  onChange: (code: string) => void;
  startPosition?: { row: number; column: number };
  readonly?: boolean;
  placeholder?: string;
  showSearchButton?: boolean;
};

const isDark = () => document.documentElement.getAttribute('data-theme') !== 'light';
const themeName = () => (isDark() ? 'ace/theme/github_dark' : 'ace/theme/github_light_default');

// Same options as the official sm-code-editor (webapp-common/shared/ui-components/data/code-editor).
/** Ace code editor with the options of the official sm-code-editor. */
export function AceEditor({ code, mode, onChange, startPosition, readonly = false, placeholder, showSearchButton = true }: Props) {
  const wrapper = useRef<HTMLDivElement>(null);
  const host = useRef<HTMLDivElement>(null);
  const editor = useRef<Ace.Editor | null>(null);
  const onChangeRef = useRef(onChange);
  onChangeRef.current = onChange;
  const setting = useRef(false);

  const createEditor = useEffectEvent(() => {
    if (!host.current) return undefined;
    const instance = ace.edit(host.current);
    editor.current = instance;
    instance.setOptions({
      readOnly: readonly,
      highlightGutterLine: !readonly,
      placeholder,
      showLineNumbers: false,
      showGutter: false,
      fontFamily: 'SFMono-Regular, Menlo, Monaco, Consolas, Liberation Mono, Courier New, monospace',
      fontSize: 13,
      highlightActiveLine: true,
      highlightSelectedWord: false,
      showPrintMargin: false,
      useWorker: true,
      enableBasicAutocompletion: true,
      enableLiveAutocompletion: true,
      enableSnippets: true,
    });
    instance.renderer.setScrollMargin(12, 12, 12, 12);
    instance.renderer.setPadding(24);
    instance.session.setMode(`ace/mode/${mode}`);
    instance.setTheme(themeName());
    setting.current = true;
    instance.session.setValue(code);
    setting.current = false;
    if (readonly) instance.renderer.hideCursor();
    instance.session.on('change', () => {
      if (setting.current) return;
      const popup = document.querySelector('.ace_autocomplete');
      if (popup && wrapper.current && popup.parentElement !== wrapper.current) wrapper.current.appendChild(popup);
      onChangeRef.current(instance.session.getValue());
    });
    const onKeyUp = (event: KeyboardEvent) => {
      if (event.ctrlKey && event.code === 'KeyF') { event.stopPropagation(); instance.execCommand('find'); }
    };
    document.addEventListener('keyup', onKeyUp);
    if (startPosition) {
      window.setTimeout(() => {
        instance.moveCursorTo(startPosition.row, startPosition.column);
        instance.scrollToLine(startPosition.row, true, false, () => undefined);
      });
    }
    instance.focus();
    const observer = new MutationObserver(() => instance.setTheme(themeName()));
    observer.observe(document.documentElement, { attributes: true, attributeFilter: ['data-theme'] });
    return () => { document.removeEventListener('keyup', onKeyUp); observer.disconnect(); instance.destroy(); editor.current = null; };
  });
  // The editor is created once; code and mode changes are applied by the effects below.
  useEffect(() => createEditor(), []);

  useEffect(() => { editor.current?.session.setMode(`ace/mode/${mode}`); }, [mode]);
  return (
    <div className="tk-ace-wrapper" ref={wrapper}>
      {showSearchButton ? (
        <div className="tk-ace-buttons">
          <button type="button" className="tk-ace-button" title="Search (Ctrl + F)" onClick={() => editor.current?.execCommand('find')}>
            <span className="al-icon al-ico-search" data-id="searchButton" />
          </button>
        </div>
      ) : null}
      <div className={`tk-ace${readonly ? ' readonly' : ''}`} data-id="aceEditor" ref={host} />
    </div>
  );
}

import ace from 'ace-builds/src-noconflict/ace';
import 'ace-builds/src-noconflict/mode-python';
import 'ace-builds/src-noconflict/mode-sh';
import 'ace-builds/src-noconflict/theme-github_light_default';
import 'ace-builds/src-noconflict/theme-github_dark';
import 'ace-builds/src-noconflict/ext-language_tools';
import 'ace-builds/src-noconflict/ext-searchbox';
import { useEffect, useRef } from 'react';
import type { Ace } from 'ace-builds';

type Props = {
  code: string;
  mode: 'python' | 'sh';
  onChange: (code: string) => void;
  startPosition?: { row: number; column: number };
};

const isDark = () => document.documentElement.getAttribute('data-theme') !== 'light';
const themeName = () => (isDark() ? 'ace/theme/github_dark' : 'ace/theme/github_light_default');

// Same options as the official sm-code-editor (webapp-common/shared/ui-components/data/code-editor).
export function AceEditor({ code, mode, onChange, startPosition }: Props) {
  const host = useRef<HTMLDivElement>(null);
  const editor = useRef<Ace.Editor | null>(null);
  const onChangeRef = useRef(onChange);
  onChangeRef.current = onChange;
  const setting = useRef(false);

  useEffect(() => {
    if (!host.current) return undefined;
    const instance = ace.edit(host.current) as Ace.Editor;
    editor.current = instance;
    instance.setOptions({
      showLineNumbers: false,
      showGutter: false,
      fontFamily: 'SFMono-Regular, Menlo, Monaco, Consolas, Liberation Mono, Courier New, monospace',
      fontSize: 13,
      highlightActiveLine: true,
      highlightSelectedWord: false,
      showPrintMargin: false,
      useWorker: false,
      enableBasicAutocompletion: true,
      enableLiveAutocompletion: true,
    });
    instance.renderer.setScrollMargin(12, 12, 12, 12);
    instance.renderer.setPadding(24);
    instance.session.setMode(`ace/mode/${mode}`);
    instance.setTheme(themeName());
    setting.current = true;
    instance.session.setValue(code);
    setting.current = false;
    instance.session.on('change', () => { if (!setting.current) onChangeRef.current(instance.session.getValue()); });
    if (startPosition) {
      window.setTimeout(() => {
        instance.moveCursorTo(startPosition.row, startPosition.column);
        instance.scrollToLine(startPosition.row, true, false, () => undefined);
      });
    }
    instance.focus();
    const observer = new MutationObserver(() => instance.setTheme(themeName()));
    observer.observe(document.documentElement, { attributes: true, attributeFilter: ['data-theme'] });
    return () => { observer.disconnect(); instance.destroy(); editor.current = null; };
  // The editor is created once; code and mode changes are applied by the effects below.
  // eslint-disable-next-line react-hooks/exhaustive-deps
  }, []);

  useEffect(() => { editor.current?.session.setMode(`ace/mode/${mode}`); }, [mode]);
  return <div className="tk-ace" data-id="aceEditor" ref={host} />;
}

import { useEffect, useEffectEvent, useMemo, useRef, useState, type ReactNode } from 'react';
import { useUnsavedChangesGuard } from '../app/leaveGuard';
import DOMPurify from 'dompurify';
import { marked } from 'marked';
import ace from 'ace-builds';
import 'ace-builds/src-noconflict/mode-markdown';
import 'ace-builds/src-noconflict/theme-github_dark';
import 'ace-builds/src-noconflict/theme-github_light_default';
import { Button, Modal } from '../../components/ui';
import '../projects/projects.css';
import './reports.css';

const WIDGET_ORIGIN = `${window.location.origin}/widgets/`;

DOMPurify.addHook('uponSanitizeElement', (node, data) => {
  if (data.tagName === 'iframe' && node instanceof HTMLIFrameElement && !node.src.startsWith(WIDGET_ORIGIN)) node.src = '';
  return node;
});

/** Renders report markdown to sanitized HTML. */
export function renderMarkdown(markdown: string): string {
  const html = marked.parser(marked.lexer(markdown));
  return DOMPurify.sanitize(html, {
    ADD_TAGS: ['iframe'],
    ADD_ATTR: ['allow', 'allowfullscreen', 'frameborder', 'scrolling'],
    FORBID_ATTR: ['action'],
  });
}

/** Rendered report markdown. */
export function MarkdownPreview({ markdown, blockUserScripts }: { markdown: string; blockUserScripts?: boolean }) {
  const html = useMemo(() => (blockUserScripts ? '' : renderMarkdown(markdown)), [markdown, blockUserScripts]);
  if (blockUserScripts) {
    return (
      <div className="pr-md__blocked">
        <div>Preview not available because 3rd party scripts are blocked.</div>
        <div>You can enable it in under <a href="/settings/webapp-configuration">User Preferences</a>.</div>
      </div>
    );
  }
  return <div className="pr-md__preview-panel" dangerouslySetInnerHTML={{ __html: html }} />;
}

type AceApi = ReturnType<typeof ace.edit>;

function AceEditor({ value, onChange, onReady }: { value: string; onChange: (value: string) => void; onReady: (editor: AceApi) => void }) {
  const host = useRef<HTMLDivElement>(null);
  const editor = useRef<AceApi | null>(null);
  const change = useRef(onChange);
  change.current = onChange;
  const createEditor = useEffectEvent(() => {
    if (!host.current) return undefined;
    const instance = ace.edit(host.current);
    const dark = () => document.documentElement.getAttribute('data-theme') === 'dark';
    const applyTheme = () => instance.setTheme(dark() ? 'ace/theme/github_dark' : 'ace/theme/github_light_default');
    instance.session.setMode('ace/mode/markdown');
    instance.session.setUseWorker(false);
    instance.session.setUseWrapMode(true);
    instance.setShowPrintMargin(false);
    instance.container.style.lineHeight = '1.8em';
    instance.setValue(value, -1);
    applyTheme();
    instance.textInput.getElement().setAttribute('aria-label', 'Markdown content');
    instance.on('change', () => change.current(instance.getValue()));
    const observer = new MutationObserver(applyTheme);
    observer.observe(document.documentElement, { attributes: true, attributeFilter: ['data-theme'] });
    editor.current = instance;
    onReady(instance);
    instance.focus();
    return () => { observer.disconnect(); instance.destroy(); editor.current = null; };
  });
  // The editor is created once with the initial value; later values are applied by the effect below.
  useEffect(() => createEditor(), []);
  useEffect(() => {
    if (editor.current && editor.current.getValue() !== value) editor.current.setValue(value, -1);
  }, [value]);
  return <div ref={host} className="pr-md__editor" />;
}

const CHEAT_SHEET: Array<[string, string]> = [
  ['# Heading 1', 'Heading 1'],
  ['## Heading 2', 'Heading 2'],
  ['**bold**', 'Bold text'],
  ['*italic*', 'Italic text'],
  ['~~strike~~', 'Strikethrough'],
  ['[title](https://example.com)', 'Link'],
  ['![alt](https://example.com/image.png)', 'Image'],
  ['- item', 'Bulleted list'],
  ['1. item', 'Numbered list'],
  ['> quote', 'Block quote'],
  ['`inline code`', 'Inline code'],
  ['```\ncode block\n```', 'Code block'],
  ['| a | b |\n|---|---|\n| 1 | 2 |', 'Table'],
  ['---', 'Horizontal rule'],
];

function CheatSheetDialog({ onClose }: { onClose: () => void }) {
  return (
    <Modal title="MARKDOWN CHEAT SHEET" iconClass="al-ico-markdown" width={720} onClose={onClose}>
      <table className="pr-cheat">
        <thead><tr><th>Markdown</th><th>Result</th></tr></thead>
        <tbody>
          {CHEAT_SHEET.map(([code, label]) => (
            <tr key={label}><td><pre>{code}</pre></td><td>{label}</td></tr>
          ))}
        </tbody>
      </table>
    </Modal>
  );
}

type Insert = { before: string; after?: string; placeholder?: string; block?: boolean };

const TOOLBAR: Array<{ icon: string; title: string; insert: Insert }> = [
  { icon: 'al-ico-bold', title: 'Bold', insert: { before: '**', after: '**', placeholder: 'bold text' } },
  { icon: 'al-ico-italic', title: 'Italic', insert: { before: '*', after: '*', placeholder: 'italic text' } },
  { icon: 'al-ico-heading', title: 'Heading', insert: { before: '## ', placeholder: 'Heading', block: true } },
  { icon: 'al-ico-quote', title: 'Quote', insert: { before: '> ', placeholder: 'quote', block: true } },
  { icon: 'al-ico-list-bulleted', title: 'Bulleted list', insert: { before: '- ', placeholder: 'item', block: true } },
  { icon: 'al-ico-list-numbered', title: 'Numbered list', insert: { before: '1. ', placeholder: 'item', block: true } },
  { icon: 'al-ico-link', title: 'Link', insert: { before: '[', after: '](https://)', placeholder: 'title' } },
  { icon: 'al-ico-code', title: 'Code', insert: { before: '```\n', after: '\n```', placeholder: 'code', block: true } },
];

export type UploadResult = { name: string; url: string; isImg: boolean };

/** Report markdown editor with live preview and uploads. */
export function MarkdownEditor({
  data,
  readOnly,
  blockUserScripts,
  onSave,
  onEditModeChange,
  onDirtyChange,
  noData,
  upload,
  resources,
  onDeleteResource,
  onImageMenuOpened,
  expandable,
  onExpandChange,
  forceEdit,
  fillHeight,
}: {
  data: string;
  readOnly?: boolean;
  blockUserScripts?: boolean;
  onSave: (markdown: string) => void | Promise<void>;
  onEditModeChange?: (editing: boolean) => void;
  onDirtyChange?: (dirty: boolean) => void;
  noData?: (startEditing: () => void) => ReactNode;
  upload?: (files: FileList) => Promise<UploadResult[]>;
  resources?: Array<{ url: string; unused: boolean }>;
  onDeleteResource?: (url: string) => void;
  onImageMenuOpened?: (markdown: string) => void;
  expandable?: boolean;
  onExpandChange?: (expanded: boolean) => void;
  forceEdit?: boolean;
  fillHeight?: boolean;
}) {
  const [editing, setEditing] = useState(false);
  const [value, setValue] = useState(data);
  const [expanded, setExpanded] = useState(false);
  const [showEditor, setShowEditor] = useState(true);
  const [cheat, setCheat] = useState(false);
  const [imageMenu, setImageMenu] = useState(false);
  const aceRef = useRef<AceApi | null>(null);
  const fileInput = useRef<HTMLInputElement>(null);
  const [narrow, setNarrow] = useState(window.innerWidth <= 990);

  useEffect(() => {
    const onResize = () => setNarrow(window.innerWidth <= 990);
    window.addEventListener('resize', onResize);
    return () => window.removeEventListener('resize', onResize);
  }, []);

  useEffect(() => { if (!editing) setValue(data); }, [data, editing]);

  const dirty = editing && value !== data;
  const duplicateNames = useMemo(() => {
    const names = Array.from(value.matchAll(/<iframe[^>]*?name=(["'])?((?:.(?!\1|>))*.?)\1?/g)).map((m) => m[2]);
    return new Set(names).size !== names.length;
  }, [value]);

  useUnsavedChangesGuard(dirty);
  useEffect(() => { onDirtyChange?.(dirty); }, [dirty, onDirtyChange]);
  useEffect(() => {
    if (!dirty) return undefined;
    const handler = (event: BeforeUnloadEvent) => { event.preventDefault(); };
    window.addEventListener('beforeunload', handler);
    return () => window.removeEventListener('beforeunload', handler);
  }, [dirty]);

  const setEditMode = (next: boolean) => {
    setEditing(next);
    onEditModeChange?.(next);
  };
  const startEditing = () => { setValue(data); setEditMode(true); };
  const cancel = () => { setValue(data); setEditMode(false); };
  const save = async () => {
    await onSave(value);
    setEditMode(false);
  };

  const startForcedEdit = useEffectEvent(() => { if (!editing && !readOnly) startEditing(); });
  useEffect(() => { if (forceEdit) startForcedEdit(); }, [forceEdit]);

  const insertText = (insert: Insert) => {
    const el = aceRef.current;
    if (!el) return;
    const selected = el.getSelectedText() || insert.placeholder || '';
    const cursor = el.getCursorPosition();
    const prefix = insert.block && cursor.column > 0 ? '\n' : '';
    el.insert(`${prefix}${insert.before}${selected}${insert.after ?? ''}`);
    el.focus();
  };

  const insertImage = (url: string) => insertText({ before: `![image](${url})`, placeholder: '' });
  const uploadFiles = async (files: FileList | null) => {
    if (!files || !upload || files.length === 0) return;
    try {
      const results = await upload(files);
      results.forEach((result) => insertText({ before: `![${result.name}](${result.url})`, placeholder: '' }));
    } catch {
      // the caller reports upload errors
    }
  };

  if (!data && !editing) {
    return <div className="pr-md pr-md--empty">{noData?.(startEditing)}</div>;
  }

  const editorHidden = narrow && editing && !showEditor;
  const previewHidden = narrow && editing && showEditor;

  return (
    <div className={`pr-md${editing ? ' pr-md--edit' : ''}${expanded ? ' pr-md--expanded' : ''}${fillHeight ? ' pr-md--fill' : ''}`}>
      <div className={`pr-md__content${editing ? ' pr-md__content--edit' : ''}${dirty ? ' pr-md__content--dirty' : ''}`}>
        {!editing ? (
          <div className="pr-md__actions">
            {expandable ? (
              <button type="button" className="pr-md__expand btn btn--outlined" title={expanded ? 'Minimize view' : 'Expand view'} data-id="expandMinimizeButton" onClick={() => { setExpanded((value) => { onExpandChange?.(!value); return !value; }); }}>
                <span className={`al-icon ${expanded ? 'al-ico-hor-minimize' : 'al-ico-hor-expand'}`} />
              </button>
            ) : null}
            {!readOnly ? <Button variant="outlined" data-id="editReportButton" onClick={startEditing}>EDIT</Button> : null}
          </div>
        ) : null}
        {editing && narrow ? (
          <button type="button" className="pr-md__preview-toggle" onClick={() => setShowEditor((v) => !v)}>{showEditor ? 'PREVIEW' : 'EDIT'}</button>
        ) : null}
        {editing ? (
          <div className="pr-md__panes">
            <div className="pr-md__pane pr-md__pane--editor" style={{ display: editorHidden ? 'none' : undefined }}>
              <div className="pr-md__toolbar">
                {TOOLBAR.map((item) => (
                  <button key={item.title} type="button" title={item.title} aria-label={item.title} onClick={() => insertText(item.insert)}>
                    <span className={`al-icon ${item.icon}`} />
                  </button>
                ))}
                {upload ? (
                  <>
                    <input ref={fileInput} type="file" accept=".jpg,.jpeg,.png,.webm" multiple hidden onChange={(event) => { void uploadFiles(event.target.files); event.target.value = ''; }} />
                    <div className="pr-md__image-menu">
                      <button
                        type="button"
                        title="Image resources"
                        data-id="imageResourcesButton"
                        onClick={() => { setImageMenu((open) => { if (!open) onImageMenuOpened?.(value); return !open; }); }}
                      >
                        <span className="al-icon al-ico-image" /><span className="al-icon al-ico-dropdown-arrow" />
                      </button>
                      {imageMenu ? (
                        <div className="pr-md__image-panel">
                          <button type="button" className="pr-md__image-item" data-id="uploadImageButton" onClick={() => { fileInput.current?.click(); setImageMenu(false); }}>
                            <span className="al-icon al-ico-upload" />Upload Image
                          </button>
                          <hr />
                          {(resources?.length ?? 0) > 0 ? resources?.map((resource) => (
                            <div className="pr-md__image-item" key={resource.url}>
                              <button type="button" className="pr-md__image-use" onClick={() => { insertImage(resource.url); setImageMenu(false); }}>
                                <span className={`al-icon ${resource.unused ? 'al-ico-broken-file' : 'al-ico-image'}`} />
                                <span className="pr-md__image-name">{decodeURIComponent(resource.url.split('/').at(-1) ?? resource.url)}</span>
                              </button>
                              <button type="button" className="pr-md__image-del" aria-label="Delete resource" onClick={() => onDeleteResource?.(resource.url)}><span className="al-icon al-ico-trash" /></button>
                            </div>
                          )) : <div className="pr-md__image-empty">No uploads yet</div>}
                        </div>
                      ) : null}
                    </div>
                  </>
                ) : null}
              </div>
              <AceEditor value={value} onChange={setValue} onReady={(instance) => { aceRef.current = instance; }} />
            </div>
            <div className="pr-md__pane pr-md__pane--preview" style={{ display: previewHidden ? 'none' : undefined }}>
              {narrow ? <span className="pr-md__preview-header">PREVIEW</span> : null}
              <MarkdownPreview markdown={value} blockUserScripts={blockUserScripts} />
            </div>
          </div>
        ) : (
          <div className="pr-md__panes pr-md__panes--view">
            <MarkdownPreview markdown={data} blockUserScripts={blockUserScripts} />
          </div>
        )}
      </div>
      {editing ? (
        <div className="pr-md__footer">
          <button type="button" className="pr-icon-btn" data-id="markdownCheatSheetButton" title="Markdown cheat sheet" onClick={() => setCheat(true)}>
            <span className="al-icon al-ico-markdown" />
          </button>
          <div className={`pr-md__warning${dirty ? ' pr-md__warning--active' : ''}`}>
            {duplicateNames ? '* You have duplicate names on different iframes' : '* You have unsaved changes'}
          </div>
          <div className="pr-md__footer-buttons">
            <Button variant="outlined" data-id="cancelEditReportButton" onClick={cancel}>CANCEL</Button>
            <Button variant="primary" data-id="saveEditReportButton" disabled={!dirty || duplicateNames} onClick={() => void save()}>SAVE</Button>
          </div>
        </div>
      ) : null}
      {cheat ? <CheatSheetDialog onClose={() => setCheat(false)} /> : null}
    </div>
  );
}

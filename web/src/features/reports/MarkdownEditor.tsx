import { useEffect, useMemo, useRef, useState, type ReactNode } from 'react';
import ReactMarkdown, { type Components } from 'react-markdown';
import remarkGfm from 'remark-gfm';
import { Button, Modal } from '../../components/ui';
import '../projects/projects.css';
import './reports.css';

const WIDGET_ORIGIN = `${window.location.origin}/widgets/`;

function parseAttrs(raw: string): Record<string, string> {
  const attrs: Record<string, string> = {};
  const re = /([a-zA-Z-]+)\s*=\s*("([^"]*)"|'([^']*)'|([^\s>]+))/g;
  let match = re.exec(raw);
  while (match) {
    attrs[match[1].toLowerCase()] = match[3] ?? match[4] ?? match[5] ?? '';
    match = re.exec(raw);
  }
  return attrs;
}

const MARKER = /\u0001FRAME(\d+)\u0001/g;

function extractFrames(markdown: string): { text: string; frames: Array<Record<string, string>> } {
  const frames: Array<Record<string, string>> = [];
  const text = markdown.replace(/<iframe\b([^>]*)>\s*<\/iframe>/gi, (_all, attrs: string) => {
    frames.push(parseAttrs(attrs));
    return `\u0001FRAME${frames.length - 1}\u0001`;
  });
  return { text, frames };
}

function Frame({ attrs }: { attrs: Record<string, string> }) {
  const { src = '', name, width, height, title } = attrs;
  if (!src.startsWith(WIDGET_ORIGIN)) return <span className="pr-md__iframe-blocked" />;
  return (
    <iframe
      className="pr-md__iframe"
      src={src}
      name={name}
      title={title ?? name ?? 'embedded widget'}
      width={width}
      height={height}
      sandbox="allow-scripts allow-same-origin allow-popups allow-forms allow-downloads"
    />
  );
}

function withFrames(children: ReactNode, frames: Array<Record<string, string>>): ReactNode {
  if (typeof children === 'string') {
    if (!children.includes('\u0001')) return children;
    const parts: ReactNode[] = [];
    let last = 0;
    children.replace(MARKER, (match, index: string, offset: number) => {
      if (offset > last) parts.push(children.slice(last, offset));
      parts.push(<Frame key={`${offset}-${index}`} attrs={frames[Number(index)] ?? {}} />);
      last = offset + match.length;
      return match;
    });
    if (last < children.length) parts.push(children.slice(last));
    return parts;
  }
  if (Array.isArray(children)) return children.map((child, index) => <span key={index} style={{ display: 'contents' }}>{withFrames(child as ReactNode, frames)}</span>);
  return children;
}

export function MarkdownPreview({ markdown, blockUserScripts }: { markdown: string; blockUserScripts?: boolean }) {
  const { text, frames } = useMemo(() => extractFrames(markdown), [markdown]);
  const components = useMemo(() => {
    const wrap = (Tag: 'p' | 'td' | 'th' | 'li') => function Wrapped({ children, node: _node, ...props }: { children?: ReactNode; node?: unknown } & Record<string, unknown>) {
      return <Tag {...(props as object)}>{withFrames(children, frames)}</Tag>;
    };
    return { p: wrap('p'), td: wrap('td'), th: wrap('th'), li: wrap('li') } as unknown as Components;
  }, [frames]);
  if (blockUserScripts) {
    return (
      <div className="pr-md__blocked">
        <div>Preview not available because 3rd party scripts are blocked.</div>
        <div>You can enable it in under <a href="/settings/webapp-configuration">User Preferences</a>.</div>
      </div>
    );
  }
  return (
    <div className="pr-md__preview-panel">
      <ReactMarkdown remarkPlugins={[remarkGfm]} components={components}>{text}</ReactMarkdown>
    </div>
  );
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
  const textarea = useRef<HTMLTextAreaElement>(null);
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

  useEffect(() => { if (forceEdit && !editing && !readOnly) startEditing(); /* eslint-disable-next-line */ }, [forceEdit]);

  const insertText = (insert: Insert) => {
    const el = textarea.current;
    if (!el) return;
    const start = el.selectionStart;
    const end = el.selectionEnd;
    const selected = value.slice(start, end) || insert.placeholder || '';
    const prefix = insert.block && start > 0 && value[start - 1] !== '\n' ? '\n' : '';
    const next = `${value.slice(0, start)}${prefix}${insert.before}${selected}${insert.after ?? ''}${value.slice(end)}`;
    setValue(next);
    window.setTimeout(() => {
      el.focus();
      const pos = start + prefix.length + insert.before.length;
      el.setSelectionRange(pos, pos + selected.length);
    }, 0);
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
              <textarea
                ref={textarea}
                className="pr-md__editor"
                value={value}
                aria-label="Markdown content"
                spellCheck={false}
                onChange={(event) => setValue(event.target.value)}
              />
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

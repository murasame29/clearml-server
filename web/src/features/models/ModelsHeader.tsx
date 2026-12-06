import { useEffect, useRef, useState } from 'react';
import { Checkbox, Icon, MenuItem, Popup } from './widgets';
import { MODEL_COLS, type ColDef, type ViewState } from './viewState';

/** "Open archive" toggle button. */
export function ToggleArchive({ archived, minimize, onToggle }: { archived: boolean; minimize?: boolean; onToggle: (v: boolean) => void }) {
  return (
    <button className={`mdl-outlined-btn${minimize ? ' icon-only' : ''}`} data-id="Open Archive" title={minimize ? (archived ? 'EXIT ARCHIVE' : 'OPEN ARCHIVE') : undefined} onClick={() => onToggle(!archived)}>
      <Icon name={archived ? 'al-ico-exit-archive' : 'al-ico-archive'} />
      {minimize ? null : <span className="button-label">{archived ? 'EXIT' : 'OPEN'} ARCHIVE</span>}
    </button>
  );
}

/** Table or details view switch. */
export function ViewToggle({ mode, disabled, onChange }: { mode: 'table' | 'info'; disabled?: boolean; onChange: (m: 'table' | 'info') => void }) {
  return (
    <div className={`mdl-button-toggle${disabled ? ' disabled' : ''}`}>
      <button className={mode === 'table' ? 'active' : ''} disabled={disabled} title="Table view" data-id="tableView" onClick={() => onChange('table')}><Icon name="al-ico-table-view" /></button>
      <button className={mode === 'info' ? 'active' : ''} disabled={disabled} title="Details view" data-id="infoView" onClick={() => onChange('info')}><Icon name="al-ico-experiment-view" /></button>
    </div>
  );
}

/** Expanding search field. */
export function CommonSearch({ value, onChange }: { value: string; onChange: (v: string) => void }) {
  const [open, setOpen] = useState(Boolean(value));
  const ref = useRef<HTMLInputElement>(null);
  useEffect(() => { if (value) setOpen(true); }, [value]);
  useEffect(() => { if (open) ref.current?.focus(); }, [open]);
  return open ? (
    <div className="mdl-search open">
      <Icon name="al-ico-search" />
      <input ref={ref} className="mdl-search__input" value={value} placeholder="Search" data-id="searchInput" onChange={(e) => onChange(e.target.value)} onKeyDown={(e) => { if (e.key === 'Escape') { onChange(''); setOpen(false); } }} onBlur={() => { if (!value) setOpen(false); }} />
      {value ? <button className="mdl-icon-btn" aria-label="Clear search" onClick={() => { onChange(''); ref.current?.focus(); }}><Icon name="al-ico-dialog-x" size="sm" /></button> : null}
    </div>
  ) : (
    <button className="mdl-icon-btn mdl-search-btn" aria-label="Search" data-id="searchButton" onClick={() => setOpen(true)}><Icon name="al-ico-search" /></button>
  );
}

/** Refresh button with an auto-refresh menu. */
export function RefreshButton({ auto, onAuto, onRefresh, spin }: { auto: boolean; onAuto: (v: boolean) => void; onRefresh: () => void; spin?: boolean }) {
  const [menu, setMenu] = useState(false);
  const timer = useRef<number | undefined>(undefined);
  const show = () => { window.clearTimeout(timer.current); timer.current = window.setTimeout(() => setMenu(true), 300); };
  const hide = () => { window.clearTimeout(timer.current); timer.current = window.setTimeout(() => setMenu(false), 500); };
  return (
    <div className={`mdl-refresh${menu ? ' show-menu' : ''}`} onMouseEnter={show} onMouseLeave={hide}>
      {menu ? (
        <div className="mdl-refresh__menu">
          <label className="mdl-switch" data-id="autoRefreshToggle"><input type="checkbox" checked={auto} onChange={(e) => onAuto(e.target.checked)} /><span className="track" /><span className={`toggle-label${auto ? ' enabled' : ''}`}>AUTO REFRESH</span></label>
          <span className="dot">•</span>
          <button className="mdl-link-btn" data-id="refreshButton" onClick={onRefresh}>REFRESH</button>
        </div>
      ) : null}
      <button className="mdl-icon-btn refresh" data-id="Auto Refresh" aria-label="Refresh" onClick={onRefresh}>
        <svg className={`arrows${spin ? ' rotate' : ''}`} xmlns="http://www.w3.org/2000/svg" width="24" height="24" viewBox="0 0 24 24"><path d="M13.79,19.79l1.61,1.61c-1.06.38-2.2.6-3.4.6-5.52,0-10-4.48-10-10,0-1.97.58-3.8,1.56-5.35l-.93-.93c-.27-.27-.08-.72.3-.72h3.64c.23,0,.42.19.42.42v3.64c0,.38-.46.57-.72.3l-1.25-1.25c-.65,1.15-1.02,2.48-1.02,3.89,0,4.41,3.59,8,8,8,.62,0,1.21-.08,1.79-.21ZM20.03,17.94c1.23-1.66,1.97-3.71,1.97-5.94,0-5.52-4.48-10-10-10-1.19,0-2.33.22-3.4.6l1.61,1.61c.58-.13,1.17-.21,1.79-.21,4.41,0,8,3.59,8,8,0,1.67-.52,3.22-1.4,4.51l-.87-.87c-.27-.27-.72-.08-.72.3v3.64c0,.23.19.42.42.42h3.64c.38,0,.57-.46.3-.72l-1.34-1.34Z" fill="#8492c2" />{auto ? <path d="M14.89,12.29l-3.99,3.05c-.33.26-.9.07-.9-.29v-6.09c0-.36.57-.54.9-.29l3.99,3.05c.15.14.15.44,0,.57Z" fill="#a9c800" /> : <path d="M15,10v4c0,.55-.45,1-1,1s-1-.45-1-1v-4c0-.55.45-1,1-1s1,.45,1,1ZM10,9c-.55,0-1,.45-1,1v4c0,.55.45,1,1,1s1-.45,1-1v-4c0-.55-.45-1-1-1Z" fill="#a9c800" />}</svg>
      </button>
    </div>
  );
}

/** Menu to show, hide and add metadata columns. */
export function ColumnsMenu({ anchor, onClose, state, onChange, metadataKeys, allCols }: { anchor: HTMLElement | null; onClose: () => void; state: ViewState; onChange: (patch: Partial<ViewState>) => void; metadataKeys: string[]; allCols: ColDef[] }) {
  const [mode, setMode] = useState<'standard' | 'metadata'>('standard');
  const [search, setSearch] = useState('');
  useEffect(() => { setMode('standard'); setSearch(''); }, [anchor]);
  const toggle = (id: string) => onChange({ hidden: state.hidden.includes(id) ? state.hidden.filter((h) => h !== id) : [...state.hidden, id] });
  const toggleMeta = (key: string) => {
    const id = `metadata.${key}.value`;
    if (state.metadataCols.includes(key)) onChange({ metadataCols: state.metadataCols.filter((k) => k !== key), order: state.order.filter((o) => o !== id) });
    else onChange({ metadataCols: [...state.metadataCols, key], order: [...state.order, id] });
  };
  return (
    <Popup anchor={anchor} onClose={onClose} align="right" className="mdl-cols-menu" width={300}>
      {mode === 'standard' ? (
        <>
          <div className="mdl-menu-title">CUSTOMIZE COLUMNS</div>
          <div className="mdl-filter-menu__search"><input className="mdl-input" placeholder="Search" value={search} onChange={(e) => setSearch(e.target.value)} /><Icon name="al-ico-search" /></div>
          <div className="mdl-filter-menu__list">
            {MODEL_COLS.filter((c) => c.id !== 'selected' && (c.label ?? c.header).toLowerCase().includes(search.toLowerCase())).map((c) => (
              <button key={c.id} className="mdl-menu-item" onClick={() => toggle(c.id)}><Checkbox checked={!state.hidden.includes(c.id)} onChange={() => toggle(c.id)} /><span className="mdl-menu-item__text">{c.header}</span></button>
            ))}
            {allCols.flatMap((c) => (c.metadataKey ? [{ id: c.id, key: c.metadataKey }] : [])).map(({ id, key }) => (
              <button key={id} className="mdl-menu-item" onClick={() => toggleMeta(key)}><Checkbox checked onChange={() => toggleMeta(key)} /><span className="mdl-menu-item__text">metadata: {key}</span></button>
            ))}
          </div>
          <hr />
          <div className="mdl-menu-title">ADD CUSTOM COLUMN</div>
          <MenuItem dataId="metadataSection" trailing={<Icon name="al-ico-caret-right" size="sm" />} onClick={() => setMode('metadata')}>Metadata</MenuItem>
        </>
      ) : (
        <>
          <button className="mdl-menu-back" onClick={() => setMode('standard')}><Icon name="al-ico-arrow-left" size="sm" /> METADATA</button>
          <div className="mdl-filter-menu__search"><input autoFocus className="mdl-input" placeholder="Search keys" value={search} onChange={(e) => setSearch(e.target.value)} /><Icon name="al-ico-search" /></div>
          <div className="mdl-filter-menu__list">
            {metadataKeys.filter((k) => k.toLowerCase().includes(search.toLowerCase())).map((k) => (
              <button key={k} className="mdl-menu-item" onClick={() => toggleMeta(k)}><Checkbox checked={state.metadataCols.includes(k)} onChange={() => toggleMeta(k)} /><span className="mdl-menu-item__text">{k}</span></button>
            ))}
            {metadataKeys.length === 0 ? <div className="mdl-filter-menu__empty">No metadata keys</div> : null}
          </div>
        </>
      )}
    </Popup>
  );
}

/** Header row of the models page. */
export function ModelsHeader(props: {
  archived: boolean;
  minimized: boolean;
  tableMode: 'table' | 'info';
  noData: boolean;
  search: string;
  hasFilters: boolean;
  auto: boolean;
  state: ViewState;
  cols: ColDef[];
  metadataKeys: string[];
  onArchived: (v: boolean) => void;
  onMode: (m: 'table' | 'info') => void;
  onSearch: (v: string) => void;
  onClearFilters: () => void;
  onDownloadScreen: () => void;
  onDownloadFull: () => void;
  onAuto: (v: boolean) => void;
  onRefresh: () => void;
  onState: (patch: Partial<ViewState>) => void;
  maxDownload: number;
}) {
  const [dl, setDl] = useState<HTMLElement | null>(null);
  const [cols, setCols] = useState<HTMLElement | null>(null);
  return (
    <div className={`mdl-header${props.archived ? ' archive-mode' : ''}`}>
      <div className="mdl-header__left">
        <ToggleArchive archived={props.archived} minimize={typeof window !== 'undefined' && window.matchMedia('(max-width: 1279px)').matches} onToggle={props.onArchived} />
        <ViewToggle mode={props.tableMode} disabled={props.noData} onChange={props.onMode} />
        <CommonSearch value={props.search} onChange={props.onSearch} />
      </div>
      <div className="mdl-header__right">
        {!props.minimized ? <button className={`mdl-icon-btn${props.hasFilters ? '' : ' disabled'}`} title="Clear filters" data-id="clearFilters" disabled={!props.hasFilters} onClick={props.onClearFilters}><Icon name="al-ico-filter-reset" /></button> : null}
        <button className="mdl-icon-btn" title="Download table as CSV" data-id="downloadCSVButton" disabled={props.noData} onClick={(e) => setDl(e.currentTarget)}><Icon name="al-ico-download" /></button>
        {!props.minimized ? <button className="mdl-icon-btn" title="Customize table" data-id="customColumns" onClick={(e) => setCols(e.currentTarget)}><Icon name="al-ico-settings" /></button> : null}
        <RefreshButton auto={props.auto} onAuto={props.onAuto} onRefresh={props.onRefresh} />
      </div>
      <Popup anchor={dl} onClose={() => setDl(null)} align="right" className="mdl-ctx">
        <MenuItem onClick={() => { setDl(null); props.onDownloadScreen(); }}>Download on screen items</MenuItem>
        <MenuItem onClick={() => { setDl(null); props.onDownloadFull(); }}>Download first {props.maxDownload} items</MenuItem>
      </Popup>
      <ColumnsMenu anchor={cols} onClose={() => setCols(null)} state={props.state} onChange={props.onState} metadataKeys={props.metadataKeys} allCols={props.cols} />
    </div>
  );
}

import { useEffect, useLayoutEffect, useRef, useState, type ReactNode } from 'react';
import { createPortal } from 'react-dom';
import { EXCLUDED_KEY, type FilterValue, type TaskCol } from './model';
import { Checkbox } from './TaskCells';
import { containsTarget } from '../../lib/dom';

export type FilterOption = { label: string; value: string | null };

/** Menu positioned under an anchor and kept inside the viewport; closes on outside click or Escape. */
export function Popover({ anchorRect, onClose, children, className = '' }: { anchorRect: DOMRect; onClose: () => void; children: ReactNode; className?: string }) {
  const ref = useRef<HTMLDivElement>(null);
  const [pos, setPos] = useState({ left: anchorRect.left, top: anchorRect.bottom + 4 });
  useLayoutEffect(() => {
    const rect = ref.current?.getBoundingClientRect();
    if (!rect) return;
    const left = anchorRect.left + rect.width > window.innerWidth - 8 ? Math.max(8, window.innerWidth - rect.width - 8) : anchorRect.left;
    const below = anchorRect.bottom + 4;
    const top = below + rect.height > window.innerHeight - 8 ? Math.max(8, anchorRect.top - rect.height - 4) : below;
    setPos({ left, top });
  }, [anchorRect]);
  useEffect(() => {
    const down = (event: MouseEvent) => { if (ref.current && !containsTarget(ref.current, event.target)) onClose(); };
    const key = (event: KeyboardEvent) => { if (event.key === 'Escape') onClose(); };
    document.addEventListener('mousedown', down);
    window.addEventListener('keydown', key);
    return () => { document.removeEventListener('mousedown', down); window.removeEventListener('keydown', key); };
  }, [onClose]);
  return createPortal(<div ref={ref} className={`tk-menu tk-popover ${className}`} style={{ left: pos.left, top: pos.top }}>{children}</div>, document.body);
}

const toLocalParts = (value: string | number | null | undefined) => {
  if (!value) return { date: '', time: '' };
  const date = new Date(value);
  if (Number.isNaN(date.getTime())) return { date: '', time: '' };
  const pad = (n: number) => String(n).padStart(2, '0');
  return { date: `${date.getFullYear()}-${pad(date.getMonth() + 1)}-${pad(date.getDate())}`, time: `${pad(date.getHours())}:${pad(date.getMinutes())}` };
};

const toIso = (date: string, time: string) => {
  if (!date) return null;
  const parsed = new Date(`${date}T${time || '00:00'}:00`);
  return Number.isNaN(parsed.getTime()) ? null : parsed.toISOString().split('.')[0];
};

function DateRange({ value, onChange }: { value: FilterValue; onChange: (value: FilterValue) => void }) {
  const [from, setFrom] = useState(toLocalParts(value[0]));
  const [to, setTo] = useState(toLocalParts(value[1]));
  const emit = (nextFrom = from, nextTo = to) => {
    const gt = toIso(nextFrom.date, nextFrom.time);
    const lt = toIso(nextTo.date, nextTo.time);
    onChange(gt === null && lt === null ? [] : [gt, lt]);
  };
  const row = (label: string, state: { date: string; time: string }, set: (v: { date: string; time: string }) => void, isFrom: boolean) => (
    <div>
      <div className="tk-filter-label">{label}</div>
      <div className="tk-filter-row">
        <input type="date" className="tk-filter-input" value={state.date} data-id={isFrom ? 'From Date' : 'to Date'}
          onChange={(event) => { const next = { date: event.target.value, time: state.time || '00:00' }; set(next); emit(isFrom ? next : from, isFrom ? to : next); }} />
        <input type="time" className="tk-filter-input tk-filter-input--time" value={state.time} disabled={!state.date}
          onChange={(event) => { const next = { ...state, time: event.target.value }; set(next); emit(isFrom ? next : from, isFrom ? to : next); }} />
        <button type="button" className="tk-icon-button" title={state.date ? 'Clear' : 'Autofill current time'}
          onClick={() => { const next = state.date ? { date: '', time: '' } : toLocalParts(Date.now()); set(next); emit(isFrom ? next : from, isFrom ? to : next); }}>
          <span className={`al-icon ${state.date ? 'al-ico-dialog-x' : 'al-ico-time'}`} />
        </button>
      </div>
    </div>
  );
  return <div className="tk-filter-form">{row('From', from, setFrom, true)}<div className="tk-filter-label tk-mt">To</div>{row('', to, setTo, false)}</div>;
}

function NumericRange({ value, onChange }: { value: FilterValue; onChange: (value: FilterValue) => void }) {
  const [gt, setGt] = useState(value[0] == null ? '' : String(value[0]));
  const [lt, setLt] = useState(value[1] == null ? '' : String(value[1]));
  const emit = (a: string, b: string) => {
    const x = a === '' || Number.isNaN(Number(a)) ? null : Number(a);
    const y = b === '' || Number.isNaN(Number(b)) ? null : Number(b);
    onChange(x === null && y === null ? [] : [x, y]);
  };
  return (
    <div className="tk-filter-form">
      <label className="tk-filter-numeric"><span>Equals or greater than</span><input className="tk-filter-input" data-id="Equals Or GreaterThan" value={gt} onChange={(event) => { setGt(event.target.value); emit(event.target.value, lt); }} /></label>
      <div className="tk-filter-divider"><span>and</span></div>
      <label className="tk-filter-numeric"><span>Equals or less than</span><input className="tk-filter-input" data-id="Equals Or LessThan" value={lt} onChange={(event) => { setLt(event.target.value); emit(gt, event.target.value); }} /></label>
    </div>
  );
}

const UNITS = [['days', 86400], ['hours', 3600], ['minutes', 60], ['seconds', 1]] as const;

function DurationInput({ seconds, onChange }: { seconds: number | null; onChange: (value: number | null) => void }) {
  const total = seconds ?? 0;
  const parts = UNITS.map(([, factor], index) => Math.floor((total % (index === 0 ? Infinity : UNITS[index - 1][1])) / factor));
  const set = (index: number, raw: string) => {
    const next = [...parts];
    next[index] = Math.max(0, Number(raw) || 0);
    const sum = next.reduce((acc, part, i) => acc + part * UNITS[i][1], 0);
    onChange(sum > 0 ? sum : null);
  };
  return (
    <div className="tk-duration">
      {UNITS.map(([name], index) => (
        <label key={name}><input className="tk-filter-input" type="number" min={0} value={seconds == null ? '' : parts[index]} placeholder="--" onChange={(event) => set(index, event.target.value)} /><span>{name}</span></label>
      ))}
    </div>
  );
}

function DurationRange({ value, onChange }: { value: FilterValue; onChange: (value: FilterValue) => void }) {
  const [gt, setGt] = useState<number | null>(typeof value[0] === 'number' ? value[0] : null);
  const [lt, setLt] = useState<number | null>(typeof value[1] === 'number' ? value[1] : null);
  const emit = (a: number | null, b: number | null) => onChange(a === null && b === null ? [] : [a, b]);
  return (
    <div className="tk-filter-form">
      <div className="tk-filter-label">Equals or greater than</div>
      <DurationInput seconds={gt} onChange={(next) => { setGt(next); emit(next, lt); }} />
      <div className="tk-filter-divider"><span>and</span></div>
      <div className="tk-filter-label">Equals or less than</div>
      <DurationInput seconds={lt} onChange={(next) => { setLt(next); emit(gt, next); }} />
    </div>
  );
}

/** Column filter menu with search, checkboxes and AND/OR matching. */
export function ColumnFilter({ col, value, options, loading, search, onSearch, onChange, matchMode, onMatchMode, noMore, onLoadMore }: {
  col: TaskCol;
  value: FilterValue;
  options: FilterOption[] | null;
  loading?: boolean;
  search: string;
  onSearch: (value: string) => void;
  onChange: (value: FilterValue) => void;
  matchMode?: 'AND' | 'OR';
  onMatchMode?: (mode: 'AND' | 'OR') => void;
  noMore?: boolean;
  onLoadMore?: () => void;
}) {
  if (col.filterType === 'duration-date') return <DateRange value={value} onChange={onChange} />;
  if (col.filterType === 'duration-numeric') return <NumericRange value={value} onChange={onChange} />;
  if (col.filterType === 'duration') return <DurationRange value={value} onChange={onChange} />;

  const stateOf = (option: FilterOption): 'on' | 'off' | 'excluded' => {
    if (value.includes(option.value)) return 'on';
    if (col.excludeFilter && option.value !== null && value.includes(`${EXCLUDED_KEY}${option.value}`)) return 'excluded';
    return 'off';
  };
  const toggle = (option: FilterOption) => {
    const current = stateOf(option);
    const stripped = value.filter((item) => item !== option.value && item !== `${EXCLUDED_KEY}${option.value}`);
    if (current === 'off') onChange([...stripped, option.value]);
    else if (current === 'on' && col.excludeFilter && option.value !== null) onChange([...stripped, `${EXCLUDED_KEY}${option.value}`]);
    else onChange(stripped);
  };
  const selectedFirst = [...(options ?? [])].sort((a, b) => Number(stateOf(b) !== 'off') - Number(stateOf(a) !== 'off'));
  const serverSide = col.asyncFilter || col.id === 'project.name' || col.id === 'parent.name';
  const visible = serverSide ? selectedFirst : selectedFirst.filter((option) => !search || option.label.toLowerCase().includes(search.toLowerCase()));
  return (
    <div className="tk-filter-list">
      {col.searchableFilter ? (
        <div className="tk-filter-search">
          <input className="tk-filter-input" placeholder="Search" value={search} autoFocus onChange={(event) => onSearch(event.target.value)} />
          <span className="al-icon al-ico-search sm" />
        </div>
      ) : null}
      {col.andFilter && onMatchMode ? (
        <div className="tk-filter-type">
          <button type="button" className={matchMode !== 'AND' ? 'selected' : ''} data-id="AnyTagOption" onClick={() => onMatchMode('OR')}>Any</button>
          <button type="button" className={matchMode === 'AND' ? 'selected' : ''} data-id="allTagOption" onClick={() => onMatchMode('AND')}>All</button>
        </div>
      ) : null}
      <div className={`tk-filter-options${col.searchableFilter ? ' searchable' : ''}`}>
        {options === null || loading ? <div className="tk-filter-empty">Loading…</div> : null}
        {options !== null && visible.length === 0 && !loading ? <div className="tk-filter-empty">No options</div> : null}
        {visible.map((option) => {
          const state = stateOf(option);
          return (
            <button type="button" key={String(option.value)} className={`tk-menu__item tk-filter-option ${state}`} title={option.label} onClick={() => toggle(option)}>
              <Checkbox checked={state === 'on'} indeterminate={state === 'excluded'} />
              <span className="tk-menu__text">{option.label}</span>
            </button>
          );
        })}
        {options !== null && !noMore && onLoadMore ? <button type="button" className="tk-menu__more" onClick={onLoadMore}>• • •</button> : null}
      </div>
      {col.excludeFilter ? <div className="tk-filter-explain">Click to include tag. Click again to exclude.</div> : null}
    </div>
  );
}

import { useCallback, useEffect, useLayoutEffect, useMemo, useRef, useState } from 'react';
import { createPortal } from 'react-dom';
import { CompareCardList, type CardTask } from './CardList';
import { useCompare } from './context';
import { hideHash, hideHashTitle, isLink, rowHasDiff, RENAME_MAP, type CompareRow } from './diff';
import { IconButton } from './parts';
import { useCompareState } from './store';

const ROW = 29;
const BUFFER = 10;

const display = (value: unknown): string => {
  if (value === null || value === undefined) return '';
  return String(value);
};

function DiffSearch({ value, onChange, count, index, onPrev, onNext }: { value: string; onChange: (value: string) => void; count: number; index: number; onPrev: () => void; onNext: () => void }) {
  const [text, setText] = useState(value);
  useEffect(() => {
    const timer = window.setTimeout(() => onChange(text), 300);
    return () => window.clearTimeout(timer);
  }, [text, onChange]);
  const active = text.length > 0 && count > 0;
  return (
    <div className="cmp-search">
      <input
        className={text ? 'active' : ''}
        placeholder="Type to search"
        value={text}
        onChange={(event) => setText(event.target.value)}
        onKeyDown={(event) => { if (event.key === 'Enter') onNext(); }}
      />
      {text && count > 0 ? <span className="counter">{index + 1}/{count}</span> : null}
      <IconButton icon="search" className="pointer-events-none" tabIndex={-1} />
      <div className="separator" />
      <IconButton icon="ico-chevron-up" disabled={!active} onClick={onPrev} />
      <IconButton icon="ico-chevron-down" disabled={!active} onClick={onNext} />
    </div>
  );
}

type Props = {
  mode: 'details' | 'params';
  tasks: CardTask[];
  rows: CompareRow[];
  totalIds: number;
  onChange: (ids: string[]) => void;
};

export function TreeCompare({ mode, tasks, rows, totalIds, onChange }: Props) {
  const { slots } = useCompare();
  const { hideIdentical } = useCompareState();
  const [expanded, setExpanded] = useState<Set<string>>(() => new Set());
  const [hoveredPath, setHoveredPath] = useState<string | null>(null);
  const [selectedPath, setSelectedPath] = useState<string | null>(null);
  const [showEllipsis, setShowEllipsis] = useState(true);
  const [scrollTop, setScrollTop] = useState(0);
  const [viewport, setViewport] = useState(700);
  const [searchText, setSearchText] = useState('');
  const [foundIndex, setFoundIndex] = useState(-1);
  const bodies = useRef<(HTMLDivElement | null)[]>([]);
  const syncing = useRef<HTMLElement | null>(null);

  const visibleRows = useMemo(() => {
    const open = new Map<string, boolean>();
    const out: CompareRow[] = [];
    rows.forEach((row) => {
      if (hideIdentical && !rowHasDiff(row)) return;
      const visible = row.level === 0 || open.get(row.parentPath) === true;
      if (visible) out.push(row);
      open.set(row.path, visible && row.hasChildren && expanded.has(row.path));
    });
    return out;
  }, [rows, expanded, hideIdentical]);

  const diffPaths = useMemo(() => rows.filter((row) => !row.hasChildren && rowHasDiff(row)).map((row) => row.path), [rows]);

  const foundPaths = useMemo(() => {
    if (!searchText) return [] as string[];
    const needle = searchText.toLowerCase();
    return rows.filter((row) => {
      const key = row.key.replace(/(a_){0,1}hash_/, '').toLowerCase();
      if (row.hasChildren) return key.includes(needle);
      return key.includes(needle) || row.perTask.some((entry) => entry.value !== undefined && JSON.stringify(entry.value)?.toLowerCase().includes(needle));
    }).map((row) => row.path);
  }, [rows, searchText]);

  useLayoutEffect(() => {
    const element = bodies.current[0];
    if (!element) return undefined;
    const observer = new ResizeObserver(() => setViewport(element.clientHeight));
    observer.observe(element);
    setViewport(element.clientHeight);
    return () => observer.disconnect();
  }, [tasks.length]);

  const expandTo = useCallback((path: string) => {
    const parts = path.split(',');
    setExpanded((state) => {
      const next = new Set(state);
      parts.slice(0, -1).forEach((_, index) => next.add(parts.slice(0, index + 1).join(',')));
      return next;
    });
  }, []);

  const scrollToPath = useCallback((path: string) => {
    window.setTimeout(() => {
      const index = visibleRowsRef.current.findIndex((row) => row.path === path);
      if (index < 0) return;
      const top = (index + 1) * ROW - (bodies.current[0]?.clientHeight ?? 600) / 2;
      bodies.current.forEach((element) => element?.scrollTo({ top }));
    }, 30);
  }, []);
  const visibleRowsRef = useRef(visibleRows);
  visibleRowsRef.current = visibleRows;

  const select = useCallback((path: string) => {
    setSelectedPath(path);
    expandTo(path);
    scrollToPath(path);
  }, [expandTo, scrollToPath]);

  const diffIndex = useRef(-1);
  const goToDiff = (direction: 'up' | 'down') => {
    if (diffPaths.length === 0) return;
    if (direction === 'down') diffIndex.current = diffPaths.length - 1 > diffIndex.current ? diffIndex.current + 1 : 0;
    else diffIndex.current = diffIndex.current > 0 ? diffIndex.current - 1 : diffPaths.length - 1;
    select(diffPaths[diffIndex.current]);
  };

  const step = (direction: 1 | -1) => {
    if (foundPaths.length === 0) return;
    const next = (foundIndex + direction + foundPaths.length) % foundPaths.length;
    setFoundIndex(next);
    select(foundPaths[next]);
  };

  const onSearch = useCallback((value: string) => {
    setSearchText(value);
    setFoundIndex(-1);
  }, []);

  useEffect(() => {
    if (searchText && foundPaths.length > 0 && foundIndex === -1) {
      setFoundIndex(0);
      select(foundPaths[0]);
    }
  }, [searchText, foundPaths, foundIndex, select]);

  const toggle = (path: string) => setExpanded((state) => {
    const next = new Set(state);
    if (next.has(path)) next.delete(path);
    else next.add(path);
    return next;
  });

  const onScroll = (event: React.UIEvent<HTMLDivElement>) => {
    const target = event.currentTarget;
    if (syncing.current && syncing.current !== target) return;
    syncing.current = target;
    setScrollTop(target.scrollTop);
    bodies.current.forEach((element) => {
      if (element && element !== target) {
        element.scrollTop = target.scrollTop;
        element.scrollLeft = target.scrollLeft;
      }
    });
    window.setTimeout(() => { syncing.current = null; }, 60);
  };

  const first = Math.max(0, Math.floor(scrollTop / ROW) - BUFFER);
  const last = Math.min(visibleRows.length, Math.ceil((scrollTop + viewport) / ROW) + BUFFER);
  const window_ = visibleRows.slice(first, last);

  return (
    <>
      <CompareCardList tasks={tasks} totalIds={totalIds} onChange={onChange} className={`mode-${mode}`}>
        {(task, taskIndex) => (
          <div className={`tree-card-body${taskIndex > 0 ? ' is-not-origin' : ''}`}>
            <div className="section h-100">
              <div
                className={`virtual-scroll-container${showEllipsis ? ' with-ellipsis' : ''}`}
                ref={(element) => { bodies.current[taskIndex] = element; }}
                onScroll={onScroll}
              >
                <div style={{ height: visibleRows.length * ROW, position: 'relative', minWidth: '100%', width: showEllipsis ? '100%' : 'max-content' }}>
                  {window_.map((row, offset) => {
                    const entry = row.perTask[taskIndex];
                    if (!entry) return null;
                    const top = (first + offset) * ROW;
                    const isSelected = selectedPath === row.path;
                    const isHovered = hoveredPath === row.path;
                    const diff = !entry.equalToOrigin;
                    if (row.hasChildren) {
                      const classStyle = [
                        diff ? 'al-danger' : '',
                        entry.emptyCollapse ? 'al-empty-collapse' : '',
                        entry.existOnCompared ? '' : 'hide-field',
                      ].filter(Boolean).join(' ');
                      const title = hideHashTitle(RENAME_MAP[row.key] ?? row.key);
                      return (
                        <div key={row.path} className="node parent" style={{ top }}>
                          <div className={`section depth-${row.level}`} onMouseEnter={() => setHoveredPath(row.path)}>
                            <div
                              className={`content ${classStyle}${isSelected ? ' selected-diff' : ''}${isHovered ? ' hovered' : ''}${taskIndex === 0 || !diff ? '' : ''}`}
                              onClick={() => toggle(row.path)}
                              data-id="expandDetailTab"
                            >
                              <i className={`al-icon al-ico-ico-chevron-down sm${expanded.has(row.path) ? '' : ' rotate-right'}`} style={{ marginLeft: 2 + row.level * 20 }} />
                              <span className={`title-key${showEllipsis ? ' ellipsis' : ''}`} title={title}>{title}</span>
                            </div>
                          </div>
                        </div>
                      );
                    }
                    const classes = [
                      'node-item-container',
                      isSelected ? 'selected-diff' : '',
                      isHovered ? 'hovered' : '',
                      entry.existOnOrigin ? '' : 'not-existing-on-origin',
                      entry.existOnCompared ? '' : 'not-existing-on-compared',
                      entry.equalToOrigin ? 'equal-row' : 'diff-row',
                      hideIdentical ? 'hide-identical-mode' : '',
                    ].filter(Boolean).join(' ');
                    const show = entry.value !== undefined || (entry.existOnOrigin && entry.existOnCompared);
                    const value = entry.value;
                    return (
                      <div key={row.path} className="node" style={{ top }}>
                        <div className="section" onClick={() => { if (diffPaths.includes(row.path)) { setSelectedPath(row.path); diffIndex.current = diffPaths.indexOf(row.path); } }} onMouseEnter={() => setHoveredPath(row.path)}>
                          <div className={classes} style={{ paddingLeft: 2 + row.level * 20 }} data-id="selectedRowHighlighter">
                            {show ? (
                              mode === 'params' ? (
                                <div className="node-row">
                                  <pre className={`node-key${showEllipsis ? ' ellipsis' : ''}${row.key.length < 15 ? ' no-ellipsis' : ''}`}>{row.key} </pre>
                                  <pre className={`node-val${showEllipsis ? ' ellipsis' : ''}${display(value).length < 15 ? ' no-ellipsis' : ''}`} data-id="diffDataRow">{display(value)} </pre>
                                  <i className="al-icon sm al-ico-line-expand extend-toggle" onClick={(event) => { event.stopPropagation(); setShowEllipsis((state) => !state); }} />
                                </div>
                              ) : (
                                <pre className={showEllipsis ? 'with-ellipsis' : ''} data-id="diffDataRow">
                                  {isLink(value) ? (
                                    <>{hideHash(row.key)}<span className="pointer link" onClick={() => window.open(value.link, '_blank')}>{value.dataValue}</span></>
                                  ) : `${hideHash(row.key)}${display(value)}`}
                                  <i className={`al-icon sm al-ico-line-expand extend-toggle${showEllipsis ? '' : ' rotate-180'}`} onClick={(event) => { event.stopPropagation(); setShowEllipsis((state) => !state); }} />
                                </pre>
                              )
                            ) : null}
                          </div>
                        </div>
                      </div>
                    );
                  })}
                </div>
              </div>
            </div>
            <span hidden>{task.id}</span>
          </div>
        )}
      </CompareCardList>
      {slots.searchDiff ? createPortal(
        <DiffSearch value={searchText} onChange={onSearch} count={foundPaths.length} index={foundIndex} onPrev={() => step(-1)} onNext={() => step(1)} />,
        slots.searchDiff,
      ) : null}
      {slots.nextDiff ? createPortal(
        <>
          <IconButton icon="arrow-up" title="Previous diff" onClick={() => goToDiff('up')} data-id="previousDiffButton" />
          <IconButton icon="arrow-down" title="Next diff" onClick={() => goToDiff('down')} data-id="nextDiffButton" />
        </>,
        slots.nextDiff,
      ) : null}
    </>
  );
}

import { useCallback, useEffect, useLayoutEffect, useRef, useState } from 'react';
import { useVirtualizer } from '@tanstack/react-virtual';
import { api, apiUrl, getToken } from '../../lib/api';
import { Icon } from './widgets';
import type { TaskFull } from './api';
import { fireAndForget } from '../../lib/async';
import type { ConsoleFilterRequest, ConsoleFilterResult } from './console-filter.worker';

type LogEvent = { timestamp: number; msg: string };
type LogLine = { key: number; timestamp: number; text: string; height: number };
type FilteredLines = { pattern: string; source: LogLine[]; lines: LogLine[] };

const BATCH = 500;
// eslint-disable-next-line no-control-regex -- strips ANSI color escapes from console output.
const ANSI = /\u001b\[[0-9;]*[A-Za-z]/g;

function pad(value: number) { return String(value).padStart(2, '0'); }
function stamp(ts: number) {
  const d = new Date(ts);
  return `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())} ${pad(d.getHours())}:${pad(d.getMinutes())}:${pad(d.getSeconds())}`;
}

/** Task console log tab. */
export function ConsoleTab({ task, refreshKey }: { task: TaskFull; refreshKey: number }) {
  const [loaded, setLoaded] = useState<LogLine[]>([]);
  const [loadedOnce, setLoadedOnce] = useState(false);
  const [atStart, setAtStart] = useState(false);
  const [loading, setLoading] = useState(true);
  const [filter, setFilter] = useState('');
  const [filtered, setFiltered] = useState<FilteredLines>();
  const viewport = useRef<HTMLDivElement>(null);
  const stickToEnd = useRef(true);
  const nextKey = useRef(0);
  const olderRequest = useRef<AbortController>(null);
  const lines = filter && filtered ? filtered.lines : loaded;
  const filtering = Boolean(filter && loaded.length && (filtered?.pattern !== filter || filtered.source !== loaded));
  const getItemKey = useCallback((index: number) => lines[index].key, [lines]);
  const hasSeparator = (index: number) => index === 0 || Math.floor(lines[index].timestamp / 1000) !== Math.floor(lines[index - 1].timestamp / 1000);
  const list = useVirtualizer({
    count: lines.length,
    getScrollElement: () => viewport.current,
    getItemKey,
    estimateSize: (index) => lines[index].height + Number(hasSeparator(index)),
    anchorTo: 'end',
    overscan: 12,
  });

  const fetchPage = useCallback(async (from: number | null, signal: AbortSignal) => {
    const res = await api<{ events: LogEvent[]; total?: number }>('events.get_task_log', {
      task: task.id,
      batch_size: BATCH,
      navigate_earlier: true,
      only_fields: ['timestamp', 'msg'],
      include_total: false,
      ...(from === null ? {} : { from_timestamp: from }),
    }, { signal });
    const events = (res.events ?? []).map(({ timestamp, msg }) => {
      const text = (msg ?? '').replace(ANSI, '');
      const height = 25 * (1 + (text.match(/\n/g)?.length ?? 0));
      return { key: nextKey.current++, timestamp, text, height };
    }).sort((a, b) => a.timestamp - b.timestamp);
    return { lines: events, total: res.total };
  }, [task.id]);

  useEffect(() => {
    const controller = new AbortController();
    setLoading(true);
    fireAndForget(async () => {
      const page = await fetchPage(null, controller.signal);
      if (controller.signal.aborted) return;
      stickToEnd.current = true;
      setLoaded(page.lines);
      setLoadedOnce(true);
      setAtStart(page.lines.length < BATCH || (page.total !== undefined && page.total <= page.lines.length));
      setLoading(false);
    }, () => { if (!controller.signal.aborted) setLoading(false); });
    return () => {
      controller.abort();
      olderRequest.current?.abort();
      olderRequest.current = null;
    };
  }, [fetchPage, refreshKey]);

  useEffect(() => {
    if (!filter || loaded.length === 0) return;
    const worker = new Worker(new URL('./console-filter.worker.ts', import.meta.url), { type: 'module' });
    const finish = (matches: ConsoleFilterResult) => {
      setFiltered({ pattern: filter, source: loaded, lines: matches?.map((index) => loaded[index]) ?? loaded });
      worker.terminate();
    };
    worker.onmessage = ({ data }: MessageEvent<ConsoleFilterResult>) => finish(data);
    worker.onerror = () => finish(null);
    const pending = window.setTimeout(() => {
      const request: ConsoleFilterRequest = { pattern: filter, messages: loaded.map((line) => line.text) };
      worker.postMessage(request);
    }, 100);
    return () => {
      window.clearTimeout(pending);
      worker.terminate();
    };
  }, [filter, loaded]);

  useLayoutEffect(() => {
    if (stickToEnd.current && lines.length) list.scrollToEnd();
  }, [lines, list]);

  const loadOlder = async () => {
    if (loading || olderRequest.current || atStart || !loaded.length) return;
    const controller = new AbortController();
    olderRequest.current = controller;
    setLoading(true);
    try {
      const page = await fetchPage(loaded[0].timestamp, controller.signal);
      if (controller.signal.aborted) return;
      if (page.lines.length) setLoaded((current) => [...page.lines, ...current]);
      if (page.lines.length < BATCH) setAtStart(true);
    } finally {
      if (olderRequest.current === controller) {
        olderRequest.current = null;
        setLoading(false);
      }
    }
  };

  const download = async () => {
    const res = await fetch(`${apiUrl('events.download_task_log')}?line_type=text&task=${task.id}`, { headers: getToken() ? { Authorization: `Bearer ${getToken()}` } : {} });
    const url = URL.createObjectURL(await res.blob());
    const a = document.createElement('a');
    a.href = url;
    a.download = `Log - ${task.id}.txt`;
    a.click();
    URL.revokeObjectURL(url);
  };

  if (!loading && loadedOnce && !loaded.length) {
    return <div className="td-no-output"><Icon name="log" className="td-xxl" /><h4>NO LOG DATA</h4></div>;
  }

  return (
    <div className="td-console">
      <div className="td-console__header">
        <div className="td-ellipsis" title={task.last_worker}><b>Hostname:</b> {task.last_worker ?? ''}</div>
        <button type="button" className="td-btn td-btn--stroked" data-id="downloadFullLogButton" onClick={() => void download()}><Icon name="download" />Download full log</button>
        {filter && !atStart ? <button type="button" className="td-btn td-btn--flat" disabled={loading} onClick={() => fireAndForget(loadOlder)}>Load older logs</button> : null}
        <input className="td-console__filter" placeholder="Filter By Regex" title="Filter the log lines loaded in this tab" data-id="filterByRegexField" value={filter} onChange={(event) => {
          setFilter(event.target.value);
          if (!event.target.value) setFiltered(undefined);
        }} />
      </div>
      <div
        className="td-console__viewport"
        ref={viewport}
        tabIndex={0}
        aria-busy={loading || filtering}
        onScroll={(event) => {
          const el = event.currentTarget;
          stickToEnd.current = el.scrollHeight - el.scrollTop - el.clientHeight < 40;
          if (!filtering && el.scrollTop < 30 && el.scrollHeight > el.clientHeight) fireAndForget(loadOlder);
        }}
      >
        <div className="td-console__space" style={{ height: list.getTotalSize() }}>
          {loading || filtering ? <div className="td-console__spinner" role="status">{loading ? 'Loading…' : 'Filtering…'}</div> : null}
          {list.getVirtualItems().map(({ key, index, start }) => {
            const line = lines[index];
            const separator = hasSeparator(index);
            return (
              <div className={`td-log-line${separator ? ' td-log-line--separator' : ''}`} key={key} data-index={index} data-id="logLine" ref={list.measureElement} style={{ top: start }}>
                <div className="td-log-line__ts">{separator ? stamp(line.timestamp) : ''}</div>
                <div className="td-log-line__entry">{line.text}</div>
              </div>
            );
          })}
        </div>
      </div>
      <button type="button" className="td-btn td-btn--flat td-console__jump" data-id="jumpToEndButton" onClick={() => list.scrollToEnd()}>
        <Icon name="arrow-down" />Jump to end
      </button>
    </div>
  );
}

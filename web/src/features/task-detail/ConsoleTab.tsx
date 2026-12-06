import { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import { api, apiUrl, getToken } from '../../lib/api';
import { Icon } from './widgets';
import type { TaskFull } from './api';
import { fireAndForget } from '../../lib/async';

type LogEvent = { timestamp: number; msg: string; level?: string; worker?: string };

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
  const [events, setEvents] = useState<LogEvent[]>([]);
  const [total, setTotal] = useState<number | null>(null);
  const [atStart, setAtStart] = useState(false);
  const [loading, setLoading] = useState(true);
  const [filter, setFilter] = useState('');
  const viewport = useRef<HTMLDivElement>(null);
  const stickToEnd = useRef(true);

  const fetchPage = useCallback(async (from: number | null, earlier: boolean) => {
    const res = await api<{ events: LogEvent[]; total?: number }>('events.get_task_log', {
      task: task.id,
      batch_size: BATCH,
      navigate_earlier: earlier,
      ...(from === null ? {} : { from_timestamp: from }),
    });
    return res;
  }, [task.id]);

  useEffect(() => {
    const scope = { cancelled: false };
    setLoading(true);
    fireAndForget(async () => {
      const res = await fetchPage(null, true);
      if (scope.cancelled) return;
      const sorted = (res.events ?? []).slice().sort((a, b) => a.timestamp - b.timestamp);
      setEvents(sorted);
      setTotal(res.total ?? sorted.length);
      setAtStart((res.events ?? []).length === 0 || (res.total ?? 0) <= sorted.length);
      setLoading(false);
      stickToEnd.current = true;
    }, () => { if (!scope.cancelled) setLoading(false); });
    return () => { scope.cancelled = true; };
  }, [fetchPage, refreshKey]);

  useEffect(() => {
    const el = viewport.current;
    if (el && stickToEnd.current) el.scrollTop = el.scrollHeight;
  }, [events, filter]);

  const loadOlder = useCallback(async () => {
    if (loading || atStart || !events.length) return;
    setLoading(true);
    const el = viewport.current;
    const prevHeight = el?.scrollHeight ?? 0;
    const res = await fetchPage(events[0].timestamp, true);
    const older = (res.events ?? []).slice().sort((a, b) => a.timestamp - b.timestamp);
    if (!older.length) setAtStart(true);
    stickToEnd.current = false;
    setEvents((current) => [...older, ...current]);
    setLoading(false);
    requestAnimationFrame(() => { if (el) el.scrollTop = el.scrollHeight - prevHeight; });
  }, [atStart, events, fetchPage, loading]);

  const regex = useMemo(() => {
    if (!filter) return null;
    try { return new RegExp(filter, 'i'); } catch { return null; }
  }, [filter]);

  const lines = useMemo(() => {
    const shown = events
      .map((event, i) => ({ key: `${event.timestamp}-${i}`, ts: event.timestamp, text: (event.msg ?? '').replace(ANSI, '') }))
      .filter((line) => !regex || regex.test(line.text));
    // A separator starts each new second of log time.
    return shown.map((line, i) => ({ ...line, separator: i === 0 || Math.floor(line.ts / 1000) !== Math.floor(shown[i - 1].ts / 1000) }));
  }, [events, regex]);

  const download = async () => {
    const res = await fetch(`${apiUrl('events.download_task_log')}?line_type=text&task=${task.id}`, { headers: getToken() ? { Authorization: `Bearer ${getToken()}` } : {} });
    const url = URL.createObjectURL(await res.blob());
    const a = document.createElement('a');
    a.href = url;
    a.download = `Log - ${task.id}.txt`;
    a.click();
    URL.revokeObjectURL(url);
  };

  if (!loading && total === 0 && !events.length) {
    return <div className="td-no-output"><Icon name="log" className="td-xxl" /><h4>NO LOG DATA</h4></div>;
  }

  return (
    <div className="td-console">
      <div className="td-console__header">
        <div className="td-ellipsis" title={task.last_worker}><b>Hostname:</b> {task.last_worker ?? ''}</div>
        <button type="button" className="td-btn td-btn--stroked" data-id="downloadFullLogButton" onClick={() => void download()}><Icon name="download" />Download full log</button>
        <input className="td-console__filter" placeholder="Filter By Regex" data-id="filterByRegexField" value={filter} onChange={(event) => setFilter(event.target.value)} />
      </div>
      <div
        className="td-console__viewport"
        ref={viewport}
        tabIndex={0}
        onScroll={(event) => {
          const el = event.currentTarget;
          stickToEnd.current = el.scrollHeight - el.scrollTop - el.clientHeight < 40;
          if (el.scrollTop < 30) void loadOlder();
        }}
      >
        {loading ? <div className="td-console__spinner">Loading…</div> : null}
        {lines.map((line) => (
          <div className={`td-log-line ${line.separator ? 'td-log-line--separator' : ''}`} key={line.key} data-id="logLine">
            <div className="td-log-line__ts">{line.separator ? stamp(line.ts) : ''}</div>
            <div className="td-log-line__entry">{line.text}</div>
          </div>
        ))}
      </div>
      <button type="button" className="td-btn td-btn--flat td-console__jump" data-id="jumpToEndButton" onClick={() => { const el = viewport.current; if (el) el.scrollTop = el.scrollHeight; }}>
        <Icon name="arrow-down" />Jump to end
      </button>
    </div>
  );
}

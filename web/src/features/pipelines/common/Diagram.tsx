import { useEffect, useLayoutEffect, useMemo, useRef, useState, type MouseEvent as ReactMouseEvent } from 'react';
import { arrowBetween, type Arrow, type DagItem } from './dag';
import { durationLabel } from './ui';

function PipelineStep({ item, selected, onOpenConsole, onExpand }: { item: DagItem; selected: boolean; onOpenConsole: () => void; onExpand: () => void }) {
  const data = item.data;
  const status = data.status || 'pending';
  const [now, setNow] = useState(() => Date.now() / 1000);
  useEffect(() => {
    if (!data.job_started || data.job_ended || status !== 'running') return undefined;
    const timer = window.setInterval(() => setNow(Date.now() / 1000), 1000);
    return () => window.clearInterval(timer);
  }, [data.job_started, data.job_ended, status]);
  const runtime = data.job_ended ? data.job_ended - (data.job_started ?? 0) : data.job_started && status === 'running' ? now - data.job_started : null;
  return (
    <div className={`dp-step${selected ? ' selected' : ''}`} data-status={status} data-id="stepContainer">
      <div className={`dp-step__title${data.isStage ? ' stage' : ''}`}>
        {data.isStage ? <span className="al-icon al-ico-grid-view" /> : <span className={`al-icon al-ico-type-${(data.job_type ?? 'training').replace('_', '-')}`} title={data.job_type ?? 'training'} />}
        <div className="dp-step__name" title={item.name}>{item.name}</div>
        {data.isStage ? (
          <button type="button" className="dp-step__btn al-icon al-ico-zoom-to-fit" title="Expand stage" data-id="openStage" onClick={(event) => { event.stopPropagation(); onExpand(); }} />
        ) : (
          <button type="button" className="dp-step__btn dp-step__console al-icon al-ico-console" data-id="stepResultButton" title="Details" onClick={(event) => { event.stopPropagation(); onOpenConsole(); }} />
        )}
      </div>
      <div className={`dp-step__footer${data.isStage ? ' stage' : ''}`} data-id="stepFooter">
        {data.isStage ? (
          <>{data.numberOfStepsInStage} Step{(data.numberOfStepsInStage ?? 0) > 1 ? 's' : ''}</>
        ) : (
          <div className="dp-step__footer-grid">
            <div className="start">{status !== 'pending' ? <span className={`al-icon al-ico-status-${status}`} data-id="stepStatusIcon" /> : null}</div>
            <div className="center">{data.stage}</div>
            <div className="end">{data.job_started ? durationLabel(runtime) : null}</div>
          </div>
        )}
      </div>
    </div>
  );
}

/** Pipeline DAG with draggable scrolling and step arrows. */
export function Diagram({
  rows,
  selectedId,
  extended,
  shrink,
  resetKey,
  onSelect,
  onOpenLog,
  onExpandStage,
}: {
  rows: DagItem[][];
  selectedId?: string;
  extended: boolean;
  shrink?: boolean;
  resetKey: string;
  onSelect: (item?: DagItem) => void;
  onOpenLog: (item: DagItem) => void;
  onExpandStage?: (item: DagItem) => void;
}) {
  const containerRef = useRef<HTMLDivElement>(null);
  const hostRefs = useRef(new Map<number, HTMLDivElement>());
  const dragging = useRef(false);
  const skipCenter = useRef(false);
  const [arrows, setArrows] = useState<Arrow[]>([]);
  const [width, setWidth] = useState(4000);
  const flat = useMemo(() => rows.flat(), [rows]);
  const stepWidth = 200;

  useLayoutEffect(() => {
    const container = containerRef.current;
    if (!container) return;
    const chart = Math.max(container.getBoundingClientRect().width, 4000, ...rows.map((row) => row.length * (stepWidth + 104)));
    setWidth(chart);
  }, [rows, stepWidth, resetKey]);

  useLayoutEffect(() => {
    const next = flat.flatMap((item) => item.parentIds.flatMap((parentId): Arrow[] => {
      const parent = parentId > 0 ? hostRefs.current.get(parentId) : undefined;
      const self = hostRefs.current.get(item.stepId);
      if (!parent || !self) return [];
      const from = { x: parent.offsetLeft, y: parent.offsetTop, w: parent.offsetWidth, h: parent.offsetHeight };
      const to = { x: self.offsetLeft, y: self.offsetTop, w: self.offsetWidth, h: self.offsetHeight };
      return [{ ...arrowBetween(from, to), sourceId: parentId, targetId: item.stepId }];
    }));
    setArrows(next);
  }, [flat, width, extended]);

  useEffect(() => {
    skipCenter.current = false;
  }, [resetKey]);

  useEffect(() => {
    const container = containerRef.current;
    if (!container || skipCenter.current || rows.length === 0) return;
    container.scrollTo({ left: (container.scrollWidth - container.getBoundingClientRect().width) / 2 });
  }, [rows, width]);

  const selectedItem = flat.find((item) => item.id === selectedId);
  const onMouseDown = (event: ReactMouseEvent<HTMLDivElement>) => {
    const container = containerRef.current;
    if (!container) return;
    const drag = { moved: false, last: { x: event.clientX, y: event.clientY } };
    const move = (e: MouseEvent) => {
      const dx = e.clientX - drag.last.x;
      const dy = e.clientY - drag.last.y;
      if (Math.abs(dx) + Math.abs(dy) > 0) {
        drag.moved = true;
        dragging.current = true;
        skipCenter.current = true;
        container.scrollTo({ left: container.scrollLeft - dx, top: container.scrollTop - dy });
        drag.last = { x: e.clientX, y: e.clientY };
        e.preventDefault();
      }
    };
    const up = () => {
      document.removeEventListener('mousemove', move);
      document.removeEventListener('mouseup', up);
      if (!drag.moved) dragging.current = false;
    };
    document.addEventListener('mousemove', move);
    document.addEventListener('mouseup', up);
  };

  const height = 50 + 132 * rows.length;
  const sorted = [...arrows].sort((a, b) => {
    const sa = selectedItem && (a.sourceId === selectedItem.stepId || a.targetId === selectedItem.stepId) ? 1 : 0;
    const sb = selectedItem && (b.sourceId === selectedItem.stepId || b.targetId === selectedItem.stepId) ? 1 : 0;
    return sa - sb;
  });

  return (
    <div
      ref={containerRef}
      className={`dp-diagram${shrink ? ' enter' : ''}${extended ? ' extend' : ''}`}
      tabIndex={1}
      data-id="pipelineContainer"
      onMouseDown={onMouseDown}
      onWheel={() => { skipCenter.current = true; }}
      onClick={() => {
        if (dragging.current) {
          dragging.current = false;
          return;
        }
        onSelect(undefined);
      }}
    >
      {rows.map((row, rowIndex) => (
        <div className="dp-level" key={rowIndex} style={{ width }}>
          {row.map((item) => (
            <div
              className="dp-step-host"
              key={item.id}
              ref={(element) => {
                if (element) hostRefs.current.set(item.stepId, element);
                else hostRefs.current.delete(item.stepId);
              }}
              onClick={(event) => {
                event.stopPropagation();
                if (selectedId !== item.id) onSelect(item);
              }}
            >
              <PipelineStep item={item} selected={selectedId === item.id} onOpenConsole={() => onOpenLog(item)} onExpand={() => onExpandStage?.(item)} />
            </div>
          ))}
        </div>
      ))}
      {width ? (
        <svg className={`dp-arrows${selectedItem ? ' selected' : ''}`} viewBox={`0 0 ${width} ${height}`} style={{ width, height }}>
          {sorted.map((arrow) => {
            const isTarget = selectedItem?.stepId === arrow.targetId;
            const isSource = selectedItem?.stepId === arrow.sourceId;
            return (
              <g key={`${arrow.sourceId}-${arrow.targetId}`} className={`${isTarget || isSource ? 'selected' : ''}${isSource ? ' outgoing' : ''}`}>
                <path d={arrow.path} fill="none" strokeWidth={2} />
                <polygon points="0,-6 12,0, 0,6" transform={arrow.head} />
              </g>
            );
          })}
        </svg>
      ) : null}
    </div>
  );
}

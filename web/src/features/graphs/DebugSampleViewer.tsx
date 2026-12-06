import { useCallback, useEffect, useRef, useState } from 'react';
import { createPortal } from 'react-dom';
import { api } from '../../lib/api';
import { fileName, isFileserverUrl, isVideoOrAudio, mediaKind, type DebugSampleRef } from './debugMedia';
import './graphs.css';
import { fireAndForget } from '../../lib/async';

type SampleResponse = { event?: DebugSampleRef; min_iteration?: number; max_iteration?: number; scroll_id?: string };
const VIEWER_AUTO_REFRESH_INTERVAL = 60 * 1000;
type View = { scale: number; x: number; y: number };

type Props = {
  sample: DebugSampleRef;
  /** The metric dropdown shows all metrics, so navigation crosses metrics. */
  isAllMetrics?: boolean;
  /** Without navigation the viewer only shows the given sample. */
  withoutNavigation?: boolean;
  /** Reloads the current sample every 60 seconds while the tab is visible (default true). */
  autoRefresh?: boolean;
  onEmbed?: (sample: DebugSampleRef) => void;
  onClose: () => void;
};

/** Full-screen debug sample viewer (official ImageViewerComponent). */
export function DebugSampleViewer({ sample, isAllMetrics = false, withoutNavigation = false, autoRefresh = true, onEmbed, onClose }: Props) {
  const containerRef = useRef<HTMLDivElement>(null);
  const imageRef = useRef<HTMLImageElement>(null);
  const [current, setCurrent] = useState<DebugSampleRef>(sample);
  const [range, setRange] = useState<{ min: number; max: number } | null>(null);
  const [iteration, setIteration] = useState(sample.iter);
  const [beginning, setBeginning] = useState(false);
  const [end, setEnd] = useState(false);
  const [loaded, setLoaded] = useState(false);
  const [natural, setNatural] = useState({ width: 0, height: 0 });
  const [view, setView] = useState<View>({ scale: 1, x: 0, y: 0 });
  const [fit, setFit] = useState(1);
  const [cursor, setCursor] = useState<{ x: number; y: number } | null>(null);
  const [dragging, setDragging] = useState(false);
  const [wheeling, setWheeling] = useState(false);
  const scrollId = useRef<string | null>(null);
  const zoomMode = useRef<'fit' | 'one' | null>(null);
  const currentRef = useRef(current);
  currentRef.current = current;
  const debounce = useRef<number>(0);
  const wheelTimer = useRef<number>(0);
  const kind = mediaKind(current.url);
  const player = isVideoOrAudio(current.url);
  const maxScale = Math.max(natural.width, natural.height, 1);

  const apply = useCallback((res: SampleResponse) => {
    if (!res.event) return false;
    if (res.event.url !== currentRef.current.url) setLoaded(false);
    setCurrent(res.event);
    setIteration(res.event.iter);
    setRange({ min: res.min_iteration ?? 0, max: res.max_iteration ?? 0 });
    scrollId.current = res.scroll_id ?? null;
    return true;
  }, []);

  useEffect(() => {
    if (withoutNavigation) return;
    fireAndForget(async () => {
      const res = await api<SampleResponse>('events.get_debug_image_sample', { task: sample.task, metric: sample.metric, variant: sample.variant, iteration: sample.iter, scroll_id: null, navigate_current_metric: !isAllMetrics });
      if (res.event) apply({ ...res, event: { ...res.event, task: res.event.task ?? sample.task } });
    });
  }, [sample, isAllMetrics, withoutNavigation, apply]);

  useEffect(() => {
    if (withoutNavigation || !autoRefresh) return undefined;
    const timer = window.setInterval(() => {
      if (document.visibilityState === 'hidden') return;
      const item = currentRef.current;
      setEnd(false);
      fireAndForget(async () => {
        const res = await api<SampleResponse>('events.get_debug_image_sample', { task: item.task, metric: item.metric, variant: item.variant, iteration: item.iter, scroll_id: null, navigate_current_metric: !isAllMetrics });
        if (res.event) apply({ ...res, event: { ...res.event, task: res.event.task ?? item.task } });
      });
    }, VIEWER_AUTO_REFRESH_INTERVAL);
    return () => window.clearInterval(timer);
  }, [withoutNavigation, autoRefresh, isAllMetrics, apply]);

  const navigate = useCallback(async (earlier: boolean, byIteration: boolean) => {
    if (withoutNavigation) return;
    const res = await api<SampleResponse>('events.next_debug_image_sample', { task: currentRef.current.task, scroll_id: scrollId.current, navigate_earlier: earlier, ...(byIteration ? { next_iteration: true } : {}) });
    if (!res.event) {
      if (earlier) setBeginning(true); else setEnd(true);
      setLoaded(true);
      return;
    }
    apply({ ...res, event: { ...res.event, task: res.event.task ?? currentRef.current.task } });
    if (earlier) setEnd(false); else setBeginning(false);
  }, [withoutNavigation, apply]);

  const next = useCallback(() => { if (!end && !withoutNavigation) { setLoaded(false); void navigate(false, false); } }, [end, withoutNavigation, navigate]);
  const previous = useCallback(() => { if (!beginning && !withoutNavigation) { setLoaded(false); void navigate(true, false); } }, [beginning, withoutNavigation, navigate]);

  const fitToScreen = useCallback(() => {
    const container = containerRef.current;
    const image = imageRef.current;
    if (!container || !image || !image.naturalWidth) return;
    zoomMode.current = 'fit';
    const scale = Math.min((container.clientHeight - 120) / image.naturalHeight, (container.clientWidth - 120) / image.naturalWidth);
    setFit(scale);
    setView({ scale, x: 0, y: 0 });
  }, []);

  const oneToOne = () => { zoomMode.current = 'one'; setView({ scale: 1, x: 0, y: 0 }); };
  const zoom = useCallback((up: boolean) => setView((state) => ({ ...state, scale: Math.min(maxScale, Math.max(state.scale + state.scale * (up ? 1 : -1) * 0.1, 0.1)) })), [maxScale]);

  const onKey = useCallback((event: KeyboardEvent) => {
    if (event.key === 'Escape') onClose();
    else if (event.key === 'ArrowRight') next();
    else if (event.key === 'ArrowLeft') previous();
    else if (event.key === 'ArrowUp' && !end && !withoutNavigation) { setLoaded(false); void navigate(false, true); }
    else if (event.key === 'ArrowDown' && !beginning && !withoutNavigation) { setLoaded(false); void navigate(true, true); }
    else if (event.key === '+') zoom(true);
    else if (event.key === '-') zoom(false);
  }, [onClose, next, previous, navigate, end, beginning, withoutNavigation, zoom]);
  useEffect(() => {
    document.addEventListener('keydown', onKey);
    return () => document.removeEventListener('keydown', onKey);
  }, [onKey]);

  const onWheel = (event: React.WheelEvent, fromOutside = false) => {
    if (player) return;
    window.clearTimeout(wheelTimer.current);
    setWheeling(true);
    wheelTimer.current = window.setTimeout(() => setWheeling(false), 300);
    const rect = imageRef.current?.getBoundingClientRect();
    setView((state) => {
      const newScale = Math.min(maxScale, Math.max(state.scale - (event.deltaY > 0 ? 0.1 : -0.1) * state.scale, 0.1));
      const ratio = newScale / state.scale;
      if (newScale > fit || event.deltaY < 0) {
        if (fromOutside || !rect) return { ...state, scale: newScale };
        return {
          scale: newScale,
          x: state.x - (((event.clientX - rect.left) - rect.width / 2) / rect.width) * (rect.width * ratio - rect.width),
          y: state.y - (((event.clientY - rect.top) - rect.height / 2) / rect.height) * (rect.height * ratio - rect.height),
        };
      }
      if (newScale > 0.1) return { scale: newScale, x: state.x - state.x / 10, y: state.y - state.y / 10 };
      return state;
    });
  };

  const changeIteration = (value: number) => {
    setIteration(value);
    window.clearTimeout(debounce.current);
    debounce.current = window.setTimeout(() => {
      const item = currentRef.current;
      fireAndForget(async () => {
        const res = await api<SampleResponse>('events.get_debug_image_sample', { task: item.task, metric: item.metric, variant: item.variant, iteration: value, scroll_id: scrollId.current, navigate_current_metric: !isAllMetrics });
        if (!res.event) return;
        apply({ ...res, event: { ...res.event, task: res.event.task ?? item.task } });
        setBeginning(false);
        setEnd(false);
      });
    }, 100);
  };

  const download = () => {
    const url = new URL(current.url, window.location.origin);
    if (isFileserverUrl(current.url)) url.searchParams.set('download', '');
    const anchor = document.createElement('a');
    anchor.href = url.toString();
    if (!withoutNavigation) anchor.download = fileName(url.pathname);
    anchor.target = '_blank';
    anchor.click();
  };

  const onImageLoad = () => {
    const image = imageRef.current;
    if (!image) return;
    setNatural({ width: image.naturalWidth, height: image.naturalHeight });
    setLoaded(true);
    if (zoomMode.current === 'one') oneToOne(); else fitToScreen();
  };

  const title = current.metric ? `${current.metric} - ${current.variant}` : '';
  const showIteration = range && !withoutNavigation && (range.max !== range.min || range.min > 0);
  const fileserver = isFileserverUrl(current.url);

  return createPortal(
    <div className="gr-dialog-backdrop gr-image-backdrop" data-id="debugSampleViewer">
      <div className="gr-dialog gr-image-dialog">
        <div className="gr-image-header">
          <div className="gr-image-title third"><h1 className="ellipsis" title={title} data-id="debugSampleName">{title}</h1></div>
          <div className="gr-image-iteration third" data-id="iterationPanel">
            {showIteration ? (
              <>
                <span>Iteration <span className="gr-image-number" data-id="iterationCount">{iteration}</span></span>
                {range.max !== range.min ? <input type="range" className="gr-iter-slider" min={range.min} max={range.max} step={1} value={iteration} data-id="iterationSlider" onChange={(event) => changeIteration(Number(event.target.value))} /> : null}
              </>
            ) : null}
          </div>
          <div className="gr-image-actions third">
            <button type="button" className="gr-viewer-action" title="Copy embed code" data-id="copyEmbedCodeButton" style={{ visibility: onEmbed ? 'visible' : 'hidden' }} onClick={() => onEmbed?.(current)}><i className="al-icon al-ico-code-square" /></button>
            <button type="button" className="gr-viewer-action" title={fileserver ? 'Download' : 'Open in a new tab'} data-id="downloadButton" onClick={download}><i className={`al-icon ${fileserver ? 'al-ico-download' : 'al-ico-export sm-md'}`} /></button>
            <button type="button" className="gr-viewer-action" title="Close" data-id="closeButton" onClick={onClose}><i className="al-icon al-ico-dialog-x" /></button>
          </div>
        </div>
        <div className="gr-image-container" ref={containerRef} data-id="fullScreenContainer" onWheel={(event) => onWheel(event, true)}>
          {kind === 'image' ? (
            <div
              className={`gr-sizeable${dragging ? ' dragging' : ''}${wheeling ? ' wheeling' : ''}`}
              style={{ width: Math.floor(natural.width * view.scale), height: Math.floor(natural.height * view.scale), transform: `translate(${view.x}px, ${view.y}px)`, visibility: loaded ? 'visible' : 'hidden' }}
              onDragStart={(event) => event.preventDefault()}
              onMouseMove={(event) => { if (dragging) setView((state) => ({ ...state, x: state.x + event.movementX, y: state.y + event.movementY })); }}
              onWheel={(event) => { event.stopPropagation(); onWheel(event); }}
            >
              <img
                ref={imageRef}
                src={current.url}
                alt={current.variant}
                data-id="SampleSource"
                onLoad={onImageLoad}
                onMouseMove={(event) => setCursor({ x: Math.floor(event.nativeEvent.offsetX / view.scale), y: Math.floor(event.nativeEvent.offsetY / view.scale) })}
                onMouseDown={() => setDragging(true)}
                onMouseUp={() => setDragging(false)}
                onMouseOut={() => { setDragging(false); setCursor(null); }}
              />
            </div>
          ) : kind === 'player' ? (
            <video className="gr-player" src={current.url} autoPlay controls />
          ) : (
            <iframe className="gr-html-frame" src={current.url} title={current.variant} referrerPolicy="origin-when-cross-origin" sandbox="allow-scripts allow-popups" />
          )}
          {kind === 'image' ? (
            <div className="gr-controllers">
              <button type="button" className={`gr-controller gr-fit${view.scale === fit ? ' disabled' : ''}`} title="Fit to window" data-id="fitToScreenButton" onClick={fitToScreen}><i className="al-icon al-ico-fit" /></button>
              <div className="gr-controller gr-zoom">
                <button type="button" className={maxScale <= view.scale ? 'disabled' : ''} title="Zoom in" data-id="ZoomInButton" onClick={() => zoom(true)}><i className="al-icon al-ico-plus" /></button>
                <button type="button" className={view.scale === 1 ? 'disabled' : ''} title="Zoom to 1:1" data-id="zoomTo1:1Ratio" onClick={oneToOne}><i className="al-icon al-ico-zoom-1-to-1 sm-md" /></button>
                <button type="button" title="Zoom out" data-id="zoomOutButton" onClick={() => zoom(false)}><i className="al-icon al-ico-minus" /></button>
              </div>
            </div>
          ) : null}
          {!withoutNavigation ? (
            <div className="gr-image-navigation">
              <button type="button" className={`gr-controller gr-next${end ? ' disabled' : ''}`} data-id="nextButton" onClick={next}><i className="al-icon al-ico-next" /></button>
              <button type="button" className={`gr-controller gr-previous${beginning ? ' disabled' : ''}`} data-id="previousButton" onClick={previous}><i className="al-icon al-ico-previous" /></button>
            </div>
          ) : null}
        </div>
        {kind === 'image' ? (
          <div className="gr-footer-info">
            <div className="gr-params" title="Image Width & Height in pixels"><span className="single"><label>w: </label>{natural.width}</span><span className="single"><label>h: </label>{natural.height}</span></div>
            <div className="gr-params" title="Tracks cursor coordinates" data-id="coordiantesPanel">
              <span className="single" data-id="xPositionCoordinate">x: <span style={{ visibility: dragging ? 'hidden' : 'visible' }}>{cursor?.x ?? ''}</span></span>
              <span className="single" data-id="yPositionCoordinate">y: <span style={{ visibility: dragging ? 'hidden' : 'visible' }}>{cursor?.y ?? ''}</span></span>
            </div>
            <div className="gr-params" title="Image zoom" data-id="Zoomdescription"><span className="double">Zoom: {Math.round(view.scale * 100)}%</span></div>
          </div>
        ) : null}
      </div>
    </div>,
    document.body,
  );
}

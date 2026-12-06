import { useRef, useState } from 'react';

const ARROWS = 'M13.79,19.79l1.61,1.61c-1.06.38-2.2.6-3.4.6-5.52,0-10-4.48-10-10,0-1.97.58-3.8,1.56-5.35l-.93-.93c-.27-.27-.08-.72.3-.72h3.64c.23,0,.42.19.42.42v3.64c0,.38-.46.57-.72.3l-1.25-1.25c-.65,1.15-1.02,2.48-1.02,3.89,0,4.41,3.59,8,8,8,.62,0,1.21-.08,1.79-.21ZM20.03,17.94c1.23-1.66,1.97-3.71,1.97-5.94,0-5.52-4.48-10-10-10-1.19,0-2.33.22-3.4.6l1.61,1.61c.58-.13,1.17-.21,1.79-.21,4.41,0,8,3.59,8,8,0,1.67-.52,3.22-1.4,4.51l-.87-.87c-.27-.27-.72-.08-.72.3v3.64c0,.23.19.42.42.42h3.64c.38,0,.57-.46.3-.72l-1.34-1.34Z';
const PLAY = 'M14.89,12.29l-3.99,3.05c-.33.26-.9.07-.9-.29v-6.09c0-.36.57-.54.9-.29l3.99,3.05c.15.14.15.44,0,.57Z';
const PAUSE = 'M15,10v4c0,.55-.45,1-1,1s-1-.45-1-1v-4c0-.55.45-1,1-1s1,.45,1,1ZM10,9c-.55,0-1,.45-1,1v4c0,.55.45,1,1,1s1-.45,1-1v-4c0-.55-.45-1-1-1Z';

/** Refresh button with an auto-refresh toggle. */
export function RefreshButton({ auto, onAuto, onRefresh, spin }: { auto: boolean; onAuto: (value: boolean) => void; onRefresh: () => void; spin?: boolean }) {
  const [menu, setMenu] = useState(false);
  const timer = useRef<number | undefined>(undefined);
  const show = () => { window.clearTimeout(timer.current); timer.current = window.setTimeout(() => setMenu(true), 300); };
  const hide = () => { window.clearTimeout(timer.current); timer.current = window.setTimeout(() => setMenu(false), 500); };
  return (
    <div className="dp-refresh-wrap" onMouseEnter={show} onMouseLeave={hide}>
      {menu ? (
        <div className="dp-refresh-wrap__menu">
          <label className="dp-switch" data-id="autoRefreshToggle">
            <input type="checkbox" checked={auto} onChange={(event) => onAuto(event.target.checked)} />
            <span className="track" />
            <span className={`toggle-label${auto ? ' enabled' : ''}`}>AUTO REFRESH</span>
          </label>
          <span className="dot">•</span>
          <button type="button" className="dp-refresh-wrap__link" data-id="refreshButton" onClick={onRefresh}>REFRESH</button>
        </div>
      ) : null}
      <button type="button" className="dp-icon-button dp-refresh" data-id="Auto Refresh" aria-label="Refresh" onClick={onRefresh}>
        <svg className={spin ? 'rotate' : undefined} xmlns="http://www.w3.org/2000/svg" width="24" height="24" viewBox="0 0 24 24" aria-hidden="true">
          <path d={ARROWS} fill="#8492c2" />
          <path d={auto ? PLAY : PAUSE} fill="#a9c800" />
        </svg>
      </button>
    </div>
  );
}

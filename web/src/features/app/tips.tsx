import { useEffect, useState } from 'react';
import { Modal } from '../../components/ui';
import { loadPreferences, savePreferences } from '../../lib/preferences';
import './app-shell.css';
import { fireAndForget } from '../../lib/async';
import { readJson } from '../../lib/json';

export type Tip = { title: string; image: string; content: string; context?: string; feature?: string };

const COOLDOWN_MS = 1000 * 60 * 60 * 24 * 3;
const NEXT_KEY = 'nextTimeToShowTips';
const VISITED_KEY = 'tipVisitedIndex';

const tipsCache: { tips: Promise<Tip[]> | null } = { tips: null };

async function fetchTips(): Promise<Tip[]> {
  try {
    const data = await readJson<{ onboarding?: Tip[] }>(await fetch('/onboarding.json'));
    return data.onboarding ?? [];
  } catch {
    return [];
  }
}

/** Loads the pro tips once. */
export function loadTips(): Promise<Tip[]> {
  tipsCache.tips ??= fetchTips();
  return tipsCache.tips;
}

/** True when the next pro tip may be shown. */
export function tipsDue(): boolean {
  const stored = window.localStorage.getItem(NEXT_KEY);
  return !stored || new Date(stored).getTime() <= Date.now();
}

/** Starts the cooldown until the next pro tip. */
export function markTipsShown() {
  window.localStorage.setItem(NEXT_KEY, new Date(Date.now() + COOLDOWN_MS).toISOString());
}

/** Clears the pro tips cooldown. */
export function resetTipsCooldown() {
  window.localStorage.removeItem(NEXT_KEY);
}

/** Turns pro tips off in the user preferences. */
export async function neverShowTipsAgain(never: boolean) {
  await savePreferences({ hideProTips: never });
  if (!never) resetTipsCooldown();
}

/** True unless the user turned pro tips off. */
export async function tipsEnabled(): Promise<boolean> {
  try { return !(await loadPreferences()).hideProTips; } catch { return true; }
}

const lightImage = (src: string) => {
  const parts = src.split('.');
  if (parts.length < 2) return src;
  parts[parts.length - 2] = `${parts[parts.length - 2]}-light`;
  return parts.join('.');
};

/** Pro tips dialog with next and previous tips. */
export function ProTipsDialog({ onClose, hideDontShow = true, automatic = false }: { onClose: () => void; hideDontShow?: boolean; automatic?: boolean }) {
  const [tips, setTips] = useState<Tip[]>([]);
  const [index, setIndex] = useState(0);
  const [never, setNever] = useState(false);
  const [error, setError] = useState('');
  const [rawStart] = useState(() => parseInt(window.localStorage.getItem(VISITED_KEY) ?? '', 10) || 0);
  const [visited, setVisited] = useState(0);
  useEffect(() => {
    fireAndForget(async () => {
      const all = await loadTips();
      if (!all.length) { setError('No tips available'); return; }
      const start = rawStart % all.length;
      setTips(all);
      setIndex(start);
      setVisited(start + 1);
      window.localStorage.setItem(VISITED_KEY, `${start + 1}`);
    });
  }, [rawStart]);
  const go = (next: number) => {
    setIndex(next);
    if (visited <= next) { setVisited(next + 1); window.localStorage.setItem(VISITED_KEY, `${next + 1}`); }
  };
  const close = () => {
    if (automatic) markTipsShown();
    if (never) void neverShowTipsAgain(true);
    onClose();
  };
  const tip = tips[index];
  const light = document.documentElement.dataset.theme === 'light';
  const image = tip?.image ? (light ? lightImage(tip.image) : tip.image) : '';
  return (
    <Modal title={tip?.title ?? 'Pro Tips'} iconClass="al-ico-tips" onClose={close} width={712}>
      {error ? <div className="error-banner" role="alert">{error}</div> : null}
      {tip ? (
        <div className="tip">
          <div className="tip__container">
            {image ? <div className={`tip__image${tip.content ? '' : ' full'}`} style={{ backgroundImage: `url(${image})` }} role="img" aria-label={tip.title} /> : null}
            {tip.content ? <div className="tip__content" dangerouslySetInnerHTML={{ __html: tip.content }} /> : null}
          </div>
          <div className={`tip__footer${hideDontShow && tips.length === 1 ? ' no-gap' : ''}`}>
            <label className={`tip__dont-show${hideDontShow ? ' invisible' : ''}`} title="Can also be set from the User Preferences section in the Profile page">
              <input type="checkbox" checked={never} onChange={(event) => setNever(event.target.checked)} /> <span className="tip__cbx">Don't show again</span>
            </label>
            {tips.length > 1 ? (
              <>
                <div className="tip__nav">
                  <button type="button" className="tip__arrow" data-id="previousButton" aria-label="Previous tip" onClick={() => go((index - 1 + tips.length) % tips.length)}><span className="al-icon al-ico-previous" /></button>
                  <button type="button" className="tip__arrow" data-id="nextButton" aria-label="Next tip" onClick={() => go((index + 1) % tips.length)}><span className="al-icon al-ico-next" /></button>
                </div>
                <div className="tip__page" data-id="proTipsPageCount">{`${index + 1} / ${tips.length}`}</div>
              </>
            ) : null}
          </div>
        </div>
      ) : null}
    </Modal>
  );
}

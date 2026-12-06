import { useCallback, useEffect, useLayoutEffect, useRef, useState, type ReactNode } from 'react';
import { createPortal } from 'react-dom';
import { targetElement } from '../../../lib/dom';
import { fireAndForget } from '../../../lib/async';

export type MenuItem = {
  label?: string;
  icon?: string;
  onClick?: () => void;
  disabled?: boolean;
  divider?: boolean;
  checked?: boolean;
  selectable?: boolean;
  keepOpen?: boolean;
  children?: MenuItem[];
  render?: (close: () => void) => ReactNode;
  testId?: string;
  suffix?: ReactNode;
};

type Anchor = { left: number; right: number; top: number; bottom: number };

function toAnchor(rect: DOMRect): Anchor {
  return { left: rect.left, right: rect.right, top: rect.top, bottom: rect.bottom };
}

export function MenuPopup({
  anchor,
  items,
  onClose,
  side = 'below',
  align = 'start',
  className,
}: {
  anchor: Anchor;
  items: MenuItem[];
  onClose: () => void;
  side?: 'below' | 'right';
  align?: 'start' | 'end';
  className?: string;
}) {
  const ref = useRef<HTMLDivElement>(null);
  const [pos, setPos] = useState<{ left: number; top: number } | null>(null);
  const [openSub, setOpenSub] = useState<{ index: number; anchor: Anchor } | null>(null);

  useLayoutEffect(() => {
    const el = ref.current;
    if (!el) return;
    const w = el.offsetWidth;
    const h = el.offsetHeight;
    let left = side === 'right' ? anchor.right : align === 'end' ? anchor.right - w : anchor.left;
    let top = side === 'right' ? anchor.top : anchor.bottom;
    if (left + w > window.innerWidth - 8) left = side === 'right' ? Math.max(8, anchor.left - w) : Math.max(8, window.innerWidth - w - 8);
    if (top + h > window.innerHeight - 8) top = Math.max(8, window.innerHeight - h - 8);
    setPos({ left: Math.max(8, left), top });
  }, [anchor, side, align]);

  return createPortal(
    <div
      ref={ref}
      className={`dp-menu${className ? ` ${className}` : ''}`}
      role="menu"
      style={pos ? { left: pos.left, top: pos.top } : { left: -9999, top: -9999 }}
      onMouseDown={(event) => event.stopPropagation()}
      onClick={(event) => event.stopPropagation()}
    >
      {items.map((item, index) => {
        if (item.divider) return <hr key={`d${index}`} />;
        if (item.render) return <div key={`r${index}`} className="dp-menu__custom">{item.render(onClose)}</div>;
        const hasSub = Boolean(item.children?.length);
        return (
          <button
            key={`${item.label}${index}`}
            type="button"
            role="menuitem"
            className={`dp-menu__item${openSub?.index === index ? ' open' : ''}`}
            disabled={item.disabled}
            data-id={item.testId}
            onMouseEnter={(event) => {
              if (hasSub && !item.disabled) setOpenSub({ index, anchor: toAnchor(event.currentTarget.getBoundingClientRect()) });
              else setOpenSub(null);
            }}
            onClick={(event) => {
              if (hasSub) {
                setOpenSub({ index, anchor: toAnchor(event.currentTarget.getBoundingClientRect()) });
                return;
              }
              item.onClick?.();
              if (!item.keepOpen) onClose();
            }}
          >
            {item.selectable ? (
              <span className={`al-icon ${item.checked ? 'al-ico-success' : ''} dp-menu__check`} />
            ) : item.icon ? (
              <span className={`al-icon ${item.icon}`} />
            ) : null}
            <span className="dp-menu__label">{item.label}</span>
            {item.suffix}
            {hasSub ? <span className="al-icon al-ico-caret-right dp-menu__caret" /> : null}
          </button>
        );
      })}
      {openSub && items[openSub.index]?.children ? (
        <MenuPopup anchor={openSub.anchor} items={items[openSub.index].children as MenuItem[]} onClose={onClose} side="right" />
      ) : null}
    </div>,
    document.body,
  );
}

export function useDismiss(active: boolean, close: () => void) {
  useEffect(() => {
    if (!active) return undefined;
    const onDown = (event: MouseEvent) => {
      if (!targetElement(event.target)?.closest('.dp-menu')) close();
    };
    const onKey = (event: KeyboardEvent) => {
      if (event.key === 'Escape') close();
    };
    document.addEventListener('mousedown', onDown);
    document.addEventListener('keydown', onKey);
    return () => {
      document.removeEventListener('mousedown', onDown);
      document.removeEventListener('keydown', onKey);
    };
  }, [active, close]);
}

export function MenuButton({
  className,
  children,
  items,
  title,
  align = 'start',
  testId,
  disabled,
  onOpenChange,
}: {
  className?: string;
  children?: ReactNode;
  items: MenuItem[];
  title?: string;
  align?: 'start' | 'end';
  testId?: string;
  disabled?: boolean;
  onOpenChange?: (open: boolean) => void;
}) {
  const [anchor, setAnchor] = useState<Anchor | null>(null);
  const close = useCallback(() => {
    setAnchor(null);
    onOpenChange?.(false);
  }, [onOpenChange]);
  useDismiss(Boolean(anchor), close);
  return (
    <>
      <button
        type="button"
        className={`${className ?? ''}${anchor ? ' menu-opened' : ''}`}
        title={title}
        aria-label={title}
        aria-haspopup="menu"
        aria-expanded={Boolean(anchor)}
        data-id={testId}
        disabled={disabled}
        onClick={(event) => {
          event.stopPropagation();
          if (anchor) close();
          else {
            setAnchor(toAnchor(event.currentTarget.getBoundingClientRect()));
            onOpenChange?.(true);
          }
        }}
      >
        {children}
      </button>
      {anchor ? <MenuPopup anchor={anchor} items={items} onClose={close} align={align} /> : null}
    </>
  );
}

export function ContextMenu({ at, items, onClose }: { at: { x: number; y: number }; items: MenuItem[]; onClose: () => void }) {
  useDismiss(true, onClose);
  return <MenuPopup anchor={{ left: at.x, right: at.x, top: at.y, bottom: at.y }} items={items} onClose={onClose} />;
}

const TAG_PALETTE = ['#803d3d', '#833e65', '#492d4e', '#5b3b80', '#38406e', '#013b6a', '#023f5c', '#385879', '#3a7777', '#326c34', '#2e521b', '#44573f', '#605c2b', '#846300', '#895200', '#7b331e', '#6e5056', '#596c71', '#2a4958', '#434141'];

export function tagColors(caption: string): { background: string; color: string } {
  const sum = Array.from(caption).reduce((total, char) => total + char.charCodeAt(0), 0);
  return { background: TAG_PALETTE[sum % TAG_PALETTE.length], color: '#fff' };
}

export function Tag({ caption, sys, onRemove, title }: { caption: string; sys?: boolean; onRemove?: () => void; title?: string }) {
  const colors = sys ? { background: '#8a5a00', color: '#fff' } : tagColors(caption);
  return (
    <span className={`dp-tag${sys ? ' dp-tag--sys' : ''}`} style={{ '--tag-bg': colors.background, '--tag-fg': colors.color }} title={title ?? caption} data-id="tagName">
      <span className="dp-tag__text">{caption}</span>
      {onRemove ? (
        <button
          type="button"
          className="dp-tag__remove al-icon al-ico-dialog-x"
          aria-label={`Remove tag ${caption}`}
          onClick={(event) => {
            event.stopPropagation();
            onRemove();
          }}
        />
      ) : null}
      <span className="dp-tag__arrow" />
    </span>
  );
}

export function EmptyTags() {
  return (
    <svg xmlns="http://www.w3.org/2000/svg" width="140" height="18" viewBox="0 0 140 18" className="dp-empty-tags" aria-hidden="true">
      {[0, 51, 99].map((pos) => (
        <g key={pos} transform={`translate(${pos})`}>
          <path d="M3.961-1H34l7 9-7 9H3.961A3.981 3.981 0 0 1 0 13V3a3.981 3.981 0 0 1 3.961-4z" transform="translate(0 1)" className="dp-empty-tags__shape" />
          <rect width="23" height="6" rx="3" transform="translate(6 6)" className="dp-empty-tags__text" />
        </g>
      ))}
    </svg>
  );
}

export function Checkbox({
  checked,
  indeterminate,
  onChange,
  disabled,
  label,
  testId,
}: {
  checked: boolean;
  indeterminate?: boolean;
  onChange?: (checked: boolean) => void;
  disabled?: boolean;
  label?: ReactNode;
  testId?: string;
}) {
  const ref = useRef<HTMLInputElement>(null);
  useEffect(() => {
    if (ref.current) ref.current.indeterminate = Boolean(indeterminate);
  }, [indeterminate]);
  return (
    <label className="dp-checkbox" onClick={(event) => event.stopPropagation()}>
      <input
        ref={ref}
        type="checkbox"
        checked={checked}
        disabled={disabled}
        data-id={testId}
        onChange={(event) => onChange?.(event.target.checked)}
      />
      <span className="dp-checkbox__box" />
      {label ? <span className="dp-checkbox__label">{label}</span> : null}
    </label>
  );
}

export function ToggleGroup<T extends string | boolean>({
  options,
  value,
  onChange,
  className,
}: {
  options: { value: T; icon?: string; label: string; text?: string }[];
  value: T;
  onChange: (value: T) => void;
  className?: string;
}) {
  return (
    <div className={`dp-toggle${className ? ` ${className}` : ''}`} role="group">
      {options.map((option) => (
        <button
          key={String(option.value)}
          type="button"
          title={option.label}
          aria-label={option.label}
          aria-pressed={option.value === value}
          className={`dp-toggle__button${option.value === value ? ' checked' : ''}`}
          onClick={() => onChange(option.value)}
        >
          {option.icon ? <span className={`al-icon ${option.icon}`} /> : null}
          {option.text ?? null}
        </button>
      ))}
    </div>
  );
}

const KEYWORDS = new Set(['import', 'from', 'return', 'def', 'if', 'as', 'for', 'in', 'class', 'with']);
const BUILTINS = new Set(['True', 'False', 'None']);

function highlightLine(line: string, mode: 'sh' | 'python'): ReactNode[] {
  if (mode === 'python' && line.trimStart().startsWith('#')) return [<span key="c" className="tok-comment">{line}</span>];
  const parts = line.split(/(\s+|[(),.=:@]|'[^']*'|"[^"]*"|--?[A-Za-z-]+)/g).filter((part) => part !== '');
  return parts.map((part, index) => {
    let cls = '';
    if (/^['"]/.test(part)) cls = 'tok-string';
    else if (mode === 'python' && KEYWORDS.has(part)) cls = 'tok-keyword';
    else if (mode === 'python' && BUILTINS.has(part)) cls = 'tok-builtin';
    else if (mode === 'python' && /^\d+$/.test(part)) cls = 'tok-number';
    else if (mode === 'sh' && /^--?[A-Za-z-]+/.test(part)) cls = 'tok-keyword';
    else if (mode === 'sh' && /^(curl|clearml-data)$/.test(part)) cls = '';
    else if (mode === 'python' && part === '/') cls = 'tok-keyword';
    return cls ? <span key={index} className={cls}>{part}</span> : part;
  });
}

export function CodeBlock({ code, mode = 'python', height }: { code: string; mode?: 'sh' | 'python'; height?: number }) {
  const [copied, setCopied] = useState(false);
  const lines = code.split('\n');
  return (
    <div className="dp-code" style={height ? { height } : undefined} data-id="codeEditor">
      <button
        type="button"
        className="dp-code__copy al-icon al-ico-copy-to-clipboard"
        title="Copy to clipboard"
        aria-label="Copy code"
        onClick={() => {
          fireAndForget(async () => {
            await navigator.clipboard?.writeText(code);
            setCopied(true);
            window.setTimeout(() => setCopied(false), 2000);
          });
        }}
      >
        {copied ? <span className="dp-code__copied">Copied</span> : null}
      </button>
      <pre>
        {lines.map((line, index) => (
          <div key={index} className={`dp-code__line${index === 0 ? ' active' : ''}`}>{highlightLine(line, mode)}{'\n'}</div>
        ))}
      </pre>
    </div>
  );
}

export function durationLabel(value?: number | null): string {
  if (value == null || Number.isNaN(value)) return '';
  if (value === 0) return '>1 s';
  const result: string[] = [];
  let units = 's';
  let rest = value;
  const days = Math.floor(rest / 86400);
  if (days) {
    units = 'd';
    result.push(String(days));
  }
  rest %= 86400;
  const hours = Math.floor(rest / 3600) % 100;
  if (days && !hours) return `${result}${units}`;
  if (hours) {
    result.push(units === 'd' ? String(hours).padStart(2, '0') : String(hours));
    if (result.length === 2) return `${result.join(':')}${units}`;
    units = 'h';
  }
  rest %= 3600;
  const minutes = Math.floor(rest / 60) % 100;
  if (hours && !minutes) return `${result}${units}`;
  if (minutes) {
    result.push(result.length > 0 ? String(minutes).padStart(2, '0') : String(minutes));
    if (result.length === 2) return `${result.join(':')}${units}`;
    units = 'm';
  }
  rest %= 60;
  const seconds = Math.floor(rest) % 100;
  if (seconds) {
    result.push(result.length > 0 ? String(seconds).padStart(2, '0') : String(seconds));
    if (result.length === 2) return `${result.join(':')}${units}`;
    units = 's';
  }
  return `${result.join(':')}${units}`;
}

export function Duration({ seconds }: { seconds?: number | null }) {
  if (!seconds || seconds < 0) return <>—</>;
  const d = Math.floor(seconds / 86400);
  const h = Math.floor((seconds % 86400) / 3600);
  const m = Math.floor((seconds % 3600) / 60);
  const s = Math.floor(seconds % 60);
  const parts = [d && `${d}d`, h && `${h}h`, m && `${m}m`, !d && !h && `${s}s`].filter(Boolean);
  return <>{parts.slice(0, 2).join(' ')}</>;
}

export function timeAgo(value?: string | number | null): string {
  if (value == null || value === '') return '';
  let date: Date;
  if (typeof value === 'number') date = new Date(value);
  else if (!(Date.parse(value) > 0)) return value;
  else date = new Date(/(\+|-)\d\d:\d\d$|Z$/.test(value) ? value : `${value}+00:00`);
  const seconds = Math.round(Math.abs((Date.now() - date.getTime()) / 1000));
  if (Number.isNaN(seconds)) return '';
  const minutes = Math.round(seconds / 60);
  const hours = Math.round(minutes / 60);
  const days = Math.round(hours / 24);
  if (seconds <= 45) return 'a few seconds ago';
  if (seconds <= 90) return 'a minute ago';
  if (minutes <= 45) return `${minutes} minutes ago`;
  if (minutes <= 90) return 'an hour ago';
  if (hours <= 22) return `${hours} hours ago`;
  if (hours <= 36) return 'a day ago';
  if (days <= 25) return `${days} days ago`;
  if (days <= 45) return 'a month ago';
  if (days <= 345) return `${Math.round(days / 30.416)} months ago`;
  if (days <= 545) return 'a year ago';
  return `${Math.round(days / 365)} years ago`;
}

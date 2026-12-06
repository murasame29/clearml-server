import { useEffect, useRef, useState } from 'react';
import { createPortal } from 'react-dom';
import { OutlinedField } from './widgets';
import { containsTarget } from '../../lib/dom';

export type EntityOption = { id: string | null; name: string };

/** sm-paginated-entity-selector: autocomplete input with clear button, "create new" suffix and load-more on scroll. */
export function EntitySelector({
  label,
  value,
  onChange,
  options,
  placeholder = 'Search for project path',
  required,
  error,
  hasMore,
  loading,
  onLoadMore,
  onCreateNew,
  autoFocus,
}: {
  label: string;
  value: string;
  onChange: (value: string) => void;
  options: EntityOption[];
  placeholder?: string;
  required?: boolean;
  error?: string | null;
  hasMore?: boolean;
  loading?: boolean;
  onLoadMore?: () => void;
  onCreateNew?: (value: string) => void;
  autoFocus?: boolean;
}) {
  const [open, setOpen] = useState(false);
  const [focused, setFocused] = useState(false);
  const input = useRef<HTMLInputElement>(null);
  const list = useRef<HTMLDivElement>(null);
  const [rect, setRect] = useState<DOMRect | null>(null);

  useEffect(() => {
    if (open && input.current) setRect(input.current.parentElement?.getBoundingClientRect() ?? null);
  }, [open, value, options.length]);

  useEffect(() => {
    if (!open) return undefined;
    const onDown = (event: MouseEvent) => {
      if (containsTarget(input.current?.parentElement, event.target) || containsTarget(list.current, event.target)) return;
      setOpen(false);
    };
    window.addEventListener('mousedown', onDown);
    return () => window.removeEventListener('mousedown', onDown);
  }, [open]);

  const names = options.map((option) => option.name);
  const showCreateNew = Boolean(onCreateNew) && !loading && value.trim() !== '' && !names.includes(value);

  return (
    <OutlinedField label={label} required={required} error={error} focused={focused}>
      <div className={`pr-select${focused ? ' pr-select--focused' : ''}`}>
        <input
          ref={input}
          className="pr-select__input"
          value={value}
          placeholder={placeholder}
          autoComplete="off"
          autoFocus={autoFocus}
          aria-label={label}
          onFocus={() => { setFocused(true); setOpen(true); }}
          onBlur={() => setFocused(false)}
          onChange={(event) => { onChange(event.target.value); setOpen(true); }}
        />
        {value ? (
          <button type="button" className="pr-select__clear" aria-label="Clear" onMouseDown={(event) => event.preventDefault()} onClick={() => { onChange(''); input.current?.focus(); }}>
            <span className="al-icon al-ico-dialog-x" />
          </button>
        ) : null}
      </div>
      {open && rect ? createPortal(
        <div
          ref={list}
          className="pr-select__panel"
          style={{ left: rect.left, top: rect.bottom + 2, width: rect.width }}
          onScroll={(event) => {
            const el = event.currentTarget;
            if (hasMore && !loading && el.scrollTop + el.clientHeight >= el.scrollHeight - 24) onLoadMore?.();
          }}
        >
          {options.map((option) => (
            <button
              type="button"
              key={option.id ?? option.name}
              className={`pr-select__option${option.name === value ? ' pr-select__option--selected' : ''}`}
              onMouseDown={(event) => event.preventDefault()}
              onClick={() => { onChange(option.name); setOpen(false); }}
            >
              {option.name}
            </button>
          ))}
          {showCreateNew ? (
            <button
              type="button"
              className="pr-select__option pr-select__option--new"
              onMouseDown={(event) => event.preventDefault()}
              onClick={() => { onCreateNew?.(value); setOpen(false); }}
            >
              {value}<span className="pr-select__new">&nbsp;(Create New)</span>
            </button>
          ) : null}
          {loading ? <div className="pr-select__loading">Loading…</div> : null}
          {!loading && options.length === 0 && !showCreateNew ? <div className="pr-select__loading">No results</div> : null}
        </div>,
        document.body,
      ) : null}
    </OutlinedField>
  );
}

import { useEffect, useState, type ReactNode } from 'react';
import { Search } from 'lucide-react';
import { shortId } from '../lib/format';
import { errorMessage } from '../lib/json';

/** Button with the app's variants and an optional icon. */
export function Button({
  children,
  variant = 'text',
  icon,
  className,
  ...props
}: React.ButtonHTMLAttributes<HTMLButtonElement> & {
  variant?: 'text' | 'primary' | 'outlined' | 'tonal' | 'danger' | 'icon';
  icon?: ReactNode;
}) {
  return (
    <button className={`btn btn--${variant}${className ? ` ${className}` : ''}`} {...props}>
      {icon}
      {children}
    </button>
  );
}

/** Page title row with optional actions. */
export function PageHeader({
  title,
  subtitle,
  actions,
}: {
  title: ReactNode;
  subtitle?: ReactNode;
  actions?: ReactNode;
}) {
  return (
    <header className="page-header">
      <div className="page-header__title">
        <h1>{title}</h1>
        {subtitle ? <span className="page-header__subtitle">{subtitle}</span> : null}
      </div>
      {actions ? <div className="page-header__actions">{actions}</div> : null}
    </header>
  );
}

/** Search text field with an icon. */
export function SearchInput({
  value,
  onChange,
  placeholder = 'Search',
}: {
  value: string;
  onChange: (value: string) => void;
  placeholder?: string;
}) {
  return (
    <div className="toolbar__search">
      <Search className="search-icon" size={17} />
      <input
        className="input"
        value={value}
        onChange={(event) => onChange(event.target.value)}
        placeholder={placeholder}
        aria-label={placeholder}
      />
    </div>
  );
}

/** Colored badge for a task or model status. */
export function StatusBadge({ status }: { status?: string }) {
  const normalized = (status || 'unknown').toLowerCase();
  return <span className={`status status--${normalized}`}>{normalized.replace(/_/g, ' ')}</span>;
}

/** Renders a list of tags. */
export function Tags({ values }: { values?: string[] }) {
  if (!values?.length) return <span className="cell-secondary">—</span>;
  return (
    <div className="tag-list">
      {values.slice(0, 4).map((value) => (
        <span className="tag" key={value}>{value}</span>
      ))}
    </div>
  );
}

/** Loading indicator. */
export function Loading({ label = 'Loading…' }: { label?: string }) {
  return (
    <div className="loading" role="status">
      <span className="spinner" aria-hidden="true" />
      <span className="sr-only">{label}</span>
    </div>
  );
}

/** Placeholder shown when a list is empty. */
export function EmptyState({ title, description, icon }: { title: string; description?: string; icon?: ReactNode }) {
  return (
    <div className="empty-state">
      <div className="empty-state__icon">{icon ?? <Search size={42} />}</div>
      <h3>{title}</h3>
      {description ? <p>{description}</p> : null}
    </div>
  );
}

/** Error message banner; renders nothing without an error. */
export function ErrorBanner({ error }: { error: unknown }) {
  if (!error) return null;
  return <div className="error-banner" role="alert">{errorMessage(error)}</div>;
}

/** Modal dialog with title, body and actions. */
export function Modal({
  title,
  children,
  onClose,
  actions,
  iconClass,
  subHeader,
  width,
}: {
  title: string;
  children: ReactNode;
  onClose: () => void;
  actions?: ReactNode;
  iconClass?: string;
  subHeader?: ReactNode;
  width?: number;
}) {
  useEffect(() => {
    const onKeyDown = (event: KeyboardEvent) => {
      if (event.key === 'Escape') onClose();
    };
    window.addEventListener('keydown', onKeyDown);
    return () => {
      window.removeEventListener('keydown', onKeyDown);
    };
  }, [onClose]);

  return (
    <div className="modal-backdrop" onMouseDown={(event) => event.target === event.currentTarget && onClose()}>
      <section className="modal" role="dialog" aria-modal="true" aria-label={title} style={width ? { width } : undefined}>
        <button type="button" className="modal__close" onClick={onClose} aria-label="Close dialog"><span className="al-icon al-ico-dialog-x" /></button>
        <header className="modal__header">
          {iconClass ? <span className={`modal__icon al-icon ${iconClass} lg`} /> : null}
          <h2>{title}</h2>
          {subHeader ? <p className="modal__subheader">{subHeader}</p> : null}
        </header>
        <div className="modal__body">{children}</div>
        {actions ? <footer className="modal__actions">{actions}</footer> : null}
      </section>
    </div>
  );
}

/** Labeled single-line text input. */
export function TextField({
  label,
  value,
  onChange,
  type = 'text',
  placeholder,
  required,
  autoFocus,
  listId,
}: {
  label: string;
  value: string;
  onChange: (value: string) => void;
  type?: string;
  placeholder?: string;
  required?: boolean;
  autoFocus?: boolean;
  listId?: string;
}) {
  return (
    <label className="field">
      <span>{label}</span>
      <input
        className="input"
        type={type}
        value={value}
        onChange={(event) => onChange(event.target.value)}
        placeholder={placeholder}
        required={required}
        autoFocus={autoFocus}
        list={listId}
      />
    </label>
  );
}

/** Labeled multi-line text input. */
export function TextAreaField({
  label,
  value,
  onChange,
  placeholder,
}: {
  label: string;
  value: string;
  onChange: (value: string) => void;
  placeholder?: string;
}) {
  return (
    <label className="field">
      <span>{label}</span>
      <textarea className="textarea" value={value} onChange={(event) => onChange(event.target.value)} placeholder={placeholder} />
    </label>
  );
}

/** Table cell showing a shortened id. */
export function IdCell({ id }: { id: string }) {
  return <code title={id}>{shortId(id)}</code>;
}

/** Tab strip for a fixed set of tab ids. */
export function Tabs<T extends string>({
  tabs,
  value,
  onChange,
}: {
  tabs: { value: T; label: string }[];
  value: T;
  onChange: (value: T) => void;
}) {
  return (
    <nav className="tabs" aria-label="Section tabs">
      {tabs.map((tab) => (
        <button
          key={tab.value}
          className={`tab${tab.value === value ? ' active' : ''}`}
          onClick={() => onChange(tab.value)}
          role="tab"
          aria-selected={tab.value === value}
        >
          {tab.label}
        </button>
      ))}
    </nav>
  );
}

/** Shows loading or error state, otherwise the children. */
export function QueryBoundary({
  loading,
  error,
  children,
}: {
  loading: boolean;
  error: unknown;
  children: ReactNode;
}) {
  if (loading) return <Loading />;
  if (error) return <ErrorBanner error={error} />;
  return children;
}

/** Returns `value` after it has stayed unchanged for `delay` milliseconds. */
export function useDebouncedValue<T>(value: T, delay = 250): T {
  const [debounced, setDebounced] = useState(value);
  useEffect(() => {
    const timer = window.setTimeout(() => setDebounced(value), delay);
    return () => window.clearTimeout(timer);
  }, [value, delay]);
  return debounced;
}

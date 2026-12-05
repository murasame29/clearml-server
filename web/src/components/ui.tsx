import { useEffect, useState, type ReactNode } from 'react';
import { Search } from 'lucide-react';
import { shortId } from '../lib/format';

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

export function StatusBadge({ status }: { status?: string }) {
  const normalized = (status || 'unknown').toLowerCase();
  return <span className={`status status--${normalized}`}>{normalized.replace(/_/g, ' ')}</span>;
}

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

export function Loading({ label = 'Loading…' }: { label?: string }) {
  return (
    <div className="loading" role="status">
      <span className="spinner" aria-hidden="true" />
      <span className="sr-only">{label}</span>
    </div>
  );
}

export function EmptyState({ title, description, icon }: { title: string; description?: string; icon?: ReactNode }) {
  return (
    <div className="empty-state">
      <div className="empty-state__icon">{icon ?? <Search size={42} />}</div>
      <h3>{title}</h3>
      {description ? <p>{description}</p> : null}
    </div>
  );
}

export function ErrorBanner({ error }: { error: unknown }) {
  if (!error) return null;
  return <div className="error-banner" role="alert">{error instanceof Error ? error.message : String(error)}</div>;
}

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

export function IdCell({ id }: { id: string }) {
  return <code title={id}>{shortId(id)}</code>;
}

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

export function useDebouncedValue<T>(value: T, delay = 250): T {
  const [debounced, setDebounced] = useState(value);
  useEffect(() => {
    const timer = window.setTimeout(() => setDebounced(value), delay);
    return () => window.clearTimeout(timer);
  }, [value, delay]);
  return debounced;
}

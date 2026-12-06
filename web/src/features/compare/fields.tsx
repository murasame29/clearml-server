import { Dropdown } from './parts';

/** Labeled dropdown for a fixed set of string values. */
export function SelectField<T extends string>({ label, value, options, onChange, divider }: { label: string; value: T; options: { value: T; label: string }[]; onChange: (value: T) => void; divider?: boolean }) {
  const current = options.find((option) => option.value === value);
  return (
    <div className={`d-flex field width-100${divider ? ' divider' : ''}`}>
      <span className="label-text">{label}</span>
      <Dropdown className="thin" value={value} options={options} onChange={onChange} trigger={<span>{current?.label ?? value}</span>} />
    </div>
  );
}

/** Labeled slider with a number input. */
export function SliderField({ label, value, min, max, step, onChange }: { label: string; value: number; min: number; max: number; step: number; onChange: (value: number) => void }) {
  return (
    <div className="d-flex field width-100">
      <div className="spacer" />
      <span className="label-text smoothing-label">{label}</span>
      <div className="d-flex align-items-center slider">
        <input type="range" className="cmp-slider" min={min} max={max} step={step} value={value} onChange={(event) => onChange(Number(event.target.value))} />
        <div className="weight">{value}</div>
      </div>
    </div>
  );
}

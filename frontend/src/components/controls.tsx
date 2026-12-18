import type { ReactNode } from "react";
import { PALETTE_IDS, paletteLabel, paletteVar } from "../lib/palette";

export function Section({
  title,
  children,
  hint,
  anchorId,
}: {
  title?: string;
  hint?: string;
  anchorId?: string;
  children: ReactNode;
}) {
  return (
    <section className="settings-section" data-qv-setting={anchorId}>
      {title && <h3 className="section-title">{title}</h3>}
      <div className="section-card">{children}</div>
      {hint && <p className="section-hint">{hint}</p>}
    </section>
  );
}

export function SettingRow({
  label,
  hint,
  children,
  stacked = false,
  anchorId,
}: {
  label: string;
  hint?: string;
  anchorId?: string;
  children: ReactNode;
  stacked?: boolean;
}) {
  return (
    <div className={`setting-row ${stacked ? "is-stacked" : ""}`} data-qv-setting={anchorId}>
      <div className="setting-copy">
        <span className="setting-label">{label}</span>
        {hint && <span className="setting-hint">{hint}</span>}
      </div>
      <div className="setting-control">{children}</div>
    </div>
  );
}

export function Toggle({
  checked,
  onChange,
  label,
  disabled,
}: {
  checked: boolean;
  onChange: (value: boolean) => void;
  label: string;
  disabled?: boolean;
}) {
  return (
    <button
      type="button"
      role="switch"
      aria-checked={checked}
      aria-label={label}
      className={`toggle ${checked ? "is-on" : ""}`}
      disabled={disabled}
      onClick={() => onChange(!checked)}
    >
      <span className="toggle-thumb" />
    </button>
  );
}

interface SegmentOption<T extends string | number> {
  value: T;
  label: string;
}

export function Segmented<T extends string | number>({
  value,
  options,
  onChange,
  ariaLabel,
  compact = false,
}: {
  value: T;
  options: Array<SegmentOption<T>>;
  onChange: (value: T) => void;
  ariaLabel: string;
  compact?: boolean;
}) {
  return (
    <div className={`segmented ${compact ? "is-compact" : ""}`} role="tablist" aria-label={ariaLabel}>
      {options.map((option) => (
        <button
          key={String(option.value)}
          type="button"
          role="tab"
          aria-selected={option.value === value}
          className={`segmented-item ${option.value === value ? "is-active" : ""}`}
          onClick={() => onChange(option.value)}
        >
          {option.label}
        </button>
      ))}
    </div>
  );
}

export function SelectField<T extends string | number>({
  value,
  options,
  onChange,
  ariaLabel,
}: {
  value: T;
  options: Array<SegmentOption<T>>;
  onChange: (value: T) => void;
  ariaLabel: string;
}) {
  return (
    <div className="select-wrap">
      <select
        className="select-field"
        aria-label={ariaLabel}
        value={String(value)}
        onChange={(event) => {
          const raw = event.target.value;
          const match = options.find((option) => String(option.value) === raw);
          if (match) onChange(match.value);
        }}
      >
        {options.map((option) => (
          <option key={String(option.value)} value={String(option.value)}>
            {option.label}
          </option>
        ))}
      </select>
      <span className="select-chevron" aria-hidden="true">
        <svg viewBox="0 0 12 12" width="10" height="10">
          <path d="M2.2 4.4 6 8.2l3.8-3.8" fill="none" stroke="currentColor" strokeWidth="1.5" strokeLinecap="round" />
        </svg>
      </span>
    </div>
  );
}

export function NumberStepper({
  value,
  min,
  max,
  step = 1,
  suffix,
  onChange,
  ariaLabel,
}: {
  value: number;
  min: number;
  max: number;
  step?: number;
  suffix?: string;
  onChange: (value: number) => void;
  ariaLabel: string;
}) {
  const clamp = (next: number) => Math.min(max, Math.max(min, Math.round(next * 10) / 10));
  return (
    <div className="stepper">
      <button
        type="button"
        className="stepper-button"
        aria-label={`${ariaLabel} −`}
        onClick={() => onChange(clamp(value - step))}
        disabled={value <= min}
      >
        −
      </button>
      <input
        className="stepper-input"
        type="number"
        aria-label={ariaLabel}
        value={Number.isFinite(value) ? value : min}
        min={min}
        max={max}
        step={step}
        onChange={(event) => {
          const parsed = Number(event.target.value);
          if (Number.isFinite(parsed)) onChange(clamp(parsed));
        }}
      />
      {suffix && <span className="stepper-suffix">{suffix}</span>}
      <button
        type="button"
        className="stepper-button"
        aria-label={`${ariaLabel} +`}
        onClick={() => onChange(clamp(value + step))}
        disabled={value >= max}
      >
        +
      </button>
    </div>
  );
}

export function SwatchGrid({
  value,
  onChange,
  ariaLabel,
}: {
  value: string;
  onChange: (id: string) => void;
  ariaLabel: string;
}) {
  return (
    <div className="swatch-grid" role="radiogroup" aria-label={ariaLabel}>
      {PALETTE_IDS.map((id) => (
        <button
          key={id}
          type="button"
          role="radio"
          aria-checked={value === id}
          aria-label={paletteLabel(id)}
          title={paletteLabel(id)}
          className={`swatch ${value === id ? "is-selected" : ""}`}
          style={{ ["--swatch-color" as string]: paletteVar(id) }}
          onClick={() => onChange(id)}
        >
          <span className="swatch-fill" />
        </button>
      ))}
    </div>
  );
}

export function GhostButton({
  children,
  onClick,
  disabled,
  tone = "default",
  className,
}: {
  children: ReactNode;
  onClick?: () => void;
  disabled?: boolean;
  tone?: "default" | "accent" | "danger";
  className?: string;
}) {
  return (
    <button
      type="button"
      className={`ghost-button is-${tone} ${className ?? ""}`}
      onClick={onClick}
      disabled={disabled}
    >
      {children}
    </button>
  );
}

export function EmptyNote({ children }: { children: ReactNode }) {
  return <p className="empty-note">{children}</p>;
}

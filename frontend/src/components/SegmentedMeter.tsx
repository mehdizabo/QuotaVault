import { isPaletteID, paletteVar } from "../lib/palette";

interface SegmentedMeterProps {
  percent: number;
  color: string;
  segments?: number;
  height?: number;
  muted?: boolean;
  className?: string;
}

/**
 * A 20-segment usage bar. Each segment fills smoothly by percentage while the
 * segment gutters stay crisp, so the meter reads as a macOS control rather than
 * a web progress bar.
 */
export function SegmentedMeter({
  percent,
  color,
  segments = 20,
  height = 8,
  muted = false,
  className,
}: SegmentedMeterProps) {
  const clamped = Math.max(0, Math.min(100, Number.isFinite(percent) ? percent : 0));
  const filled = (clamped / 100) * segments;
  return (
    <div
      className={`segmented-meter ${muted ? "is-muted" : ""} ${className ?? ""}`}
      style={{ height, ["--meter-color" as string]: muted ? "var(--qd-track)" : color }}
      role="progressbar"
      aria-valuemin={0}
      aria-valuemax={100}
      aria-valuenow={Math.round(clamped)}
    >
      {Array.from({ length: segments }, (_, index) => {
        const fill = Math.max(0, Math.min(1, filled - index));
        return (
          <span className="meter-segment" key={index}>
            <span
              className="meter-segment-fill"
              style={{ width: `${fill * 100}%` }}
            />
          </span>
        );
      })}
    </div>
  );
}

interface ResetBarProps {
  percent: number;
  color?: string;
  height?: number;
}

/** Thin continuous bar under a segmented meter: time left before the reset. */
export function ResetBar({ percent, color, height = 2.5 }: ResetBarProps) {
  const clamped = Math.max(0, Math.min(100, Number.isFinite(percent) ? percent : 0));
  return (
    <div
      className="reset-bar"
      style={{ height, ["--reset-color" as string]: color ?? "var(--qd-label)" }}
      aria-hidden="true"
    >
      <span style={{ width: `${clamped}%` }} />
    </div>
  );
}

export function severityColor(severity: string, warningColor: string, dangerColor: string): string {
  if (severity === "danger") return paletteVar(dangerColor);
  if (severity === "warning") return paletteVar(warningColor);
  return "var(--qd-percent)";
}

export function meterColor(
  severity: string,
  providerColor: string,
  warningColor: string,
  dangerColor: string,
  providerColors?: Record<string, string>,
): string {
  if (severity === "danger") return paletteVar(dangerColor);
  if (severity === "warning") return paletteVar(warningColor);
  const resolved = isPaletteID(providerColor)
    ? providerColor
    : providerColors?.[providerColor];
  return paletteVar(resolved);
}

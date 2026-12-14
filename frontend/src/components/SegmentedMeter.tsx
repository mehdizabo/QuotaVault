import { isPaletteID, paletteVar } from "../lib/palette";

interface SegmentedMeterProps {
  percent: number;
  color: string;
  /** Kept for callers tuned to the old segmented look; has no visual effect. */
  segments?: number;
  height?: number;
  muted?: boolean;
  className?: string;
}

/**
 * Capsule usage meter: a rounded track with a gradient fill. The name is kept
 * from the segmented version so class names across views stay stable.
 */
export function SegmentedMeter(props: SegmentedMeterProps) {
  const { percent, color, height = 8, muted = false, className } = props;
  const clamped = Math.max(0, Math.min(100, Number.isFinite(percent) ? percent : 0));
  return (
    <div
      className={`segmented-meter ${muted ? "is-muted" : ""} ${className ?? ""}`}
      style={{ height, ["--meter-color" as string]: muted ? "var(--qv-track)" : color }}
      role="progressbar"
      aria-valuemin={0}
      aria-valuemax={100}
      aria-valuenow={Math.round(clamped)}
    >
      <span className="meter-sweep" style={{ width: `${clamped}%` }} />
    </div>
  );
}

export function severityColor(severity: string, warningColor: string, dangerColor: string): string {
  if (severity === "danger") return paletteVar(dangerColor);
  if (severity === "warning") return paletteVar(warningColor);
  return "var(--qv-percent)";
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

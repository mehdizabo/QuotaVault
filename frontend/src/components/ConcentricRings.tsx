import { useMemo, useState } from "react";
import type { Config, UsageRowDTO } from "../types/quotadock";
import { meterColor, severityColor } from "./SegmentedMeter";
import { ProviderIcon } from "./ProviderIcon";

export type RingSlot = "5h" | "7D" | "30D";

export interface RingDatum {
  slot: RingSlot;
  row: UsageRowDTO;
  percent: number;
  color: string;
  radius: number;
  strokeWidth: number;
  hoverStrokeWidth: number;
}

const SVG_SIZE = 116;
const CENTER = SVG_SIZE / 2;
const RING_RADII = [46, 35, 25.5] as const;

function formatExactPercent(value: number): string {
  const clamped = Math.max(0, Math.min(100, Number.isFinite(value) ? value : 0));
  const rounded1 = Math.round(clamped * 10) / 10;
  return Number.isInteger(rounded1) ? `${rounded1}%` : `${rounded1.toFixed(1)}%`;
}

/**
 * Dynamically detects which time windows a provider actually exposes (5h, 7D, 30D)
 * and builds only the rings backed by real, known readings.
 * The 5h ring (when present) is rendered slightly thicker than the inner rings.
 */
export function extractRings(rows: UsageRowDTO[], config: Config): RingDatum[] {
  const usable = rows.filter(
    (row) => !row.usageUnknown && !/fable/i.test(row.label),
  );

  const session = usable
    .filter(
      (row) =>
        row.nanoSlot === "session" ||
        (row.windowMinutes > 0 && row.windowMinutes < 6 * 24 * 60),
    )
    .sort((a, b) => a.windowMinutes - b.windowMinutes)[0];

  const weekly = usable
    .filter(
      (row) =>
        row.nanoSlot === "weekly" ||
        (row.windowMinutes >= 6 * 24 * 60 && row.windowMinutes < 20 * 24 * 60),
    )
    .sort((a, b) => a.windowMinutes - b.windowMinutes)[0];

  const monthly = usable
    .filter(
      (row) =>
        row.nanoSlot === "monthly" || row.windowMinutes >= 20 * 24 * 60,
    )
    .sort((a, b) => a.windowMinutes - b.windowMinutes)[0];

  const candidates: Array<{ slot: RingSlot; row: UsageRowDTO }> = [];
  if (session) candidates.push({ slot: "5h", row: session });
  if (weekly) candidates.push({ slot: "7D", row: weekly });
  if (monthly) candidates.push({ slot: "30D", row: monthly });

  const hasSession = Boolean(session);

  return candidates.map((entry, index) => {
    const base = meterColor(
      entry.row.severity,
      entry.row.colorKey,
      config.warningColor,
      config.dangerColor,
      config.providerColors,
    );

    let color = base;
    if (entry.row.severity === "normal") {
      const coolBase = /cyan|sky|blue|indigo|violet|purple/.test(base);
      if (entry.slot === "7D" && hasSession) {
        color = coolBase
          ? `color-mix(in srgb, ${base} 62%, var(--qd-palette-indigo) 38%)`
          : `color-mix(in srgb, ${base} 66%, var(--qd-palette-sky) 34%)`;
      } else if (entry.slot === "30D" && candidates.length > 1) {
        color = coolBase
          ? `color-mix(in srgb, ${base} 52%, var(--qd-palette-violet) 48%)`
          : `color-mix(in srgb, ${base} 54%, var(--qd-palette-teal) 46%)`;
      }
    }

    const is5h = entry.slot === "5h";
    const isSingle = candidates.length === 1;
    const strokeWidth = is5h ? 8.5 : isSingle ? 7.2 : entry.slot === "7D" ? 6.0 : 5.4;
    const hoverStrokeWidth = strokeWidth + 1.5;
    const radius = isSingle ? 44 : RING_RADII[index];

    return {
      slot: entry.slot,
      row: entry.row,
      percent: Math.max(0, Math.min(100, entry.row.displayPercent)),
      color,
      radius,
      strokeWidth,
      hoverStrokeWidth,
    };
  });
}

interface ConcentricRingsProps {
  name: string;
  plan?: string;
  iconKind: string;
  rows: UsageRowDTO[];
  config: Config;
  svgs?: Record<string, string>;
}

export function ConcentricRings({
  name,
  plan,
  iconKind,
  rows,
  config,
  svgs,
}: ConcentricRingsProps) {
  const [hoveredSlot, setHoveredSlot] = useState<RingSlot | null>(null);
  const rings = useMemo(() => extractRings(rows, config), [rows, config]);
  const hovered = hoveredSlot ? rings.find((r) => r.slot === hoveredSlot) ?? null : null;

  const hoveredTextColor = hovered
    ? hovered.row.severity === "normal"
      ? hovered.color
      : severityColor(hovered.row.severity, config.warningColor, config.dangerColor)
    : undefined;

  return (
    <div
      className={`ring-card ${hovered ? "has-hover" : ""}`}
      onMouseLeave={() => setHoveredSlot(null)}
    >
      <div className="ring-gauge">
        <svg
          className="ring-svg"
          viewBox={`0 0 ${SVG_SIZE} ${SVG_SIZE}`}
          width={108}
          height={108}
          role="img"
          aria-label={name}
        >
          {rings.map((ring) => {
            const circumference = 2 * Math.PI * ring.radius;
            const visualPct = ring.percent > 0 ? Math.max(1.5, ring.percent) : 0;
            const dashOffset = circumference * (1 - visualPct / 100);
            const isHovered = hoveredSlot === ring.slot;
            const isDimmed = hoveredSlot !== null && !isHovered;
            const activeStroke = isHovered ? ring.hoverStrokeWidth : ring.strokeWidth;

            return (
              <g
                key={ring.slot}
                className={`ring-group ${isHovered ? "is-hovered" : ""} ${isDimmed ? "is-dimmed" : ""}`}
                style={{ ["--ring-color" as string]: ring.color }}
              >
                <circle
                  className="ring-track"
                  cx={CENTER}
                  cy={CENTER}
                  r={ring.radius}
                  fill="none"
                  strokeWidth={ring.strokeWidth}
                />
                {visualPct > 0 && (
                  <circle
                    className="ring-arc"
                    cx={CENTER}
                    cy={CENTER}
                    r={ring.radius}
                    fill="none"
                    stroke={ring.color}
                    strokeWidth={activeStroke}
                    strokeLinecap="round"
                    strokeDasharray={circumference}
                    strokeDashoffset={dashOffset}
                    transform={`rotate(-90 ${CENTER} ${CENTER})`}
                  />
                )}
                {/* Wide transparent stroke annulus for silky, non-overlapping per-ring hover */}
                <circle
                  className="ring-hit"
                  cx={CENTER}
                  cy={CENTER}
                  r={ring.radius}
                  fill="none"
                  stroke="transparent"
                  strokeWidth={ring.strokeWidth + 4.5}
                  pointerEvents="stroke"
                  onMouseEnter={() => setHoveredSlot(ring.slot)}
                  onMouseLeave={() => setHoveredSlot((cur) => (cur === ring.slot ? null : cur))}
                />
              </g>
            );
          })}
        </svg>

        <div className="ring-center" aria-live="polite">
          {hovered ? (
            <div className="ring-center-hover">
              <span className="ring-center-pct" style={{ color: hoveredTextColor }}>
                {formatExactPercent(hovered.percent)}
              </span>
              <span className="ring-center-slot" style={{ color: hovered.color }}>
                {hovered.slot}
              </span>
              {hovered.row.countdown && (
                <span className="ring-center-reset">{hovered.row.countdown}</span>
              )}
            </div>
          ) : (
            <div className="ring-center-idle">
              <ProviderIcon kind={iconKind} size={22} svgs={svgs} />
            </div>
          )}
        </div>
      </div>

      <div className="ring-card-header">
        <span className="ring-card-name" title={name}>
          {name}
        </span>
        {plan && plan !== "UNKNOWN" && (
          <span className="ring-card-plan">{plan}</span>
        )}
      </div>

      <div className="ring-legend">
        {rings.map((ring) => {
          const isHovered = hoveredSlot === ring.slot;
          const isDimmed = hoveredSlot !== null && !isHovered;
          return (
            <button
              key={ring.slot}
              type="button"
              className={`ring-pill ${isHovered ? "is-hovered" : ""} ${isDimmed ? "is-dimmed" : ""}`}
              style={{ ["--ring-color" as string]: ring.color }}
              onMouseEnter={() => setHoveredSlot(ring.slot)}
              onMouseLeave={() => setHoveredSlot((cur) => (cur === ring.slot ? null : cur))}
              onFocus={() => setHoveredSlot(ring.slot)}
              onBlur={() => setHoveredSlot((cur) => (cur === ring.slot ? null : cur))}
              title={`${ring.row.displayLabel || ring.row.label} · ${formatExactPercent(ring.percent)}${ring.row.countdown ? ` (${ring.row.countdown})` : ""}`}
            >
              <span className="ring-pill-dot" />
              <span className="ring-pill-slot">{ring.slot}</span>
              <span className="ring-pill-val">{Math.round(ring.percent)}%</span>
            </button>
          );
        })}
      </div>
    </div>
  );
}

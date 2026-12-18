import { useMemo, useState } from "react";
import type { Config, UsageRowDTO } from "../types/quotavault";
import { meterColor } from "./SegmentedMeter";
import { providerColorVar } from "../lib/palette";
import { ProviderIcon } from "./ProviderIcon";

export type RingSlot = "5h" | "7D" | "30D";

export interface RingDatum {
  /** Unique per card: one slot can carry several rings (plan + free). */
  id: string;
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
const SLOT_ORDER: RingSlot[] = ["5h", "7D", "30D"];

function formatExactPercent(value: number): string {
  const clamped = Math.max(0, Math.min(100, Number.isFinite(value) ? value : 0));
  const rounded1 = Math.round(clamped * 10) / 10;
  return Number.isInteger(rounded1) ? `${rounded1}%` : `${rounded1.toFixed(1)}%`;
}

function slotOf(row: UsageRowDTO): RingSlot | null {
  switch (row.nanoSlot) {
    case "session":
      return "5h";
    case "weekly":
      return "7D";
    case "monthly":
      return "30D";
  }
  if (row.windowMinutes > 0 && row.windowMinutes < 6 * 24 * 60) return "5h";
  if (row.windowMinutes >= 6 * 24 * 60 && row.windowMinutes < 20 * 24 * 60) return "7D";
  if (row.windowMinutes >= 20 * 24 * 60) return "30D";
  return null;
}

/** The free allowance is a separate bucket that can share a plan's window. */
function isFreeRow(row: UsageRowDTO): boolean {
  return /free/i.test(row.label || row.displayLabel || "");
}

/**
 * Dynamically detects which time windows a provider actually exposes (5h, 7D,
 * 30D) and builds one ring per real, known reading. When several readings share
 * a window (Token Harbor's plan and free buckets are both weekly) they all get
 * a ring, with the free bucket outermost.
 */
export function extractRings(rows: UsageRowDTO[], config: Config): RingDatum[] {
  const usable = rows.filter(
    (row) => !row.usageUnknown && !/fable/i.test(row.label),
  );
  const bySlot = new Map<RingSlot, UsageRowDTO[]>();
  for (const row of usable) {
    const slot = slotOf(row);
    if (!slot) continue;
    const group = bySlot.get(slot) ?? [];
    group.push(row);
    bySlot.set(slot, group);
  }

  const candidates: Array<{ slot: RingSlot; row: UsageRowDTO }> = [];
  for (const slot of SLOT_ORDER) {
    const group = (bySlot.get(slot) ?? []).sort(
      (a, b) => a.windowMinutes - b.windowMinutes,
    );
    // Stable sort: free rows first (outermost), window order kept inside.
    group.sort((a, b) => Number(isFreeRow(b)) - Number(isFreeRow(a)));
    for (const row of group) candidates.push({ slot, row });
  }
  // The radius table defines how many rings fit; extra rows stay as pills.
  const capped = candidates.slice(0, RING_RADII.length);
  const hasSession = capped.some((entry) => entry.slot === "5h");

  return capped.map((entry, index) => {
    const indexInSlot = capped
      .slice(0, index)
      .filter((other) => other.slot === entry.slot).length;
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
      if (indexInSlot > 0) {
        // A second ring in the same slot must not be the same colour as the
        // first, or the two circles read as one thick band.
        color = coolBase
          ? `color-mix(in srgb, ${base} 55%, var(--qv-palette-violet) 45%)`
          : `color-mix(in srgb, ${base} 55%, var(--qv-palette-teal) 45%)`;
      } else if (entry.slot === "7D" && hasSession) {
        color = coolBase
          ? `color-mix(in srgb, ${base} 62%, var(--qv-palette-indigo) 38%)`
          : `color-mix(in srgb, ${base} 66%, var(--qv-palette-sky) 34%)`;
      } else if (entry.slot === "30D" && capped.length > 1) {
        color = coolBase
          ? `color-mix(in srgb, ${base} 52%, var(--qv-palette-violet) 48%)`
          : `color-mix(in srgb, ${base} 54%, var(--qv-palette-teal) 46%)`;
      }
    }

    const is5h = entry.slot === "5h";
    const isSingle = capped.length === 1;
    const strokeWidth = is5h ? 8.5 : isSingle ? 7.2 : entry.slot === "7D" ? 6.0 : 5.4;
    const hoverStrokeWidth = strokeWidth + 1.5;
    const radius = isSingle ? 44 : RING_RADII[index];

    return {
      id: `${entry.slot}:${entry.row.group}:${entry.row.label}:${entry.row.windowMinutes}`,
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

/**
 * Rows that did not fit in the ring table (unknown readings, or more rows than
 * the three radii can carry) are still real readings, so they become extra
 * legend entries instead of disappearing. Unknown rows are kept: a dash is
 * honest, silence is not.
 */
export function extractExtraRows(rows: UsageRowDTO[], rings: RingDatum[]): UsageRowDTO[] {
  const represented = new Set(rings.map((ring) => ring.row));
  return rows.filter(
    (row) => !/fable/i.test(row.label) && !represented.has(row),
  );
}

interface ConcentricRingsProps {
  name: string;
  plan?: string;
  iconKind: string;
  rows: UsageRowDTO[];
  config: Config;
  svgs?: Record<string, string>;
  onDetach?: () => void;
  isDetached?: boolean;
  detachLabel?: string;
}

export function ConcentricRings({
  name,
  plan,
  iconKind,
  rows,
  config,
  svgs,
  onDetach,
  isDetached = false,
  detachLabel,
}: ConcentricRingsProps) {
  const [hoveredId, setHoveredId] = useState<string | null>(null);
  const rings = useMemo(() => extractRings(rows, config), [rows, config]);
  const extras = useMemo(() => extractExtraRows(rows, rings), [rows, rings]);
  const slotCounts = useMemo(() => {
    const counts = new Map<RingSlot, number>();
    for (const ring of rings) counts.set(ring.slot, (counts.get(ring.slot) ?? 0) + 1);
    return counts;
  }, [rings]);

  // Two rows in one window are indistinguishable by slot alone: fall back to
  // the provider's own label ("Plan", "Free") whenever it is not unique.
  const ringTag = (ring: RingDatum): string =>
    (slotCounts.get(ring.slot) ?? 0) > 1 || extras.length > 0
      ? ring.row.label || ring.row.displayLabel || ring.slot
      : ring.slot;

  const pc = providerColorVar(rows[0]?.colorKey, config.providerColors);

  return (
    <div
      className={`ring-card ${isDetached ? "is-detached" : ""} ${hoveredId ? "has-hover" : ""}`}
      style={{ ["--pc" as string]: pc }}
      onMouseLeave={() => setHoveredId(null)}
    >
      <div className="ring-gauge">
        <svg
          className="ring-svg"
          viewBox={`0 0 ${SVG_SIZE} ${SVG_SIZE}`}
          role="img"
          aria-label={name}
        >
          {rings.map((ring) => {
            const circumference = 2 * Math.PI * ring.radius;
            const visualPct = ring.percent > 0 ? Math.max(1.5, ring.percent) : 0;
            const dashOffset = circumference * (1 - visualPct / 100);
            const isHovered = hoveredId === ring.id;
            const isDimmed = hoveredId !== null && !isHovered;
            const activeStroke = isHovered ? ring.hoverStrokeWidth : ring.strokeWidth;

            return (
              <g
                key={ring.id}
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
                  onMouseEnter={() => setHoveredId(ring.id)}
                  onMouseLeave={() => setHoveredId((cur) => (cur === ring.id ? null : cur))}
                />
              </g>
            );
          })}
        </svg>

        <div className="ring-center" aria-hidden="true">
          <ProviderIcon kind={iconKind} size={12} svgs={svgs} />
        </div>
      </div>

      <div className="ring-card-header">
        <span className="ring-card-name" title={plan ? `${name} · ${plan}` : name}>
          {name}
        </span>
        {onDetach && (
          <button
            type="button"
            className="ring-detach-btn"
            title={detachLabel}
            aria-label={detachLabel}
            onClick={(event) => {
              event.stopPropagation();
              onDetach();
            }}
          >
            <svg viewBox="0 0 16 16" width={11} height={11} fill="none" stroke="currentColor" strokeWidth={1.4} strokeLinecap="round" strokeLinejoin="round" aria-hidden="true">
              <path d="M9.5 2.5h4v4" />
              <path d="M13.5 2.5L7.5 8.5" />
              <path d="M11.5 9.5v3a1 1 0 0 1-1 1h-7a1 1 0 0 1-1-1v-7a1 1 0 0 1 1-1h3" />
            </svg>
          </button>
        )}
      </div>

      <div className="ring-legend">
        {rings.map((ring) => {
          const isHovered = hoveredId === ring.id;
          const isDimmed = hoveredId !== null && !isHovered;
          return (
            <button
              key={ring.id}
              type="button"
              className={`ring-pill ${isHovered ? "is-hovered" : ""} ${isDimmed ? "is-dimmed" : ""}`}
              style={{ ["--ring-color" as string]: ring.color }}
              onMouseEnter={() => setHoveredId(ring.id)}
              onMouseLeave={() => setHoveredId((cur) => (cur === ring.id ? null : cur))}
              onFocus={() => setHoveredId(ring.id)}
              onBlur={() => setHoveredId((cur) => (cur === ring.id ? null : cur))}
              title={`${ring.row.displayLabel || ring.row.label} · ${formatExactPercent(ring.percent)}${ring.row.countdown ? ` (${ring.row.countdown})` : ""}`}
            >
              <span className="ring-pill-dot" />
              <span className="ring-pill-slot">{ringTag(ring)}</span>
              <span className="ring-pill-val">{Math.round(ring.percent)}%</span>
            </button>
          );
        })}
        {extras.map((row) => {
          const color = meterColor(
            row.severity,
            row.colorKey,
            config.warningColor,
            config.dangerColor,
            config.providerColors,
          );
          // The raw label ("Free", "Plan") is what tells two same-window rows
          // apart; the display label is often just the window name for both.
          const label = row.label || row.displayLabel;
          return (
            <span
              key={`${row.group}-${row.label}-${row.windowMinutes}`}
              className={`ring-pill is-extra ${row.usageUnknown ? "is-unknown" : ""}`}
              style={{ ["--ring-color" as string]: color }}
              title={`${label} · ${row.usageUnknown ? "?" : formatExactPercent(row.displayPercent)}${row.countdown ? ` (${row.countdown})` : ""}`}
            >
              <span className="ring-pill-dot" />
              <span className="ring-pill-slot">{label}</span>
              <span className="ring-pill-val">
                {row.usageUnknown ? "—" : `${Math.round(row.displayPercent)}%`}
              </span>
            </span>
          );
        })}
      </div>
    </div>
  );
}

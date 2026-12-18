import { useMemo } from "react";
import type { AppSnapshot, Config, LaneDTO, UsageRowDTO } from "../types/quotavault";
import type { Translator } from "../i18n";
import { meterColor, SegmentedMeter, severityColor } from "./SegmentedMeter";
import { providerColorVar } from "../lib/palette";
import { ProviderIcon, useProviderSvgs } from "./ProviderIcon";
import { HoverTip, TipLines } from "./Tooltip";

interface NanoViewProps {
  snapshot: AppSnapshot;
  t: Translator;
  onSelect: () => void;
  onCycle: () => void;
  onToggleVertical: () => void;
  onSettings: () => void;
}

interface NanoCell {
  key: string;
  provider: string;
  name: string;
  iconKind: string;
  connected: boolean;
  rows: UsageRowDTO[];
}

function pickNanoRows(rows: UsageRowDTO[], weeklyOnly: boolean): UsageRowDTO[] {
  const usable = rows.filter((row) => !/fable/i.test(row.label));
  const weekly = usable
    .filter((row) => row.windowMinutes >= 6 * 24 * 60)
    .sort((a, b) => a.windowMinutes - b.windowMinutes)[0];
  const session = usable
    .filter((row) => row.windowMinutes > 0 && row.windowMinutes < 6 * 24 * 60)
    .sort((a, b) => a.windowMinutes - b.windowMinutes)[0];
  if (weeklyOnly) return weekly ? [weekly] : [];
  const picked: UsageRowDTO[] = [];
  if (session) picked.push(session);
  if (weekly) picked.push(weekly);
  return picked;
}

function slotLabel(row: UsageRowDTO): string {
  switch (row.nanoSlot) {
    case "session":
      return "5h";
    case "weekly":
      return "7D";
    case "monthly":
      return "30D";
    default:
      return row.windowMinutes > 0 ? `${Math.round(row.windowMinutes / 60)}h` : "—";
  }
}

/** Nano splits Antigravity into Gemini and Claude/GPT cells, exactly like Fyne. */
export function nanoCells(snapshot: AppSnapshot): NanoCell[] {
  const config = snapshot.config;
  const byProvider = new Map(snapshot.lanes.map((lane) => [lane.provider, lane]));
  const order = config.laneOrder ?? [];
  const lanes = [...snapshot.lanes].sort((a, b) => {
    const ra = order.indexOf(a.provider);
    const rb = order.indexOf(b.provider);
    return (ra < 0 ? 999 : ra) - (rb < 0 ? 999 : rb);
  });
  const cells: NanoCell[] = [];
  for (const lane of lanes) {
    if (!lane.visible) continue;
    const id = lane.provider;
    if (id.startsWith("claude")) {
      if (!config.showClaude) continue;
      cells.push({
        key: id,
        provider: id,
        name: lane.displayName,
        iconKind: "claude",
        connected: lane.status === "connected",
        rows: pickNanoRows(lane.rows, false),
      });
      continue;
    }
    if (id.startsWith("codex")) {
      if (!config.showCodex) continue;
      cells.push({
        key: id,
        provider: id,
        name: lane.displayName,
        iconKind: "codex",
        connected: lane.status === "connected",
        rows: pickNanoRows(lane.rows, true),
      });
      continue;
    }
    if (id === "antigravity") {
      const gemini = lane.rows.filter((row) => row.group === "gemini" || /gemini/i.test(row.label));
      const claude = lane.rows.filter((row) => row.group !== "gemini" && !/gemini/i.test(row.label));
      if (config.showAGGemini) {
        cells.push({
          key: "antigravity-gemini",
          provider: id,
          name: "AG Gemini",
          iconKind: "antigravity-gemini",
          connected: lane.status === "connected",
          rows: pickNanoRows(gemini, false),
        });
      }
      if (config.showAGClaude) {
        cells.push({
          key: "antigravity",
          provider: id,
          name: "AG Claude",
          iconKind: "antigravity-claude",
          connected: lane.status === "connected",
          rows: pickNanoRows(claude, false),
        });
      }
      continue;
    }
    if (id === "grok") {
      if (!config.showGrok) continue;
      cells.push({
        key: id,
        provider: id,
        name: lane.displayName,
        iconKind: "grok",
        connected: lane.status === "connected",
        rows: pickNanoRows(lane.rows, true),
      });
      continue;
    }
    if (id === "opencode") {
      if (!config.showOpencode) continue;
      cells.push({
        key: id,
        provider: id,
        name: lane.displayName,
        iconKind: "opencode",
        connected: lane.status === "connected",
        rows: pickNanoRows(lane.rows, false),
      });
      continue;
    }
    if (id === "tokenharbor") {
      if (!config.showTokenHarbor) continue;
      cells.push({
        key: id,
        provider: id,
        name: lane.displayName,
        iconKind: "tokenharbor",
        connected: lane.status === "connected",
        rows: pickNanoRows(lane.rows, false),
      });
      continue;
    }
    if (id === "sideren") {
      if (!config.showSideren) continue;
      cells.push({
        key: id,
        provider: id,
        name: lane.displayName,
        iconKind: "sideren",
        connected: lane.status === "connected",
        rows: pickNanoRows(lane.rows, false),
      });
      continue;
    }
    if (id === "opendesign") {
      if (!config.showOpenDesign) continue;
      cells.push({
        key: id,
        provider: id,
        name: lane.displayName,
        iconKind: "opendesign",
        connected: lane.status === "connected",
        rows: pickNanoRows(lane.rows, false),
      });
      continue;
    }
    if (id === "wallet") {
      // Balances carry no window length, so they are not picked by slot: the
      // first two services are the summary a nano cell can hold.
      cells.push({
        key: id,
        provider: id,
        name: lane.displayName,
        iconKind: "wallet",
        connected: lane.status === "connected",
        rows: lane.rows.slice(0, 2),
      });
      continue;
    }
  }
  return cells;
}

function CellRow({
  cell,
  row,
  config,
  t,
}: {
  cell: NanoCell;
  row: UsageRowDTO;
  config: Config;
  t: Translator;
}) {
  const color = meterColor(row.severity, row.colorKey, config.warningColor, config.dangerColor, config.providerColors);
  const numberColor = severityColor(row.severity, config.warningColor, config.dangerColor);
  const unknown = row.usageUnknown;
  const label = row.displayLabel || row.label;
  if (cell.provider === "wallet") {
    return (
      <HoverTip
        content={<TipLines title={`${cell.name} · ${label}`} lines={[]} />}
        placement="top"
      >
        <div className="nano-row is-wallet">
          <span className="nano-wallet-row">{label}</span>
          {unknown && <span className="nano-percent">–</span>}
        </div>
      </HoverTip>
    );
  }
  return (
    <HoverTip
      content={
        <TipLines
          title={`${cell.name} · ${row.displayLabel || row.label}`}
          lines={[
            {
              label: slotLabel(row),
              value: unknown ? "—" : `${Math.round(row.displayPercent)}%`,
              accent: numberColor,
            },
            { label: t("usage.resets_at", "Reset"), value: row.resetTimeText || "—" },
          ]}
        />
      }
    >
      <div className="nano-row">
        <span className="nano-slot">{slotLabel(row)}</span>
        <SegmentedMeter
          percent={row.displayPercent}
          color={color}
          muted={unknown}
          height={4}
          segments={10}
          className="nano-meter"
        />
        <span className="nano-percent" style={{ color: numberColor }}>
          {unknown ? "–" : Math.round(row.displayPercent)}
        </span>
      </div>
    </HoverTip>
  );
}

export function NanoView({ snapshot, t, onSelect, onCycle, onToggleVertical, onSettings }: NanoViewProps) {
  const svgs = useProviderSvgs();
  const cells = useMemo(() => nanoCells(snapshot), [snapshot]);
  const vertical = Boolean(snapshot.config.nanoVertical);

  return (
    <div className={`nano-view ${vertical ? "is-vertical" : "is-horizontal"}`}>
      {cells.map((cell) => {
        const pc = providerColorVar(cell.rows[0]?.colorKey, snapshot.config.providerColors);
        return (
        <div
          key={cell.key}
          style={{ ["--pc" as string]: pc }}
          className={`nano-cell ${cell.connected ? "" : "is-offline"}`}
          role="button"
          tabIndex={0}
          onClick={onSelect}
          onKeyDown={(event) => {
            if (event.key === "Enter" || event.key === " ") {
              event.preventDefault();
              onSelect();
            }
          }}
        >
          <div className="nano-cell-inner">
            <span className={`provider-badge is-xs ${cell.connected ? "" : "is-muted"}`}>
              <ProviderIcon
                kind={cell.iconKind}
                svgs={svgs}
                size={vertical ? 11 : 10}
                muted={!cell.connected}
              />
            </span>
            <div className="nano-readout">
              <span className="nano-name">{cell.name}</span>
              {cell.connected && cell.rows.length > 0 ? (
                cell.rows.map((row) => (
                  <CellRow
                    key={`${cell.key}-${row.label}`}
                    cell={cell}
                    row={row}
                    config={snapshot.config}
                    t={t}
                  />
                ))
              ) : (
                <span className="nano-status">
                  {cell.connected
                    ? t("error.usage_unavailable", "Usage unavailable")
                    : t("status.disconnected", "Not connected")}
                </span>
              )}
            </div>
          </div>
          <div className="nano-hover-controls" onClick={(event) => event.stopPropagation()}>
            <button
              type="button"
              aria-label={t("action.display_mode", "Display size")}
              onClick={onCycle}
            >
              <svg viewBox="0 0 16 16" width="11" height="11" aria-hidden="true">
                <path
                  d="M3 8a5 5 0 0 1 8.6-3.5M13 8a5 5 0 0 1-8.6 3.5M11.9 2.4v2.6h-2.6M4.1 13.6V11h2.6"
                  fill="none"
                  stroke="currentColor"
                  strokeWidth="1.3"
                  strokeLinecap="round"
                  strokeLinejoin="round"
                />
              </svg>
            </button>
            <button
              type="button"
              aria-label={vertical ? t("action.nano_horizontal", "Lay nano flat") : t("action.nano_vertical", "Stand nano upright")}
              onClick={onToggleVertical}
            >
              <svg viewBox="0 0 16 16" width="11" height="11" aria-hidden="true">
                <rect
                  x="3"
                  y="2.5"
                  width="10"
                  height="11"
                  rx="1.6"
                  fill="none"
                  stroke="currentColor"
                  strokeWidth="1.2"
                />
                <path d="M10.4 5v6" stroke="currentColor" strokeWidth="1.2" strokeLinecap="round" />
              </svg>
            </button>
            <button type="button" aria-label={t("action.settings", "Settings")} onClick={onSettings}>
              <svg viewBox="0 0 16 16" width="11" height="11" aria-hidden="true">
                <circle cx="8" cy="8" r="2" fill="none" stroke="currentColor" strokeWidth="1.2" />
                <path
                  d="M8 2.4l.8 1.4 1.6-.3.3 1.6 1.4.8-.7 1.5.7 1.5-1.4.8-.3 1.6-1.6-.3L8 13.6l-.8-1.4-1.6.3-.3-1.6-1.4-.8.7-1.5-.7-1.5 1.4-.8.3-1.6 1.6.3L8 2.4Z"
                  fill="none"
                  stroke="currentColor"
                  strokeWidth="1"
                  strokeLinejoin="round"
                />
              </svg>
            </button>
          </div>
        </div>
        );
      })}
    </div>
  );
}

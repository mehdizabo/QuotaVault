import { useMemo, useState } from "react";
import type { AppSnapshot, Config, LaneDTO, UsageRowDTO } from "../types/quotavault";
import type { Translator } from "../i18n";
import { meterColor, SegmentedMeter, severityColor } from "./SegmentedMeter";
import { providerColorVar } from "../lib/palette";
import { ProviderIcon, useProviderSvgs } from "./ProviderIcon";
import { ConnectionGuide } from "./ConnectionGuide";

interface NormalViewProps {
  snapshot: AppSnapshot;
  t: Translator;
  onReorder: (order: string[]) => void;
  onMethod: (provider: string, method: string) => void;
  onSignIn: (provider: string) => void;
  onCancelSignIn: (provider: string) => void;
  onInspect: (provider: string) => void;
  onReconnect: (provider: string) => void;
  onOpenURL: (url: string) => void;
}

function rankOrder(config: Config): Map<string, number> {
  const order = config.laneOrder ?? [];
  return new Map(order.map((id, index) => [id, index]));
}

export function sortLanes(lanes: LaneDTO[], config: Config): LaneDTO[] {
  const ranks = rankOrder(config);
  return [...lanes].sort((a, b) => {
    const ra = ranks.get(a.provider) ?? Number.MAX_SAFE_INTEGER;
    const rb = ranks.get(b.provider) ?? Number.MAX_SAFE_INTEGER;
    return ra - rb;
  });
}

function creditLine(lane: LaneDTO, config: Config, t: Translator): string | null {
  const credits = lane.credits;
  if (!credits || !credits.show) return null;
  const isClaude = lane.provider.startsWith("claude");
  const isCodex = lane.provider.startsWith("codex");
  if (isClaude && !config.showClaudeCredits) return null;
  if (isCodex && !config.showCodexCredits) return null;
  return t("usage.credits", "Credits %s", credits.balanceText);
}

function UsageRow({
  row,
  config,
  lane,
  t,
}: {
  row: UsageRowDTO;
  config: Config;
  lane: LaneDTO;
  t: Translator;
}) {
  const unknown = row.usageUnknown;
  const label = row.displayLabel || row.label;
  if (lane.provider === "wallet") {
    // A wallet balance has no plan window: show the amount, never a quota bar.
    return (
      <div className="usage-row is-wallet">
        <span className="usage-label" title={label}>
          {label}
        </span>
        <span className="usage-wallet-state">{unknown ? "—" : ""}</span>
        <span className="sr-only">{lane.displayName}</span>
      </div>
    );
  }
  const color = meterColor(row.severity, row.colorKey, config.warningColor, config.dangerColor, config.providerColors);
  const numberColor = severityColor(row.severity, config.warningColor, config.dangerColor);
  return (
    <div className="usage-row" title={row.paceText || undefined}>
      <div className="usage-row-main">
        <span className="usage-label" title={label}>
          {label}
        </span>
        <div className="meter-stack">
          <SegmentedMeter percent={row.displayPercent} color={color} muted={unknown} height={8} />
          {!unknown && row.paceText && (
            <span className={`usage-pace is-${row.paceStatus || "ok"}`}>
              {row.paceText}
            </span>
          )}
        </div>
      </div>
      <span className={`usage-percent ${unknown ? "is-unknown" : ""}`} style={{ color: numberColor }}>
        {unknown ? "—" : `${Math.round(row.displayPercent)}%`}
      </span>
      <div className="usage-reset">
        {unknown ? (
          <span className="usage-countdown is-unknown">
            {lane.provider === "wallet" ? "—" : t("error.usage_unavailable", "Usage unavailable")}
          </span>
        ) : (
          <>
            <span className="usage-countdown">{row.countdown || "—"}</span>
            <span className="usage-reset-at">{row.resetTimeText}</span>
          </>
        )}
      </div>
      <span className="sr-only">{lane.displayName}</span>
    </div>
  );
}

export function NormalView({
  snapshot,
  t,
  onReorder,
  onMethod,
  onSignIn,
  onCancelSignIn,
  onInspect,
  onReconnect,
  onOpenURL,
}: NormalViewProps) {
  const svgs = useProviderSvgs();
  const [openGuide, setOpenGuide] = useState<string | null>(null);
  const [dragging, setDragging] = useState<string | null>(null);
  const [dropTarget, setDropTarget] = useState<string | null>(null);
  const config = snapshot.config;
  const lanes = useMemo(
    () => sortLanes(snapshot.lanes.filter((lane) => lane.visible), config),
    [snapshot.lanes, config],
  );

  const moveLane = (source: string, target: string) => {
    const order = [...(config.laneOrder ?? [])];
    const from = order.indexOf(source);
    const to = order.indexOf(target);
    if (from < 0 || to < 0 || from === to) return;
    order.splice(from, 1);
    order.splice(to, 0, source);
    onReorder(order);
  };

  return (
    <div className="normal-view">
      <div className="usage-header">
        <span>{t("header.usage", t("settings.usage_used", "Usage"))}</span>
        <span className="usage-header-reset">
          {t("header.resets_at", t("usage.resets_at", "Resets At"))}
        </span>
      </div>

      <div className="lane-list">
        {lanes.map((lane) => {
          const connected = lane.status === "connected";
          const showGuide = openGuide === lane.provider;
          const credits = creditLine(lane, config, t);
          const pc = providerColorVar(lane.colorKey, config.providerColors);
          return (
            <article
              key={lane.provider}
              style={{ ["--pc" as string]: pc }}
              className={`provider-card ${connected ? "" : "is-offline"} ${
                lane.provider === "wallet" ? "is-wallet" : ""
              } ${dropTarget === lane.provider ? "is-drop-target" : ""} ${
                dragging === lane.provider ? "is-dragging" : ""
              }`}
              draggable
              onDragStart={(event) => {
                setDragging(lane.provider);
                event.dataTransfer.effectAllowed = "move";
                event.dataTransfer.setData("text/plain", lane.provider);
              }}
              onDragEnd={() => {
                setDragging(null);
                setDropTarget(null);
              }}
              onDragOver={(event) => {
                if (!dragging || dragging === lane.provider) return;
                event.preventDefault();
                event.dataTransfer.dropEffect = "move";
                setDropTarget(lane.provider);
              }}
              onDragLeave={() => {
                setDropTarget((current) => (current === lane.provider ? null : current));
              }}
              onDrop={(event) => {
                event.preventDefault();
                const source = dragging ?? event.dataTransfer.getData("text/plain");
                setDropTarget(null);
                setDragging(null);
                if (source) moveLane(source, lane.provider);
              }}
            >
              <header className="card-head">
                <span className="drag-grip" aria-hidden="true">
                  <svg viewBox="0 0 10 16" width="8" height="13">
                    <g fill="currentColor">
                      <circle cx="3" cy="3" r="1.1" />
                      <circle cx="7" cy="3" r="1.1" />
                      <circle cx="3" cy="8" r="1.1" />
                      <circle cx="7" cy="8" r="1.1" />
                      <circle cx="3" cy="13" r="1.1" />
                      <circle cx="7" cy="13" r="1.1" />
                    </g>
                  </svg>
                </span>
                <span className={`provider-badge ${connected ? "" : "is-muted"}`}>
                  <ProviderIcon kind={lane.iconKind || lane.provider} svgs={svgs} size={13} muted={!connected} />
                </span>
                <span className="card-name">{lane.displayName}</span>
                {lane.plan && lane.plan !== "UNKNOWN" && (
                  <span className="plan-pill">{lane.plan}</span>
                )}
                {lane.staleFor > 0 && (
                  <span
                    className="stale-dot"
                    title={t("connection.stale", "Connected · showing the last reading")}
                    aria-label={t("connection.stale", "Connected · showing the last reading")}
                  />
                )}
                <span className="card-spacer" />
                {credits && <span className="credits-line">{credits}</span>}
              </header>

              {connected ? (
                <div className="card-body">
                  {lane.rows.map((row) => (
                    <UsageRow
                      key={`${row.group}-${row.label}-${row.windowMinutes}`}
                      row={row}
                      config={config}
                      lane={lane}
                      t={t}
                    />
                  ))}
                </div>
              ) : (
                <div className="card-body is-status">
                  <div className="status-line">
                    <span className={`status-dot is-${lane.status}`} aria-hidden="true" />
                    <span className="status-text">
                      {lane.errorText ||
                        t(lane.errorKey, t("error.unavailable", "The provider is unavailable."))}
                    </span>
                    <button
                      type="button"
                      className={`guide-link ${showGuide ? "is-open" : ""}`}
                      onClick={() =>
                        setOpenGuide((current) => (current === lane.provider ? null : lane.provider))
                      }
                    >
                      {t("connection.guide_shortcut", "Connection guide")}
                      <svg viewBox="0 0 10 10" width="9" height="9" aria-hidden="true">
                        <path
                          d="M2 3.6 5 6.4l3-2.8"
                          fill="none"
                          stroke="currentColor"
                          strokeWidth="1.4"
                          strokeLinecap="round"
                          strokeLinejoin="round"
                        />
                      </svg>
                    </button>
                  </div>
                  {showGuide && (
                    <ConnectionGuide
                      lane={lane}
                      t={t}
                      onMethod={(method) => onMethod(lane.provider, method)}
                      onSignIn={() => onSignIn(lane.provider)}
                      onCancelSignIn={() => onCancelSignIn(lane.provider)}
                      onInspect={() => onInspect(lane.provider)}
                      onReconnect={() => onReconnect(lane.provider)}
                      onOpenURL={onOpenURL}
                      onClose={() => setOpenGuide(null)}
                    />
                  )}
                </div>
              )}
            </article>
          );
        })}
      </div>

      <footer className="widget-footer">
        <span className="last-refresh">{snapshot.lastRefreshLabel}</span>
      </footer>
    </div>
  );
}

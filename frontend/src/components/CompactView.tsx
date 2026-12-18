import { useMemo, useState } from "react";
import type { AppSnapshot, Config, LaneDTO, UsageRowDTO } from "../types/quotavault";
import type { Translator } from "../i18n";
import { meterColor, SegmentedMeter, severityColor } from "./SegmentedMeter";
import { providerColorVar } from "../lib/palette";
import { ProviderIcon, useProviderSvgs } from "./ProviderIcon";
import { ConnectionGuide } from "./ConnectionGuide";
import { HoverTip, TipLines } from "./Tooltip";
import { sortLanes } from "./NormalView";

interface CompactViewProps {
  snapshot: AppSnapshot;
  t: Translator;
  onMethod: (provider: string, method: string) => void;
  onSignIn: (provider: string) => void;
  onCancelSignIn: (provider: string) => void;
  onInspect: (provider: string) => void;
  onReconnect: (provider: string) => void;
  onOpenURL: (url: string) => void;
}

function CompactRow({
  lane,
  row,
  config,
  t,
}: {
  lane: LaneDTO;
  row: UsageRowDTO;
  config: Config;
  t: Translator;
}) {
  const color = meterColor(row.severity, row.colorKey, config.warningColor, config.dangerColor, config.providerColors);
  const numberColor = severityColor(row.severity, config.warningColor, config.dangerColor);
  const unknown = row.usageUnknown;
  const label = row.displayLabel || row.label;
  if (lane.provider === "wallet") {
    return (
      <HoverTip
        content={<TipLines title={`${lane.displayName} · ${label}`} lines={[]} />}
        placement="top"
      >
        <div className="compact-row is-wallet">
          <span className="compact-label">{label}</span>
          {unknown && <span className="compact-wallet-state">—</span>}
        </div>
      </HoverTip>
    );
  }
  const tip = (
    <TipLines
      title={`${lane.displayName} · ${row.displayLabel || row.label}`}
      lines={[
        {
          label: t("header.usage", "Usage"),
          value: unknown ? "—" : `${Math.round(row.displayPercent)}%`,
          accent: numberColor,
        },
        { label: t("usage.resets_at", "Reset"), value: row.resetTimeText || "—" },
        ...(row.paceText ? [{ label: "Pace", value: row.paceText }] : []),
      ]}
    />
  );
  return (
    <HoverTip content={tip} placement="top">
      <div className="compact-row">
        <span className="compact-label">{row.displayLabel || row.label}</span>
        <div className="compact-meter">
          <SegmentedMeter percent={row.displayPercent} color={color} muted={unknown} height={6} />
        </div>
        <span className="compact-percent" style={{ color: numberColor }}>
          {unknown ? "–" : Math.round(row.displayPercent)}
        </span>
        <span className="compact-until">{unknown ? "" : row.countdown}</span>
      </div>
    </HoverTip>
  );
}

export function CompactView({
  snapshot,
  t,
  onMethod,
  onSignIn,
  onCancelSignIn,
  onInspect,
  onReconnect,
  onOpenURL,
}: CompactViewProps) {
  const svgs = useProviderSvgs();
  const config = snapshot.config;
  const lanes = useMemo(
    () => sortLanes(snapshot.lanes.filter((lane) => lane.visible), config),
    [snapshot.lanes, config],
  );
  const [openGuide, setOpenGuide] = useState<string | null>(null);

  return (
    <div className="compact-view">
      {lanes.map((lane) => {
        const connected = lane.status === "connected";
        const showGuide = openGuide === lane.provider;
        const pc = providerColorVar(lane.colorKey, config.providerColors);
        return (
          <section
            className={`compact-lane ${connected ? "" : "is-offline"}`}
            style={{ ["--pc" as string]: pc }}
            key={lane.provider}
          >
            <button
              type="button"
              className={`compact-lane-head ${connected ? "is-connected" : "is-offline"}`}
              aria-expanded={connected ? undefined : showGuide}
              onClick={() => {
                if (connected) return;
                setOpenGuide((current) => (current === lane.provider ? null : lane.provider));
              }}
            >
              <span className={`provider-badge is-sm ${connected ? "" : "is-muted"}`}>
                <ProviderIcon
                  kind={lane.iconKind || lane.provider}
                  svgs={svgs}
                  size={11}
                  muted={!connected}
                />
              </span>
              <span className="compact-name">{lane.displayName}</span>
              {lane.plan && lane.plan !== "UNKNOWN" && (
                <span className="plan-pill is-tiny">{lane.plan}</span>
              )}
              {!connected && <span className="status-dot is-inline" aria-hidden="true" />}
              <span className="compact-head-spacer" />
              {lane.credits?.show &&
                (lane.provider.startsWith("claude")
                  ? config.showClaudeCredits
                  : config.showCodexCredits) && (
                  <span className="compact-credits">{lane.credits.balanceText}</span>
                )}
              <svg
                className={`compact-chevron ${showGuide ? "is-open" : ""}`}
                viewBox="0 0 10 10"
                width="9"
                height="9"
                aria-hidden="true"
              >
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

            {connected ? (
              <div className="compact-rows">
                {lane.rows.map((row) => (
                  <CompactRow
                    key={`${row.group}-${row.label}-${row.windowMinutes}`}
                    lane={lane}
                    row={row}
                    config={config}
                    t={t}
                  />
                ))}
              </div>
            ) : (
              <div className="compact-status">
                <span className={`status-dot is-${lane.status}`} aria-hidden="true" />
                <span>
                  {lane.errorText ||
                    t("error.unavailable", "The provider is unavailable.")}
                </span>
              </div>
            )}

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
          </section>
        );
      })}
      <footer className="widget-footer is-compact">
        <span className="last-refresh">{snapshot.lastRefreshLabel}</span>
      </footer>
    </div>
  );
}

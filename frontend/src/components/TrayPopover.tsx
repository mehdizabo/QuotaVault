import { useEffect, useMemo, useRef } from "react";
import { bridge } from "../api/bridge";
import { useQuotaVault } from "../hooks/useQuotaVault";
import { useTheme } from "../hooks/useTheme";
import { makeTranslator } from "../i18n";
import type { AppSnapshot, UsageRowDTO } from "../types/quotavault";
import { ConcentricRings, extractRings } from "./ConcentricRings";
import { AppMark, ProviderIcon, useProviderSvgs } from "./ProviderIcon";

interface PopoverCard {
  key: string;
  name: string;
  plan?: string;
  iconKind: string;
  connected: boolean;
  rows: UsageRowDTO[];
}

function buildPopoverCards(snapshot: AppSnapshot): {
  active: PopoverCard[];
  offline: PopoverCard[];
} {
  const config = snapshot.config;
  const order = config.laneOrder ?? [];
  const lanes = [...snapshot.lanes].sort((a, b) => {
    const ra = order.indexOf(a.provider);
    const rb = order.indexOf(b.provider);
    return (ra < 0 ? 999 : ra) - (rb < 0 ? 999 : rb);
  });

  const active: PopoverCard[] = [];
  const offline: PopoverCard[] = [];

  const pushCard = (card: PopoverCard) => {
    const rings = extractRings(card.rows, config);
    if (card.connected && rings.length > 0) {
      active.push(card);
    } else {
      offline.push(card);
    }
  };

  for (const lane of lanes) {
    if (!lane.visible) continue;
    const id = lane.provider;
    if (id === "antigravity") {
      const gemini = lane.rows.filter(
        (row) => row.group === "gemini" || /gemini/i.test(row.label),
      );
      const claude = lane.rows.filter(
        (row) => row.group !== "gemini" && !/gemini/i.test(row.label),
      );
      if (config.showAGGemini) {
        pushCard({
          key: "antigravity-gemini",
          name: "AG Gemini",
          plan: lane.plan,
          iconKind: "antigravity-gemini",
          connected: lane.status === "connected",
          rows: gemini,
        });
      }
      if (config.showAGClaude) {
        pushCard({
          key: "antigravity-claude",
          name: "AG Claude",
          plan: lane.plan,
          iconKind: "antigravity-claude",
          connected: lane.status === "connected",
          rows: claude,
        });
      }
      continue;
    }

    pushCard({
      key: id,
      name: lane.displayName || lane.name,
      plan: lane.plan,
      iconKind: lane.iconKind || id,
      connected: lane.status === "connected",
      rows: lane.rows,
    });
  }

  return { active, offline };
}

export function TrayPopover() {
  const state = useQuotaVault();
  const { snapshot, busy, rebuildStatus } = state;
  const svgs = useProviderSvgs();
  const rootRef = useRef<HTMLDivElement | null>(null);
  const theme = useTheme(snapshot?.config.theme ?? "system");
  const t = useMemo(() => makeTranslator(snapshot?.strings), [snapshot?.strings]);

  const { active, offline } = useMemo(
    () => (snapshot ? buildPopoverCards(snapshot) : { active: [], offline: [] }),
    [snapshot],
  );

  const width = active.length <= 1 ? 268 : 356;

  // Cmd+, opens settings in the main window: the popover has no settings of
  // its own. The native key binding may consume the press first; this covers
  // the webview-first case.
  useEffect(() => {
    const onKey = (event: KeyboardEvent) => {
      if ((event.metaKey || event.ctrlKey) && event.key === ",") {
        event.preventDefault();
        void bridge.openSettings();
      }
    };
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, []);

  useEffect(() => {
    const el = rootRef.current;
    if (!el) return;
    let lastW = -1;
    let lastH = -1;
    let timer = 0;

    const measure = () => {
      const rect = el.getBoundingClientRect();
      const nextW = Math.ceil(width);
      const nextH = Math.ceil(rect.height);
      if (Math.abs(nextW - lastW) < 2 && Math.abs(nextH - lastH) < 2) return;
      window.clearTimeout(timer);
      timer = window.setTimeout(() => {
        if (Math.abs(nextW - lastW) < 2 && Math.abs(nextH - lastH) < 2) return;
        lastW = nextW;
        lastH = nextH;
        void bridge.resizePopover(nextW, nextH);
      }, 50);
    };

    const observer = new ResizeObserver(measure);
    observer.observe(el);
    measure();
    return () => {
      window.clearTimeout(timer);
      observer.disconnect();
    };
  }, [width, snapshot, rebuildStatus]);

  if (!snapshot) {
    return (
      <div
        ref={rootRef}
        className="popover-shell is-booting"
        style={{ width }}
        data-theme-resolved={theme}
      >
        <div className="popover-boot">
          <AppMark size={18} />
          <span>QuotaVault</span>
        </div>
      </div>
    );
  }

  const modeBadge =
    snapshot.config.usageMode === "remaining"
      ? t("settings.usage_remaining", "Remaining")
      : t("settings.usage_used", "Used");

  return (
    <div
      ref={rootRef}
      className="popover-shell"
      style={{ width }}
      data-theme-resolved={theme}
      data-demo={snapshot.demoMode ? "true" : "false"}
    >
      <header className="popover-header">
        <div className="popover-brand">
          <AppMark size={16} />
          <span className="popover-title">QuotaVault</span>
          <span className="popover-mode-tag">{modeBadge}</span>
        </div>
        <div className="popover-actions">
          <button
            type="button"
            className={`popover-icon-btn ${busy ? "is-spinning" : ""}`}
            onClick={() => void state.refresh()}
            title={t("action.refresh", "Refresh")}
            aria-label={t("action.refresh", "Refresh")}
          >
            <svg viewBox="0 0 24 24" width={13} height={13} fill="none" stroke="currentColor" strokeWidth={2} strokeLinecap="round" strokeLinejoin="round">
              <path d="M21 12a9 9 0 1 1-2.64-6.36" />
              <polyline points="21 3 21 9 15 9" />
            </svg>
          </button>
          <button
            type="button"
            className="popover-open-btn"
            onClick={() => void bridge.openMainWindow()}
            title={t("tray.show", "Open Widget")}
          >
            Widget
            <svg viewBox="0 0 24 24" width={11} height={11} fill="none" stroke="currentColor" strokeWidth={2.2} strokeLinecap="round" strokeLinejoin="round">
              <path d="M7 17L17 7" />
              <path d="M9 7h8v8" />
            </svg>
          </button>
        </div>
      </header>

      <div className="popover-body">
        {active.length > 0 ? (
          <div className={`ring-grid ${active.length === 1 ? "is-single" : ""}`}>
            {active.map((card) => (
              <ConcentricRings
                key={card.key}
                name={card.name}
                plan={card.plan}
                iconKind={card.iconKind}
                rows={card.rows}
                config={snapshot.config}
                svgs={svgs}
              />
            ))}
          </div>
        ) : (
          <div className="popover-empty">
            <span>{t("status.unavailable", "No active provider")}</span>
            <button
              type="button"
              className="popover-open-btn"
              onClick={() => void bridge.openMainWindow()}
            >
              {t("tray.show", "Open QuotaVault")}
            </button>
          </div>
        )}

        {offline.length > 0 && (
          <div className="popover-offline-strip">
            {offline.map((card) => (
              <button
                key={card.key}
                type="button"
                className="popover-offline-pill"
                onClick={() => void bridge.openMainWindow()}
                title={`${card.name} — offline`}
              >
                <ProviderIcon kind={card.iconKind} size={12} svgs={svgs} muted />
                <span>{card.name}</span>
              </button>
            ))}
          </div>
        )}
      </div>

      {snapshot.devMode && (
        <footer className="popover-devbar">
          <div className="popover-devbar-row">
            <span className="popover-dev-tag">LIVE DEV</span>
            <div className="popover-dev-btns">
              <button
                type="button"
                className="popover-dev-btn"
                onClick={() => void bridge.reloadFrontend()}
                disabled={Boolean(rebuildStatus?.running)}
                title="Reload UI from frontend/dist"
              >
                Reload UI
              </button>
              <button
                type="button"
                className="popover-dev-btn is-accent"
                onClick={() => void bridge.rebuildAndRelaunch()}
                disabled={Boolean(rebuildStatus?.running)}
                title="Rebuild frontend + Go binary and restart app"
              >
                {rebuildStatus?.running ? "Rebuilding..." : "Rebuild"}
              </button>
            </div>
          </div>
          {rebuildStatus && (rebuildStatus.running || rebuildStatus.error) && (
            <div className={`popover-dev-status ${rebuildStatus.error ? "is-error" : ""}`}>
              {rebuildStatus.error ? rebuildStatus.error : rebuildStatus.message}
            </div>
          )}
        </footer>
      )}
    </div>
  );
}

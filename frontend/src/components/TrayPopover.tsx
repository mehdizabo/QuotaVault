import { useEffect, useMemo, useRef, useState } from "react";
import type { CSSProperties } from "react";
import { bridge } from "../api/bridge";
import { useQuotaVault } from "../hooks/useQuotaVault";
import { useTheme } from "../hooks/useTheme";
import { makeTranslator } from "../i18n";
import type { AppSnapshot, LaneDTO, UsageRowDTO, WalletBalanceDTO } from "../types/quotavault";
import { ConcentricRings, extractRings } from "./ConcentricRings";
import { AppMark, ProviderIcon, useProviderSvgs } from "./ProviderIcon";
import "../styles/popover-wallet.css";

const WALLET_TILE_COLORS = ["blue", "violet", "teal", "orange", "green", "indigo", "cyan", "amber", "purple", "emerald", "sky", "red"];

function walletTileColor(id: string): string {
  let hash = 0;
  for (const character of id) hash = (hash * 31 + character.charCodeAt(0)) >>> 0;
  return WALLET_TILE_COLORS[hash % WALLET_TILE_COLORS.length];
}

function formatWalletAmount(amount: number, currency: string): string {
  const decimals = amount > 0 && amount < 0.01 ? 4 : 2;
  if (!currency || currency === "USD") return `$${amount.toFixed(decimals)}`;
  return `${amount.toFixed(decimals)} ${currency}`;
}

function walletTotalLabel(entries: { id: string }[], walletLane: LaneDTO | undefined, balances: Record<string, WalletBalanceDTO> | undefined): string {
  const credits = walletLane?.credits;
  if (credits?.show && credits.balanceText) return credits.balanceText;
  const sums = new Map<string, number>();
  for (const entry of entries) {
    const balance = balances?.[entry.id];
    if (!balance || balance.error || typeof balance.amount !== "number" || !Number.isFinite(balance.amount)) continue;
    const currency = balance.currency || "USD";
    sums.set(currency, (sums.get(currency) ?? 0) + balance.amount);
  }
  if (sums.size === 0) return "—";
  return [...sums.entries()].map(([currency, amount]) => formatWalletAmount(amount, currency)).join(" · ");
}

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
    if (lane.provider === "wallet") continue;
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
  const { snapshot, busy, rebuildStatus, updateStatus } = state;
  const [updating, setUpdating] = useState(false);
  const [checked, setChecked] = useState(false);
  const [walletOpen, setWalletOpen] = useState(false);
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
  }, [width, snapshot, rebuildStatus, updateStatus, updating, checked, walletOpen]);

  const runDownload = async () => {
    setUpdating(true);
    try {
      await state.downloadUpdate();
    } catch {
      // The status DTO carries the error; keep the footer usable.
    } finally {
      setUpdating(false);
      setChecked(true);
    }
  };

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

  const walletEntries = snapshot.config.walletEntries ?? [];
  const walletLane = snapshot.lanes.find((lane) => lane.provider === "wallet");
  const walletTotal = walletTotalLabel(walletEntries, walletLane, snapshot.walletBalances);

  const downloading = Boolean(updateStatus?.downloading);
  const releaseStatus = updating
    ? downloading
      ? t("update.downloading", "Downloading %d%%", updateStatus?.progress ?? 0)
      : t("update.checking", "Checking for updates…")
    : updateStatus?.error
      ? `${t("update.check_failed", "Could not check for updates")} · ${updateStatus.error}`
      : updateStatus?.downloaded
        ? `${t("update.downloaded", "Update downloaded")} · ${updateStatus.fileName ?? ""}`
        : updateStatus?.available
          ? t("update.available", "Version %s is available", updateStatus.latestVersion)
          : checked
            ? t("update.up_to_date", "You are on the latest version")
            : "";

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
                onDetach={() => void bridge.detach("provider", card.key)}
                detachLabel={t("action.detach", "Detach")}
                isDetached={snapshot.detached?.some((item) => item.kind === "provider" && item.id === card.key)}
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

        {walletEntries.length > 0 && (
          <div className="popover-wallet">
            <button
              type="button"
              className={`popover-wallet-pill ${walletOpen ? "is-open" : ""}`}
              onClick={() => setWalletOpen((open) => !open)}
              aria-expanded={walletOpen}
            >
              <svg viewBox="0 0 16 16" width={12} height={12} fill="none" stroke="currentColor" strokeWidth={1.4} strokeLinecap="round" strokeLinejoin="round" aria-hidden="true">
                <path d="M2 5.2A1.2 1.2 0 0 1 3.2 4h8.4A1.4 1.4 0 0 1 13 5.4v5.4a1.2 1.2 0 0 1-1.2 1.2H3.2A1.2 1.2 0 0 1 2 10.8V5.2z" />
                <path d="M13 6.8h-2.6a1.5 1.5 0 0 0 0 3H13" />
              </svg>
              <span className="popover-wallet-label">{t("settings.tab.wallet", "Wallet")}</span>
              <span className="popover-wallet-total">{walletTotal}</span>
              <svg className="popover-wallet-chevron" viewBox="0 0 16 16" width={10} height={10} fill="none" stroke="currentColor" strokeWidth={1.8} strokeLinecap="round" strokeLinejoin="round" aria-hidden="true">
                <path d="M4 6l4 4 4-4" />
              </svg>
            </button>
            {walletOpen && (
              <div className="popover-wallet-list">
                {walletEntries.map((entry) => {
                  const balance = snapshot.walletBalances?.[entry.id];
                  const balanceText = balance?.text || "—";
                  const muted = balanceText === "—" || Boolean(balance?.error);
                  const isDetached = snapshot.detached?.some((item) => item.kind === "wallet" && item.id === entry.id);
                  return (
                    <div key={entry.id} className={`wallet-row ${isDetached ? "is-detached" : ""}`}>
                      <span
                        className="wallet-row-tile"
                        aria-hidden="true"
                        style={{ "--tile": `var(--qv-palette-${walletTileColor(entry.id)})` } as CSSProperties}
                      >
                        {entry.label.slice(0, 1).toUpperCase()}
                      </span>
                      <span className="wallet-row-label" title={entry.label}>{entry.label}</span>
                      {balance?.signIn ? (
                        <button
                          type="button"
                          className="wallet-signin-btn"
                          aria-label={`${entry.label} · ${t("connection.sign_in", "Sign in")}`}
                          onClick={() => void bridge.signInWallet(entry.id).catch(() => undefined)}
                        >
                          {t("connection.sign_in", "Sign in")}
                        </button>
                      ) : (
                        <span
                          className={`wallet-row-balance ${muted ? "is-muted" : ""}`}
                          title={balance?.error || balance?.source}
                        >
                          {balanceText}
                        </span>
                      )}
                      <button
                        type="button"
                        className="wallet-detach-btn"
                        title={`${entry.label} · ${t("action.detach", "Detach")}`}
                        aria-label={`${entry.label} · ${t("action.detach", "Detach")}`}
                        onClick={() => void bridge.detach("wallet", entry.id)}
                      >
                        <svg viewBox="0 0 16 16" width={11} height={11} fill="none" stroke="currentColor" strokeWidth={1.4} strokeLinecap="round" strokeLinejoin="round" aria-hidden="true">
                          <path d="M9.5 2.5h4v4" />
                          <path d="M13.5 2.5L7.5 8.5" />
                          <path d="M11.5 9.5v3a1 1 0 0 1-1 1h-7a1 1 0 0 1-1-1v-7a1 1 0 0 1 1-1h3" />
                        </svg>
                      </button>
                    </div>
                  );
                })}
              </div>
            )}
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

      {snapshot.devMode ? (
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
      ) : (
        <footer className="popover-releasebar">
          <div className="popover-releasebar-row">
            <span className="popover-release-version">v{snapshot.appVersion}</span>
            <button
              type="button"
              className="popover-dev-btn is-accent"
              onClick={() => void runDownload()}
              disabled={updating || downloading || Boolean(updateStatus?.checking)}
            >
              {t("action.update", "Update")}
            </button>
          </div>
          {releaseStatus && (
            <div className={`popover-dev-status ${updateStatus?.error ? "is-error" : ""}`}>
              {releaseStatus}
            </div>
          )}
        </footer>
      )}
    </div>
  );
}

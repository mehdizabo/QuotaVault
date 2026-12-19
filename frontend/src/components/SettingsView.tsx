import { Fragment, useEffect, useMemo, useState, type CSSProperties } from "react";
import { bridge } from "../api/bridge";
import type {
  AppSnapshot,
  CloudConnectionStatusDTO,
  CloudLoginResultDTO,
  Config,
  DisplayMode,
  RebuildStatusDTO,
  TailscaleSetupDTO,
  UpdateStatusDTO,
  WalletEntryDTO,
  WebAccessDTO,
} from "../types/quotavault";
import type { Translator } from "../i18n";
import { DATE_TIME_FORMATS, dateTimeFormatKey } from "../i18n";
import { uiLabels } from "../i18n/uiLabels";
import { PROVIDER_COLOR_KEYS } from "../lib/palette";
import { AISettingsTab } from "./AISettingsTab";
import { AIBalanceModal } from "./AIBalanceModal";
import { SettingsSearchBar } from "./SettingsSearchBar";
import type { DynamicSearchItem, SettingsSearchHit } from "../search/settingsSearch";
import {
  EmptyNote,
  GhostButton,
  NumberStepper,
  Section,
  Segmented,
  SelectField,
  SettingRow,
  SwatchGrid,
  Toggle,
} from "./controls";

export type SettingsTab = "general" | "providers" | "wallet" | "ai" | "alerts" | "about";

interface SettingsViewProps {
  snapshot: AppSnapshot;
  t: Translator;
  updateStatus: UpdateStatusDTO | null;
  rebuildStatus?: RebuildStatusDTO | null;
  tab: SettingsTab;
  onTab: (tab: SettingsTab) => void;
  onBack: () => void;
  onConfig: (patch: Partial<Config>) => void;
  onReorder: (order: string[]) => void;
  onMethod: (provider: string, method: string) => void;
  onCheckUpdate: () => Promise<UpdateStatusDTO>;
  onOpenOnboarding: () => void;
  onOpenURL: (url: string) => void;
  onQuit: () => void;
}

const REFRESH_CHOICES = [60, 120, 300, 600, 900, 1800];

const CLAUDE_IDS = ["claude", "claude-auth", "claude-3", "claude-4", "claude-5"];
const CODEX_IDS = ["codex", "codex-2", "codex-3", "codex-4", "codex-5"];

// Wallet entries have no logo of their own: a letter tile tinted from the
// provider palette gives each service a stable, recognizable mark.
const WALLET_TILE_COLORS = ["blue", "violet", "teal", "orange", "green", "indigo", "cyan", "amber", "purple", "emerald", "sky", "red"];

function walletTileColor(id: string): string {
  let hash = 0;
  for (const character of id) hash = (hash * 31 + character.charCodeAt(0)) >>> 0;
  return WALLET_TILE_COLORS[hash % WALLET_TILE_COLORS.length];
}

function accountTitle(id: string, index: number): string {
  if (id.startsWith("claude")) {
    if (index === 0) return "Claude";
    if (index === 1) return "Claude Auth";
    return `Claude ${index + 1}`;
  }
  return index === 0 ? "Codex" : `Codex ${index + 1}`;
}

type TailscaleAction = "install" | "connect" | "funnel" | "restart";

function WebRemoteWizard({
  t,
  tailscale,
  busyAction,
  failed,
  onAction,
  onOpenURL,
}: {
  t: Translator;
  tailscale: TailscaleSetupDTO | null;
  busyAction: TailscaleAction | null;
  failed: boolean;
  onAction: (action: TailscaleAction) => void;
  onOpenURL: (url: string) => void;
}) {
  if (!tailscale) {
    return (
      <div className="web-wizard">
        <p className="web-wizard-body">{t("settings.web_waiting", "Waiting…")}</p>
      </div>
    );
  }

  const step = tailscale.step;
  if (step === "ready") {
    return (
      <div className="web-wizard is-ready">
        <p className="web-wizard-title">{t("settings.web_ready_title", "Phone access is active")}</p>
        <p className="web-wizard-body">
          {t("settings.web_ready_body", "Scan the code with your phone (or open the address) and add it to your Home Screen.")}
        </p>
        {tailscale.qrDataURL ? (
          <img className="web-qr" src={tailscale.qrDataURL} alt="" width={148} height={148} />
        ) : null}
      </div>
    );
  }

  const activeIndex = step === "install" ? 0 : step === "connect" ? 1 : 2;
  const busy = busyAction !== null || tailscale.busy;
  const waiting = t("settings.web_waiting", "Waiting…");
  let title = "";
  let text = "";
  let actionLabel = "";
  let action: TailscaleAction = "install";
  let link: string | undefined;
  let linkLabel = "";
  if (step === "install") {
    title = t("settings.web_install_title", "Install Tailscale");
    text = t(
      "settings.web_install_body",
      "Tailscale lets your phone reach the dashboard securely. I download the official installer and open it: finish the installation, then I'll continue on my own.",
    );
    actionLabel = busy ? waiting : t("settings.web_install_action", "Install Tailscale");
    action = "install";
    link = "https://tailscale.com/download/mac";
    linkLabel = t("settings.web_install_link", "Open the download page");
  } else if (step === "connect") {
    title = t("settings.web_connect_title", "Sign in to Tailscale");
    text = t(
      "settings.web_connect_body",
      "The browser opens to sign in with your Tailscale account (the free plan is enough).",
    );
    actionLabel = busy ? waiting : t("settings.web_connect_action", "Sign in to Tailscale");
    action = "connect";
    link = tailscale.pendingURL;
    linkLabel = t("settings.web_connect_link", "Open the sign-in page");
  } else {
    title = t("settings.web_funnel_title", "Enable phone access");
    text = t(
      "settings.web_funnel_body",
      "I open the HTTPS tunnel to the app. If Tailscale asks to enable Funnel, open the link and confirm: then I'll continue on my own.",
    );
    actionLabel = busy ? waiting : t("settings.web_funnel_action", "Enable phone access");
    action = "funnel";
    link = tailscale.pendingURL;
    linkLabel = t("settings.web_funnel_link", "Enable Funnel on Tailscale");
  }

  return (
    <div className="web-wizard">
      <div className="web-steps" aria-hidden="true">
        {[0, 1, 2].map((index) => (
          <span
            key={index}
            className={`web-step-dot${index < activeIndex ? " is-done" : ""}${index === activeIndex ? " is-active" : ""}`}
          />
        ))}
      </div>
      <p className="web-wizard-title">{title}</p>
      <p className="web-wizard-body">{text}</p>
      <div className="web-wizard-actions">
        <GhostButton tone="accent" disabled={busy} onClick={() => onAction(action)}>
          {actionLabel}
        </GhostButton>
        {link ? (
          <button type="button" className="web-wizard-link" onClick={() => onOpenURL(link)}>
            {linkLabel}
          </button>
        ) : null}
      </div>
      {(failed || tailscale.error) && (
        <p className="web-wizard-error" role="alert">
          {t("settings.web_error", "Something went wrong. Try again or use “Restart procedure”.")}
        </p>
      )}
    </div>
  );
}

function AliasInput({
  value,
  placeholder,
  onCommit,
}: {
  value: string;
  placeholder: string;
  onCommit: (value: string) => void;
}) {
  const [draft, setDraft] = useState(value);
  useEffect(() => setDraft(value), [value]);
  return (
    <input
      className="text-input"
      type="text"
      maxLength={20}
      value={draft}
      placeholder={placeholder}
      onChange={(event) => setDraft(event.target.value)}
      onBlur={() => {
        if (draft !== value) onCommit(draft);
      }}
      onKeyDown={(event) => {
        if (event.key === "Enter") {
          event.currentTarget.blur();
        }
      }}
    />
  );
}

export function SettingsView({
  snapshot,
  t,
  updateStatus,
  rebuildStatus,
  tab,
  onTab,
  onBack,
  onConfig,
  onReorder,
  onMethod,
  onCheckUpdate,
  onOpenOnboarding,
  onOpenURL,
  onQuit,
}: SettingsViewProps) {
  const config = snapshot.config;
  const isItalian = snapshot.effectiveLanguage.startsWith("it");
  const [aiExtractEntry, setAiExtractEntry] = useState<WalletEntryDTO | null>(null);
  const [checking, setChecking] = useState(false);
  const [downloadingUpdate, setDownloadingUpdate] = useState(false);
  const [downloadResult, setDownloadResult] = useState<UpdateStatusDTO | null>(null);
  const [walletDraft, setWalletDraft] = useState({ label: "", endpoint: "", secret: "" });
  const [walletEditDraft, setWalletEditDraft] = useState({ label: "", endpoint: "", secret: "" });
  const [editingWalletId, setEditingWalletId] = useState<string | null>(null);
  const [walletError, setWalletError] = useState<string | null>(null);
  const [walletChecking, setWalletChecking] = useState<Record<string, boolean>>({});
  const [webAccess, setWebAccess] = useState<WebAccessDTO | null>(null);
  useEffect(() => {
    void bridge.getWebAccess().then(setWebAccess).catch(() => {});
  }, []);
  const [tailscale, setTailscale] = useState<TailscaleSetupDTO | null>(null);
  const [tailscaleAction, setTailscaleAction] = useState<TailscaleAction | null>(null);
  const [tailscaleFailed, setTailscaleFailed] = useState(false);
  useEffect(() => {
    if (tab !== "general") return;
    let cancelled = false;
    const load = () => {
      if (document.visibilityState !== "visible") return;
      void bridge
        .getTailscaleSetup()
        .then((next) => {
          if (!cancelled) setTailscale(next);
        })
        .catch(() => {});
    };
    load();
    const timer = window.setInterval(load, 2500);
    return () => {
      cancelled = true;
      window.clearInterval(timer);
    };
  }, [tab]);
  const runTailscaleAction = async (action: TailscaleAction) => {
    if (tailscaleAction) return;
    setTailscaleAction(action);
    setTailscaleFailed(false);
    try {
      const next =
        action === "install"
          ? await bridge.installTailscale()
          : action === "connect"
            ? await bridge.connectTailscale()
            : action === "funnel"
              ? await bridge.enableTailscaleFunnel()
              : await bridge.restartTailscaleSetup();
      setTailscale(next);
    } catch {
      setTailscaleFailed(true);
    } finally {
      setTailscaleAction(null);
    }
  };
  const [cloudConnections, setCloudConnections] = useState<CloudConnectionStatusDTO[]>([]);
  const [cloudLoginBusy, setCloudLoginBusy] = useState<"bedrock" | "vertex" | null>(null);
  const [cloudLoginFeedback, setCloudLoginFeedback] = useState<CloudLoginResultDTO | null>(null);
  const [pendingAnchor, setPendingAnchor] = useState<string | null>(null);
  const [aiRequestedLevel, setAiRequestedLevel] = useState<"free" | "vault" | "local" | null>(null);

  const refreshCloudConnections = () => {
    void bridge
      .getCloudConnections()
      .then((list) => setCloudConnections(list))
      .catch(() => {});
  };

  useEffect(() => {
    if (tab !== "providers") return;
    refreshCloudConnections();
  }, [tab]);

  useEffect(() => {
    if (!pendingAnchor) return;
    let clearTimer: number | undefined;
    const raf = window.requestAnimationFrame(() => {
      const target =
        document.querySelector<HTMLElement>(`[data-qv-setting="${pendingAnchor}"]`) ??
        document.querySelector<HTMLElement>(`[data-qv-setting="${pendingAnchor.split(".")[0]}"]`);
      if (target) {
        target.scrollIntoView({ behavior: "smooth", block: "center" });
        target.classList.remove("qv-search-highlight");
        void target.offsetWidth;
        target.classList.add("qv-search-highlight");
        clearTimer = window.setTimeout(() => {
          target.classList.remove("qv-search-highlight");
        }, 2500);
      }
      setPendingAnchor(null);
    });
    return () => {
      window.cancelAnimationFrame(raf);
      if (clearTimer !== undefined) window.clearTimeout(clearTimer);
    };
  }, [pendingAnchor, tab, aiRequestedLevel]);

  const findCloudWalletEntry = (provider: "bedrock" | "vertex"): WalletEntryDTO | undefined => {
    const entries = config.walletEntries ?? [];
    return entries.find((entry) => {
      const hay = `${entry.endpoint} ${entry.label}`.toLowerCase();
      return provider === "bedrock"
        ? hay.includes("amazonaws.com") || hay.includes("bedrock")
        : hay.includes("cloud.google.com") || hay.includes("googleapis.com") || hay.includes("vertex") || hay.includes("gcloud");
    });
  };

  const [cloudBalanceBusy, setCloudBalanceBusy] = useState<"bedrock" | "vertex" | null>(null);

  const addOrOpenCloudBalance = async (provider: "bedrock" | "vertex") => {
    if (cloudBalanceBusy) return;
    const existing = findCloudWalletEntry(provider);
    if (existing) {
      onTab("wallet");
      setPendingAnchor(`wallet.entry.${existing.id}`);
      const bal = snapshot.walletBalances?.[existing.id];
      if (provider === "vertex" || !bal?.text) {
        setAiExtractEntry(existing);
      }
      return;
    }
    setCloudBalanceBusy(provider);
    try {
      const preset =
        provider === "bedrock"
          ? { label: "AWS Bedrock", endpoint: "https://bedrock-runtime.us-east-1.amazonaws.com" }
          : { label: "Google Cloud Credits", endpoint: "https://console.cloud.google.com/billing/credits" };
      const updated = await bridge.saveWalletEntry(preset.label, preset.endpoint, "");
      const created =
        (updated.config.walletEntries ?? []).find((e) => e.endpoint === preset.endpoint) ?? {
          id: preset.label.toLowerCase().replace(/[^a-z0-9]+/g, "-"),
          label: preset.label,
          endpoint: preset.endpoint,
          preview: "CLI / Billing",
        };
      onTab("wallet");
      setPendingAnchor(`wallet.entry.${created.id}`);
      if (provider === "vertex") {
        setAiExtractEntry(created);
      }
    } catch (err) {
      setCloudLoginFeedback({
        provider,
        started: false,
        method: "error",
        message: err instanceof Error ? err.message : String(err),
        command: "",
      });
    } finally {
      setCloudBalanceBusy(null);
    }
  };

  const triggerCloudLogin = async (provider: "bedrock" | "vertex") => {
    if (cloudLoginBusy) return;
    setCloudLoginBusy(provider);
    try {
      const result = await bridge.startCloudLogin(provider);
      setCloudLoginFeedback(result);
      window.setTimeout(refreshCloudConnections, 2500);
    } catch {
      setCloudLoginFeedback({
        provider,
        started: false,
        method: "error",
        message: isItalian
          ? "Impossibile avviare il login dal CLI locale."
          : "Could not start the local CLI login.",
        command: provider === "vertex" ? "gcloud auth application-default login" : "aws sso login",
      });
    } finally {
      setCloudLoginBusy(null);
    }
  };

  const lanesByProvider = useMemo(
    () => new Map(snapshot.lanes.map((lane) => [lane.provider, lane])),
    [snapshot.lanes],
  );

  const dynamicSearchItems = useMemo<DynamicSearchItem[]>(() => {
    const entries = config.walletEntries ?? [];
    return entries.map((entry) => ({
      id: `wallet.entry.${entry.id}`,
      tab: "wallet",
      anchorId: `wallet.entry.${entry.id}`,
      title: entry.label,
      description: entry.endpoint,
      keywords: [entry.id, entry.endpoint, "wallet", "portafoglio", "saldo", "api key"],
    }));
  }, [config.walletEntries]);

  const handleSearchSelect = (hit: SettingsSearchHit) => {
    if (hit.anchorId === "ai.level.free") setAiRequestedLevel("free");
    else if (hit.anchorId === "ai.level.vault") setAiRequestedLevel("vault");
    else if (hit.anchorId === "ai.level.local" || hit.anchorId === "ai.level.cloud") {
      setAiRequestedLevel("local");
    }
    onTab(hit.tab);
    setPendingAnchor(hit.anchorId);
  };

  const languageOptions = [
    { value: "system", label: t("settings.language_system", "System") },
    ...snapshot.languages.map((language) => ({
      value: language.code,
      label: language.endonym,
    })),
  ];

  const dateTimeOptions = DATE_TIME_FORMATS.map((format) => ({
    value: format,
    label: t(dateTimeFormatKey(format), format),
  }));

  const labels = uiLabels(snapshot.effectiveLanguage);

  const providerName = (id: string) => {
    const alias = config.accountLabels?.[id];
    if (alias) return alias;
    const lane = lanesByProvider.get(id);
    if (lane) return lane.displayName;
    if (id === "claude-auth") return "Claude Auth";
    if (/^claude-\d$/.test(id)) return `Claude ${id.slice("claude-".length)}`;
    if (/^codex-\d$/.test(id)) return `Codex ${id.slice("codex-".length)}`;
    if (id.startsWith("claude")) return "Claude";
    if (id.startsWith("codex")) return "Codex";
    if (id.startsWith("antigravity")) return "Antigravity";
    if (id === "tokenharbor") return "Token Harbor";
    if (id === "opendesign") return "OpenDesign";
    return id.charAt(0).toUpperCase() + id.slice(1);
  };

  const moveLane = (index: number, delta: number) => {
    const order = [...(config.laneOrder ?? [])];
    const target = index + delta;
    if (target < 0 || target >= order.length) return;
    const [item] = order.splice(index, 1);
    order.splice(target, 0, item);
    onReorder(order);
  };

  const setAccountLabel = (provider: string, value: string) => {
    const labels = { ...(config.accountLabels ?? {}) };
    if (value.trim()) labels[provider] = value.trim();
    else delete labels[provider];
    onConfig({ accountLabels: labels });
  };

  // Removal only ever drops the last slot of a family: the slots are a prefix
  // of a fixed id list, so a middle account cannot disappear without moving the
  // saved browser session of every slot after it. Every Claude row can instead
  // clear its saved login in place, which is what makes a sole OAuth account
  // recoverable.
  const removeAccount = async (family: "claude" | "codex", id: string, count: number, dropSlot: boolean) => {
    if (family === "claude") {
      await bridge.clearAccountSession(id);
    }
    const labels = { ...(config.accountLabels ?? {}) };
    delete labels[id];
    if (dropSlot) {
      const next = count - 1;
      if (family === "claude") {
        onConfig({ claudeAccounts: next, showClaudeAuth: next >= 2, accountLabels: labels });
      } else {
        onConfig({ codexAccounts: next, accountLabels: labels });
      }
      return;
    }
    onConfig({ accountLabels: labels });
  };

  const addWalletEntry = async () => {
    setWalletError(null);
    try {
      await bridge.saveWalletEntry(walletDraft.label, walletDraft.endpoint, walletDraft.secret);
      setWalletDraft({ label: "", endpoint: "", secret: "" });
    } catch (reason) {
      setWalletError(reason instanceof Error ? reason.message : String(reason));
    }
  };

  const startWalletEdit = (id: string, label: string, endpoint: string) => {
    setWalletError(null);
    setEditingWalletId(id);
    setWalletEditDraft({ label, endpoint, secret: "" });
  };

  const cancelWalletEdit = () => {
    setEditingWalletId(null);
    setWalletEditDraft({ label: "", endpoint: "", secret: "" });
  };

  const saveWalletEdit = async () => {
    if (!editingWalletId) return;
    setWalletError(null);
    try {
      await bridge.updateWalletEntry(editingWalletId, walletEditDraft.label, walletEditDraft.endpoint, walletEditDraft.secret);
      cancelWalletEdit();
    } catch (reason) {
      setWalletError(reason instanceof Error ? reason.message : String(reason));
    }
  };

  const checkWalletEntry = async (id: string) => {
    setWalletChecking((current) => ({ ...current, [id]: true }));
    try {
      await bridge.checkWalletEntry(id);
    } catch {
      // The failure reason arrives with the walletBalances snapshot entry.
    } finally {
      setWalletChecking((current) => ({ ...current, [id]: false }));
    }
  };

  const signInWallet = async (id: string) => {
    setWalletError("");
    try {
      await bridge.signInWallet(id);
    } catch (reason) {
      setWalletError(reason instanceof Error ? reason.message : String(reason));
    }
  };

  const walletBalanceView = (
    id: string,
  ): { text: string; title?: string; signIn?: boolean; pasteCredits?: boolean } | null => {
    if (walletChecking[id]) return { text: "…" };
    const live = snapshot.walletBalances?.[id];
    if (!live) return null;
    if (live.signIn) return { text: "—", title: live.error, signIn: true };
    if (live.text) {
      const parts = [live.source, live.checkedAt].filter(Boolean);
      return { text: live.text, title: parts.length > 0 ? parts.join(" · ") : undefined };
    }
    if (live.error === "paste GCP credits" || live.error === "no AWS budget") {
      return { text: "—", title: live.error, pasteCredits: true };
    }
    if (live.error) return { text: "—", title: live.error };
    return null;
  };

  const runCheck = async () => {
    setChecking(true);
    setDownloadResult(null);
    try {
      await onCheckUpdate();
    } finally {
      setChecking(false);
    }
  };

  const runDownload = async () => {
    setDownloadingUpdate(true);
    try {
      const result = await bridge.downloadUpdate();
      setDownloadResult(result);
    } finally {
      setDownloadingUpdate(false);
    }
  };

  const status = downloadResult ?? updateStatus;
  const updateMessage =
    checking || status?.checking
      ? t("update.checking", "Checking for updates…")
      : downloadingUpdate || status?.downloading
        ? t("update.downloading", "Downloading %d%%", status?.progress ?? 0)
        : status?.downloaded
          ? `${t("update.downloaded", "Update downloaded")} · ${status.fileName ?? ""}`
          : status?.error
            ? `${t("update.check_failed", "Could not check for updates")} · ${status.error}`
            : status?.available
              ? t("update.available", "Version %s is available", status.latestVersion)
              : t("update.up_to_date", "You are on the latest version");

  return (
    <div className="settings-view">
      <div className="settings-topbar">
        <button type="button" className="back-button" onClick={onBack}>
          <svg viewBox="0 0 12 12" width="11" height="11" aria-hidden="true">
            <path
              d="M7.4 2.4 3.8 6l3.6 3.6"
              fill="none"
              stroke="currentColor"
              strokeWidth="1.6"
              strokeLinecap="round"
              strokeLinejoin="round"
            />
          </svg>
          <span>{t("tooltip.back", "Back")}</span>
        </button>
        <span className="settings-title">{t("settings.title", "SETTINGS")}</span>
        <span className="settings-topbar-spacer" />
      </div>

      <div className="settings-tabs" role="tablist" aria-label={t("settings.title", "SETTINGS")}>
        {(
          [
            ["general", uiLabels(snapshot.effectiveLanguage).general],
            ["providers", uiLabels(snapshot.effectiveLanguage).providers],
            ["wallet", t("settings.tab.wallet", "Wallet")],
            ["ai", "AI"],
            ["alerts", uiLabels(snapshot.effectiveLanguage).alerts],
            ["about", uiLabels(snapshot.effectiveLanguage).about],
          ] as Array<[SettingsTab, string]>
        ).map(([value, label]) => (
          <button
            key={value}
            type="button"
            role="tab"
            aria-selected={tab === value}
            className={`settings-tab ${tab === value ? "is-active" : ""}`}
            onClick={() => onTab(value)}
          >
            {label}
          </button>
        ))}
      </div>

      <SettingsSearchBar
        isItalian={isItalian}
        dynamicItems={dynamicSearchItems}
        onSelect={handleSearchSelect}
      />

      <div className="settings-body">
        {tab === "general" && (
          <>
            <Section title={t("settings.group.display", "DISPLAY · LANGUAGE")} anchorId="general.display">
              <SettingRow label={t("settings.language", "Language")} anchorId="general.language">
                <SelectField
                  value={config.language}
                  options={languageOptions}
                  onChange={(value) => onConfig({ language: value })}
                  ariaLabel={t("settings.language", "Language")}
                />
              </SettingRow>
              <SettingRow label={t("settings.datetime", "Date / time")} anchorId="general.datetime">
                <SelectField
                  value={config.dateTimeFormat}
                  options={dateTimeOptions}
                  onChange={(value) => onConfig({ dateTimeFormat: value })}
                  ariaLabel={t("settings.datetime", "Date / time")}
                />
              </SettingRow>
              <SettingRow label={t("settings.theme", "Theme")} anchorId="general.theme">
                <Segmented
                  value={config.theme}
                  ariaLabel={t("settings.theme", "Theme")}
                  options={[
                    { value: "light", label: t("settings.theme_light", "Light") },
                    { value: "dark", label: t("settings.theme_dark", "Dark") },
                    { value: "system", label: t("settings.theme_system", "System") },
                  ]}
                  onChange={(value) => onConfig({ theme: value })}
                />
              </SettingRow>
              <SettingRow label={t("settings.usage_mode", "Display method")} anchorId="general.barStyle">
                <Segmented
                  value={config.usageMode}
                  ariaLabel={t("settings.usage_mode", "Display method")}
                  options={[
                    { value: "used", label: t("settings.usage_used", "Usage") },
                    { value: "remaining", label: t("settings.usage_remaining", "Remaining") },
                  ]}
                  onChange={(value) => onConfig({ usageMode: value })}
                />
              </SettingRow>
              <SettingRow label={t("settings.refresh_interval", "Refresh interval")} anchorId="general.refresh">
                <SelectField
                  value={config.refreshSeconds}
                  options={[
                    ...REFRESH_CHOICES,
                    ...(REFRESH_CHOICES.includes(config.refreshSeconds)
                      ? []
                      : [config.refreshSeconds]),
                  ].map((seconds) => ({
                    value: seconds,
                    label: seconds < 60 ? `${seconds}s` : `${seconds / 60} min`,
                  }))}
                  onChange={(value) => onConfig({ refreshSeconds: value })}
                  ariaLabel={t("settings.refresh_interval", "Refresh interval")}
                />
              </SettingRow>
            </Section>

            <Section title={t("settings.group.behavior", "GENERAL BEHAVIOR")} anchorId="general.behavior">
              <SettingRow label={t("settings.always_on_top", "Always on top")} anchorId="general.pace">
                <Toggle
                  label={t("settings.always_on_top", "Always on top")}
                  checked={config.alwaysOnTop}
                  onChange={(value) => onConfig({ alwaysOnTop: value })}
                />
              </SettingRow>
              <SettingRow label={t("settings.auto_start", "Start with Windows")} anchorId="general.launchAtLogin">
                <Toggle
                  label={t("settings.auto_start", "Start with Windows")}
                  checked={config.autoStart}
                  onChange={(value) => onConfig({ autoStart: value })}
                />
              </SettingRow>
              <SettingRow label={t("settings.start_minimized", "Start minimized")}>
                <Toggle
                  label={t("settings.start_minimized", "Start minimized")}
                  checked={config.startMinimized}
                  onChange={(value) => onConfig({ startMinimized: value })}
                />
              </SettingRow>
              <SettingRow label={t("settings.show_in_taskbar", "Show in taskbar")} anchorId="general.menubar">
                <Toggle
                  label={t("settings.show_in_taskbar", "Show in taskbar")}
                  checked={config.showInTaskbar}
                  onChange={(value) => onConfig({ showInTaskbar: value })}
                />
              </SettingRow>
              <SettingRow label={t("settings.promote_tray", "Pin to taskbar")}>
                <Toggle
                  label={t("settings.promote_tray", "Pin to taskbar")}
                  checked={config.promoteTrayIcon}
                  onChange={(value) => onConfig({ promoteTrayIcon: value })}
                />
              </SettingRow>
              <SettingRow label={t("action.nano_vertical", "Stand nano upright")}>
                <Toggle
                  label={t("action.nano_vertical", "Stand nano upright")}
                  checked={Boolean(config.nanoVertical)}
                  onChange={(value) => onConfig({ nanoVertical: value })}
                />
              </SettingRow>
              <SettingRow label={uiLabels(snapshot.effectiveLanguage).size} anchorId="general.displayMode">
                <Segmented
                  value={config.displayMode}
                  ariaLabel={uiLabels(snapshot.effectiveLanguage).size}
                  compact
                  options={[
                    { value: "normal", label: uiLabels(snapshot.effectiveLanguage).normal },
                    { value: "compact", label: uiLabels(snapshot.effectiveLanguage).compact },
                    { value: "nano", label: uiLabels(snapshot.effectiveLanguage).nano },
                  ]}
                  onChange={(mode) => onConfig({ displayMode: mode as DisplayMode })}
                />
              </SettingRow>
            </Section>

            <Section
              anchorId="general.remote"
              title={t("settings.web_title", "Remote web")}
              hint={t(
                "settings.web_hint",
                "Open this address on your phone and enter the access key. After signing in, enable Face ID / Touch ID with the button in the app. Keep Tailscale Funnel active to reach it from outside home.",
              )}
            >
              <WebRemoteWizard
                t={t}
                tailscale={tailscale}
                busyAction={tailscaleAction}
                failed={tailscaleFailed}
                onAction={runTailscaleAction}
                onOpenURL={onOpenURL}
              />
              <SettingRow label={t("settings.web_url", "Address")} stacked>
                <div className="web-access-row">
                  <input
                    className="text-input web-access-value"
                    type="text"
                    readOnly
                    value={tailscale?.url || (webAccess ? webAccess.url || webAccess.localURL : "…")}
                    onFocus={(event) => event.currentTarget.select()}
                  />
                  {webAccess && !tailscale?.url && !webAccess.url && (
                    <span className="web-access-note">
                      Tailscale · {t("status.disconnected", "Not connected")}
                    </span>
                  )}
                </div>
              </SettingRow>
              <SettingRow label={t("settings.web_key", "Access key")} stacked>
                <input
                  className="text-input web-access-value"
                  type="text"
                  readOnly
                  value={webAccess ? webAccess.key : "…"}
                  onFocus={(event) => event.currentTarget.select()}
                />
              </SettingRow>
              <div className="web-reset-row">
                <GhostButton
                  disabled={tailscaleAction !== null}
                  onClick={() => runTailscaleAction("restart")}
                >
                  {t("settings.web_restart", "Restart procedure")}
                </GhostButton>
                <GhostButton tone="accent" onClick={onOpenOnboarding}>
                  {isItalian ? "Riapri guida primo avvio" : "First-run guide"}
                </GhostButton>
              </div>
            </Section>
          </>
        )}

        {tab === "providers" && (
          <>
            <Section title={t("settings.group.usage", "PROVIDER DISPLAY · USAGE")} anchorId="providers.usage">
              <SettingRow label={t("settings.show_claude", "Show Claude")}>
                <Toggle
                  label={t("settings.show_claude", "Show Claude")}
                  checked={config.showClaude}
                  onChange={(value) => onConfig({ showClaude: value })}
                />
              </SettingRow>
              <SettingRow label={labels.claudeAccounts} hint={`${config.claudeAccounts ?? 1} / 5`}>
                <NumberStepper
                  value={config.claudeAccounts ?? 1}
                  min={1}
                  max={5}
                  ariaLabel="Claude accounts"
                  onChange={(value) =>
                    onConfig({ claudeAccounts: value, showClaudeAuth: value >= 2 })
                  }
                />
              </SettingRow>
              {CLAUDE_IDS.slice(0, config.claudeAccounts ?? 1).map((id, index) => {
                const count = config.claudeAccounts ?? 1;
                const dropSlot = index > 0 && index === count - 1;
                const action = dropSlot
                  ? t("connection.remove_account", "Remove the last account")
                  : t("connection.clear_login", "Clear saved login");
                return (
                  <SettingRow
                    key={id}
                    label={`${accountTitle(id, index)} · ${t("connection.account_label", "Display name")}`}
                    hint={t("connection.account_label_hint", "Optional short name")}
                  >
                    <div className="account-row-actions">
                      <AliasInput
                        value={config.accountLabels?.[id] ?? ""}
                        placeholder={providerName(id)}
                        onCommit={(value) => setAccountLabel(id, value)}
                      />
                      <button
                        type="button"
                        className="account-remove"
                        title={action}
                        aria-label={action}
                        onClick={() => void removeAccount("claude", id, count, dropSlot)}
                      >
                        <svg viewBox="0 0 16 16" width="12" height="12" aria-hidden="true">
                          <path
                            d="M3 4.5h10M6.5 4.5V3h3v1.5M4.5 4.5l.6 8.5h5.8l.6-8.5"
                            fill="none"
                            stroke="currentColor"
                            strokeWidth="1.3"
                            strokeLinecap="round"
                            strokeLinejoin="round"
                          />
                        </svg>
                      </button>
                    </div>
                  </SettingRow>
                );
              })}

              <SettingRow label={t("settings.show_codex", "Show Codex")}>
                <Toggle
                  label={t("settings.show_codex", "Show Codex")}
                  checked={config.showCodex}
                  onChange={(value) => onConfig({ showCodex: value })}
                />
              </SettingRow>
              <SettingRow label={labels.codexAccounts} hint={`${config.codexAccounts ?? 1} / 5`}>
                <NumberStepper
                  value={config.codexAccounts ?? 1}
                  min={1}
                  max={5}
                  ariaLabel="Codex accounts"
                  onChange={(value) => onConfig({ codexAccounts: value })}
                />
              </SettingRow>
              {CODEX_IDS.slice(0, config.codexAccounts ?? 1).map((id, index) => {
                const count = config.codexAccounts ?? 1;
                return (
                  <SettingRow
                    key={id}
                    label={`${accountTitle(id, index)} · ${t("connection.account_label", "Display name")}`}
                    hint={t("connection.account_label_hint", "Optional short name")}
                  >
                    <div className="account-row-actions">
                      <AliasInput
                        value={config.accountLabels?.[id] ?? ""}
                        placeholder={providerName(id)}
                        onCommit={(value) => setAccountLabel(id, value)}
                      />
                      {index > 0 && index === count - 1 && (
                        <button
                          type="button"
                          className="account-remove"
                          title={t("connection.remove_account", "Remove the last account")}
                          aria-label={t("connection.remove_account", "Remove the last account")}
                          onClick={() => void removeAccount("codex", id, count, true)}
                        >
                          <svg viewBox="0 0 16 16" width="12" height="12" aria-hidden="true">
                            <path
                              d="M3 4.5h10M6.5 4.5V3h3v1.5M4.5 4.5l.6 8.5h5.8l.6-8.5"
                              fill="none"
                              stroke="currentColor"
                              strokeWidth="1.3"
                              strokeLinecap="round"
                              strokeLinejoin="round"
                            />
                          </svg>
                        </button>
                      )}
                    </div>
                  </SettingRow>
                );
              })}

              <SettingRow label={t("settings.show_ag_gemini", "Show AG Gemini")}>
                <Toggle
                  label={t("settings.show_ag_gemini", "Show AG Gemini")}
                  checked={config.showAGGemini}
                  onChange={(value) => onConfig({ showAGGemini: value })}
                />
              </SettingRow>
              <SettingRow label={t("settings.show_ag_claude", "Show AG Claude")}>
                <Toggle
                  label={t("settings.show_ag_claude", "Show AG Claude")}
                  checked={config.showAGClaude}
                  onChange={(value) => onConfig({ showAGClaude: value })}
                />
              </SettingRow>
              <SettingRow label={t("settings.show_grok", "Show Grok")}>
                <Toggle
                  label={t("settings.show_grok", "Show Grok")}
                  checked={config.showGrok}
                  onChange={(value) => onConfig({ showGrok: value })}
                />
              </SettingRow>
              <SettingRow label={t("settings.show_opencode", "Show OpenCode")}>
                <Toggle
                  label={t("settings.show_opencode", "Show OpenCode")}
                  checked={config.showOpencode}
                  onChange={(value) => onConfig({ showOpencode: value })}
                />
              </SettingRow>
              <SettingRow label={t("settings.show_tokenharbor", "Show Token Harbor")}>
                <Toggle
                  label={t("settings.show_tokenharbor", "Show Token Harbor")}
                  checked={config.showTokenHarbor}
                  onChange={(value) => onConfig({ showTokenHarbor: value })}
                />
              </SettingRow>
              <SettingRow label={t("settings.show_sideren", "Show Sideren")}>
                <Toggle
                  label={t("settings.show_sideren", "Show Sideren")}
                  checked={config.showSideren}
                  onChange={(value) => onConfig({ showSideren: value })}
                />
              </SettingRow>
              <SettingRow label={t("settings.show_opendesign", "Show OpenDesign")}>
                <Toggle
                  label={t("settings.show_opendesign", "Show OpenDesign")}
                  checked={config.showOpenDesign}
                  onChange={(value) => onConfig({ showOpenDesign: value })}
                />
              </SettingRow>
              <SettingRow label={t("settings.credits", "Credits")}>
                <div className="inline-toggles">
                  <span className="inline-toggle-label">Claude</span>
                  <Toggle
                    label="Claude credits"
                    checked={config.showClaudeCredits}
                    onChange={(value) => onConfig({ showClaudeCredits: value })}
                  />
                  <span className="inline-toggle-label">Codex</span>
                  <Toggle
                    label="Codex credits"
                    checked={config.showCodexCredits}
                    onChange={(value) => onConfig({ showCodexCredits: value })}
                  />
                </div>
              </SettingRow>
            </Section>

            <Section title={labels.order} hint={labels.orderHint} anchorId="providers.order">
              <div className="lane-order-list">
                {(config.laneOrder ?? []).map((id, index) => (
                  <div className="lane-order-row" key={id}>
                    <span className="lane-order-name">{providerName(id)}</span>
                    <div className="lane-order-actions">
                      <button
                        type="button"
                        aria-label={`${providerName(id)} up`}
                        disabled={index === 0}
                        onClick={() => moveLane(index, -1)}
                      >
                        ↑
                      </button>
                      <button
                        type="button"
                        aria-label={`${providerName(id)} down`}
                        disabled={index === (config.laneOrder ?? []).length - 1}
                        onClick={() => moveLane(index, 1)}
                      >
                        ↓
                      </button>
                    </div>
                  </div>
                ))}
              </div>
            </Section>

            <Section title={t("settings.group.connections", "CONNECTIONS")} anchorId="providers.connections">
              {(["claude", "codex", "antigravity", "grok", "opencode", "tokenharbor", "sideren", "opendesign"] as const).map((key) => {
                const lane = lanesByProvider.get(key);
                const methods = lane?.connection.supportedMethods ?? ["cli", "auth"];
                return (
                  <SettingRow key={key} label={providerName(key)} anchorId={`providers.conn.${key}`}>
                    <div className="account-row-actions">
                      <Segmented
                        compact
                        ariaLabel={`${providerName(key)} connection`}
                        value={(config.connectionMethods ?? {})[key] ?? methods[0] ?? "cli"}
                        options={methods.map((method) => ({
                          value: method,
                          label: t(`connection.method_${method}`, method.toUpperCase()),
                        }))}
                        onChange={(method) => onMethod(key, method)}
                      />
                      {key === "opendesign" && (
                        <button
                          type="button"
                          className="account-remove"
                          title={t("connection.clear_login", "Clear saved login")}
                          aria-label={t("connection.clear_login", "Clear saved login")}
                          onClick={() => void bridge.clearAccountSession(key)}
                        >
                          <svg viewBox="0 0 16 16" width="12" height="12" aria-hidden="true">
                            <path
                              d="M3 4.5h10M6.5 4.5V3h3v1.5M4.5 4.5l.6 8.5h5.8l.6-8.5"
                              fill="none"
                              stroke="currentColor"
                              strokeWidth="1.3"
                              strokeLinecap="round"
                              strokeLinejoin="round"
                            />
                          </svg>
                        </button>
                      )}
                    </div>
                  </SettingRow>
                );
              })}
              {(["bedrock", "vertex"] as const).map((cloudKey) => {
                const info = cloudConnections.find((item) => item.provider === cloudKey);
                const isBedrock = cloudKey === "bedrock";
                const label = isBedrock ? "AWS Bedrock" : "Google Vertex AI";
                const hint = info?.connected
                  ? info.account
                    ? `${info.authMethod} · ${info.account}${info.region ? ` · ${info.region}` : ""}`
                    : info.detail || info.authMethod
                  : info && !info.cliFound
                    ? isItalian
                      ? isBedrock
                        ? "Installa AWS CLI oppure usa AWS_BEARER_TOKEN_BEDROCK"
                        : "Installa gcloud CLI oppure usa VERTEX_API_KEY"
                      : isBedrock
                        ? "Install AWS CLI or set AWS_BEARER_TOKEN_BEDROCK"
                        : "Install gcloud CLI or set VERTEX_API_KEY"
                    : isBedrock
                      ? "AWS CLI / SSO"
                      : "gcloud OAuth (ADC)";
                const busy = cloudLoginBusy === cloudKey;
                const walletEntry = findCloudWalletEntry(cloudKey);
                const walletBal = walletEntry ? snapshot.walletBalances?.[walletEntry.id] : undefined;
                const balanceBusy = cloudBalanceBusy === cloudKey;
                return (
                  <SettingRow
                    key={cloudKey}
                    label={label}
                    hint={hint}
                    anchorId={`providers.conn.${cloudKey}`}
                  >
                    <div className="qv-cloud-conn-controls">
                      <span className={`qv-cloud-conn-pill ${info?.connected ? "is-connected" : ""}`}>
                        <span className="qv-cloud-conn-dot" aria-hidden="true" />
                        {info?.connected
                          ? isItalian
                            ? "Connesso"
                            : "Connected"
                          : info && !info.cliFound
                            ? isItalian
                              ? "CLI assente"
                              : "No CLI"
                            : isBedrock
                              ? "SSO / CLI"
                              : "OAuth"}
                      </span>
                      <button
                        type="button"
                        className="qv-cloud-conn-btn is-balance"
                        disabled={balanceBusy}
                        title={
                          walletEntry
                            ? isItalian
                              ? "Apri o aggiorna il saldo nel Portafoglio"
                              : "Open or update balance in Wallet"
                            : isItalian
                              ? isBedrock
                                ? "Aggiungi AWS al Portafoglio (legge in automatico AWS Credits e Budgets via CLI)"
                                : "Aggiungi Google Cloud Credits al Portafoglio e somma tutti i crediti"
                              : isBedrock
                                ? "Add AWS to Wallet (auto-reads AWS Credits & Budgets via CLI)"
                                : "Add Google Cloud Credits to Wallet and sum all active credits"
                        }
                        onClick={() => void addOrOpenCloudBalance(cloudKey)}
                      >
                        {balanceBusy
                          ? "…"
                          : walletBal?.text
                            ? walletBal.text
                            : walletEntry
                              ? isItalian
                                ? isBedrock
                                  ? "Saldo"
                                  : "Incolla crediti"
                                : isBedrock
                                  ? "Balance"
                                  : "Paste credits"
                              : isItalian
                                ? "+ Saldo"
                                : "+ Balance"}
                      </button>
                      {info && !info.cliFound ? (
                        <button
                          type="button"
                          className="qv-cloud-conn-btn"
                          onClick={() => onOpenURL(info.installUrl)}
                        >
                          {isItalian ? "Installa CLI ↗" : "Install CLI ↗"}
                        </button>
                      ) : (
                        <button
                          type="button"
                          className="qv-cloud-conn-btn"
                          disabled={busy}
                          onClick={() => void triggerCloudLogin(cloudKey)}
                        >
                          {busy
                            ? isItalian
                              ? "Apro…"
                              : "Opening…"
                            : info?.connected
                              ? isItalian
                                ? "Riautentica"
                                : "Re-auth"
                              : isBedrock
                                ? info?.ssoConfigured
                                  ? "SSO Login"
                                  : "AWS Login"
                                : "OAuth Login"}
                        </button>
                      )}
                      <button
                        type="button"
                        className="qv-cloud-conn-btn"
                        title={isItalian ? "Configura regione / progetto in AI" : "Configure region / project in AI"}
                        onClick={() => {
                          setAiRequestedLevel("local");
                          onTab("ai");
                          setPendingAnchor("ai.level.cloud");
                        }}
                      >
                        {isItalian ? "Configura" : "Configure"}
                      </button>
                    </div>
                  </SettingRow>
                );
              })}
              {cloudLoginFeedback && (
                <div className="qv-cloud-conn-feedback" role="status">
                  <span>
                    {cloudLoginFeedback.message}
                    {cloudLoginFeedback.command &&
                      !cloudLoginFeedback.message.includes(cloudLoginFeedback.command) && (
                        <>
                          {" "}
                          <code>{cloudLoginFeedback.command}</code>
                        </>
                      )}
                  </span>
                  <div className="qv-cloud-conn-controls">
                    {cloudLoginFeedback.installUrl && (
                      <button
                        type="button"
                        className="qv-cloud-conn-btn"
                        onClick={() => onOpenURL(cloudLoginFeedback.installUrl!)}
                      >
                        {isItalian ? "Guida installazione ↗" : "Install guide ↗"}
                      </button>
                    )}
                    <button
                      type="button"
                      className="qv-cloud-conn-btn"
                      onClick={() => refreshCloudConnections()}
                    >
                      {isItalian ? "Verifica stato" : "Check status"}
                    </button>
                  </div>
                </div>
              )}
            </Section>

            <Section title={labels.colors} anchorId="providers.colors">
              {PROVIDER_COLOR_KEYS.map((key) => (
                <div className="color-setting" key={key}>
                  <SettingRow
                    label={
                      key === "antigravity-gemini"
                        ? "AG Gemini"
                        : key === "antigravity"
                          ? "AG Claude"
                          : providerName(key)
                    }
                  >
                    <SwatchGrid
                      ariaLabel={providerName(key)}
                      value={(config.providerColors ?? {})[key] ?? "slate"}
                      onChange={(value) =>
                        onConfig({
                          providerColors: { ...(config.providerColors ?? {}), [key]: value },
                        })
                      }
                    />
                  </SettingRow>
                </div>
              ))}
            </Section>
          </>
        )}

        {tab === "wallet" && (
          <Section
            anchorId="wallet.section"
            title={t("settings.group.wallet", "WALLET · API KEYS")}
            hint={t(
              "settings.wallet_hint",
              "Keys stay in the system keychain; the settings file only keeps the identifier and the endpoint.",
            )}
          >
            <div data-qv-setting="wallet.list">
            {(config.walletEntries ?? []).length === 0 ? (
              <EmptyNote>{t("settings.wallet_empty", "No saved keys yet.")}</EmptyNote>
            ) : (
              (config.walletEntries ?? []).map((entry) => {
                const balance = walletBalanceView(entry.id);
                return (
                <Fragment key={entry.id}>
                <div className="wallet-entry" data-qv-setting={`wallet.entry.${entry.id}`}>
                  <span
                    className="wallet-entry-icon"
                    aria-hidden="true"
                    style={{ "--tile": `var(--qv-palette-${walletTileColor(entry.id)})` } as CSSProperties}
                  >
                    {entry.label.slice(0, 1).toUpperCase()}
                  </span>
                  <div className="wallet-entry-main">
                    <span className="wallet-entry-label">{entry.label}</span>
                    <span className="wallet-entry-endpoint">{entry.endpoint}</span>
                  </div>
                  <span className="wallet-entry-preview">{entry.preview || "••••"}</span>
                  {balance && !balance.signIn && !balance.pasteCredits && (
                    <span
                      className={`wallet-entry-balance${balance.text === "—" || balance.text === "…" ? " is-muted" : ""}`}
                      title={balance.title}
                    >
                      {balance.text}
                      {snapshot.walletBalances?.[entry.id]?.source === "ai-verified" && (
                        <span className="qv-wallet-ai-tag" title={isItalian ? "Saldo verificato con AI" : "AI-verified balance"}>
                          AI
                        </span>
                      )}
                    </span>
                  )}
                  {balance?.pasteCredits && (
                    <button
                      type="button"
                      className="wallet-signin-btn"
                      aria-label={`${entry.label} · ${isItalian ? "Incolla crediti" : "Paste credits"}`}
                      onClick={() => setAiExtractEntry(entry)}
                    >
                      {isItalian ? "Incolla crediti" : "Paste credits"}
                    </button>
                  )}
                  {balance?.signIn && (
                    <button
                      type="button"
                      className="wallet-signin-btn"
                      aria-label={`${entry.label} · ${t("connection.sign_in", "Sign in")}`}
                      onClick={() => void signInWallet(entry.id)}
                    >
                      {t("connection.sign_in", "Sign in")}
                    </button>
                  )}
                  <button
                    type="button"
                    className="account-remove"
                    title={isItalian ? "Estrai saldo con AI" : "Extract balance with AI"}
                    aria-label={`${entry.label} · ${isItalian ? "Estrai saldo con AI" : "Extract balance with AI"}`}
                    onClick={() => setAiExtractEntry((current) => (current?.id === entry.id ? null : entry))}
                  >
                    <svg viewBox="0 0 16 16" width="12" height="12" aria-hidden="true">
                      <path
                        d="M8 1.6l1.3 3.7 3.7 1.3-3.7 1.3L8 11.6 6.7 7.9 3 6.6l3.7-1.3L8 1.6zM12.3 10.6l.6 1.5 1.5.6-1.5.6-.6 1.5-.6-1.5-1.5-.6 1.5-.6.6-1.5z"
                        fill="none"
                        stroke="currentColor"
                        strokeWidth="1.2"
                        strokeLinejoin="round"
                      />
                    </svg>
                  </button>
                  <button
                    type="button"
                    className="account-remove"
                    title={t("settings.wallet_edit", "Edit key")}
                    aria-label={`${entry.label} · ${t("settings.wallet_edit", "Edit key")}`}
                    onClick={() => startWalletEdit(entry.id, entry.label, entry.endpoint)}
                  >
                    <svg viewBox="0 0 16 16" width="12" height="12" aria-hidden="true">
                      <path
                        d="M11.2 2.6l2.2 2.2-7.9 7.9-2.7.5.5-2.7 7.9-7.9z"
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
                    className="account-remove"
                    title={t("settings.wallet_check", "Check balance")}
                    aria-label={`${entry.label} · ${t("settings.wallet_check", "Check balance")}`}
                    disabled={Boolean(walletChecking[entry.id])}
                    onClick={() => void checkWalletEntry(entry.id)}
                  >
                    <svg viewBox="0 0 16 16" width="12" height="12" aria-hidden="true">
                      <path
                        d="M13.4 8a5.4 5.4 0 1 1-1.6-3.8M13.6 2.4v3.4h-3.4"
                        fill="none"
                        stroke="currentColor"
                        strokeWidth="1.4"
                        strokeLinecap="round"
                        strokeLinejoin="round"
                      />
                    </svg>
                  </button>
                  <button
                    type="button"
                    className="account-remove"
                    title={t("connection.copy", "Copy")}
                    aria-label={`${entry.label} · ${t("connection.copy", "Copy")}`}
                    onClick={() => void bridge.copyWalletEntryKey(entry.id)}
                  >
                    <svg viewBox="0 0 16 16" width="12" height="12" aria-hidden="true">
                      <rect x="5.5" y="5.5" width="7" height="8" rx="1.4" fill="none" stroke="currentColor" strokeWidth="1.3" />
                      <path
                        d="M10.5 5.5v-1a1.4 1.4 0 0 0-1.4-1.4H4.9A1.4 1.4 0 0 0 3.5 4.5v6.2A1.4 1.4 0 0 0 4.9 12h.6"
                        fill="none"
                        stroke="currentColor"
                        strokeWidth="1.3"
                      />
                    </svg>
                  </button>
                  <button
                    type="button"
                    className="account-remove"
                    title={t("settings.wallet_delete", "Delete key")}
                    aria-label={`${entry.label} · ${t("settings.wallet_delete", "Delete key")}`}
                    onClick={() => void bridge.deleteWalletEntry(entry.id)}
                  >
                    <svg viewBox="0 0 16 16" width="12" height="12" aria-hidden="true">
                      <path
                        d="M3 4.5h10M6.5 4.5V3h3v1.5M4.5 4.5l.6 8.5h5.8l.6-8.5"
                        fill="none"
                        stroke="currentColor"
                        strokeWidth="1.3"
                        strokeLinecap="round"
                        strokeLinejoin="round"
                      />
                    </svg>
                  </button>
                </div>
                {snapshot.walletBalances?.[entry.id]?.proposal && (() => {
                  const proposal = snapshot.walletBalances![entry.id].proposal!;
                  const reasonText =
                    proposal.reason === "api-schema-changed"
                      ? isItalian ? "API saldo cambiata" : "Balance API changed"
                      : isItalian ? "Layout pagina cambiato" : "Page layout changed";
                  return (
                    <div className="qv-wallet-proposal" role="status">
                      <div className="qv-wallet-proposal-copy">
                        <span className="qv-wallet-proposal-badge">AI</span>
                        <span className="qv-wallet-proposal-text">
                          {reasonText} ·{" "}
                          {isItalian ? "proposta" : "proposed"}{" "}
                          <strong>{proposal.text}</strong>
                          {proposal.modelUsed ? (
                            <span className="qv-wallet-proposal-meta"> ({proposal.modelUsed})</span>
                          ) : null}
                        </span>
                      </div>
                      <div className="qv-wallet-proposal-actions">
                        <button
                          type="button"
                          className="qv-proposal-btn is-confirm"
                          onClick={() => void bridge.saveConfirmedWalletBalance(entry.id, proposal.amount, proposal.currency)}
                        >
                          {isItalian ? "Conferma" : "Confirm"}
                        </button>
                        <button
                          type="button"
                          className="qv-proposal-btn"
                          onClick={() => setAiExtractEntry(entry)}
                        >
                          {isItalian ? "Rivedi" : "Review"}
                        </button>
                        <button
                          type="button"
                          className="qv-proposal-btn is-dismiss"
                          onClick={() => void bridge.dismissWalletBalanceProposal(entry.id)}
                        >
                          {isItalian ? "Ignora" : "Dismiss"}
                        </button>
                      </div>
                    </div>
                  );
                })()}
                {editingWalletId === entry.id && (
                  <div className="wallet-edit">
                    <input
                      className="text-input"
                      type="text"
                      placeholder={t("settings.wallet_label", "Identifier")}
                      value={walletEditDraft.label}
                      onChange={(event) => setWalletEditDraft({ ...walletEditDraft, label: event.target.value })}
                    />
                    <input
                      className="text-input"
                      type="text"
                      spellCheck={false}
                      placeholder={t("settings.wallet_endpoint", "Endpoint URL")}
                      value={walletEditDraft.endpoint}
                      onChange={(event) => setWalletEditDraft({ ...walletEditDraft, endpoint: event.target.value })}
                    />
                    <input
                      className="text-input"
                      type="password"
                      autoComplete="off"
                      placeholder={entry.preview ? `${t("settings.wallet_key", "API key")} · ${entry.preview}` : t("settings.wallet_key", "API key")}
                      value={walletEditDraft.secret}
                      onChange={(event) => setWalletEditDraft({ ...walletEditDraft, secret: event.target.value })}
                    />
                    <div className="wallet-edit-actions">
                      <GhostButton onClick={cancelWalletEdit}>{t("action.cancel", "Cancel")}</GhostButton>
                      <GhostButton
                        tone="accent"
                        disabled={!walletEditDraft.label.trim() || !walletEditDraft.endpoint.trim()}
                        onClick={() => void saveWalletEdit()}
                      >
                        {t("action.save", "Save")}
                      </GhostButton>
                    </div>
                  </div>
                )}
                </Fragment>
                );
              })
            )}
            </div>
            <div className="wallet-add" data-qv-setting="wallet.add">
              <input
                className="text-input"
                type="text"
                placeholder={t("settings.wallet_label", "Identifier")}
                value={walletDraft.label}
                onChange={(event) => setWalletDraft({ ...walletDraft, label: event.target.value })}
              />
              <input
                className="text-input"
                type="text"
                spellCheck={false}
                placeholder={t("settings.wallet_endpoint", "Endpoint URL")}
                value={walletDraft.endpoint}
                onChange={(event) => setWalletDraft({ ...walletDraft, endpoint: event.target.value })}
              />
              <input
                className="text-input"
                type="password"
                autoComplete="off"
                placeholder={t("settings.wallet_key", "API key")}
                value={walletDraft.secret}
                onChange={(event) => setWalletDraft({ ...walletDraft, secret: event.target.value })}
              />
              <GhostButton
                tone="accent"
                disabled={!walletDraft.label.trim() || !walletDraft.endpoint.trim() || !walletDraft.secret.trim()}
                onClick={() => void addWalletEntry()}
              >
                {t("settings.wallet_add", "Add")}
              </GhostButton>
            </div>
            {walletError && <p className="wallet-error">{walletError}</p>}
            {aiExtractEntry && (
              <AIBalanceModal
                entry={aiExtractEntry}
                aiEnabled={Boolean(config.aiEnabled)}
                hasAIBalance={snapshot.walletBalances?.[aiExtractEntry.id]?.source === "ai-verified"}
                initialProposal={snapshot.walletBalances?.[aiExtractEntry.id]?.proposal}
                isItalian={isItalian}
                onOpenURL={onOpenURL}
                onClose={() => setAiExtractEntry(null)}
                onGoToAISettings={() => {
                  setAiExtractEntry(null);
                  onTab("ai");
                }}
              />
            )}
          </Section>
        )}

        {tab === "ai" && (
          <AISettingsTab
            snapshot={snapshot}
            onConfig={onConfig}
            onOpenURL={onOpenURL}
            requestedLevel={aiRequestedLevel}
          />
        )}

        {tab === "alerts" && (
          <Section title={t("settings.warnings", "Usage alerts")} anchorId="alerts.section">
            <SettingRow label={t("settings.warnings", "Usage alerts")} anchorId="alerts.notifications">
              <Toggle
                label={t("settings.warnings", "Usage alerts")}
                checked={config.warningsEnabled}
                onChange={(value) => onConfig({ warningsEnabled: value })}
              />
            </SettingRow>
            <SettingRow label={t("settings.warning_threshold", "Warning threshold")} anchorId="alerts.threshold">
              <NumberStepper
                value={config.warningPercent}
                min={1}
                max={99}
                suffix="%"
                ariaLabel={t("settings.warning_threshold", "Warning threshold")}
                onChange={(value) => onConfig({ warningPercent: value })}
              />
            </SettingRow>
            <SettingRow label={t("settings.danger_threshold", "Danger threshold")}>
              <NumberStepper
                value={config.dangerPercent}
                min={1}
                max={99}
                suffix="%"
                ariaLabel={t("settings.danger_threshold", "Danger threshold")}
                onChange={(value) => onConfig({ dangerPercent: value })}
              />
            </SettingRow>
            <SettingRow label={t("settings.warning_threshold", "Warning")} stacked>
              <SwatchGrid
                ariaLabel="Warning color"
                value={config.warningColor}
                onChange={(value) => onConfig({ warningColor: value })}
              />
            </SettingRow>
            <SettingRow label={t("settings.danger_threshold", "Danger")} stacked>
              <SwatchGrid
                ariaLabel="Danger color"
                value={config.dangerColor}
                onChange={(value) => onConfig({ dangerColor: value })}
              />
            </SettingRow>
          </Section>
        )}

        {tab === "about" && (
          <>
            <Section anchorId="about.version">
              <div className="about-hero">
                <span className="about-version">v{snapshot.appVersion}</span>
                <span className="about-name">{t("app.title", "QuotaVault")}</span>
                <span className="about-platform">{snapshot.platform}</span>
              </div>
              <div className="about-update">
                <GhostButton tone="accent" onClick={runCheck} disabled={checking}>
                  {t("action.update", "Update")}
                </GhostButton>
                <span className="about-update-status">{updateMessage}</span>
              </div>
              {status?.available && status.releaseURL && (
                <div className="about-release">
                  <GhostButton
                    onClick={() => void runDownload()}
                    disabled={
                      checking ||
                      downloadingUpdate ||
                      Boolean(status?.checking) ||
                      Boolean(status?.downloading)
                    }
                  >
                    {t("action.update_now", "Update now")}
                  </GhostButton>
                  <span className="about-release-url">{status.releaseURL}</span>
                </div>
              )}
              {snapshot.demoMode && <EmptyNote>Demo · browser preview</EmptyNote>}
            </Section>
            {snapshot.devMode && (
              <Section title="Live Dev Mode">
                <div className="dev-about-card">
                  {snapshot.devRepoDir && (
                    <div className="dev-about-path" title={snapshot.devRepoDir}>
                      {snapshot.devRepoDir}
                    </div>
                  )}
                  <div className="dev-about-actions">
                    <GhostButton
                      onClick={() => void bridge.reloadFrontend()}
                      disabled={Boolean(rebuildStatus?.running)}
                    >
                      Reload UI
                    </GhostButton>
                    <GhostButton
                      tone="accent"
                      onClick={() => void bridge.rebuildAndRelaunch()}
                      disabled={Boolean(rebuildStatus?.running)}
                    >
                      {rebuildStatus?.running ? "Rebuilding..." : "Rebuild & Riavvia"}
                    </GhostButton>
                  </div>
                  {rebuildStatus && (rebuildStatus.running || rebuildStatus.error) && (
                    <div className={`dev-about-status ${rebuildStatus.error ? "is-error" : ""}`}>
                      {rebuildStatus.error ? rebuildStatus.error : rebuildStatus.message}
                    </div>
                  )}
                </div>
              </Section>
            )}
            <Section title={isItalian ? "Guida rapida" : "Welcome guide"} anchorId="about.guide">
              <SettingRow
                anchorId="general.onboarding"
                label={isItalian ? "Riapri guida introduttiva" : "Reopen setup guide"}
                hint={
                  isItalian
                    ? "Mostra di nuovo i 5 passaggi guidati per configurare provider, Wallet e AI."
                    : "Show the 5-step walkthrough for providers, Wallet and AI again."
                }
              >
                <GhostButton onClick={onOpenOnboarding}>
                  {isItalian ? "Apri guida" : "Open guide"}
                </GhostButton>
              </SettingRow>
            </Section>
            <Section title={isItalian ? "Crediti e licenza" : "Credits & License"} anchorId="about.credits">
              <div className="setting-row is-stacked">
                <div className="setting-copy">
                  <span className="setting-label">
                    {isItalian ? "Ispirato a QuotaDock (licenza MIT)" : "Inspired by QuotaDock (MIT License)"}
                  </span>
                  <span className="setting-hint">
                    {isItalian
                      ? "QuotaVault nasce per macOS ispirandosi a QuotaDock di jungdosa (MIT). Avvisi di copyright completi e licenze in LICENSE e THIRD_PARTY.md."
                      : "QuotaVault for macOS is inspired by QuotaDock by jungdosa (MIT License). Full copyright notices and license texts are included in LICENSE and THIRD_PARTY.md."}
                  </span>
                  <button
                    type="button"
                    className="web-wizard-link"
                    onClick={() => onOpenURL("https://github.com/jungdosa/QuotaDock")}
                  >
                    github.com/jungdosa/QuotaDock
                  </button>
                </div>
              </div>
            </Section>
            <Section title={t("tray.quit", "Quit")} anchorId="about.quit">
              <SettingRow label={t("tray.quit", "Quit")}>
                <GhostButton tone="danger" onClick={onQuit}>
                  {t("tray.quit", "Quit")}
                </GhostButton>
              </SettingRow>
            </Section>
          </>
        )}
      </div>
    </div>
  );
}

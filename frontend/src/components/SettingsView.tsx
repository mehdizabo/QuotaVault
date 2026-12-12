import { useEffect, useMemo, useState } from "react";
import { bridge } from "../api/bridge";
import type { AppSnapshot, Config, DisplayMode, RebuildStatusDTO, UpdateStatusDTO } from "../types/quotadock";
import type { Translator } from "../i18n";
import { DATE_TIME_FORMATS, dateTimeFormatKey } from "../i18n";
import { uiLabels } from "../i18n/uiLabels";
import { PROVIDER_COLOR_KEYS } from "../lib/palette";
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

export type SettingsTab = "general" | "providers" | "alerts" | "about";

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
  onOpenURL: (url: string) => void;
  onQuit: () => void;
}

const REFRESH_CHOICES = [60, 120, 300, 600, 900, 1800];

const CLAUDE_IDS = ["claude", "claude-auth", "claude-3", "claude-4", "claude-5"];
const CODEX_IDS = ["codex", "codex-2", "codex-3", "codex-4", "codex-5"];

function accountTitle(id: string, index: number): string {
  if (id.startsWith("claude")) {
    if (index === 0) return "Claude";
    if (index === 1) return "Claude Auth";
    return `Claude ${index + 1}`;
  }
  return index === 0 ? "Codex" : `Codex ${index + 1}`;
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
  onOpenURL,
  onQuit,
}: SettingsViewProps) {
  const config = snapshot.config;
  const [checking, setChecking] = useState(false);
  const lanesByProvider = useMemo(
    () => new Map(snapshot.lanes.map((lane) => [lane.provider, lane])),
    [snapshot.lanes],
  );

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

  const runCheck = async () => {
    setChecking(true);
    try {
      await onCheckUpdate();
    } finally {
      setChecking(false);
    }
  };

  const status = updateStatus;
  const updateMessage = checking || status?.checking
    ? t("update.checking", "Checking for updates…")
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

      <div className="settings-body">
        {tab === "general" && (
          <>
            <Section title={t("settings.group.display", "DISPLAY · LANGUAGE")}>
              <SettingRow label={t("settings.language", "Language")}>
                <SelectField
                  value={config.language}
                  options={languageOptions}
                  onChange={(value) => onConfig({ language: value })}
                  ariaLabel={t("settings.language", "Language")}
                />
              </SettingRow>
              <SettingRow label={t("settings.datetime", "Date / time")}>
                <SelectField
                  value={config.dateTimeFormat}
                  options={dateTimeOptions}
                  onChange={(value) => onConfig({ dateTimeFormat: value })}
                  ariaLabel={t("settings.datetime", "Date / time")}
                />
              </SettingRow>
              <SettingRow label={t("settings.theme", "Theme")}>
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
              <SettingRow label={t("settings.usage_mode", "Display method")}>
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
              <SettingRow label={t("settings.refresh_interval", "Refresh interval")}>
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

            <Section title={t("settings.group.behavior", "GENERAL BEHAVIOR")}>
              <SettingRow label={t("settings.always_on_top", "Always on top")}>
                <Toggle
                  label={t("settings.always_on_top", "Always on top")}
                  checked={config.alwaysOnTop}
                  onChange={(value) => onConfig({ alwaysOnTop: value })}
                />
              </SettingRow>
              <SettingRow label={t("settings.auto_start", "Start with Windows")}>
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
              <SettingRow label={t("settings.show_in_taskbar", "Show in taskbar")}>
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
              <SettingRow label={uiLabels(snapshot.effectiveLanguage).size}>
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
          </>
        )}

        {tab === "providers" && (
          <>
            <Section title={t("settings.group.usage", "PROVIDER DISPLAY · USAGE")}>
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
              {CLAUDE_IDS.slice(0, config.claudeAccounts ?? 1).map((id, index) => (
                  <SettingRow
                    key={id}
                    label={`${accountTitle(id, index)} · ${t("connection.account_label", "Display name")}`}
                    hint={t("connection.account_label_hint", "Optional short name")}
                  >
                    <AliasInput
                      value={config.accountLabels?.[id] ?? ""}
                      placeholder={providerName(id)}
                      onCommit={(value) => setAccountLabel(id, value)}
                    />
                  </SettingRow>
                ))}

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
              {CODEX_IDS.slice(0, config.codexAccounts ?? 1).map((id, index) => (
                  <SettingRow
                    key={id}
                    label={`${accountTitle(id, index)} · ${t("connection.account_label", "Display name")}`}
                    hint={t("connection.account_label_hint", "Optional short name")}
                  >
                    <AliasInput
                      value={config.accountLabels?.[id] ?? ""}
                      placeholder={providerName(id)}
                      onCommit={(value) => setAccountLabel(id, value)}
                    />
                  </SettingRow>
                ))}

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

            <Section title={labels.order} hint={labels.orderHint}>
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

            <Section title={t("settings.group.connections", "CONNECTIONS")}>
              {(["claude", "codex", "antigravity", "grok", "opencode", "tokenharbor"] as const).map((key) => {
                const lane = lanesByProvider.get(key);
                const methods = lane?.connection.supportedMethods ?? ["cli", "auth"];
                return (
                  <SettingRow key={key} label={providerName(key)}>
                    <Segmented
                      compact
                      ariaLabel={`${providerName(key)} connection`}
                      value={config.connectionMethods[key] ?? methods[0] ?? "cli"}
                      options={methods.map((method) => ({
                        value: method,
                        label: t(`connection.method_${method}`, method.toUpperCase()),
                      }))}
                      onChange={(method) => onMethod(key, method)}
                    />
                  </SettingRow>
                );
              })}
            </Section>

            <Section title={labels.colors}>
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
                      value={config.providerColors[key] ?? "slate"}
                      onChange={(value) =>
                        onConfig({
                          providerColors: { ...config.providerColors, [key]: value },
                        })
                      }
                    />
                  </SettingRow>
                </div>
              ))}
            </Section>
          </>
        )}

        {tab === "alerts" && (
          <Section title={t("settings.warnings", "Usage alerts")}>
            <SettingRow label={t("settings.warnings", "Usage alerts")}>
              <Toggle
                label={t("settings.warnings", "Usage alerts")}
                checked={config.warningsEnabled}
                onChange={(value) => onConfig({ warningsEnabled: value })}
              />
            </SettingRow>
            <SettingRow label={t("settings.warning_threshold", "Warning threshold")}>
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
            <Section>
              <div className="about-hero">
                <span className="about-version">v{snapshot.appVersion}</span>
                <span className="about-name">{t("app.title", "QuotaDock")}</span>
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
                  <GhostButton onClick={() => onOpenURL(status.releaseURL)}>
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
            <Section title={t("tray.quit", "Quit")}>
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

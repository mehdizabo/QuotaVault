import type { AppSnapshot, DisplayMode } from "../types/quotavault";
import type { Translator } from "../i18n";
import { AppMark } from "./ProviderIcon";
import { uiLabels } from "../i18n/uiLabels";
import { HoverTip } from "./Tooltip";

const ICONS: Record<string, React.ReactNode> = {
  normal: (
    <>
      <rect x="3" y="5" width="18" height="4" rx="1.4" />
      <rect x="3" y="11" width="18" height="4" rx="1.4" />
      <rect x="3" y="17" width="18" height="3" rx="1.4" />
    </>
  ),
  compact: (
    <>
      <rect x="3" y="6" width="18" height="2.6" rx="1.3" />
      <rect x="3" y="11" width="18" height="2.6" rx="1.3" />
      <rect x="3" y="16" width="18" height="2.6" rx="1.3" />
    </>
  ),
  nano: (
    <>
      <rect x="3" y="9" width="5" height="6" rx="1.4" />
      <rect x="10" y="9" width="5" height="6" rx="1.4" />
      <rect x="17" y="9" width="4" height="6" rx="1.4" />
    </>
  ),
  refresh: (
    <path
      d="M19.4 12a7.4 7.4 0 1 1-2.2-5.3M19.6 4.6v4.2h-4.2"
      fill="none"
      stroke="currentColor"
      strokeWidth="1.7"
      strokeLinecap="round"
      strokeLinejoin="round"
    />
  ),
  sun: (
    <>
      <circle cx="12" cy="12" r="4" fill="none" stroke="currentColor" strokeWidth="1.7" />
      <path
        d="M12 2.6v2.1M12 19.3v2.1M2.6 12h2.1M19.3 12h2.1M5.3 5.3l1.5 1.5M17.2 17.2l1.5 1.5M18.7 5.3l-1.5 1.5M6.8 17.2l-1.5 1.5"
        fill="none"
        stroke="currentColor"
        strokeWidth="1.7"
        strokeLinecap="round"
      />
    </>
  ),
  moon: (
    <path
      d="M20 14.6A8.4 8.4 0 0 1 9.4 4a8.6 8.6 0 1 0 10.6 10.6Z"
      fill="none"
      stroke="currentColor"
      strokeWidth="1.7"
      strokeLinejoin="round"
    />
  ),
  system: (
    <>
      <circle cx="12" cy="12" r="8" fill="none" stroke="currentColor" strokeWidth="1.7" />
      <path d="M12 4a8 8 0 0 0 0 16Z" fill="currentColor" />
    </>
  ),
  pin: (
    <path
      d="M9 3.6h6l-.7 5.1 3.3 3.2v1.5h-4.1v6l-.5 1-.5-1v-6H6.4v-1.5l3.3-3.2L9 3.6Z"
      fill="currentColor"
      stroke="currentColor"
      strokeWidth="0.6"
      strokeLinejoin="round"
    />
  ),
  gear: (
    <>
      <circle cx="12" cy="12" r="3" fill="none" stroke="currentColor" strokeWidth="1.7" />
      <path
        d="M19.4 15a1.65 1.65 0 0 0 .33 1.82l.06.06a2 2 0 1 1-2.83 2.83l-.06-.06a1.65 1.65 0 0 0-1.82-.33 1.65 1.65 0 0 0-1 1.51V21a2 2 0 1 1-4 0v-.09a1.65 1.65 0 0 0-1-1.51 1.65 1.65 0 0 0-1.82.33l-.06.06a2 2 0 1 1-2.83-2.83l.06-.06a1.65 1.65 0 0 0 .33-1.82 1.65 1.65 0 0 0-1.51-1H3a2 2 0 1 1 0-4h.09a1.65 1.65 0 0 0 1.51-1 1.65 1.65 0 0 0-.33-1.82l-.06-.06a2 2 0 1 1 2.83-2.83l.06.06a1.65 1.65 0 0 0 1.82.33H9a1.65 1.65 0 0 0 1-1.51V3a2 2 0 1 1 4 0v.09a1.65 1.65 0 0 0 1 1.51 1.65 1.65 0 0 0 1.82-.33l.06-.06a2 2 0 1 1 2.83 2.83l-.06.06a1.65 1.65 0 0 0-.33 1.82V9c.26.6.85 1 1.51 1H21a2 2 0 1 1 0 4h-.09a1.65 1.65 0 0 0-1.51 1Z"
        fill="none"
        stroke="currentColor"
        strokeWidth="1.5"
        strokeLinecap="round"
        strokeLinejoin="round"
      />
    </>
  ),
  minimize: <path d="M5 12h14" fill="none" stroke="currentColor" strokeWidth="1.9" strokeLinecap="round" />,
  close: (
    <path
      d="M6.4 6.4l11.2 11.2M17.6 6.4 6.4 17.6"
      fill="none"
      stroke="currentColor"
      strokeWidth="1.9"
      strokeLinecap="round"
    />
  ),
  vertical: (
    <>
      <rect x="4" y="3.5" width="16" height="17" rx="2.4" fill="none" stroke="currentColor" strokeWidth="1.5" />
      <path d="M15.5 7v10" stroke="currentColor" strokeWidth="1.5" strokeLinecap="round" />
    </>
  ),
};

function Glyph({ name, size = 15 }: { name: keyof typeof ICONS | string; size?: number }) {
  return (
    <svg viewBox="0 0 24 24" width={size} height={size} fill="currentColor" aria-hidden="true" focusable="false">
      {ICONS[name] ?? null}
    </svg>
  );
}

function ToolButton({
  icon,
  label,
  onClick,
  active = false,
  className,
  spin = false,
}: {
  icon: string;
  label: string;
  onClick: () => void;
  active?: boolean;
  className?: string;
  spin?: boolean;
}) {
  return (
    <HoverTip content={<span className="tip-simple">{label}</span>}>
      <button
        type="button"
        className={`tool-button ${active ? "is-active" : ""} ${spin ? "is-spinning" : ""} ${className ?? ""}`}
        aria-label={label}
        onClick={onClick}
      >
        <Glyph name={icon} />
      </button>
    </HoverTip>
  );
}

const THEME_ORDER = ["light", "dark", "system"] as const;

interface TitleBarProps {
  snapshot: AppSnapshot;
  t: Translator;
  mode: DisplayMode;
  busy: boolean;
  nano: boolean;
  onCycleMode: () => void;
  onRefresh: () => void;
  onTheme: (theme: "light" | "dark" | "system") => void;
  onTogglePin: () => void;
  onOpenSettings: () => void;
  onMinimize: () => void;
  onHide: () => void;
}

export function TitleBar({
  snapshot,
  t,
  mode,
  busy,
  nano,
  onCycleMode,
  onRefresh,
  onTheme,
  onTogglePin,
  onOpenSettings,
  onMinimize,
  onHide,
}: TitleBarProps) {
  const nextMode: DisplayMode =
    mode === "normal" ? "compact" : mode === "compact" ? "nano" : "normal";
  const labels = uiLabels(snapshot.effectiveLanguage);
  const nextModeLabel =
    nextMode === "normal" ? labels.normal : nextMode === "compact" ? labels.compact : labels.nano;
  const theme = snapshot.config.theme;
  const themeIndex = THEME_ORDER.indexOf(theme);
  const nextTheme = THEME_ORDER[(themeIndex + 1) % THEME_ORDER.length];
  const themeLabel =
    theme === "light"
      ? t("tooltip.theme_light", "Light")
      : theme === "dark"
        ? t("tooltip.theme_dark", "Dark")
        : t("tooltip.theme_system", "System");

  return (
    <header className={`titlebar ${nano ? "is-nano" : ""}`}>
      <div className="titlebar-identity" onDoubleClick={onOpenSettings}>
        <AppMark size={nano ? 14 : mode === "compact" ? 15 : 18} />
        {!nano && (
          <span className="app-title">
            {t("app.title", "QuotaVault")}
            <span className="app-version"> v{snapshot.appVersion}</span>
          </span>
        )}
      </div>

      <div className="titlebar-tools">
        <ToolButton
          icon={mode}
          label={`${t("action.display_mode", "Display size")} · ${t("tooltip.display", "Switch to %s", nextModeLabel)}`}
          onClick={onCycleMode}
        />
        <ToolButton
          icon="refresh"
          label={`${t("action.refresh", "Refresh")} · ${snapshot.lastRefreshLabel}`}
          onClick={onRefresh}
          spin={busy}
        />
        {!nano && (
          <ToolButton
            icon={theme === "light" ? "sun" : theme === "dark" ? "moon" : "system"}
            label={`${t("tooltip.theme", "Theme: %s", themeLabel)}`}
            onClick={() => onTheme(nextTheme)}
          />
        )}
        <ToolButton
          icon="pin"
          label={t("settings.always_on_top", "Always on top")}
          onClick={onTogglePin}
          active={snapshot.config.alwaysOnTop}
          className="pin-button"
        />
        <ToolButton
          icon="gear"
          label={t("action.settings", "Settings")}
          onClick={onOpenSettings}
        />
        {!nano && <div className="titlebar-divider" aria-hidden="true" />}
        <ToolButton icon="minimize" label={t("action.minimize", "Minimize")} onClick={onMinimize} />
        <ToolButton icon="close" label={t("action.close", "Hide to tray")} onClick={onHide} />
      </div>
    </header>
  );
}

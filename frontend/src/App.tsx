import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import { bridge } from "./api/bridge";
import { useQuotaVault } from "./hooks/useQuotaVault";
import { useAutoSize } from "./hooks/useAutoSize";
import { useTheme } from "./hooks/useTheme";
import { makeTranslator } from "./i18n";
import { TitleBar } from "./components/TitleBar";
import { NormalView } from "./components/NormalView";
import { CompactView } from "./components/CompactView";
import { NanoView, nanoCells } from "./components/NanoView";
import { SettingsView, type SettingsTab } from "./components/SettingsView";
import { OnboardingGuide } from "./components/OnboardingGuide";
import { TrayPopover } from "./components/TrayPopover";
import { DetachedPin } from "./components/DetachedPin";
import type { DisplayMode } from "./types/quotavault";

const NORMAL_WIDTH = 460;
const COMPACT_WIDTH = 316;
const SETTINGS_WIDTH = 480;
const SETTINGS_HEIGHT = 600;
const NANO_VERTICAL_WIDTH = 104;
const NANO_CELL_WIDTH = 108;
const NANO_GAP = 6;
const NANO_PADDING = 20;
// Mirrors maxWindowWidth in internal/wailsapp/service.go: a wider request is
// clamped by the backend, which used to cut the rightmost cells off-screen.
const NANO_MAX_WIDTH = 760;

function isPopoverRoute(): boolean {
  return typeof window !== "undefined" && window.location.hash === "#popover";
}

function isPinRoute(): boolean {
  return typeof window !== "undefined" && window.location.hash === "#pin";
}

export default function App() {
  if (isPinRoute()) {
    return <DetachedPin />;
  }
  if (isPopoverRoute()) {
    return <TrayPopover />;
  }
  return <MainWidgetApp />;
}

function MainWidgetApp() {
  const state = useQuotaVault();
  const { snapshot, settingsOpen, setSettingsOpen } = state;
  const [tab, setTab] = useState<SettingsTab>("general");
  const [onboardingManual, setOnboardingManual] = useState(false);
  const [onboardingDismissed, setOnboardingDismissed] = useState(false);
  const rootRef = useRef<HTMLDivElement | null>(null);

  const showOnboarding = Boolean(
    snapshot &&
      (onboardingManual ||
        (!snapshot.demoMode &&
          snapshot.firstRun &&
          !snapshot.config.onboardingCompleted &&
          !onboardingDismissed)),
  );

  const closeOnboarding = useCallback(() => {
    setOnboardingManual(false);
    setOnboardingDismissed(true);
    if (snapshot && !snapshot.config.onboardingCompleted) {
      void state.updateConfig({ onboardingCompleted: true });
    }
  }, [snapshot, state]);

  const theme = useTheme(snapshot?.config.theme ?? "system");
  const t = useMemo(() => makeTranslator(snapshot?.strings), [snapshot?.strings]);

  const mode: DisplayMode = snapshot?.config.displayMode ?? "normal";
  const verticalNano = Boolean(snapshot?.config.nanoVertical);
  const cells = useMemo(
    () => (snapshot && mode === "nano" ? nanoCells(snapshot).length : 0),
    [snapshot, mode],
  );

  const width = settingsOpen || showOnboarding
    ? SETTINGS_WIDTH
    : mode === "normal"
      ? NORMAL_WIDTH
      : mode === "compact"
        ? COMPACT_WIDTH
        : verticalNano
          ? NANO_VERTICAL_WIDTH
          : Math.min(
              NANO_MAX_WIDTH,
              Math.max(
                250,
                NANO_PADDING + cells * NANO_CELL_WIDTH + Math.max(0, cells - 1) * NANO_GAP,
              ),
            );

  const fixedHeight = settingsOpen || showOnboarding ? SETTINGS_HEIGHT : undefined;
  useAutoSize(rootRef, width, fixedHeight);

  const openSettings = useCallback(() => {
    setSettingsOpen(true);
    setTab("general");
  }, [setSettingsOpen]);

  useEffect(() => {
    if (!settingsOpen) return;
    const onKey = (event: KeyboardEvent) => {
      if (event.key === "Escape") setSettingsOpen(false);
    };
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, [settingsOpen, setSettingsOpen]);

  // Cmd+, toggles settings, the macOS convention. The native key binding
  // consumes the press when a QuotaVault window is key; this listener covers
  // the webview-first case and is what the browser preview exercises.
  useEffect(() => {
    const onKey = (event: KeyboardEvent) => {
      if ((event.metaKey || event.ctrlKey) && event.key === ",") {
        event.preventDefault();
        setSettingsOpen(!settingsOpen);
      }
    };
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, [settingsOpen, setSettingsOpen]);

  // Mirror the resolved theme on the root so CSS can pick scrim strengths
  // without re-reading matchMedia in every component.
  const rootStyle = { width } as React.CSSProperties;

  if (!snapshot) {
    return (
      <div ref={rootRef} className="widget is-booting" style={{ width: settingsOpen ? SETTINGS_WIDTH : 320 }}>
        <div className="boot-card">
          <span className="boot-mark" />
          <span className="boot-label">{state.error ? state.error : "QuotaVault"}</span>
          {state.error && (
            <button
              type="button"
              className="ghost-button is-accent"
              onClick={() => window.location.reload()}
            >
              Retry
            </button>
          )}
        </div>
      </div>
    );
  }

  const widgetClass = [
    "widget",
    `mode-${settingsOpen ? "settings" : mode}`,
    mode === "nano" && !settingsOpen ? (verticalNano ? "is-vertical" : "is-horizontal") : "",
    snapshot.demoMode ? "is-demo" : "",
  ]
    .filter(Boolean)
    .join(" ");

  return (
    <div
      ref={rootRef}
      className={widgetClass}
      style={rootStyle}
      data-theme-resolved={theme}
      data-demo={snapshot.demoMode ? "true" : "false"}
    >
      <TitleBar
        snapshot={snapshot}
        t={t}
        mode={mode}
        busy={state.busy}
        nano={mode === "nano" && !settingsOpen}
        onCycleMode={() => void state.cycleDisplayMode()}
        onRefresh={() => void state.refresh()}
        onTheme={(next) => void state.updateConfig({ theme: next })}
        onTogglePin={() => void state.updateConfig({ alwaysOnTop: !snapshot.config.alwaysOnTop })}
        onOpenSettings={() => (settingsOpen ? setSettingsOpen(false) : openSettings())}
        onMinimize={() => void bridge.minimizeWindow()}
        onHide={() => void bridge.hideWindow()}
      />

      <main className={`widget-body ${settingsOpen ? "is-settings" : ""}`}>
        {settingsOpen ? (
          <SettingsView
            snapshot={snapshot}
            t={t}
            updateStatus={state.updateStatus}
            rebuildStatus={state.rebuildStatus}
            tab={tab}
            onTab={setTab}
            onBack={() => setSettingsOpen(false)}
            onConfig={(patch) => void state.updateConfig(patch)}
            onReorder={(order) => void state.reorderLanes(order)}
            onMethod={(provider, method) => void state.setConnectionMethod(provider, method)}
            onCheckUpdate={state.checkUpdate}
            onOpenOnboarding={() => setOnboardingManual(true)}
            onOpenURL={(url) => void bridge.openURL(url)}
            onQuit={() => void bridge.quitApp()}
          />
        ) : mode === "normal" ? (
          <NormalView
            snapshot={snapshot}
            t={t}
            onReorder={(order) => void state.reorderLanes(order)}
            onMethod={(provider, method) => void state.setConnectionMethod(provider, method)}
            onSignIn={(provider) => void state.signInProvider(provider)}
            onCancelSignIn={(provider) => void state.cancelSignIn(provider)}
            onInspect={(provider) => void state.inspectProvider(provider)}
            onReconnect={(provider) => void state.reconnectProvider(provider)}
            onOpenURL={(url) => void bridge.openURL(url)}
          />
        ) : mode === "compact" ? (
          <CompactView
            snapshot={snapshot}
            t={t}
            onMethod={(provider, method) => void state.setConnectionMethod(provider, method)}
            onSignIn={(provider) => void state.signInProvider(provider)}
            onCancelSignIn={(provider) => void state.cancelSignIn(provider)}
            onInspect={(provider) => void state.inspectProvider(provider)}
            onReconnect={(provider) => void state.reconnectProvider(provider)}
            onOpenURL={(url) => void bridge.openURL(url)}
          />
        ) : (
          <NanoView
            snapshot={snapshot}
            t={t}
            onSelect={() => void state.setDisplayMode("compact")}
            onCycle={() => void state.cycleDisplayMode()}
            onToggleVertical={() => void state.toggleNanoVertical()}
            onSettings={openSettings}
          />
        )}
      </main>
      {showOnboarding && (
        <OnboardingGuide
          snapshot={snapshot}
          onComplete={closeOnboarding}
          onOpenURL={(url) => void bridge.openURL(url)}
        />
      )}
    </div>
  );
}

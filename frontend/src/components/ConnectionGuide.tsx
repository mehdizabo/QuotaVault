import { useEffect, useState } from "react";
import type { LaneDTO } from "../types/quotavault";
import type { Translator } from "../i18n";
import { GhostButton } from "./controls";

interface ConnectionGuideProps {
  lane: LaneDTO;
  t: Translator;
  onMethod: (method: string) => void;
  onSignIn: () => void;
  onCancelSignIn: () => void;
  onInspect: () => void;
  onReconnect: () => void;
  onOpenURL: (url: string) => void;
  onClose?: () => void;
  signingIn?: boolean;
}

async function copyText(value: string): Promise<boolean> {
  try {
    await navigator.clipboard.writeText(value);
    return true;
  } catch {
    try {
      const area = document.createElement("textarea");
      area.value = value;
      area.style.position = "fixed";
      area.style.opacity = "0";
      document.body.appendChild(area);
      area.select();
      const ok = document.execCommand("copy");
      area.remove();
      return ok;
    } catch {
      return false;
    }
  }
}

function CommandRow({
  label,
  command,
  copiedLabel,
  copyLabel,
}: {
  label: string;
  command: string;
  copiedLabel: string;
  copyLabel: string;
}) {
  const [copied, setCopied] = useState(false);
  useEffect(() => {
    if (!copied) return;
    const timer = window.setTimeout(() => setCopied(false), 1600);
    return () => window.clearTimeout(timer);
  }, [copied]);
  return (
    <div className="command-row">
      <span className="command-label">{label}</span>
      <code className="command-code">{command}</code>
      <button
        type="button"
        className="command-copy"
        onClick={async () => {
          if (await copyText(command)) setCopied(true);
        }}
      >
        {copied ? copiedLabel : copyLabel}
      </button>
    </div>
  );
}

/**
 * Inline connection panel for an unavailable, logged-out, outdated or erroring
 * lane: method pills, install/sign-in commands with copy, sign-in, docs and the
 * provider's own help copy. Mirrors the Fyne connection guide one-for-one.
 */
export function ConnectionGuide({
  lane,
  t,
  onMethod,
  onSignIn,
  onCancelSignIn,
  onInspect,
  onReconnect,
  onOpenURL,
  onClose,
  signingIn = false,
}: ConnectionGuideProps) {
  const connection = lane.connection;
  const methods = connection.supportedMethods.length
    ? connection.supportedMethods
    : ["cli"];
  const title = lane.status === "logged_out"
    ? t("connection.panel_sign_in_title", "%s sign-in required", lane.displayName)
    : lane.status === "outdated"
      ? t("connection.panel_update_title", "%s update required", lane.displayName)
      : t("connection.panel_install_title", "%s connection — installation required", lane.displayName);

  return (
    <div className="connection-guide">
      <div className="connection-head">
        <span className="connection-title">{title}</span>
        {onClose && (
          <button
            type="button"
            className="connection-close"
            aria-label={t("connection.panel_close", "Close")}
            onClick={onClose}
          >
            ×
          </button>
        )}
      </div>

      <div className="method-pills" role="radiogroup" aria-label={t("settings.group.connections", "Connections")}>
        {methods.map((method) => (
          <button
            key={method}
            type="button"
            role="radio"
            aria-checked={connection.activeMethod === method}
            className={`method-pill ${connection.activeMethod === method ? "is-active" : ""}`}
            onClick={() => onMethod(method)}
          >
            {t(`connection.method_${method}`, method.toUpperCase())}
          </button>
        ))}
      </div>

      {connection.installCommand && (
        <CommandRow
          label={t("action.install", "Install guide")}
          command={connection.installCommand}
          copiedLabel={t("connection.copied", "Copied")}
          copyLabel={t("connection.copy", "Copy")}
        />
      )}
      {connection.signInCommand && lane.status !== "connected" && (
        <div className="command-block">
          <p className="connection-step">
            {t("connection.sign_in_step_1", "Run %s in a terminal and sign in", connection.signInCommand)}
          </p>
          <CommandRow
            label={t("connection.sign_in", "Sign in")}
            command={connection.signInCommand}
            copiedLabel={t("connection.copied", "Copied")}
            copyLabel={t("connection.copy", "Copy")}
          />
        </div>
      )}

      {connection.helpBody && (
        <div className="connection-help">
          <strong>{connection.helpTitle || lane.displayName}</strong>
          <p>{connection.helpBody}</p>
          {connection.helpRetry && <p className="connection-retry">{connection.helpRetry}</p>}
        </div>
      )}

      {connection.searchPaths && (
        <p className="connection-meta">
          {t("connection.search_paths", "Search paths %s", connection.searchPaths)}
        </p>
      )}

      <div className="connection-actions">
        {connection.supportsSignIn && lane.status !== "connected" && (
          <GhostButton tone="accent" onClick={signingIn ? onCancelSignIn : onSignIn}>
            {signingIn
              ? t("connection.cancel_sign_in", "Cancel sign-in")
              : t("connection.sign_in", "Sign in")}
          </GhostButton>
        )}
        <GhostButton onClick={onInspect}>{t("action.rescan", "Rescan")}</GhostButton>
        <GhostButton onClick={onReconnect}>{t("action.reconnect", "Reconnect")}</GhostButton>
        {connection.docsURL && (
          <GhostButton onClick={() => onOpenURL(connection.docsURL)}>
            {t("action.open_install_docs", "Open install docs")}
          </GhostButton>
        )}
      </div>
    </div>
  );
}

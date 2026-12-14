import { useEffect, useState } from "react";
import { bridge } from "../api/bridge";
import { ICON_PATHS } from "./iconPaths";

type IconKey = "claude" | "openai" | "gemini" | "grok" | "opencode" | "tokenharbor" | "sideren" | "opendesign" | "wallet";

const ALLOWED_TAGS = new Set([
  "svg",
  "g",
  "path",
  "circle",
  "rect",
  "ellipse",
  "line",
  "polyline",
  "polygon",
]);
const ALLOWED_ATTRS = new Set([
  "viewBox",
  "d",
  "fill",
  "fill-rule",
  "clip-rule",
  "cx",
  "cy",
  "r",
  "rx",
  "ry",
  "x",
  "y",
  "x1",
  "x2",
  "y1",
  "y2",
  "points",
  "transform",
]);

let svgCache: Promise<Record<string, string>> | null = null;

export function loadProviderSvgs(): Promise<Record<string, string>> {
  if (!svgCache) {
    svgCache = bridge.getProviderSVGs().catch(() => ({}));
  }
  return svgCache;
}

export function useProviderSvgs(): Record<string, string> {
  const [svgs, setSvgs] = useState<Record<string, string>>({});
  useEffect(() => {
    let active = true;
    loadProviderSvgs().then((value) => {
      if (active) setSvgs(value);
    });
    return () => {
      active = false;
    };
  }, []);
  return svgs;
}

/** Resolves a DTO iconKind (or provider id) onto a bundled glyph. */
export function iconKey(kind: string): IconKey {
  switch (kind) {
    case "codex":
    case "codex-2":
    case "codex-3":
    case "codex-4":
    case "codex-5":
    case "openai":
      return "openai";
    case "antigravity":
    case "antigravity-gemini":
    case "gemini":
      return "gemini";
    case "antigravity-claude":
    case "ag-claude":
    case "claude":
    case "claude-auth":
    case "claude-3":
    case "claude-4":
    case "claude-5":
      return "claude";
    case "grok":
      return "grok";
    case "opencode":
      return "opencode";
    case "tokenharbor":
      return "tokenharbor";
    case "sideren":
      return "sideren";
    case "opendesign":
    	return "opendesign";
    case "wallet":
    	return "wallet";
    default:
    	return "claude";
  }
}

/**
 * Sanitizes a backend-provided SVG string down to inert geometry. Only the
 * small allowlist above survives: no scripts, styles, event handlers, image or
 * link references, so the markup can be rendered without risk.
 */
export function sanitizeSvg(raw: string): string | null {
  if (!raw || typeof DOMParser === "undefined") return null;
  try {
    const doc = new DOMParser().parseFromString(raw, "image/svg+xml");
    const root = doc.documentElement;
    if (!root || root.nodeName.toLowerCase() !== "svg") return null;
    const walk = (node: Element) => {
      for (const child of Array.from(node.children)) {
        if (!ALLOWED_TAGS.has(child.nodeName.toLowerCase())) {
          child.remove();
          continue;
        }
        for (const attr of Array.from(child.attributes)) {
          if (!ALLOWED_ATTRS.has(attr.name)) child.removeAttribute(attr.name);
        }
        walk(child);
      }
    };
    for (const attr of Array.from(root.attributes)) {
      if (!ALLOWED_ATTRS.has(attr.name)) root.removeAttribute(attr.name);
    }
    walk(root);
    root.setAttribute("width", "100%");
    root.setAttribute("height", "100%");
    return new XMLSerializer().serializeToString(root);
  } catch {
    return null;
  }
}

const BACKEND_KEYS: Record<IconKey, string> = {
  claude: "claude",
  openai: "codex",
  gemini: "antigravity-gemini",
  grok: "grok",
  opencode: "opencode",
  tokenharbor: "tokenharbor",
  sideren: "sideren",
  opendesign: "opendesign",
  wallet: "wallet",
  };

function pickBackendSvg(svgs: Record<string, string>, kind: string): string | null {
  if (!svgs) return null;
  const direct = svgs[kind];
  if (direct) {
    const safe = sanitizeSvg(direct);
    if (safe) return safe;
  }
  const alias = BACKEND_KEYS[iconKey(kind)];
  for (const key of [alias, iconKey(kind)]) {
    const value = svgs[key];
    if (!value) continue;
    const safe = sanitizeSvg(value);
    if (safe) return safe;
  }
  return null;
}

interface ProviderIconProps {
  kind: string;
  size?: number;
  className?: string;
  svgs?: Record<string, string>;
  muted?: boolean;
}

export function ProviderIcon({ kind, size = 18, className, svgs, muted }: ProviderIconProps) {
  const backend = svgs ? pickBackendSvg(svgs, kind) : null;
  const key = iconKey(kind);
  const style = {
    width: size,
    height: size,
    color: muted ? "var(--qd-disconnected)" : "var(--qd-icon-color)",
    opacity: muted ? 0.7 : 1,
  } as React.CSSProperties;

  if (backend) {
    return (
      <span
        className={`provider-icon ${className ?? ""}`}
        style={style}
        aria-hidden="true"
        dangerouslySetInnerHTML={{ __html: backend }}
      />
    );
  }

  return (
    <svg
      className={`provider-icon ${className ?? ""}`}
      style={style}
      viewBox="0 0 24 24"
      fill="currentColor"
      fillRule="evenodd"
      aria-hidden="true"
      focusable="false"
    >
      {ICON_PATHS[key].map((d, index) => (
        <path key={index} d={d} />
      ))}
    </svg>
  );
}

/** The app mark: a small dock tile with a quota bar, drawn inline. */
export function AppMark({ size = 18 }: { size?: number }) {
  return (
    <svg
      className="app-mark"
      width={size}
      height={size}
      viewBox="0 0 24 24"
      fill="none"
      aria-hidden="true"
      focusable="false"
    >
      <rect x="2.5" y="3.5" width="19" height="17" rx="4.5" fill="url(#qd-mark-gradient)" />
      <path
        d="M6.5 15.4V9.2h2.6v6.2H6.5Zm4.2 0V7h2.6v8.4h-2.6Zm4.2 0v-4.1h2.6v4.1h-2.6Z"
        fill="rgba(255,255,255,0.92)"
      />
      <defs>
        <linearGradient id="qd-mark-gradient" x1="2.5" y1="3.5" x2="21.5" y2="20.5">
          <stop stopColor="#7BA7F0" />
          <stop offset="1" stopColor="#4F72C8" />
        </linearGradient>
      </defs>
    </svg>
  );
}

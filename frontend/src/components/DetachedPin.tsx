import { useEffect, useMemo, useRef, useState } from "react";
import type { CSSProperties } from "react";
import { Events } from "@wailsio/runtime";
import { bridge } from "../api/bridge";
import { useQuotaVault } from "../hooks/useQuotaVault";
import { useTheme } from "../hooks/useTheme";
import type { AppSnapshot, DetachedTargetDTO, UsageRowDTO } from "../types/quotavault";
import { extractRings } from "./ConcentricRings";
import { computeRackLayout } from "./detachedLayout";
import { ProviderIcon, useProviderSvgs } from "./ProviderIcon";
import "../styles/detached-pin.css";

// Mirrors ConcentricRings' geometry: same viewBox and radii, rendered smaller.
const SVG_SIZE = 116;
const CENTER = SVG_SIZE / 2;

interface PinCard {
  key: string;
  name: string;
  plan?: string;
  iconKind: string;
  connected: boolean;
  rows: UsageRowDTO[];
}

interface PinPointer {
  x: number;
  y: number;
  inside: boolean;
  cmd?: boolean;
}

function tokenOf(item: DetachedTargetDTO): string {
  return `${item.kind}:${item.id}`;
}

// Same derivation as buildPopoverCards in TrayPopover: visible lanes only,
// Antigravity split into Gemini/Claude cards, one card per provider lane.
function buildPinCards(snapshot: AppSnapshot): PinCard[] {
  const config = snapshot.config;
  const order = config.laneOrder ?? [];
  const lanes = [...snapshot.lanes].sort((a, b) => {
    const ra = order.indexOf(a.provider);
    const rb = order.indexOf(b.provider);
    return (ra < 0 ? 999 : ra) - (rb < 0 ? 999 : rb);
  });

  const cards: PinCard[] = [];
  const pushCard = (card: PinCard) => {
    const rings = extractRings(card.rows, config);
    if (card.connected && rings.length > 0) cards.push(card);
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

  return cards;
}

const WALLET_TILE_COLORS = ["blue", "violet", "teal", "orange", "green", "indigo", "cyan", "amber", "purple", "emerald", "sky", "red"];

function walletTileColor(id: string): string {
  let hash = 0;
  for (const character of id) hash = (hash * 31 + character.charCodeAt(0)) >>> 0;
  return WALLET_TILE_COLORS[hash % WALLET_TILE_COLORS.length];
}

function NeutralRing({
  iconKind,
  svgs,
  iconSize,
}: {
  iconKind: string;
  svgs: Record<string, string>;
  iconSize: number;
}) {
  return (
    <>
      <svg
        className="pin-ring-svg"
        viewBox={`0 0 ${SVG_SIZE} ${SVG_SIZE}`}
        role="img"
        aria-label={iconKind}
      >
        <circle
          className="pin-ring-track is-neutral"
          cx={CENTER}
          cy={CENTER}
          r={44}
          fill="none"
          strokeWidth={7.2}
        />
      </svg>
      <div className="pin-center">
        <ProviderIcon kind={iconKind} size={iconSize} svgs={svgs} />
      </div>
    </>
  );
}

function ProviderPin({
  card,
  svgs,
  config,
  pointer,
  iconSize,
  showLabel,
}: {
  card: PinCard;
  svgs: Record<string, string>;
  config: AppSnapshot["config"];
  pointer: PinPointer | null;
  iconSize: number;
  showLabel: boolean;
}) {
  const [hoveredId, setHoveredId] = useState<string | null>(null);
  const gaugeRef = useRef<HTMLDivElement | null>(null);
  const rings = useMemo(() => extractRings(card.rows, config), [card.rows, config]);
  const hovered = hoveredId ? rings.find((ring) => ring.id === hoveredId) : undefined;

  // Hit-testing the transparent SVG stroke is unreliable in WKWebView, so
  // pick the ring whose radius is closest to the pointer.
  const trackHover = (event: React.MouseEvent<HTMLDivElement>) => {
    const gauge = gaugeRef.current;
    if (!gauge) return;
    const rect = gauge.getBoundingClientRect();
    if (rect.width <= 0) return;
    const scale = SVG_SIZE / rect.width;
    const dx = (event.clientX - (rect.left + rect.width / 2)) * scale;
    const dy = (event.clientY - (rect.top + rect.height / 2)) * scale;
    const distance = Math.hypot(dx, dy);
    let nearest: string | null = null;
    let nearestDelta = Infinity;
    for (const ring of rings) {
      const delta = Math.abs(distance - ring.radius);
      if (delta <= ring.strokeWidth / 2 + 5 && delta < nearestDelta) {
        nearest = ring.id;
        nearestDelta = delta;
      }
    }
    setHoveredId((current) => (current === nearest ? current : nearest));
  };

  // Background pointer stream from the backend: works even when another app
  // is frontmost (WKWebView then stops sending mousemove to this window).
  useEffect(() => {
    if (!pointer || !pointer.inside) {
      setHoveredId(null);
      return;
    }
    const gauge = gaugeRef.current;
    if (!gauge) return;
    const rect = gauge.getBoundingClientRect();
    if (rect.width <= 0) return;
    const scale = SVG_SIZE / rect.width;
    const dx = (pointer.x - (rect.left + rect.width / 2)) * scale;
    const dy = (pointer.y - (rect.top + rect.height / 2)) * scale;
    const distance = Math.hypot(dx, dy);
    let nearest: string | null = null;
    let nearestDelta = Infinity;
    for (const ring of rings) {
      const delta = Math.abs(distance - ring.radius);
      if (delta <= ring.strokeWidth / 2 + 5 && delta < nearestDelta) {
        nearest = ring.id;
        nearestDelta = delta;
      }
    }
    setHoveredId((current) => (current === nearest ? current : nearest));
  }, [pointer, rings]);

  return (
    <>
      <div
        ref={gaugeRef}
        className="pin-gauge"
        onMouseMove={trackHover}
        onMouseLeave={() => setHoveredId(null)}
      >
        <svg
          className="pin-ring-svg"
          viewBox={`0 0 ${SVG_SIZE} ${SVG_SIZE}`}
          role="img"
          aria-label={card.name}
        >
          {rings.map((ring) => {
            const circumference = 2 * Math.PI * ring.radius;
            const visualPct = ring.percent > 0 ? Math.max(1.5, ring.percent) : 0;
            const dashOffset = circumference * (1 - visualPct / 100);
            const isHovered = hoveredId === ring.id;
            const isDimmed = hoveredId !== null && !isHovered;
            const activeStroke = isHovered ? ring.hoverStrokeWidth : ring.strokeWidth;
            return (
              <g
                key={ring.id}
                className={`pin-ring-group ${isHovered ? "is-hovered" : ""} ${isDimmed ? "is-dimmed" : ""}`}
                style={{ ["--ring-color" as string]: ring.color }}
              >
                <circle
                  className="pin-ring-track"
                  cx={CENTER}
                  cy={CENTER}
                  r={ring.radius}
                  fill="none"
                  strokeWidth={ring.strokeWidth}
                />
                {visualPct > 0 && (
                  <circle
                    className="pin-ring-arc"
                    cx={CENTER}
                    cy={CENTER}
                    r={ring.radius}
                    fill="none"
                    stroke={ring.color}
                    strokeWidth={activeStroke}
                    strokeLinecap="round"
                    strokeDasharray={circumference}
                    strokeDashoffset={dashOffset}
                    transform={`rotate(-90 ${CENTER} ${CENTER})`}
                  />
                )}
                <circle
                  className="pin-ring-hit"
                  cx={CENTER}
                  cy={CENTER}
                  r={ring.radius}
                  fill="none"
                  stroke="transparent"
                  strokeWidth={ring.strokeWidth + 4.5}
                  pointerEvents="none"
                />
              </g>
            );
          })}
        </svg>
        <div className="pin-center">
          {hovered ? (
            <span
              className={`pin-center-pct ${rings.length > 1 ? "is-compact" : ""}`}
              style={{ color: hovered.color }}
            >
              {Math.round(hovered.percent)}%
            </span>
          ) : (
            <ProviderIcon kind={card.iconKind} size={iconSize} svgs={svgs} />
          )}
        </div>
      </div>
      {showLabel && (
        <span className="pin-name" title={card.plan ? `${card.name} · ${card.plan}` : card.name}>
          {card.name}
        </span>
      )}
    </>
  );
}

function WalletPin({
  id,
  label,
  balance,
  pointer,
  balanceSize,
  showLabel,
}: {
  id: string;
  label: string;
  balance: string;
  pointer: PinPointer | null;
  balanceSize: number;
  showLabel: boolean;
}) {
  const [hovered, setHovered] = useState(false);
  const gaugeRef = useRef<HTMLDivElement | null>(null);
  const color = `var(--qv-palette-${walletTileColor(id)})`;
  const initial = label.trim().charAt(0).toUpperCase() || "?";
  const radius = 44;
  const circumference = 2 * Math.PI * radius;
  const lengthFactor = balance.length > 7 ? 0.84 : balance.length > 5 ? 0.92 : 1;
  const fontSize = Math.max(7.5, Math.round(balanceSize * lengthFactor * 2) / 2);

  useEffect(() => {
    if (!pointer || !pointer.inside) {
      setHovered(false);
      return;
    }
    const gauge = gaugeRef.current;
    if (!gauge) {
      setHovered(false);
      return;
    }
    const rect = gauge.getBoundingClientRect();
    const dx = pointer.x - (rect.left + rect.width / 2);
    const dy = pointer.y - (rect.top + rect.height / 2);
    setHovered(Math.hypot(dx, dy) <= rect.width / 2 + 4);
  }, [pointer]);

  return (
    <>
      <div
        ref={gaugeRef}
        className="pin-gauge"
        style={{ ["--ring-color" as string]: color }}
        onMouseEnter={() => setHovered(true)}
        onMouseLeave={() => setHovered(false)}
      >
        <svg
          className="pin-ring-svg"
          viewBox={`0 0 ${SVG_SIZE} ${SVG_SIZE}`}
          role="img"
          aria-label={label}
        >
          <g
            className={`pin-ring-group ${hovered ? "is-hovered" : ""}`}
            style={{ ["--ring-color" as string]: color }}
          >
            <circle
              className="pin-ring-track"
              cx={CENTER}
              cy={CENTER}
              r={radius}
              fill="none"
              strokeWidth={7.2}
            />
            <circle
              className="pin-ring-arc"
              cx={CENTER}
              cy={CENTER}
              r={radius}
              fill="none"
              stroke={color}
              strokeWidth={hovered ? 8.7 : 7.2}
              strokeLinecap="round"
              strokeDasharray={circumference}
              strokeDashoffset={0}
              transform={`rotate(-90 ${CENTER} ${CENTER})`}
            />
          </g>
        </svg>
        <div className="pin-center">
          {hovered ? (
            <span
              className={`pin-center-balance ${balance === "—" ? "is-muted" : ""}`}
              style={{ fontSize }}
            >
              {balance}
            </span>
          ) : (
            <span className="pin-center-letter">{initial}</span>
          )}
        </div>
      </div>
      {showLabel && (
        <span className="pin-name" title={label}>
          {label}
        </span>
      )}
    </>
  );
}

export function DetachedPin() {
  const { snapshot } = useQuotaVault();
  const theme = useTheme(snapshot?.config.theme ?? "system");
  const svgs = useProviderSvgs();
  const [pointer, setPointer] = useState<PinPointer | null>(null);
  const [cmdHeld, setCmdHeld] = useState(false);
  const [dragIndex, setDragIndex] = useState<number | null>(null);
  const [dragOrder, setDragOrder] = useState<string[] | null>(null);
  const [viewport, setViewport] = useState(() => ({
    width: typeof window !== "undefined" ? window.innerWidth : 116,
    height: typeof window !== "undefined" ? window.innerHeight : 132,
  }));

  // Current visual order (tokens) during a drag, read synchronously by the
  // window listeners and mirrored into React state for rendering.
  const orderRef = useRef<string[]>([]);
  const dragTokenRef = useRef<string | null>(null);
  const slotRefs = useRef(new Map<string, HTMLDivElement>());
  const shellRef = useRef<HTMLDivElement | null>(null);

  const items = snapshot?.detached ?? [];

  useEffect(() => {
    const update = () => {
      const el = shellRef.current;
      const width = el?.clientWidth || window.innerWidth;
      const height = el?.clientHeight || window.innerHeight;
      if (width <= 0 || height <= 0) return;
      setViewport((prev) =>
        prev.width === width && prev.height === height ? prev : { width, height },
      );
    };
    update();
    window.addEventListener("resize", update);
    const observer =
      typeof ResizeObserver !== "undefined" ? new ResizeObserver(update) : null;
    if (observer && shellRef.current) {
      observer.observe(shellRef.current);
    }
    return () => {
      window.removeEventListener("resize", update);
      observer?.disconnect();
    };
  }, [items.length]);

  const layout = useMemo(
    () => computeRackLayout(items.length, viewport.width, viewport.height),
    [items.length, viewport.width, viewport.height],
  );

  const layoutStyle = useMemo(
    () =>
      ({
        "--pin-cols": String(layout.cols),
        "--pin-rows": String(layout.rows),
        "--pin-pad-x": `${layout.padX}px`,
        "--pin-pad-y": `${layout.padY}px`,
        "--pin-gap-x": `${layout.gapX}px`,
        "--pin-gap-y": `${layout.gapY}px`,
        "--pin-gauge-size": `${layout.gaugeSize}px`,
        "--pin-name-size": `${layout.labelSize}px`,
        "--pin-name-max": `${layout.nameMaxWidth}px`,
        "--pin-label-gap": `${layout.labelGap}px`,
        "--pin-pct-size": `${layout.pctSize}px`,
        "--pin-pct-compact-size": `${layout.pctCompactSize}px`,
        "--pin-letter-size": `${layout.letterSize}px`,
        "--pin-balance-size": `${layout.balanceSize}px`,
      }) as CSSProperties,
    [layout],
  );

  useEffect(() => {
    const runtimeWindow = window as unknown as { _wails?: unknown; wails?: unknown };
    if (!runtimeWindow._wails && !runtimeWindow.wails) return;
    const off = Events.On("quotavault:pin-pointer", (event: unknown) => {
      const envelope = event as { data?: unknown };
      let raw: unknown = envelope?.data;
      if (Array.isArray(raw)) raw = raw.length > 0 ? raw[0] : undefined;
      if (typeof raw === "string") {
        try {
          raw = JSON.parse(raw) as unknown;
        } catch {
          raw = undefined;
        }
      }
      if (!raw || typeof raw !== "object") return;
      const candidate = raw as Partial<PinPointer>;
      if (typeof candidate.inside === "boolean") {
        setPointer({
          inside: candidate.inside,
          x: Number(candidate.x) || 0,
          y: Number(candidate.y) || 0,
          cmd: Boolean(candidate.cmd),
        });
      }
    });
    return () => {
      if (typeof off === "function") off();
    };
  }, []);

  useEffect(() => {
    const onKeyDown = (event: KeyboardEvent) => {
      if (event.key === "Meta") setCmdHeld(true);
    };
    const onKeyUp = (event: KeyboardEvent) => {
      if (event.key === "Meta") setCmdHeld(false);
    };
    const onBlur = () => setCmdHeld(false);
    window.addEventListener("keydown", onKeyDown);
    window.addEventListener("keyup", onKeyUp);
    window.addEventListener("blur", onBlur);
    return () => {
      window.removeEventListener("keydown", onKeyDown);
      window.removeEventListener("keyup", onKeyUp);
      window.removeEventListener("blur", onBlur);
    };
  }, []);

  useEffect(() => {
    if (pointer) setCmdHeld(Boolean(pointer.cmd));
  }, [pointer]);

  const cards = useMemo(() => {
    if (!snapshot) return new Map<string, PinCard>();
    return new Map(buildPinCards(snapshot).map((card) => [card.key, card] as const));
  }, [snapshot]);

  const baseTokens = useMemo(() => items.map(tokenOf), [items]);
  const orderedTokens = dragOrder ?? baseTokens;

  // Mirror the rendered order into the ref used by the window listeners.
  orderRef.current = orderedTokens;
  useEffect(() => {
    // Keep tokens stable if the snapshot loses an entry mid-drag.
    if (dragOrder && dragOrder.some((token) => !items.some((item) => tokenOf(item) === token))) {
      setDragOrder(null);
      setDragIndex(null);
    }
  }, [dragOrder, items]);

  // Window-level drag listeners: reorder live, commit on mouseup.
  useEffect(() => {
    if (dragIndex === null) return;

    const onMouseMove = (event: MouseEvent) => {
      const tokens = orderRef.current;
      if (tokens.length === 0) return;
      let target = -1;
      let nearestIndex = 0;
      let nearestDistance = Infinity;
      for (let i = 0; i < tokens.length; i++) {
        const element = slotRefs.current.get(tokens[i]);
        if (!element) continue;
        const rect = element.getBoundingClientRect();
        const cx = rect.left + rect.width / 2;
        const cy = rect.top + rect.height / 2;
        if (event.clientX >= rect.left && event.clientX <= rect.right && event.clientY >= rect.top && event.clientY <= rect.bottom) {
          target = i;
          break;
        }
        const distance = Math.hypot(event.clientX - cx, event.clientY - cy);
        if (distance < nearestDistance) {
          nearestDistance = distance;
          nearestIndex = i;
        }
      }
      if (target < 0) target = nearestIndex;
      const draggedToken = dragTokenRef.current;
      const from = draggedToken ? tokens.indexOf(draggedToken) : dragIndex;
      if (from < 0 || target === from) return;
      const next = [...tokens];
      const [moved] = next.splice(from, 1);
      next.splice(target, 0, moved);
      orderRef.current = next;
      setDragOrder(next);
      setDragIndex(target);
    };

    const onMouseUp = () => {
      const finalOrder = [...orderRef.current];
      dragTokenRef.current = null;
      setDragIndex(null);
      void bridge
        .reorderDetached(finalOrder)
        .finally(() => setDragOrder(null));
    };

    window.addEventListener("mousemove", onMouseMove);
    window.addEventListener("mouseup", onMouseUp);
    return () => {
      window.removeEventListener("mousemove", onMouseMove);
      window.removeEventListener("mouseup", onMouseUp);
    };
  }, [dragIndex]);

  if (!snapshot || items.length === 0) {
    return (
      <div
        ref={shellRef}
        className="pin-shell"
        data-theme-resolved={theme}
        data-platform={snapshot?.platform}
      />
    );
  }

  const renderPinContent = (item: DetachedTargetDTO): React.ReactNode => {
    if (item.kind === "provider") {
      const card = cards.get(item.id);
      if (card) {
        return (
          <ProviderPin
            card={card}
            svgs={svgs}
            config={snapshot.config}
            pointer={pointer}
            iconSize={layout.iconSize}
            showLabel={layout.showLabel}
          />
        );
      }
      return (
        <>
          <div className="pin-gauge">
            <NeutralRing iconKind={item.id} svgs={svgs} iconSize={layout.iconSize} />
          </div>
          {layout.showLabel && (
            <span className="pin-name" title={item.id}>
              {item.id}
            </span>
          )}
        </>
      );
    }
    const entry = (snapshot.config.walletEntries ?? []).find(
      (wallet) => wallet.id === item.id,
    );
    if (entry) {
      const balance = snapshot.walletBalances?.[entry.id]?.text || "—";
      return (
        <WalletPin
          id={entry.id}
          label={entry.label}
          balance={balance}
          pointer={pointer}
          balanceSize={layout.balanceSize}
          showLabel={layout.showLabel}
        />
      );
    }
    return (
      <>
        <div className="pin-gauge">
          <svg
            className="pin-ring-svg"
            viewBox={`0 0 ${SVG_SIZE} ${SVG_SIZE}`}
            role="img"
            aria-label={item.id}
          >
            <circle
              className="pin-ring-track is-neutral"
              cx={CENTER}
              cy={CENTER}
              r={44}
              fill="none"
              strokeWidth={7.2}
            />
          </svg>
          <div className="pin-center">
            <span className="pin-center-balance is-muted">—</span>
          </div>
        </div>
        {layout.showLabel && (
          <span className="pin-name" title={item.id}>
            {item.id}
          </span>
        )}
      </>
    );
  };

  if (items.length === 1) {
    return (
      <div
        ref={shellRef}
        className="pin-shell"
        data-theme-resolved={theme}
        data-platform={snapshot.platform}
        style={layoutStyle}
      >
        <div className="pin-bubble">{renderPinContent(items[0])}</div>
      </div>
    );
  }

  const itemByToken = new Map(items.map((item) => [tokenOf(item), item] as const));
  const orderedItems = orderedTokens
    .map((token) => itemByToken.get(token))
    .filter((item): item is DetachedTargetDTO => item !== undefined);
  const dragging = dragIndex !== null;
  const lockWindowDrag = cmdHeld || dragging;
  const rootStyle: CSSProperties = lockWindowDrag
    ? ({ ...layoutStyle, "--wails-draggable": "no-drag" } as CSSProperties)
    : layoutStyle;

  return (
    <div
      ref={shellRef}
      className={`pin-shell ${cmdHeld ? "is-cmd" : ""} ${dragging ? "is-reordering" : ""}`}
      data-theme-resolved={theme}
      data-platform={snapshot.platform}
      style={rootStyle}
    >
      <div className="pin-rack">
        {orderedItems.map((item, index) => {
          const token = tokenOf(item);
          const isDraggingSlot = dragIndex === index;
          return (
            <div
              key={token}
              ref={(element) => {
                if (element) slotRefs.current.set(token, element);
                else slotRefs.current.delete(token);
              }}
              className={`pin-slot ${isDraggingSlot ? "is-dragging" : ""}`}
              style={{ "--custom-contextmenu-data": token } as CSSProperties}
              onMouseDown={(event) => {
                if (event.button !== 0) return;
                if (event.metaKey || cmdHeld) {
                  if (items.length < 2) return;
                  event.preventDefault();
                  event.stopPropagation();
                  const currentOrder = orderRef.current.length > 0 ? [...orderRef.current] : items.map(tokenOf);
                  dragTokenRef.current = token;
                  orderRef.current = currentOrder;
                  setDragOrder(currentOrder);
                  setDragIndex(currentOrder.indexOf(token));
                  return;
                }
                // Slots opt out of Wails' automatic drag (so Cmd+drag can
                // reorder); a plain drag starts the native window move through
                // the same runtime message the Wails listener would send.
                const messageHandlers = (window as unknown as {
                  webkit?: { messageHandlers?: { external?: { postMessage?: (message: string) => void } } };
                  chrome?: { webview?: { postMessage?: (message: string) => void } };
                });
                if (messageHandlers.webkit?.messageHandlers?.external?.postMessage) {
                  messageHandlers.webkit.messageHandlers.external.postMessage("wails:drag");
                } else if (messageHandlers.chrome?.webview?.postMessage) {
                  messageHandlers.chrome.webview.postMessage("wails:drag");
                }
              }}
            >
              {renderPinContent(item)}
            </div>
          );
        })}
      </div>
    </div>
  );
}

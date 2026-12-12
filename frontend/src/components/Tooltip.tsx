import {
  useCallback,
  useEffect,
  useRef,
  useState,
  type ReactNode,
} from "react";
import { createPortal } from "react-dom";

interface HoverTipProps {
  content: ReactNode;
  children: ReactNode;
  placement?: "top" | "bottom";
  delay?: number;
  className?: string;
  disabled?: boolean;
}

interface Position {
  x: number;
  y: number;
  above: boolean;
}

/**
 * Portalled hover tooltip. It measures the anchor and the bubble, flips below
 * the anchor when there is no room above, and clamps itself to the viewport so
 * a nano strip parked at the screen edge never clips its own tooltip.
 */
export function HoverTip({
  content,
  children,
  placement = "top",
  delay = 140,
  className,
  disabled = false,
}: HoverTipProps) {
  const anchor = useRef<HTMLSpanElement | null>(null);
  const bubble = useRef<HTMLDivElement | null>(null);
  const timer = useRef(0);
  const [open, setOpen] = useState(false);
  const [position, setPosition] = useState<Position | null>(null);

  const measure = useCallback(() => {
    const node = anchor.current;
    if (!node) return;
    const rect = node.getBoundingClientRect();
    const bubbleRect = bubble.current?.getBoundingClientRect();
    const bubbleWidth = bubbleRect?.width ?? 220;
    const bubbleHeight = bubbleRect?.height ?? 48;
    const above =
      placement === "top"
        ? rect.top - bubbleHeight - 10 >= 8
        : rect.bottom + bubbleHeight + 10 > window.innerHeight - 8;
    const centerX = rect.left + rect.width / 2;
    const x = Math.min(
      Math.max(centerX, bubbleWidth / 2 + 8),
      window.innerWidth - bubbleWidth / 2 - 8,
    );
    const y = above ? rect.top - 8 : rect.bottom + 8;
    setPosition({ x, y, above });
  }, [placement]);

  const show = useCallback(() => {
    if (disabled) return;
    window.clearTimeout(timer.current);
    timer.current = window.setTimeout(() => setOpen(true), delay);
  }, [delay, disabled]);

  const hide = useCallback(() => {
    window.clearTimeout(timer.current);
    setOpen(false);
  }, []);

  useEffect(() => () => window.clearTimeout(timer.current), []);

  useEffect(() => {
    if (!open) return;
    measure();
    const frame = requestAnimationFrame(measure);
    const onScroll = () => measure();
    window.addEventListener("scroll", onScroll, true);
    window.addEventListener("resize", onScroll);
    return () => {
      cancelAnimationFrame(frame);
      window.removeEventListener("scroll", onScroll, true);
      window.removeEventListener("resize", onScroll);
    };
  }, [open, measure]);

  return (
    <>
      <span
        ref={anchor}
        className={`hover-tip-anchor ${className ?? ""}`}
        onMouseEnter={show}
        onMouseLeave={hide}
        onFocus={show}
        onBlur={hide}
      >
        {children}
      </span>
      {open &&
        createPortal(
          <div
            ref={bubble}
            className={`hover-tip ${position?.above ? "is-above" : "is-below"}`}
            role="tooltip"
            style={{
              left: position?.x ?? 0,
              top: position?.y ?? 0,
              transform: position?.above
                ? "translate(-50%, -100%)"
                : "translate(-50%, 0)",
            }}
          >
            {content}
          </div>,
          document.body,
        )}
    </>
  );
}

interface TipLinesProps {
  title: string;
  lines: Array<{ label: string; value: string; accent?: string }>;
}

export function TipLines({ title, lines }: TipLinesProps) {
  return (
    <div className="tip-body">
      <div className="tip-title">{title}</div>
      {lines.map((line) => (
        <div className="tip-line" key={`${line.label}-${line.value}`}>
          <span className="tip-line-label">{line.label}</span>
          <span className="tip-line-value" style={line.accent ? { color: line.accent } : undefined}>
            {line.value}
          </span>
        </div>
      ))}
    </div>
  );
}

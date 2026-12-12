import { useEffect, type RefObject } from "react";
import { bridge } from "../api/bridge";

/**
 * Keeps the native window hugging the widget. Width is owned by the view (each
 * display mode has a fixed or cell-derived width), height comes from the
 * measured content. Updates are debounced to one resize per 60ms and skipped
 * when neither axis moved by 2px or more, so a ticking countdown never makes
 * the window jitter.
 */
export function useAutoSize(
  ref: RefObject<HTMLElement | null>,
  width: number,
  fixedHeight?: number,
): void {
  useEffect(() => {
    const element = ref.current;
    if (!element) return;
    let lastWidth = -1;
    let lastHeight = -1;
    let timer = 0;

    const schedule = () => {
      const rect = element.getBoundingClientRect();
      const nextWidth = Math.max(1, Math.ceil(width));
      const nextHeight = Math.max(1, Math.ceil(fixedHeight ?? rect.height));
      if (Math.abs(nextWidth - lastWidth) < 2 && Math.abs(nextHeight - lastHeight) < 2) {
        return;
      }
      window.clearTimeout(timer);
      timer = window.setTimeout(() => {
        if (Math.abs(nextWidth - lastWidth) < 2 && Math.abs(nextHeight - lastHeight) < 2) {
          return;
        }
        lastWidth = nextWidth;
        lastHeight = nextHeight;
        void bridge.resizeWindow(nextWidth, nextHeight);
      }, 60);
    };

    const observer = new ResizeObserver(schedule);
    observer.observe(element);
    schedule();
    return () => {
      window.clearTimeout(timer);
      observer.disconnect();
    };
  }, [ref, width, fixedHeight]);
}

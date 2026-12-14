import { useEffect, useState } from "react";
import type { ThemeMode } from "../types/quotavault";

const STORAGE_KEY = "quotavault.theme";

/** Applies the stored preference to <html data-theme> and resolves "system". */
export function useTheme(preference: ThemeMode): "light" | "dark" {
  const [systemDark, setSystemDark] = useState<boolean>(() =>
    typeof window !== "undefined"
      ? window.matchMedia("(prefers-color-scheme: dark)").matches
      : true,
  );

  useEffect(() => {
    if (typeof window === "undefined") return;
    const media = window.matchMedia("(prefers-color-scheme: dark)");
    const onChange = (event: MediaQueryListEvent) => setSystemDark(event.matches);
    media.addEventListener("change", onChange);
    return () => media.removeEventListener("change", onChange);
  }, []);

  const resolved: "light" | "dark" =
    preference === "system" ? (systemDark ? "dark" : "light") : preference;

  useEffect(() => {
    if (typeof document === "undefined") return;
    document.documentElement.setAttribute("data-theme", resolved);
    document.documentElement.setAttribute("data-theme-pref", preference);
    try {
      localStorage.setItem(STORAGE_KEY, preference);
    } catch {
      // A locked-down webview may refuse storage; the config still carries it.
    }
  }, [resolved, preference]);

  return resolved;
}

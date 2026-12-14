// The 16 semantic palette ids shared with internal/ui/colors.go. Values live in
// CSS custom properties (--qv-palette-*) so a theme switch repaints every meter
// without recomputing them in JavaScript.
export const PALETTE_IDS = [
  "white",
  "slate",
  "gray",
  "red",
  "orange",
  "amber",
  "yellow",
  "lime",
  "green",
  "emerald",
  "teal",
  "cyan",
  "sky",
  "blue",
  "indigo",
  "violet",
  "purple",
] as const;

export type PaletteID = (typeof PALETTE_IDS)[number];

export function isPaletteID(value: string | undefined): value is PaletteID {
  return !!value && (PALETTE_IDS as readonly string[]).includes(value);
}

/** CSS var reference for a palette id, with the shipped slate fallback. */
export function paletteVar(id: string | undefined): string {
  return `var(--qv-palette-${isPaletteID(id) ? id : "slate"})`;
}

/**
 * CSS var reference for a lane's provider hue, ignoring warning/danger
 * severity. Feeds the card tint, the icon badge and the plan pill so every
 * surface of one provider agrees on its colour.
 */
export function providerColorVar(
  colorKey: string | undefined,
  providerColors?: Record<string, string>,
): string {
  const resolved = isPaletteID(colorKey)
    ? colorKey
    : colorKey
      ? providerColors?.[colorKey]
      : undefined;
  return paletteVar(resolved);
}

export function paletteLabel(id: string): string {
  return id.charAt(0).toUpperCase() + id.slice(1);
}

export const PROVIDER_COLOR_KEYS = [
  "claude",
  "claude-auth",
  "claude-3",
  "claude-4",
  "claude-5",
  "codex",
  "codex-2",
  "codex-3",
  "codex-4",
  "codex-5",
  "antigravity",
  "antigravity-gemini",
  "grok",
  "opencode",
  "tokenharbor",
  "sideren",
  "opendesign",
  "wallet",
  ] as const;

# QuotaVault frontend

React 19 + TypeScript + Vite 6 shell for the QuotaVault desktop widget, driven by
the Wails v3 `internal/wailsapp.Service` bridge.

```bash
pnpm install
pnpm dev        # browser preview with an in-memory mock bridge
pnpm typecheck  # tsc --noEmit
pnpm build      # typecheck + dist/ for //go:embed all:frontend/dist
```

## Layout

- `src/api/bridge.ts` — every service call (`Call.ByName` on
  `github.com/mehdizabo/QuotaVault/internal/wailsapp.Service`) plus the
  `quotavault:state` / `quotavault:open-settings` event subscriptions. When no
  Wails runtime is present it degrades to `src/mock/mockBackend.ts`, so
  `vite dev` renders realistic lanes in a plain browser.
- `src/types/quotavault.ts` — DTOs copied field-for-field from the Go service.
- `src/styles/theme.css` — BrandColors and the 17-entry palette from
  `internal/ui/colors.go`, as CSS custom properties for light and dark.
- `src/components/` — `TitleBar`, `NormalView`, `CompactView`, `NanoView`
  (horizontal + vertical), `SettingsView`, `ConnectionGuide`, shared meters,
  tooltips and settings controls.
- `src/i18n/` — the Go catalog is delivered in `AppSnapshot.strings`; `en.json`
  and `it.json` are bundled only as the preview/first-paint fallback.
  `uiLabels.ts` covers the handful of shell-only labels (settings tabs, the
  words Normal/Compact/Nano) that the Go catalog does not define.

## Window sizing

`useAutoSize` measures the widget and calls `ResizeWindow` (debounced 60 ms, 2 px
threshold): Normal 460 px, Compact 316 px, Settings 480×600, Nano horizontal
`cells × 94 + gaps`, Nano vertical 104 px wide with auto height.

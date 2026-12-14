import {
  DEFAULT_CONFIG,
  type AppSnapshot,
  type Config,
  type CreditsDTO,
  type DisplayMode,
  type LaneDTO,
  type Severity,
  type UpdateStatusDTO,
  type UsageRowDTO,
  type WalletBalanceDTO,
} from "../types/quotavault";
import { FALLBACK_LANGUAGES, MOCK_LOCALES, intlLocale, makeTranslator } from "../i18n";

// Browser-only stand-in for internal/wailsapp.Service. It exists so `vite dev`
// renders the real widget with believable data, and so the React tree can be
// exercised without a Wails window. Field shapes are identical to the Go DTOs.

const PROVIDER_NAMES = {
  claude: "Claude",
  "claude-auth": "Claude Auth",
  codex: "Codex",
  antigravity: "Antigravity",
  grok: "Grok",
  opencode: "OpenCode",
  tokenharbor: "Token Harbor",
} as const;

type RowSeed = {
  label: string;
  percent: number;
  windowMinutes: number;
  usageUnknown?: boolean;
  group?: string;
  iconKind?: string;
};

type LaneSeed = {
  provider: string;
  name: string;
  displayName: string;
  plan: string;
  status: string;
  error?: string;
  errorText?: string;
  colorKey: string;
  iconKind: string;
  staleFor?: number;
  credits?: CreditsDTO;
  rows: RowSeed[];
  methods?: string[];
  activeMethod?: string;
};

const LANE_SEEDS: LaneSeed[] = [
  {
    provider: "claude",
    name: "Claude",
    displayName: "Claude",
    plan: "MAX 20X",
    status: "connected",
    colorKey: "claude",
    iconKind: "claude",
    credits: {
      balance: 42.5,
      balanceText: "$42.50",
      resetCredits: 3,
      hasResetCredits: true,
      show: true,
    },
    rows: [
      { label: "Session", percent: 62, windowMinutes: 300 },
      { label: "Weekly", percent: 34, windowMinutes: 10080 },
    ],
  },
  {
    provider: "codex",
    name: "Codex",
    displayName: "Codex",
    plan: "PLUS",
    status: "connected",
    colorKey: "codex",
    iconKind: "codex",
    rows: [{ label: "Weekly", percent: 41, windowMinutes: 10080 }],
  },
  {
    provider: "antigravity",
    name: "Antigravity",
    displayName: "Antigravity",
    plan: "AI ULTRA",
    status: "connected",
    colorKey: "antigravity",
    iconKind: "antigravity",
    methods: ["ide", "cli"],
    activeMethod: "ide",
    rows: [
      {
        label: "Gemini Models",
        percent: 47,
        windowMinutes: 300,
        group: "gemini",
        iconKind: "gemini",
      },
      {
        label: "Gemini Weekly",
        percent: 18,
        windowMinutes: 10080,
        group: "gemini",
        iconKind: "gemini",
      },
      {
        label: "Claude/GPT Models",
        percent: 73,
        windowMinutes: 300,
        group: "claude",
        iconKind: "ag-claude",
      },
      {
        label: "Claude/GPT Weekly",
        percent: 51,
        windowMinutes: 10080,
        group: "claude",
        iconKind: "ag-claude",
      },
    ],
  },
  {
    provider: "opencode",
    name: "OpenCode",
    displayName: "OpenCode",
    plan: "PRO",
    status: "connected",
    colorKey: "opencode",
    iconKind: "opencode",
    staleFor: 0,
    rows: [
      { label: "Session", percent: 22, windowMinutes: 300 },
      { label: "Weekly", percent: 64, windowMinutes: 10080 },
      { label: "Monthly", percent: 9, windowMinutes: 43200 },
    ],
  },
  {
    provider: "tokenharbor",
    name: "Token Harbor",
    displayName: "Token Harbor",
    plan: "PRO",
    status: "connected",
    colorKey: "tokenharbor",
    iconKind: "tokenharbor",
    rows: [
      { label: "Weekly", percent: 42, windowMinutes: 10080 },
      { label: "Free", percent: 12, windowMinutes: 10080 },
    ],
  },
  {
    provider: "sideren",
    name: "Sideren",
    displayName: "Sideren",
    plan: "GO",
    status: "connected",
    colorKey: "sideren",
    iconKind: "sideren",
    credits: { balance: 4.25, balanceText: "$4.25", resetCredits: 0, hasResetCredits: false, show: true },
    rows: [
      { label: "5h", percent: 12, windowMinutes: 300 },
      { label: "Weekly", percent: 34, windowMinutes: 10080 },
      { label: "Monthly", percent: 56, windowMinutes: 43200 },
    ],
  },
  {
    provider: "opendesign",
    name: "OpenDesign",
    displayName: "OpenDesign",
    plan: "PRO",
    status: "connected",
    colorKey: "opendesign",
    iconKind: "opendesign",
    methods: ["auth"],
    activeMethod: "auth",
    credits: { balance: 12.5, balanceText: "$12.50", resetCredits: 0, hasResetCredits: false, show: true },
    rows: [
      { label: "5h", percent: 24, windowMinutes: 300 },
      { label: "Weekly", percent: 48, windowMinutes: 10080 },
    ],
  },
  {
    provider: "wallet",
    name: "Wallet",
    displayName: "Wallet",
    plan: "UNKNOWN",
    status: "connected",
    colorKey: "wallet",
    iconKind: "wallet",
    credits: { balance: 40, balanceText: "$40.00", resetCredits: 0, hasResetCredits: false, show: true },
    rows: [
      { label: "OpenRouter $30.00", percent: 75, windowMinutes: 300 },
      { label: "DeepSeek $10.00", percent: 25, windowMinutes: 10080 },
    ],
  },
  {
    provider: "grok",
    name: "Grok",
    displayName: "Grok",
    plan: "UNKNOWN",
    status: "logged_out",
    error: "not_logged_in",
    errorText: "Sign in to continue.",
    colorKey: "grok",
    iconKind: "grok",
    rows: [
      { label: "Weekly", percent: 0, windowMinutes: 10080, usageUnknown: true },
    ],
  },
];

const CONNECTION_HELP: Record<string, { title: string; body: string; retry: string }> = {
  claude: {
    title: "Claude",
    body: "Choosing CLI reads the Claude Code sign-in on this Mac (one account). If Claude Code is not installed, use Auth.",
    retry: "If the session expires and 'Sign in required' appears, sign in to Claude again.",
  },
  codex: {
    title: "Codex",
    body: "The official Codex CLI must be installed. Choose CLI to read this Mac's Codex CLI login, or Auth to sign in to a separate space for this account.",
    retry: "Check codex --version in a terminal. If it is not detected, complete Codex CLI sign-in and reconnect.",
  },
  antigravity: {
    title: "Antigravity",
    body: "Antigravity IDE must be running and signed in. QuotaVault connects only to the local LSP to read Gemini and Claude usage.",
    retry: "If 'Not found' appears, start Antigravity IDE and reconnect.",
  },
  grok: {
    title: "Grok",
    body: "The official Grok CLI must be installed and signed in. The app reads only the credential the CLI already stored.",
    retry: "Run grok --version in a terminal, sign in again with the Grok CLI, then reconnect.",
  },
  opencode: {
    title: "OpenCode",
    body: "The official OpenCode CLI must be installed and signed in. QuotaVault reads only the credential the CLI already stored.",
    retry: "Run opencode --version, sign in with opencode auth login, then reconnect.",
  },
  tokenharbor: {
    title: "Token Harbor",
    body: "The official Token Harbor CLI must be installed and signed in. QuotaVault reads only the key the CLI already stored.",
    retry: "Run tokenharbor --version, sign in with tokenharbor auth login, then reconnect.",
  },
  sideren: {
    title: "Sideren",
    body: "QuotaVault reads your Sideren key from ~/.config/opencode/opencode.json or SIDEREN_API_KEY and asks api.sideren.io for the plan windows and wallet balance.",
    retry: "Check the key on sideren.io/dashboard, then reconnect.",
  },
  opendesign: {
    title: "OpenDesign",
    body: "Sign in to OpenDesign Cloud (including Google SSO) inside QuotaVault to read your Coding Plan windows (5h, 7d) and wallet balance.",
    retry: "Sign in again if the session expired, then reconnect.",
  },
};

function classify(
  usedPercent: number,
  config: Config,
): Severity {
  if (!config.warningsEnabled) return "normal";
  if (usedPercent >= config.dangerPercent) return "danger";
  if (usedPercent >= config.warningPercent) return "warning";
  return "normal";
}

function nanoSlot(windowMinutes: number): UsageRowDTO["nanoSlot"] {
  if (windowMinutes <= 0) return "other";
  if (windowMinutes <= 360) return "session";
  if (windowMinutes <= 10080) return "weekly";
  return "monthly";
}

function humanCountdown(minutesLeft: number): string {
  const clamped = Math.max(0, Math.floor(minutesLeft));
  const days = Math.floor(clamped / 1440);
  const hours = Math.floor((clamped % 1440) / 60);
  const minutes = clamped % 60;
  if (days > 0) return `${days}d ${hours}h`;
  if (hours > 0) return `${hours}h ${minutes}m`;
  return `${minutes}m`;
}

class MockBackend {
  private config: Config = {
    ...DEFAULT_CONFIG,
    providerColors: { ...DEFAULT_CONFIG.providerColors },
    laneOrder: [...(DEFAULT_CONFIG.laneOrder ?? [])],
    walletEntries: [
      { id: "openrouter", label: "OpenRouter", endpoint: "https://openrouter.ai/api/v1", preview: "sk••••abcd" },
    ],
  };
  private listeners = new Set<(snapshot: AppSnapshot) => void>();
  private walletBalances: Record<string, WalletBalanceDTO> = {
    openrouter: {
      text: "$30.00",
      amount: 30,
      currency: "USD",
      source: "openrouter-credits",
      checkedAt: new Date().toISOString(),
    },
  };
  private jitter = 0;
  private updateStatus: UpdateStatusDTO = {
    checking: false,
    available: true,
    latestVersion: "1.8.0",
    releaseURL: "https://github.com/mehdizabo/QuotaVault/releases/latest",
    error: "",
  };

  private effectiveLanguage(): string {
    if (this.config.language !== "system") return this.config.language;
    const nav = typeof navigator !== "undefined" ? navigator.language : "en";
    const exact = FALLBACK_LANGUAGES.find((l) => l.code === nav);
    if (exact) return exact.code;
    const base = nav.split("-")[0];
    return FALLBACK_LANGUAGES.find((l) => l.code === base)?.code ?? "en";
  }

  private strings(): Record<string, string> {
    return MOCK_LOCALES[this.effectiveLanguage()] ?? MOCK_LOCALES.en;
  }

  private formatMoment(date: Date): { time: string; full: string } {
    const locale = intlLocale(this.effectiveLanguage());
    const format = this.config.dateTimeFormat;
    const day = format.endsWith("-day");
    const hour12 = format.startsWith("12h");
    const options: Intl.DateTimeFormatOptions = {
      month: "numeric",
      day: "numeric",
      hour: "numeric",
      minute: "2-digit",
      hour12,
      ...(day ? { weekday: "short" } : {}),
    };
    try {
      const full = new Intl.DateTimeFormat(locale, options).format(date);
      return { time: full, full };
    } catch {
      return { time: date.toLocaleString(), full: date.toLocaleString() };
    }
  }

  private buildLane(seed: LaneSeed, now: Date): LaneDTO {
    const t = makeTranslator(this.strings());
    const rows: UsageRowDTO[] = seed.rows.map((row) => {
      const used = Math.min(100, Math.max(0, row.percent));
      const windowMinutes = row.windowMinutes;
      const reset = new Date(now.getTime() + windowMinutes * 60_000 * 0.42);
      const remaining = Math.max(
        0,
        Math.round(((reset.getTime() - now.getTime()) / (windowMinutes * 60_000)) * 100),
      );
      const danger = classify(used, this.config);
      const displayPercent = this.config.usageMode === "used" ? used : 100 - used;
      return {
        label: row.label,
        displayLabel: row.label,
        percent: used,
        displayPercent: Math.round(displayPercent * 10) / 10,
        usageUnknown: Boolean(row.usageUnknown),
        resetsAt: reset.toISOString(),
        windowMinutes,
        countdown: row.usageUnknown ? "" : humanCountdown((reset.getTime() - now.getTime()) / 60_000),
        resetTimeText: row.usageUnknown ? "" : this.formatMoment(reset).time,
        remainingTimePercent: remaining,
        severity: danger,
        group: row.group ?? "",
        colorKey: seed.colorKey,
        iconKind: row.iconKind ?? seed.iconKind,
        nanoSlot: nanoSlot(windowMinutes),
      };
    });

    const help = CONNECTION_HELP[seed.provider] ?? CONNECTION_HELP.claude;
    const helpKey = seed.provider.split("-")[0];
    const supported = seed.methods ?? ["cli", "auth"];
    return {
      provider: seed.provider,
      name: seed.name,
      displayName: seed.displayName,
      plan: seed.plan,
      status: seed.status,
      error: seed.error ?? "",
      errorKey: seed.error ? `error.${seed.error}` : "",
      errorText: seed.error ? t(`error.${seed.error}`, seed.errorText ?? "") : "",
      cliPath: `/opt/homebrew/bin/${seed.provider.split("-")[0]}`,
      cliVersion: seed.status === "connected" ? "2.4.1" : "",
      source: seed.provider === "antigravity" ? "Local LSP" : "CLI",
      fetchedAt: now.toISOString(),
      staleFor: seed.staleFor ?? 0,
      visible: true,
      colorKey: seed.colorKey,
      iconKind: seed.iconKind,
      credits: seed.credits,
      rows,
      connection: {
        provider: seed.provider,
        supportedMethods: supported,
        activeMethod: seed.activeMethod ?? supported[0] ?? "cli",
        signInCommand:
          seed.provider === "codex"
            ? "codex login"
            : seed.provider === "grok"
              ? "grok login"
              : seed.provider === "opencode"
                ? "opencode auth login"
                : seed.provider === "tokenharbor"
                  ? "tokenharbor auth login"
                  : seed.provider === "sideren" || seed.provider === "opendesign"
                    ? ""
                    : "claude",
        installCommand:
          seed.provider === "codex"
            ? "npm install -g @openai/codex"
            : seed.provider === "grok"
              ? "npm install -g @xai/grok-cli"
              : seed.provider === "opencode"
                ? "npm install -g opencode-ai"
                : seed.provider === "tokenharbor"
                  ? "npm install -g tokenharbor"
                  : seed.provider === "sideren" || seed.provider === "opendesign"
                    ? ""
                    : "npm install -g @anthropic-ai/claude-code",
        searchPaths: "/opt/homebrew/bin, /usr/local/bin, ~/.local/bin",
        docsURL: "https://github.com/mehdizabo/QuotaVault#connections",
        helpTitle: t(`help.${helpKey}_title`, help.title),
        helpBody: t(`help.${helpKey}`, help.body),
        helpRetry: t(`help.${helpKey}_retry`, help.retry),
        supportsSignIn: seed.provider === "codex" || seed.provider === "claude" || seed.provider === "opendesign",
      },
    };
  }

  private snapshot(): AppSnapshot {
    const now = new Date();
    const t = makeTranslator(this.strings());
    const lanes = LANE_SEEDS.map((seed) => this.buildLane(seed, now)).filter(
      (lane) => lane.status === "connected" || this.visible(lane.provider),
    );
    return {
      lanes,
      lastRefresh: now.toISOString(),
      lastRefreshLabel: t("usage.last_refresh", "Last checked %s", this.formatMoment(now).time),
      config: this.config,
      strings: this.strings(),
      languages: FALLBACK_LANGUAGES,
      effectiveLanguage: this.effectiveLanguage(),
      appVersion: "1.6.2",
      demoMode: true,
      firstRun: false,
      webAuthAvailable: true,
      platform: "darwin",
      updateStatus: this.updateStatus,
      walletBalances: this.walletBalances,
    };
  }

  private visible(provider: string): boolean {
    switch (provider) {
      case "claude":
        return this.config.showClaude;
      case "codex":
        return this.config.showCodex;
      case "antigravity":
        return this.config.showAGGemini || this.config.showAGClaude;
      case "grok":
        return this.config.showGrok;
      case "opencode":
        return this.config.showOpencode;
      case "tokenharbor":
        return this.config.showTokenHarbor;
      case "sideren":
        return this.config.showSideren;
      case "opendesign":
        return this.config.showOpenDesign;
      default:
        return true;
    }
  }

  private publish(): AppSnapshot {
    const snap = this.snapshot();
    this.listeners.forEach((listener) => listener(snap));
    return snap;
  }

  subscribe(listener: (snapshot: AppSnapshot) => void): () => void {
    this.listeners.add(listener);
    return () => this.listeners.delete(listener);
  }

  getSnapshot(): AppSnapshot {
    return this.snapshot();
  }

  refresh(): AppSnapshot {
    this.jitter = (this.jitter + 1) % 4;
    return this.publish();
  }

  updateConfig(config: Config): AppSnapshot {
    this.config = { ...config };
    return this.publish();
  }

  setDisplayMode(mode: DisplayMode): AppSnapshot {
    this.config = { ...this.config, displayMode: mode };
    return this.publish();
  }

  cycleDisplayMode(): AppSnapshot {
    const next: DisplayMode =
      this.config.displayMode === "normal"
        ? "compact"
        : this.config.displayMode === "compact"
          ? "nano"
          : "normal";
    return this.setDisplayMode(next);
  }

  toggleNanoVertical(): AppSnapshot {
    this.config = { ...this.config, nanoVertical: !this.config.nanoVertical };
    return this.publish();
  }

  reorderLanes(order: string[]): AppSnapshot {
    this.config = { ...this.config, laneOrder: order };
    return this.publish();
  }

  inspect(provider: string): AppSnapshot {
    const lane = this.snapshot().lanes.find((entry) => entry.provider === provider);
    if (lane) lane.errorText = lane.status === "connected" ? "" : lane.errorText;
    return this.publish();
  }

  reconnect(provider: string): AppSnapshot {
    return this.publish();
  }

  setConnectionMethod(provider: string, method: string): AppSnapshot {
    this.config = {
      ...this.config,
      connectionMethods: { ...this.config.connectionMethods, [provider]: method },
    };
    return this.publish();
  }

  saveWalletEntry(label: string, endpoint: string, secret: string): AppSnapshot {
    const trimmed = label.trim();
    const id = trimmed.toLowerCase().replace(/[^a-z0-9]+/g, "-").replace(/^-+|-+$/g, "");
    const preview = secret.length > 6 ? secret.slice(0, 2) + "••••" + secret.slice(-4) : "••••";
    this.config = {
      ...this.config,
      walletEntries: [
        ...(this.config.walletEntries ?? []),
        { id, label: trimmed, endpoint: endpoint.trim(), preview },
      ],
    };
    this.walletBalances = {
      ...this.walletBalances,
      [id]: { text: "$25.00", amount: 25, currency: "USD", source: "mock", checkedAt: new Date().toISOString() },
    };
    return this.publish();
  }

  deleteWalletEntry(id: string): AppSnapshot {
    this.config = {
      ...this.config,
      walletEntries: (this.config.walletEntries ?? []).filter((entry) => entry.id !== id),
    };
    const balances = { ...this.walletBalances };
    delete balances[id];
    this.walletBalances = balances;
    return this.publish();
  }

  copyWalletEntryKey(_id: string): void {}

  checkWalletEntry(id: string): string {
    this.walletBalances = {
      ...this.walletBalances,
      [id]: { text: "$12.34", amount: 12.34, currency: "USD", source: "mock", checkedAt: new Date().toISOString() },
    };
    this.publish();
    return "$12.34";
  }

  checkUpdate(): Promise<UpdateStatusDTO> {
    this.updateStatus = { ...this.updateStatus, checking: true };
    return new Promise((resolve) => {
      setTimeout(() => {
        this.updateStatus = { ...this.updateStatus, checking: false, available: true };
        resolve(this.updateStatus);
      }, 900);
    });
  }
}

export function createMockBackend(): MockBackend {
  return new MockBackend();
}

export type { MockBackend };

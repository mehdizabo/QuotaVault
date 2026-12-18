import {
  DEFAULT_CONFIG,
  type AIModelDTO,
  type AIStatusDTO,
  type AppSnapshot,
  type BalanceExtractionDTO,
  type CloudConnectionStatusDTO,
  type CloudLoginResultDTO,
  type Config,
  type CreditsDTO,
  type DetachedTargetDTO,
  type DisplayMode,
  type LaneDTO,
  type SanitizePreviewDTO,
  type Severity,
  type TailscaleSetupDTO,
  type UpdateStatusDTO,
  type UsageRowDTO,
  type WalletBalanceDTO,
  type WebAccessDTO,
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
      { id: "aws-bedrock", label: "AWS Bedrock", endpoint: "https://bedrock-runtime.us-east-1.amazonaws.com", preview: "AK••••9XYZ" },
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
    "aws-bedrock": {
      text: "",
      amount: 0,
      error: "no AWS budget",
      checkedAt: new Date().toISOString(),
      proposal: {
        amount: 84.5,
        currency: "USD",
        text: "$84.50",
        confidence: "high",
        note: "AWS Bedrock budget remaining",
        modelUsed: "gemini-2.5-flash",
        sourceUsed: "vertex",
        reason: "web-layout-changed",
        proposedAt: new Date().toISOString(),
      },
    },
  };
  private walletSecrets: Record<string, string> = {};
  private detached: DetachedTargetDTO[] = [];
  private tailscaleStep: TailscaleSetupDTO["step"] = "install";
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
      const elapsedShare = (100 - remaining) / 100;
      let paceStatus: "ok" | "tight" | "fast" | "depleted" | "" = "";
      let paceText = "";
      let projectedPercent: number | undefined;
      if (seed.provider !== "wallet" && !row.usageUnknown && elapsedShare > 0.02 && used >= 1.5) {
        const isIt = this.effectiveLanguage().startsWith("it");
        const proj = Math.min(999, Math.round(used / elapsedShare));
        projectedPercent = proj;
        if (used >= 99.5) {
          paceStatus = "depleted";
          paceText = isIt ? "Quota esaurita" : "Quota reached";
        } else if (proj > 105) {
          paceStatus = "fast";
          paceText = isIt ? `Al ritmo attuale ~${proj}%` : `Fast pace (~${proj}%)`;
        } else if (proj >= 85) {
          paceStatus = "tight";
          paceText = isIt ? `Al limite (~${proj}% al reset)` : `Close to limit (~${proj}% by reset)`;
        } else {
          paceStatus = "ok";
          paceText = isIt ? `Ritmo ok (~${proj}% al reset)` : `On pace (~${proj}% by reset)`;
        }
      }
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
        paceStatus,
        paceText,
        projectedPercent,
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
      detached: this.detached.length > 0 ? this.detached.map((entry) => ({ ...entry })) : undefined,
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
    const stripped = secret.trim();
    const cleanEndpoint = endpoint.trim();
    const lowerEndpoint = cleanEndpoint.toLowerCase();
    const isCloudBilling =
      lowerEndpoint.includes("amazonaws.com") ||
      lowerEndpoint.includes("cloud.google.com") ||
      lowerEndpoint.includes("googleapis.com");
    const preview = stripped
      ? stripped.length > 6
        ? stripped.slice(0, 2) + "••••" + stripped.slice(-4)
        : "••••"
      : isCloudBilling
        ? "CLI / Billing"
        : "••••";
    if (stripped) {
      this.walletSecrets = { ...this.walletSecrets, [id]: stripped };
    }
    this.config = {
      ...this.config,
      walletEntries: [
        ...(this.config.walletEntries ?? []),
        { id, label: trimmed, endpoint: cleanEndpoint, preview },
      ],
    };
    this.walletBalances = {
      ...this.walletBalances,
      [id]: lowerEndpoint.includes("cloud.google.com") || lowerEndpoint.includes("googleapis.com")
        ? { text: "", amount: 0, currency: "", error: "paste GCP credits", checkedAt: new Date().toISOString() }
        : lowerEndpoint.includes("amazonaws.com")
          ? { text: "$185.00", amount: 185, currency: "USD", source: "aws-budgets", checkedAt: new Date().toISOString() }
          : { text: "$25.00", amount: 25, currency: "USD", source: "mock", checkedAt: new Date().toISOString() },
    };
    return this.publish();
  }

  updateWalletEntry(id: string, label: string, endpoint: string, secret: string): AppSnapshot {
    const entries = this.config.walletEntries ?? [];
    const index = entries.findIndex((entry) => entry.id === id);
    if (index < 0) throw new Error("wallet: no entry with this identifier");
    const existing = entries[index];
    const trimmedLabel = label.trim();
    const trimmedEndpoint = endpoint.trim();
    if (!trimmedLabel) throw new Error("wallet: a label is required");
    if (!trimmedEndpoint) throw new Error("wallet: the endpoint must be an http(s) URL");
    const newId = trimmedLabel.toLowerCase().replace(/[^a-z0-9]+/g, "-").replace(/^-+|-+$/g, "");
    if (entries.some((entry, position) => position !== index && entry.id === newId)) {
      throw new Error("wallet: an entry with this identifier already exists");
    }
    const stripped = secret.trim();
    let preview = existing.preview;
    if (stripped) {
      preview = stripped.length > 6 ? stripped.slice(0, 2) + "••••" + stripped.slice(-4) : "••••";
    }
    const secrets = { ...this.walletSecrets };
    const keptSecret = secrets[id];
    if (stripped) secrets[newId] = stripped;
    else if (keptSecret !== undefined) secrets[newId] = keptSecret;
    if (newId !== id) delete secrets[id];
    this.walletSecrets = secrets;
    const updated = [...entries];
    updated[index] = { id: newId, label: trimmedLabel, endpoint: trimmedEndpoint, preview };
    this.config = { ...this.config, walletEntries: updated };
    if (newId !== id) {
      const balances = { ...this.walletBalances };
      if (balances[id]) {
        balances[newId] = balances[id];
        delete balances[id];
      }
      this.walletBalances = balances;
    }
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

  detach(kind: "provider" | "wallet", id: string): AppSnapshot {
    if (kind === "wallet") {
      const entries = this.config.walletEntries ?? [];
      if (entries.length > 0 && !entries.some((entry) => entry.id === id)) {
        throw new Error("wallet: no entry with this identifier");
      }
    }
    if (!this.detached.some((entry) => entry.kind === kind && entry.id === id)) {
      this.detached = [...this.detached, { kind, id }];
    }
    return this.publish();
  }

  removeDetached(kind: "provider" | "wallet", id: string): AppSnapshot {
    this.detached = this.detached.filter((entry) => !(entry.kind === kind && entry.id === id));
    return this.publish();
  }

  reorderDetached(order: string[]): AppSnapshot {
    const remaining = [...this.detached];
    const next: DetachedTargetDTO[] = [];
    for (const token of order) {
      const separator = token.indexOf(":");
      if (separator <= 0) continue;
      const kind = token.slice(0, separator);
      const id = token.slice(separator + 1);
      if (kind !== "provider" && kind !== "wallet") continue;
      const index = remaining.findIndex((entry) => entry.kind === kind && entry.id === id);
      if (index < 0) continue;
      next.push(remaining[index]);
      remaining.splice(index, 1);
    }
    this.detached = next;
    return this.publish();
  }

  closeDetached(): AppSnapshot {
    this.detached = [];
    return this.publish();
  }

  copyWalletEntryKey(_id: string): void {}

  getWebAccess(): WebAccessDTO {
    return {
      url: "https://macbook-pro-di-mehdi.tailnet.ts.net",
      localURL: "http://127.0.0.1:4318",
      key: "DEMOKEY234567890234567890AB",
      port: 4318,
    };
  }

  private tailscaleSetup(): TailscaleSetupDTO {
    const step = this.tailscaleStep;
    const ready = step === "ready";
    const connected = step === "funnel" || ready;
    return {
      step,
      installed: step !== "install",
      backendState: step === "install" || step === "connect" ? "NeedsLogin" : "Running",
      busy: false,
      dnsName: connected ? "macbook-pro-di-mehdi.tailnet.ts.net" : "",
      funnelActive: ready,
      url: ready ? "https://macbook-pro-di-mehdi.tailnet.ts.net" : "",
      pendingURL: step === "connect" ? "https://login.tailscale.com/a/demo" : step === "funnel" ? "https://login.tailscale.com/f/funnel?node=demo" : "",
      canInstall: true,
      qrDataURL: "",
      error: "",
    };
  }

  getTailscaleSetup(): TailscaleSetupDTO {
    return this.tailscaleSetup();
  }

  installTailscale(): TailscaleSetupDTO {
    if (this.tailscaleStep === "install") this.tailscaleStep = "connect";
    return this.tailscaleSetup();
  }

  connectTailscale(): TailscaleSetupDTO {
    if (this.tailscaleStep === "install" || this.tailscaleStep === "connect") this.tailscaleStep = "funnel";
    return this.tailscaleSetup();
  }

  enableTailscaleFunnel(): TailscaleSetupDTO {
    if (this.tailscaleStep !== "install") this.tailscaleStep = "ready";
    return this.tailscaleSetup();
  }

  restartTailscaleSetup(): TailscaleSetupDTO {
    this.tailscaleStep = "connect";
    return this.tailscaleSetup();
  }

  checkWalletEntry(id: string): string {
    this.walletBalances = {
      ...this.walletBalances,
      [id]: { text: "$12.34", amount: 12.34, currency: "USD", source: "mock", checkedAt: new Date().toISOString() },
    };
    this.publish();
    return "$12.34";
  }

  getAIStatus(): AIStatusDTO {
    const entries = this.config.walletEntries ?? [];
    return {
      enabled: Boolean(this.config.aiEnabled),
      selectedSource: this.config.aiSourceKind ?? "",
      selectedWalletEntryId: this.config.aiWalletEntryId ?? "",
      selectedModel: this.config.aiModel ?? "",
      freeProviders: [
        {
          id: "openrouter",
          name: "OpenRouter (Free models)",
          endpoint: "https://openrouter.ai/api/v1",
          signupURL: "https://openrouter.ai/keys",
          docsURL: "https://openrouter.ai/docs",
          freeQuota: "Free :free models daily",
          suggestedModel: "nvidia/nemotron-nano-9b-v2:free",
          badge: "Free",
          stepsEN: ["Create a free account on openrouter.ai.", "Open Keys and generate an API key.", "Paste it into QuotaVault's Vault below and pick any :free model."],
          stepsIT: ["Crea un account gratuito su openrouter.ai.", "Vai su Keys e genera una chiave API.", "Incollala nel Vault qui sotto e scegli un modello :free."],
        },
        {
          id: "google-ai-studio",
          name: "Google AI Studio (Gemini)",
          endpoint: "https://generativelanguage.googleapis.com/v1beta/openai",
          signupURL: "https://aistudio.google.com/apikey",
          docsURL: "https://ai.google.dev/gemini-api/docs",
          freeQuota: "Free Gemini Flash tier",
          suggestedModel: "gemini-2.5-flash",
          badge: "Free",
          stepsEN: ["Sign in at aistudio.google.com/apikey.", "Click Create API key.", "Connect it in the Vault below."],
          stepsIT: ["Accedi su aistudio.google.com/apikey.", "Clicca su Create API key.", "Collegala nel Vault qui sotto."],
        },
        {
          id: "groq",
          name: "Groq",
          endpoint: "https://api.groq.com/openai/v1",
          signupURL: "https://console.groq.com/keys",
          docsURL: "https://console.groq.com/docs",
          freeQuota: "Fast free rate limit",
          suggestedModel: "llama-3.3-70b-versatile",
          badge: "Free",
          stepsEN: ["Sign up on console.groq.com.", "Generate an API key under API Keys.", "Save it in QuotaVault's Vault."],
          stepsIT: ["Registrati su console.groq.com.", "Crea una chiave in API Keys.", "Salvala nel Vault di QuotaVault."],
        },
      ],
      sources: [
        ...entries.map((entry) => ({
          kind: "vault",
          label: entry.label,
          available: true,
          detail: entry.endpoint,
          walletEntryId: entry.id,
        })),
        { kind: "cli-claude", label: "Claude CLI", available: true, detail: "~/.local/bin/claude" },
        { kind: "cli-codex", label: "Codex CLI", available: true, detail: "~/.local/bin/codex" },
        { kind: "cli-opencode", label: "OpenCode CLI", available: true, detail: "~/.local/bin/opencode" },
        { kind: "ollama", label: "Ollama (locale)", available: true, detail: "http://127.0.0.1:11434" },
        {
          kind: "bedrock",
          label: "AWS Bedrock",
          available: true,
          detail: `AWS CLI · ${this.config.aiBedrockRegion || "us-east-1"}`,
        },
        {
          kind: "vertex",
          label: "Google Vertex AI",
          available: true,
          detail: `gcloud · ${this.config.aiVertexProject || "demo-gcp"} · ${this.config.aiVertexLocation || "us-central1"}`,
        },
      ],
    };
  }

  listAIModels(sourceKind: string, _walletEntryID: string): AIModelDTO[] {
    if (sourceKind === "bedrock") {
      return [
        { id: "us.anthropic.claude-haiku-4-5-20251001-v1:0", name: "Claude Haiku 4.5", source: "bedrock" },
        { id: "us.anthropic.claude-sonnet-4-5-20250929-v1:0", name: "Claude Sonnet 4.5", source: "bedrock" },
        { id: "amazon.nova-micro-v1:0", name: "Amazon Nova Micro", source: "bedrock" },
        { id: "amazon.nova-lite-v1:0", name: "Amazon Nova Lite", source: "bedrock" },
      ];
    }
    if (sourceKind === "vertex") {
      return [
        { id: "gemini-2.5-flash", name: "Gemini 2.5 Flash", source: "vertex" },
        { id: "gemini-2.5-flash-lite", name: "Gemini 2.5 Flash-Lite", source: "vertex" },
        { id: "gemini-2.5-pro", name: "Gemini 2.5 Pro", source: "vertex" },
      ];
    }
    if (sourceKind === "ollama") {
      return [
        { id: "qwen2.5:7b", name: "qwen2.5:7b", source: "ollama", free: true },
        { id: "llama3.2:3b", name: "llama3.2:3b", source: "ollama", free: true },
      ];
    }
    if (sourceKind === "cli-claude") {
      return [
        { id: "haiku", name: "Claude Haiku", source: "cli-claude" },
        { id: "sonnet", name: "Claude Sonnet", source: "cli-claude" },
      ];
    }
    if (sourceKind === "cli-codex") {
      return [
        { id: "gpt-5.4-mini", name: "gpt-5.4-mini", source: "cli-codex" },
        { id: "gpt-5.4", name: "gpt-5.4", source: "cli-codex" },
      ];
    }
    if (sourceKind === "cli-opencode") {
      return [
        { id: "opencode/big-pickle", name: "opencode/big-pickle", source: "cli-opencode", free: true },
      ];
    }
    return [
      { id: "nvidia/nemotron-nano-9b-v2:free", name: "nvidia/nemotron-nano-9b-v2:free", source: "vault", free: true },
      { id: "gemini-2.5-flash", name: "gemini-2.5-flash", source: "vault", free: true },
      { id: "deepseek-chat", name: "deepseek-chat", source: "vault" },
    ];
  }

  previewAISanitize(rawText: string): SanitizePreviewDTO {
    const removedCounts: Record<string, number> = {};
    let text = rawText.replace(/<[^>]+>/g, "\n");
    text = text.replace(/\b[A-Za-z0-9._%+-]+@[A-Za-z0-9.-]+\.[A-Za-z]{2,}\b/g, () => {
      removedCounts.emails = (removedCounts.emails ?? 0) + 1;
      return "[email]";
    });
    text = text.replace(/\b(sk-[A-Za-z0-9_-]{8,}|sdn_[A-Za-z0-9_-]{8,}|AIza[A-Za-z0-9_-]{10,}|Bearer\s+\S+)\b/gi, () => {
      removedCounts.keys = (removedCounts.keys ?? 0) + 1;
      return "[redacted]";
    });
    const lines = text
      .split(/\r?\n/)
      .map((line) => line.trim())
      .filter((line) => line && /(\$|€|£|¥|\d|balance|credit|saldo|wallet|remaining|available)/i.test(line));
    const cleaned = lines.join("\n").slice(0, 3000);
    return {
      cleaned,
      removedCounts,
      lineCount: lines.length,
      charCount: cleaned.length,
      truncated: false,
    };
  }

  extractWalletBalanceWithAI(_walletEntryID: string, rawText: string): BalanceExtractionDTO {
    const preview = this.previewAISanitize(rawText);
    const match = preview.cleaned.match(/(?:([$€£¥])\s*)?(-?\d+(?:[.,]\d{1,4})?)\s*(USD|EUR|CNY|GBP)?/i);
    const amount = match ? Number.parseFloat(match[2].replace(",", ".")) : 14.8;
    const sym = match?.[1] ?? "";
    const cur = (match?.[3] || (sym === "€" ? "EUR" : sym === "£" ? "GBP" : sym === "¥" ? "CNY" : "USD")).toUpperCase();
    const prefix = cur === "EUR" ? "€" : cur === "GBP" ? "£" : cur === "CNY" ? "¥" : "$";
    return {
      found: true,
      amount: Number.isFinite(amount) ? amount : 14.8,
      currency: cur,
      formatted: `${prefix}${(Number.isFinite(amount) ? amount : 14.8).toFixed(2)}`,
      confidence: "high",
      note: "Extracted from sanitized balance text (mock).",
      sanitizedText: preview.cleaned,
      modelUsed: this.config.aiModel || "mock-model",
      sourceUsed: this.config.aiSourceKind || "vault",
    };
  }

  saveConfirmedWalletBalance(walletEntryID: string, amount: number, currency: string): AppSnapshot {
    const cur = (currency || "USD").toUpperCase();
    const prefix = cur === "EUR" ? "€" : cur === "GBP" ? "£" : cur === "CNY" ? "¥" : "$";
    const text = `${prefix}${amount.toFixed(2)}`;
    this.config = {
      ...this.config,
      walletManualBalances: {
        ...(this.config.walletManualBalances ?? {}),
        [walletEntryID]: { amount, currency: cur, source: "ai-verified", updatedAt: new Date().toISOString() },
      },
    };
    this.walletBalances = {
      ...this.walletBalances,
      [walletEntryID]: { text, amount, currency: cur, source: "ai-verified", checkedAt: new Date().toISOString() },
    };
    return this.publish();
  }

  clearConfirmedWalletBalance(walletEntryID: string): AppSnapshot {
    const manual = { ...(this.config.walletManualBalances ?? {}) };
    delete manual[walletEntryID];
    this.config = { ...this.config, walletManualBalances: manual };
    const current = this.walletBalances[walletEntryID];
    if (current?.proposal) {
      this.walletBalances = {
        ...this.walletBalances,
        [walletEntryID]: { ...current, proposal: undefined },
      };
    }
    return this.publish();
  }

  dismissWalletBalanceProposal(walletEntryID: string): AppSnapshot {
    const current = this.walletBalances[walletEntryID];
    if (current?.proposal) {
      this.walletBalances = {
        ...this.walletBalances,
        [walletEntryID]: { ...current, proposal: undefined },
      };
    }
    return this.publish();
  }

  getCloudConnections(): CloudConnectionStatusDTO[] {
    return [
      {
        provider: "bedrock",
        label: "AWS Bedrock",
        cliFound: true,
        connected: false,
        authMethod: "none",
        region: this.config.aiBedrockRegion || "us-east-1",
        ssoConfigured: true,
        detail: "AWS CLI ready · SSO",
        installUrl: "https://docs.aws.amazon.com/cli/latest/userguide/getting-started-install.html",
        loginCmd: "aws sso login",
      },
      {
        provider: "vertex",
        label: "Google Vertex AI",
        cliFound: true,
        connected: true,
        authMethod: "gcloud-adc",
        account: "my-gcp-project",
        region: this.config.aiVertexLocation || "us-central1",
        detail: "gcloud ADC · my-gcp-project",
        installUrl: "https://cloud.google.com/sdk/docs/install",
        loginCmd: "gcloud auth application-default login",
      },
    ];
  }

  startCloudLogin(provider: "bedrock" | "vertex"): CloudLoginResultDTO {
    if (provider === "vertex") {
      return {
        provider: "vertex",
        started: true,
        method: "gcloud-adc",
        message: "Opened Google OAuth login via gcloud auth application-default login.",
        command: "gcloud auth application-default login",
      };
    }
    return {
      provider: "bedrock",
      started: true,
      method: "aws-sso",
      message: "Opened AWS SSO browser login via aws sso login.",
      command: "aws sso login",
    };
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

  downloadUpdate(): Promise<UpdateStatusDTO> {
    this.updateStatus = { ...this.updateStatus, checking: true, downloading: true, progress: 0, downloaded: false, fileName: "" };
    return new Promise((resolve) => {
      setTimeout(() => {
        this.updateStatus = { ...this.updateStatus, checking: false, available: true, downloading: true, progress: 45 };
      }, 300);
      setTimeout(() => {
        this.updateStatus = {
          ...this.updateStatus,
          checking: false,
          available: true,
          latestVersion: this.updateStatus.latestVersion,
          downloading: false,
          downloaded: true,
          progress: 100,
          fileName: `QuotaVault-v${this.updateStatus.latestVersion}-macos.zip`,
          error: "",
        };
        resolve(this.updateStatus);
      }, 900);
    });
  }
}

export function createMockBackend(): MockBackend {
  return new MockBackend();
}

export type { MockBackend };

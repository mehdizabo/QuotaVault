// Wire types mirroring internal/wailsapp DTOs exactly. Field names are part of
// the Wails bridge contract: never rename them to fit local style.

export type ThemeMode = "light" | "dark" | "system";
export type UsageMode = "used" | "remaining";
export type DisplayMode = "normal" | "compact" | "nano";
export type DateTimeFormat =
  | "12h-date"
  | "12h-date-day"
  | "24h-date"
  | "24h-date-day";
export type Severity = "normal" | "warning" | "danger";
export type NanoSlot = "session" | "weekly" | "monthly" | "other";
export type LanguageCode = string;

export interface Config {
  schemaVersion: number;
  language: LanguageCode;
  dateTimeFormat: DateTimeFormat;
  theme: ThemeMode;
  usageMode: UsageMode;
  refreshSeconds: number;
  warningsEnabled: boolean;
  warningPercent: number;
  dangerPercent: number;
  warningColor: string;
  dangerColor: string;
  providerColors: Record<string, string>;
  accountLabels?: Record<string, string>;
  laneOrder?: string[];
  showClaude: boolean;
  showClaudeAuth: boolean;
  claudeAccounts?: number;
  codexAccounts?: number;
  showCodex: boolean;
  showAGGemini: boolean;
  showAGClaude: boolean;
  showGrok: boolean;
  showOpencode: boolean;
  showTokenHarbor: boolean;
  showSideren: boolean;
  showOpenDesign: boolean;
  showClaudeCredits: boolean;
  showCodexCredits: boolean;
  connectionMethods: Record<string, string>;
  walletEntries?: WalletEntryDTO[];
  autoStart: boolean;
  startMinimized: boolean;
  nanoVertical?: boolean;
  alwaysOnTop: boolean;
  showInTaskbar: boolean;
  promoteTrayIcon: boolean;
  displayMode: DisplayMode;
  windowX?: number;
  windowY?: number;
  windowPositioned?: boolean;
}

// WalletEntryDTO is the non-secret half of a saved API key: the secret itself
// stays in the OS keychain and never crosses the bridge.
export interface WalletEntryDTO {
  id: string;
  label: string;
  endpoint: string;
  preview?: string;
}

// WalletBalanceDTO is the last reading for one saved key, success or reason.
export interface WalletBalanceDTO {
  text: string;
  amount: number;
  currency?: string;
  source?: string;
  checkedAt?: string;
  error?: string;
}

export interface LanguageOption {
  code: string;
  endonym: string;
}

export interface CreditsDTO {
  balance: number;
  balanceText: string;
  resetCredits: number;
  hasResetCredits: boolean;
  show: boolean;
}

export interface ConnectionInfoDTO {
  provider: string;
  supportedMethods: string[];
  activeMethod: string;
  signInCommand: string;
  installCommand: string;
  searchPaths: string;
  docsURL: string;
  helpTitle: string;
  helpBody: string;
  helpRetry: string;
  supportsSignIn: boolean;
}

export interface UsageRowDTO {
  label: string;
  displayLabel: string;
  percent: number;
  displayPercent: number;
  usageUnknown: boolean;
  resetsAt: string;
  windowMinutes: number;
  countdown: string;
  resetTimeText: string;
  remainingTimePercent: number;
  severity: Severity;
  group: string;
  colorKey: string;
  iconKind: string;
  nanoSlot: NanoSlot;
}

export interface LaneDTO {
  provider: string;
  name: string;
  displayName: string;
  plan: string;
  status: string;
  error: string;
  errorKey: string;
  errorText: string;
  cliPath: string;
  cliVersion: string;
  source: string;
  fetchedAt: string;
  staleFor: number;
  visible: boolean;
  colorKey: string;
  iconKind: string;
  credits?: CreditsDTO;
  rows: UsageRowDTO[];
  connection: ConnectionInfoDTO;
}

export interface UpdateStatusDTO {
  checking: boolean;
  available: boolean;
  latestVersion: string;
  releaseURL: string;
  error: string;
}

export interface RebuildStatusDTO {
  running: boolean;
  phase: string;
  message: string;
  error?: string;
}

export interface AppSnapshot {
  lanes: LaneDTO[];
  lastRefresh: string;
  lastRefreshLabel: string;
  config: Config;
  strings: Record<string, string>;
  languages: LanguageOption[];
  effectiveLanguage: string;
  appVersion: string;
  demoMode: boolean;
  firstRun: boolean;
  webAuthAvailable: boolean;
  platform: string;
  devMode?: boolean;
  devRepoDir?: string;
  updateStatus?: UpdateStatusDTO;
  walletBalances?: Record<string, WalletBalanceDTO>;
}

export interface UsageEventEnvelope {
  data?: unknown;
}

export const DEFAULT_CONFIG: Config = {
  schemaVersion: 8,
  language: "system",
  dateTimeFormat: "12h-date",
  theme: "system",
  usageMode: "used",
  refreshSeconds: 300,
  warningsEnabled: true,
  warningPercent: 80,
  dangerPercent: 90,
  warningColor: "amber",
  dangerColor: "red",
  providerColors: {
    claude: "orange",
    "claude-auth": "slate",
    "claude-3": "teal",
    "claude-4": "indigo",
    "claude-5": "purple",
    codex: "gray",
    "codex-2": "teal",
    "codex-3": "indigo",
    "codex-4": "purple",
    "codex-5": "sky",
    antigravity: "slate",
    "antigravity-gemini": "violet",
    grok: "sky",
    opencode: "cyan",
    tokenharbor: "emerald",
    sideren: "teal",
    opendesign: "indigo",
    wallet: "emerald",
  },
  laneOrder: [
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
    "grok",
    "opencode",
    "tokenharbor",
    "sideren",
    "opendesign",
    "wallet",
  ],
  showClaude: true,
  showClaudeAuth: false,
  claudeAccounts: 1,
  codexAccounts: 1,
  showCodex: true,
  showAGGemini: true,
  showAGClaude: true,
  showGrok: false,
  showOpencode: true,
  showTokenHarbor: true,
  showSideren: true,
  showOpenDesign: true,
  showClaudeCredits: true,
  showCodexCredits: true,
  connectionMethods: {},
  walletEntries: [],
  autoStart: false,
  startMinimized: false,
  nanoVertical: false,
  alwaysOnTop: true,
  showInTaskbar: true,
  promoteTrayIcon: true,
  displayMode: "normal",
};

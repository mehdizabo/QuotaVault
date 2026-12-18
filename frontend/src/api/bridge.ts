import { Call, Events } from "@wailsio/runtime";
import type {
  AIModelDTO,
  AIStatusDTO,
  AppSnapshot,
  BalanceExtractionDTO,
  CloudConnectionStatusDTO,
  CloudLoginResultDTO,
  Config,
  DisplayMode,
  RebuildStatusDTO,
  SanitizePreviewDTO,
  TailscaleSetupDTO,
  UpdateStatusDTO,
  WebAccessDTO,
} from "../types/quotavault";
import { createMockBackend } from "../mock/mockBackend";

const FQN = "github.com/mehdizabo/QuotaVault/internal/wailsapp.Service";

export interface BridgeHandlers {
  onState: (snapshot: AppSnapshot) => void;
  onOpenSettings: () => void;
  onToggleSettings?: () => void;
  onRebuildStatus?: (status: RebuildStatusDTO) => void;
}

function hasWailsRuntime(): boolean {
  if (typeof window === "undefined") return false;
  const w = window as unknown as { _wails?: unknown; wails?: unknown };
  return Boolean(w._wails || w.wails);
}

function withTimeout<T>(promise: Promise<T>, ms: number): Promise<T> {
  return new Promise<T>((resolve, reject) => {
    const timer = window.setTimeout(() => reject(new Error("wails-probe-timeout")), ms);
    promise.then(
      (value) => {
        window.clearTimeout(timer);
        resolve(value);
      },
      (error: unknown) => {
        window.clearTimeout(timer);
        reject(error instanceof Error ? error : new Error(String(error)));
      },
    );
  });
}

/** Wails v3 delivers event.data either bare or wrapped in an array. */
function unwrapEventData(data: unknown): unknown {
  if (Array.isArray(data)) return data.length > 0 ? data[0] : undefined;
  return data;
}

function looksLikeSnapshot(value: unknown): value is AppSnapshot {
  if (!value || typeof value !== "object") return false;
  const candidate = value as Partial<AppSnapshot>;
  return Array.isArray(candidate.lanes) && Boolean(candidate.config);
}

class QuotaVaultBridge {
  private mock = createMockBackend();
  private mockMode = false;
  private started = false;
  private detaching: Array<() => void> = [];
  private mockUnsub: (() => void) | null = null;

  isMock(): boolean {
    return this.mockMode;
  }

  private async wailsCall<T>(method: string, ...args: unknown[]): Promise<T> {
    return Call.ByName(`${FQN}.${method}`, ...args) as Promise<T>;
  }

  private async detectWails(): Promise<boolean> {
    if (!hasWailsRuntime()) return false;
    try {
      await withTimeout(this.wailsCall<AppSnapshot>("GetSnapshot"), 2500);
      return true;
    } catch {
      return false;
    }
  }

  async start(handlers: BridgeHandlers): Promise<AppSnapshot> {
    if (this.started) {
      return this.getSnapshot();
    }
    this.started = true;
    this.mockMode = !(await this.detectWails());

    if (this.mockMode) {
      this.mockUnsub = this.mock.subscribe((snapshot) => handlers.onState(snapshot));
      return this.mock.getSnapshot();
    }

    const offState = Events.On("quotavault:state", (event: unknown) => {
      const envelope = event as { data?: unknown };
      const raw = unwrapEventData(envelope?.data);
      let payload: unknown = raw;
      if (typeof raw === "string") {
        try {
          payload = JSON.parse(raw) as unknown;
        } catch {
          payload = undefined;
        }
      }
      if (looksLikeSnapshot(payload)) handlers.onState(payload);
    });
    const offSettings = Events.On("quotavault:open-settings", () => {
      handlers.onOpenSettings();
    });
    const offToggle = Events.On("quotavault:toggle-settings", () => {
      handlers.onToggleSettings?.();
    });
    const offRebuild = Events.On("quotavault:rebuild-status", (event: unknown) => {
      if (!handlers.onRebuildStatus) return;
      const envelope = event as { data?: unknown };
      const raw = unwrapEventData(envelope?.data);
      let payload: unknown = raw;
      if (typeof raw === "string") {
        try {
          payload = JSON.parse(raw) as unknown;
        } catch {
          payload = undefined;
        }
      }
      if (payload && typeof payload === "object" && "phase" in payload) {
        handlers.onRebuildStatus(payload as RebuildStatusDTO);
      }
    });
    if (typeof offState === "function") this.detaching.push(offState);
    if (typeof offSettings === "function") this.detaching.push(offSettings);
    if (typeof offToggle === "function") this.detaching.push(offToggle);
    if (typeof offRebuild === "function") this.detaching.push(offRebuild);

    return this.getSnapshot();
  }

  dispose(): void {
    this.detaching.forEach((off) => off());
    this.detaching = [];
    this.mockUnsub?.();
    this.mockUnsub = null;
    this.started = false;
  }

  async getSnapshot(): Promise<AppSnapshot> {
    if (this.mockMode) return this.mock.getSnapshot();
    return this.wailsCall<AppSnapshot>("GetSnapshot");
  }

  async refresh(): Promise<AppSnapshot> {
    if (this.mockMode) return this.mock.refresh();
    return this.wailsCall<AppSnapshot>("Refresh");
  }

  async updateConfig(config: Config): Promise<AppSnapshot> {
    if (this.mockMode) return this.mock.updateConfig(config);
    return this.wailsCall<AppSnapshot>("UpdateConfig", config);
  }

  async setDisplayMode(mode: DisplayMode): Promise<AppSnapshot> {
    if (this.mockMode) return this.mock.setDisplayMode(mode);
    return this.wailsCall<AppSnapshot>("SetDisplayMode", mode);
  }

  async cycleDisplayMode(): Promise<AppSnapshot> {
    if (this.mockMode) return this.mock.cycleDisplayMode();
    return this.wailsCall<AppSnapshot>("CycleDisplayMode");
  }

  async toggleNanoVertical(): Promise<AppSnapshot> {
    if (this.mockMode) return this.mock.toggleNanoVertical();
    return this.wailsCall<AppSnapshot>("ToggleNanoVertical");
  }

  async reorderLanes(order: string[]): Promise<AppSnapshot> {
    if (this.mockMode) return this.mock.reorderLanes(order);
    return this.wailsCall<AppSnapshot>("ReorderLanes", order);
  }

  async inspectProvider(providerID: string): Promise<AppSnapshot> {
    if (this.mockMode) return this.mock.inspect(providerID);
    return this.wailsCall<AppSnapshot>("InspectProvider", providerID);
  }

  async reconnectProvider(providerID: string): Promise<AppSnapshot> {
    if (this.mockMode) return this.mock.reconnect(providerID);
    return this.wailsCall<AppSnapshot>("ReconnectProvider", providerID);
  }

  async signInProvider(providerID: string): Promise<void> {
    if (this.mockMode) return;
    await this.wailsCall<void>("SignInProvider", providerID);
  }

  async cancelSignIn(providerID: string): Promise<void> {
    if (this.mockMode) return;
    await this.wailsCall<void>("CancelSignIn", providerID);
  }

  async setConnectionMethod(providerID: string, method: string): Promise<AppSnapshot> {
    if (this.mockMode) return this.mock.setConnectionMethod(providerID, method);
    return this.wailsCall<AppSnapshot>("SetConnectionMethod", providerID, method);
  }

  async openURL(rawURL: string): Promise<void> {
    if (this.mockMode) {
      if (typeof window !== "undefined") window.open(rawURL, "_blank", "noopener,noreferrer");
      return;
    }
    await this.wailsCall<void>("OpenURL", rawURL);
  }

  async checkUpdate(): Promise<UpdateStatusDTO> {
    if (this.mockMode) return this.mock.checkUpdate();
    return this.wailsCall<UpdateStatusDTO>("CheckUpdate");
  }

  async downloadUpdate(): Promise<UpdateStatusDTO> {
    if (this.mockMode) return this.mock.downloadUpdate();
    return this.wailsCall<UpdateStatusDTO>("DownloadUpdate");
  }

  async resizeWindow(width: number, height: number): Promise<void> {
    if (this.mockMode) return;
    await this.wailsCall<void>("ResizeWindow", width, height);
  }

  async clearAccountSession(providerID: string): Promise<void> {
    if (this.mockMode) return;
    await this.wailsCall<void>("ClearAccountSession", providerID);
  }

  async saveWalletEntry(label: string, endpoint: string, secret: string): Promise<AppSnapshot> {
    if (this.mockMode) return this.mock.saveWalletEntry(label, endpoint, secret);
    return this.wailsCall<AppSnapshot>("SaveWalletEntry", label, endpoint, secret);
  }

  async updateWalletEntry(id: string, label: string, endpoint: string, secret: string): Promise<AppSnapshot> {
    if (this.mockMode) return this.mock.updateWalletEntry(id, label, endpoint, secret);
    return this.wailsCall<AppSnapshot>("UpdateWalletEntry", id, label, endpoint, secret);
  }

  async deleteWalletEntry(id: string): Promise<AppSnapshot> {
    if (this.mockMode) return this.mock.deleteWalletEntry(id);
    return this.wailsCall<AppSnapshot>("DeleteWalletEntry", id);
  }

  async detach(kind: "provider" | "wallet", id: string): Promise<AppSnapshot> {
    if (this.mockMode) return this.mock.detach(kind, id);
    return this.wailsCall<AppSnapshot>("Detach", kind, id);
  }

  async removeDetached(kind: "provider" | "wallet", id: string): Promise<AppSnapshot> {
    if (this.mockMode) return this.mock.removeDetached(kind, id);
    return this.wailsCall<AppSnapshot>("RemoveDetached", kind, id);
  }

  async reorderDetached(order: string[]): Promise<AppSnapshot> {
    if (this.mockMode) return this.mock.reorderDetached(order);
    return this.wailsCall<AppSnapshot>("ReorderDetached", order);
  }

  async closeDetached(): Promise<AppSnapshot> {
    if (this.mockMode) return this.mock.closeDetached();
    return this.wailsCall<AppSnapshot>("CloseDetached");
  }

  async copyWalletEntryKey(id: string): Promise<void> {
    if (this.mockMode) return this.mock.copyWalletEntryKey(id);
    await this.wailsCall<void>("CopyWalletEntryKey", id);
  }

  async checkWalletEntry(id: string): Promise<string> {
    if (this.mockMode) return this.mock.checkWalletEntry(id);
    return this.wailsCall<string>("CheckWalletEntry", id);
  }

  async signInWallet(id: string): Promise<void> {
    if (this.mockMode) return;
    await this.wailsCall<void>("SignInWallet", id);
  }

  async minimizeWindow(): Promise<void> {
    if (this.mockMode) return;
    await this.wailsCall<void>("MinimizeWindow");
  }

  async hideWindow(): Promise<void> {
    if (this.mockMode) return;
    await this.wailsCall<void>("HideWindow");
  }

  async openMainWindow(): Promise<void> {
    if (this.mockMode) return;
    await this.wailsCall<void>("OpenMainWindow");
  }

  async openSettings(): Promise<void> {
    if (this.mockMode) return;
    await this.wailsCall<void>("OpenSettings");
  }

  async resizePopover(width: number, height: number): Promise<void> {
    if (this.mockMode) return;
    await this.wailsCall<void>("ResizePopover", width, height);
  }

  async reloadFrontend(): Promise<void> {
    if (this.mockMode) {
      window.location.reload();
      return;
    }
    await this.wailsCall<void>("ReloadFrontend");
  }

  async rebuildAndRelaunch(): Promise<void> {
    if (this.mockMode) return;
    await this.wailsCall<void>("RebuildAndRelaunch");
  }

  async quitApp(): Promise<void> {
    if (this.mockMode) return;
    await this.wailsCall<void>("QuitApp");
  }

  async getWebAccess(): Promise<WebAccessDTO> {
    if (this.mockMode) return this.mock.getWebAccess();
    return this.wailsCall<WebAccessDTO>("GetWebAccess");
  }

  async getTailscaleSetup(): Promise<TailscaleSetupDTO> {
    if (this.mockMode) return this.mock.getTailscaleSetup();
    return this.wailsCall<TailscaleSetupDTO>("GetTailscaleSetup");
  }

  async installTailscale(): Promise<TailscaleSetupDTO> {
    if (this.mockMode) return this.mock.installTailscale();
    return this.wailsCall<TailscaleSetupDTO>("InstallTailscale");
  }

  async connectTailscale(): Promise<TailscaleSetupDTO> {
    if (this.mockMode) return this.mock.connectTailscale();
    return this.wailsCall<TailscaleSetupDTO>("ConnectTailscale");
  }

  async enableTailscaleFunnel(): Promise<TailscaleSetupDTO> {
    if (this.mockMode) return this.mock.enableTailscaleFunnel();
    return this.wailsCall<TailscaleSetupDTO>("EnableTailscaleFunnel");
  }

  async restartTailscaleSetup(): Promise<TailscaleSetupDTO> {
    if (this.mockMode) return this.mock.restartTailscaleSetup();
    return this.wailsCall<TailscaleSetupDTO>("RestartTailscaleSetup");
  }

  async getAIStatus(): Promise<AIStatusDTO> {
    if (this.mockMode) return this.mock.getAIStatus();
    return this.wailsCall<AIStatusDTO>("GetAIStatus");
  }

  async listAIModels(sourceKind: string, walletEntryID: string): Promise<AIModelDTO[]> {
    if (this.mockMode) return this.mock.listAIModels(sourceKind, walletEntryID);
    return this.wailsCall<AIModelDTO[]>("ListAIModels", sourceKind, walletEntryID);
  }

  async previewAISanitize(rawText: string): Promise<SanitizePreviewDTO> {
    if (this.mockMode) return this.mock.previewAISanitize(rawText);
    return this.wailsCall<SanitizePreviewDTO>("PreviewAISanitize", rawText);
  }

  async extractWalletBalanceWithAI(walletEntryID: string, rawText: string): Promise<BalanceExtractionDTO> {
    if (this.mockMode) return this.mock.extractWalletBalanceWithAI(walletEntryID, rawText);
    return this.wailsCall<BalanceExtractionDTO>("ExtractWalletBalanceWithAI", walletEntryID, rawText);
  }

  async saveConfirmedWalletBalance(walletEntryID: string, amount: number, currency: string): Promise<AppSnapshot> {
    if (this.mockMode) return this.mock.saveConfirmedWalletBalance(walletEntryID, amount, currency);
    return this.wailsCall<AppSnapshot>("SaveConfirmedWalletBalance", walletEntryID, amount, currency);
  }

  async clearConfirmedWalletBalance(walletEntryID: string): Promise<AppSnapshot> {
    if (this.mockMode) return this.mock.clearConfirmedWalletBalance(walletEntryID);
    return this.wailsCall<AppSnapshot>("ClearConfirmedWalletBalance", walletEntryID);
  }

  async dismissWalletBalanceProposal(walletEntryID: string): Promise<AppSnapshot> {
    if (this.mockMode) return this.mock.dismissWalletBalanceProposal(walletEntryID);
    return this.wailsCall<AppSnapshot>("DismissWalletBalanceProposal", walletEntryID);
  }

  async getCloudConnections(): Promise<CloudConnectionStatusDTO[]> {
    if (this.mockMode) return this.mock.getCloudConnections();
    return this.wailsCall<CloudConnectionStatusDTO[]>("GetCloudConnections");
  }

  async startCloudLogin(provider: "bedrock" | "vertex"): Promise<CloudLoginResultDTO> {
    if (this.mockMode) return this.mock.startCloudLogin(provider);
    return this.wailsCall<CloudLoginResultDTO>("StartCloudLogin", provider);
  }

  async getProviderSVGs(): Promise<Record<string, string>> {
    if (this.mockMode) return {};
    try {
      return await this.wailsCall<Record<string, string>>("GetProviderSVGs");
    } catch {
      return {};
    }
  }
}

export const bridge = new QuotaVaultBridge();
export type { QuotaVaultBridge };

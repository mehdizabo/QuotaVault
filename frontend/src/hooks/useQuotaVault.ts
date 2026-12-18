import { useCallback, useEffect, useRef, useState } from "react";
import { bridge } from "../api/bridge";
import type {
  AppSnapshot,
  Config,
  DisplayMode,
  RebuildStatusDTO,
  UpdateStatusDTO,
} from "../types/quotavault";

interface Actions {
  refresh: () => Promise<void>;
  updateConfig: (patch: Partial<Config>) => Promise<void>;
  setDisplayMode: (mode: DisplayMode) => Promise<void>;
  cycleDisplayMode: () => Promise<void>;
  toggleNanoVertical: () => Promise<void>;
  reorderLanes: (order: string[]) => Promise<void>;
  inspectProvider: (provider: string) => Promise<void>;
  reconnectProvider: (provider: string) => Promise<void>;
  signInProvider: (provider: string) => Promise<void>;
  cancelSignIn: (provider: string) => Promise<void>;
  setConnectionMethod: (provider: string, method: string) => Promise<void>;
  detach: (kind: "provider" | "wallet", id: string) => Promise<void>;
  removeDetached: (kind: "provider" | "wallet", id: string) => Promise<void>;
  reorderDetached: (order: string[]) => Promise<void>;
  closeDetached: () => Promise<void>;
  checkUpdate: () => Promise<UpdateStatusDTO>;
  downloadUpdate: () => Promise<UpdateStatusDTO>;
}

interface QuotaVaultState extends Actions {
  snapshot: AppSnapshot | null;
  loading: boolean;
  error: string | null;
  busy: boolean;
  settingsOpen: boolean;
  setSettingsOpen: (open: boolean) => void;
  updateStatus: UpdateStatusDTO | null;
  rebuildStatus: RebuildStatusDTO | null;
}

export function useQuotaVault(): QuotaVaultState {
  const [snapshot, setSnapshot] = useState<AppSnapshot | null>(null);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);
  const [settingsOpen, setSettingsOpen] = useState(false);
  const [updateStatus, setUpdateStatus] = useState<UpdateStatusDTO | null>(null);
  const [rebuildStatus, setRebuildStatus] = useState<RebuildStatusDTO | null>(null);
  const snapshotRef = useRef<AppSnapshot | null>(null);
  const alive = useRef(true);

  const commit = useCallback((next: AppSnapshot | null | undefined) => {
    if (!next || !alive.current) return;
    snapshotRef.current = next;
    setSnapshot(next);
    if (next.updateStatus) setUpdateStatus(next.updateStatus);
  }, []);

  useEffect(() => {
    alive.current = true;
    let cancelled = false;
    bridge
      .start({
        onState: (next) => {
          if (!cancelled) commit(next);
        },
        onOpenSettings: () => {
          if (!cancelled) setSettingsOpen(true);
        },
        onToggleSettings: () => {
          if (!cancelled) setSettingsOpen((open) => !open);
        },
        onRebuildStatus: (status) => {
          if (!cancelled) setRebuildStatus(status);
        },
      })
      .then((initial) => {
        if (cancelled) return;
        commit(initial);
        setError(null);
      })
      .catch((reason: unknown) => {
        if (cancelled) return;
        setError(reason instanceof Error ? reason.message : String(reason));
      })
      .finally(() => {
        if (!cancelled) setLoading(false);
      });
    return () => {
      cancelled = true;
      alive.current = false;
      bridge.dispose();
    };
  }, [commit]);

  const runSnapshot = useCallback(
    async (fn: () => Promise<AppSnapshot>) => {
      setBusy(true);
      try {
        commit(await fn());
      } finally {
        if (alive.current) setBusy(false);
      }
    },
    [commit],
  );

  const runVoid = useCallback(async (fn: () => Promise<void>) => {
    setBusy(true);
    try {
      await fn();
    } finally {
      if (alive.current) setBusy(false);
    }
  }, []);

  const refresh = useCallback(() => runSnapshot(() => bridge.refresh()), [runSnapshot]);

  const updateConfig = useCallback(
    (patch: Partial<Config>) =>
      runSnapshot(() => {
        const base = snapshotRef.current?.config;
        if (!base) return bridge.getSnapshot();
        return bridge.updateConfig({ ...base, ...patch });
      }),
    [runSnapshot],
  );

  const setDisplayMode = useCallback(
    (mode: DisplayMode) => runSnapshot(() => bridge.setDisplayMode(mode)),
    [runSnapshot],
  );

  const cycleDisplayMode = useCallback(
    () => runSnapshot(() => bridge.cycleDisplayMode()),
    [runSnapshot],
  );

  const toggleNanoVertical = useCallback(
    () => runSnapshot(() => bridge.toggleNanoVertical()),
    [runSnapshot],
  );

  const reorderLanes = useCallback(
    (order: string[]) => runSnapshot(() => bridge.reorderLanes(order)),
    [runSnapshot],
  );

  const inspectProvider = useCallback(
    (provider: string) => runSnapshot(() => bridge.inspectProvider(provider)),
    [runSnapshot],
  );

  const reconnectProvider = useCallback(
    (provider: string) => runSnapshot(() => bridge.reconnectProvider(provider)),
    [runSnapshot],
  );

  const signInProvider = useCallback(
    (provider: string) => runVoid(() => bridge.signInProvider(provider)),
    [runVoid],
  );

  const cancelSignIn = useCallback(
    (provider: string) => runVoid(() => bridge.cancelSignIn(provider)),
    [runVoid],
  );

  const setConnectionMethod = useCallback(
    (provider: string, method: string) =>
      runSnapshot(() => bridge.setConnectionMethod(provider, method)),
    [runSnapshot],
  );

  const detach = useCallback(
    (kind: "provider" | "wallet", id: string) => runSnapshot(() => bridge.detach(kind, id)),
    [runSnapshot],
  );

  const removeDetached = useCallback(
    (kind: "provider" | "wallet", id: string) => runSnapshot(() => bridge.removeDetached(kind, id)),
    [runSnapshot],
  );

  const reorderDetached = useCallback(
    (order: string[]) => runSnapshot(() => bridge.reorderDetached(order)),
    [runSnapshot],
  );

  const closeDetached = useCallback(
    () => runSnapshot(() => bridge.closeDetached()),
    [runSnapshot],
  );

  const checkUpdate = useCallback(async () => {
    const status = await bridge.checkUpdate();
    if (alive.current) setUpdateStatus(status);
    return status;
  }, []);

  const downloadUpdate = useCallback(async () => {
    const status = await bridge.downloadUpdate();
    if (alive.current) setUpdateStatus(status);
    return status;
  }, []);

  return {
    snapshot,
    loading,
    error,
    busy,
    settingsOpen,
    setSettingsOpen,
    updateStatus,
    rebuildStatus,
    refresh,
    updateConfig,
    setDisplayMode,
    cycleDisplayMode,
    toggleNanoVertical,
    reorderLanes,
    inspectProvider,
    reconnectProvider,
    signInProvider,
    cancelSignIn,
    setConnectionMethod,
    detach,
    removeDetached,
    reorderDetached,
    closeDetached,
    checkUpdate,
    downloadUpdate,
  };
}

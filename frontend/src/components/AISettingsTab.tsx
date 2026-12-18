import { useEffect, useRef, useState } from "react";
import { bridge } from "../api/bridge";
import type {
  AIModelDTO,
  AISourceInfoDTO,
  AISourceKind,
  AIStatusDTO,
  AppSnapshot,
  Config,
  FreeProviderDTO,
} from "../types/quotavault";
import { EmptyNote, GhostButton, Section, SettingRow, Toggle } from "./controls";

interface AISettingsTabProps {
  snapshot: AppSnapshot;
  onConfig: (patch: Partial<Config>) => void;
  onOpenURL: (url: string) => void;
  requestedLevel?: "free" | "vault" | "local" | null;
}

type LevelTab = "free" | "vault" | "local";

const CLI_LOCAL_KINDS: AISourceKind[] = ["cli-claude", "cli-codex", "cli-opencode", "ollama"];
const CLOUD_KINDS: AISourceKind[] = ["bedrock", "vertex"];

const BEDROCK_REGIONS = ["us-east-1", "us-west-2", "eu-west-1", "eu-central-1", "ap-northeast-1"];
const VERTEX_LOCATIONS = ["us-central1", "global", "europe-west4", "europe-west1", "us-east4"];

const SOURCE_LABELS: Record<string, { it: string; en: string }> = {
  vault: { it: "Vault", en: "Vault" },
  ollama: { it: "Ollama (locale)", en: "Ollama (local)" },
  "cli-claude": { it: "Claude CLI", en: "Claude CLI" },
  "cli-codex": { it: "Codex CLI", en: "Codex CLI" },
  "cli-opencode": { it: "OpenCode CLI", en: "OpenCode CLI" },
  bedrock: { it: "AWS Bedrock", en: "AWS Bedrock" },
  vertex: { it: "Google Vertex AI", en: "Google Vertex AI" },
};

function sourceLabel(kind: string, it: boolean): string {
  const labels = SOURCE_LABELS[kind];
  if (!labels) return kind || (it ? "Nessuna" : "None");
  return it ? labels.it : labels.en;
}

function initialLevelFor(kind: AISourceKind): LevelTab {
  if (kind === "vault") return "vault";
  if (kind && (CLI_LOCAL_KINDS.includes(kind) || CLOUD_KINDS.includes(kind))) return "local";
  return "free";
}

function ModelPicker({
  models,
  value,
  loading,
  onPick,
  onRefresh,
  it,
  placeholder,
}: {
  models: AIModelDTO[];
  value: string;
  loading: boolean;
  onPick: (id: string) => void;
  onRefresh?: () => void;
  it: boolean;
  placeholder?: string;
}) {
  const [draft, setDraft] = useState(value);
  useEffect(() => setDraft(value), [value]);
  const commit = () => {
    const next = draft.trim();
    if (next && next !== value) onPick(next);
  };
  const hasFree = models.some((model) => model.free);

  return (
    <div className="qv-ai-models" data-qv-setting="ai.model">
      <div className="qv-ai-models-head">
        <span className="qv-ai-field-label">{it ? "Modello attivo" : "Active model"}</span>
        {onRefresh && (
          <button
            type="button"
            className="qv-ai-inline-link"
            disabled={loading}
            onClick={onRefresh}
          >
            {loading ? (it ? "Aggiorno…" : "Refreshing…") : it ? "Aggiorna elenco" : "Refresh list"}
          </button>
        )}
      </div>

      {models.length > 0 && (
        <select
          className="qv-ai-select"
          aria-label={it ? "Modello" : "Model"}
          value={models.some((model) => model.id === value) ? value : ""}
          onChange={(event) => {
            if (event.target.value) onPick(event.target.value);
          }}
        >
          <option value="">{it ? "Scegli dall'elenco…" : "Choose from list…"}</option>
          {models.map((model) => (
            <option key={model.id} value={model.id}>
              {model.free ? "★ " : ""}
              {model.name && model.name !== model.id ? `${model.name} (${model.id})` : model.id}
              {model.free ? " · free" : ""}
            </option>
          ))}
        </select>
      )}

      <input
        className="text-input qv-ai-input"
        type="text"
        value={draft}
        spellCheck={false}
        aria-label={it ? "ID modello personalizzato" : "Custom model ID"}
        placeholder={placeholder || (it ? "oppure scrivi ID modello (es. gemini-2.5-flash)" : "or type model ID (e.g. gemini-2.5-flash)")}
        onChange={(event) => setDraft(event.target.value)}
        onBlur={commit}
        onKeyDown={(event) => {
          if (event.key === "Enter") {
            event.preventDefault();
            commit();
          }
        }}
      />
      {hasFree && <p className="qv-ai-free-note">★ {it ? "modello gratuito (:free)" : "free model (:free)"}</p>}
    </div>
  );
}

export function AISettingsTab({ snapshot, onConfig, onOpenURL, requestedLevel }: AISettingsTabProps) {
  const it = snapshot.effectiveLanguage.startsWith("it");
  const L = (itText: string, enText: string) => (it ? itText : enText);
  const config = snapshot.config;
  const aiEnabled = Boolean(config.aiEnabled);
  const walletEntries = config.walletEntries ?? [];
  const walletKey = walletEntries.map((entry) => `${entry.id}:${entry.endpoint}`).join("|");
  const cloudKey = `${config.aiBedrockRegion ?? ""}|${config.aiVertexProject ?? ""}|${config.aiVertexLocation ?? ""}`;

  const selectedKind = (config.aiSourceKind ?? "") as AISourceKind;
  const selectedEntryId = config.aiWalletEntryId ?? "";
  const selectedModel = config.aiModel ?? "";

  const [level, setLevel] = useState<LevelTab>(() => initialLevelFor(selectedKind));
  const [status, setStatus] = useState<AIStatusDTO | null>(null);
  const [statusError, setStatusError] = useState("");
  const [expandedProvider, setExpandedProvider] = useState<string | null>(null);
  const [connectProvider, setConnectProvider] = useState<string | null>(null);
  const [secret, setSecret] = useState("");
  const [savingProvider, setSavingProvider] = useState<string | null>(null);
  const [providerErrors, setProviderErrors] = useState<Record<string, string>>({});
  const [models, setModels] = useState<Record<string, AIModelDTO[]>>({});
  const [modelsLoading, setModelsLoading] = useState<string | null>(null);
  const [modelsError, setModelsError] = useState("");

  // Local drafts for cloud inputs so typing does not spam settings writes.
  const [bedrockRegion, setBedrockRegion] = useState(config.aiBedrockRegion || "us-east-1");
  const [vertexProject, setVertexProject] = useState(config.aiVertexProject || "");
  const [vertexLocation, setVertexLocation] = useState(config.aiVertexLocation || "us-central1");
  useEffect(() => setBedrockRegion(config.aiBedrockRegion || "us-east-1"), [config.aiBedrockRegion]);
  useEffect(() => setVertexProject(config.aiVertexProject || ""), [config.aiVertexProject]);
  useEffect(() => setVertexLocation(config.aiVertexLocation || "us-central1"), [config.aiVertexLocation]);

  const autoLoadedRef = useRef<Set<string>>(new Set());

  useEffect(() => {
    let cancelled = false;
    setStatusError("");
    bridge
      .getAIStatus()
      .then((next) => {
        if (!cancelled) setStatus(next);
      })
      .catch(() => {
        if (!cancelled) setStatusError(it ? "Impossibile leggere lo stato AI." : "Could not read AI status.");
      });
    return () => {
      cancelled = true;
    };
  }, [walletKey, cloudKey, aiEnabled, it]);

  const loadModels = async (kind: AISourceKind, entryId: string, switchingSource = false) => {
    if (!kind) return;
    const key = `${kind}:${entryId}`;
    setModelsLoading(key);
    setModelsError("");
    try {
      const list = await bridge.listAIModels(kind, entryId);
      setModels((prev) => ({ ...prev, [key]: list }));
      // Auto-pick the first suggested model when none is set or when switching
      // to a source whose catalog does not include the previous model ID.
      if (list.length > 0 && (!selectedModel || (switchingSource && !list.some((m) => m.id === selectedModel)))) {
        onConfig({ aiModel: list[0].id });
      }
    } catch {
      setModelsError(
        it
          ? "Non riesco a scaricare l'elenco modelli: puoi comunque scrivere l'ID modello a mano."
          : "Could not fetch models: you can still type the model ID manually.",
      );
    } finally {
      setModelsLoading(null);
    }
  };

  // Auto-load models once when the user opens the tab with an active source.
  useEffect(() => {
    if (!aiEnabled || !selectedKind) return;
    if (selectedKind === "vault" && !selectedEntryId) return;
    const key = `${selectedKind}:${selectedKind === "vault" ? selectedEntryId : ""}`;
    if (autoLoadedRef.current.has(key) || models[key]) return;
    autoLoadedRef.current.add(key);
    void loadModels(selectedKind, selectedKind === "vault" ? selectedEntryId : "");
  }, [aiEnabled, selectedKind, selectedEntryId]);

  const connectFreeProvider = async (provider: FreeProviderDTO) => {
    const trimmed = secret.trim();
    if (!trimmed) return;
    setSavingProvider(provider.id);
    setProviderErrors((prev) => ({ ...prev, [provider.id]: "" }));
    try {
      const next = await bridge.saveWalletEntry(provider.name, provider.endpoint, trimmed);
      const entries = next.config.walletEntries ?? [];
      const saved = entries.find((entry) => entry.endpoint === provider.endpoint) ?? entries[entries.length - 1];
      const slug = saved?.id ?? provider.id;
      onConfig({ aiSourceKind: "vault", aiWalletEntryId: slug, aiModel: provider.suggestedModel });
      setConnectProvider(null);
      setSecret("");
      setLevel("vault");
      void loadModels("vault", slug);
    } catch {
      setProviderErrors((prev) => ({
        ...prev,
        [provider.id]: it ? "Salvataggio non riuscito. Riprova." : "Saving failed. Try again.",
      }));
    } finally {
      setSavingProvider(null);
    }
  };

  const allSources = status?.sources ?? [];
  const cliSources = allSources.filter((s) => (CLI_LOCAL_KINDS as string[]).includes(s.kind));
  const cloudSources = allSources.filter((s) => (CLOUD_KINDS as string[]).includes(s.kind));
  const localReadyCount = [...cliSources, ...cloudSources].filter((s) => s.available).length;

  const selectedEntry = walletEntries.find((entry) => entry.id === selectedEntryId);
  const isReady = Boolean(
    selectedKind &&
      selectedModel.trim() &&
      (selectedKind !== "vault" || Boolean(selectedEntry)),
  );

  const activeSourceDisplay =
    selectedKind === "vault" && selectedEntry
      ? `${selectedEntry.label} (Vault)`
      : sourceLabel(selectedKind, it);

  const renderSourceRow = (source: AISourceInfoDTO) => {
    const kind = source.kind as AISourceKind;
    const isSelected = selectedKind === kind;
    const key = `${kind}:`;
    const list = models[key] ?? [];
    const isCloud = kind === "bedrock" || kind === "vertex";

    return (
      <div className={`qv-ai-source-wrap${isSelected ? " is-selected" : ""}`} key={source.kind}>
        <button
          type="button"
          className="qv-ai-source"
          disabled={!source.available && !isCloud}
          aria-pressed={isSelected}
          onClick={() => {
            if (!source.available && !isCloud) return;
            const changed = selectedKind !== kind;
            onConfig({ aiSourceKind: kind, aiWalletEntryId: "" });
            if (source.available) {
              void loadModels(kind, "", changed);
            }
          }}
        >
          <span className={`qv-ai-dot${source.available ? " is-on" : " is-off"}`} aria-hidden="true" />
          <span className="qv-ai-source-main">
            <span className="qv-ai-source-label">{source.label}</span>
            {source.detail && <span className="qv-ai-source-detail">{source.detail}</span>}
          </span>
          <span className={`qv-ai-source-state${source.available ? " is-ready" : ""}`}>
            {isSelected && source.available
              ? L("Attivo", "Active")
              : source.available
                ? L("Pronto", "Ready")
                : L("Non rilevato", "Not detected")}
          </span>
        </button>

        {isSelected && (
          <div className="qv-ai-source-body">
            {kind === "bedrock" && (
              <div className="qv-ai-cloud-box">
                <div className="qv-ai-cloud-grid is-single">
                  <label className="qv-ai-field">
                    <span className="qv-ai-field-label">{L("Regione AWS", "AWS region")}</span>
                    <input
                      className="text-input qv-ai-input"
                      type="text"
                      list="qv-bedrock-regions"
                      spellCheck={false}
                      value={bedrockRegion}
                      placeholder="us-east-1"
                      onChange={(event) => setBedrockRegion(event.target.value)}
                      onBlur={() => onConfig({ aiBedrockRegion: bedrockRegion.trim() || "us-east-1" })}
                    />
                    <datalist id="qv-bedrock-regions">
                      {BEDROCK_REGIONS.map((r) => (
                        <option key={r} value={r} />
                      ))}
                    </datalist>
                  </label>
                </div>
                <p className="qv-ai-meta">
                  {source.available
                    ? L(
                        "Usa automaticamente AWS_BEARER_TOKEN_BEDROCK o il profilo aws CLI configurato sul Mac.",
                        "Automatically uses AWS_BEARER_TOKEN_BEDROCK or your configured local aws CLI profile.",
                      )
                    : L(
                        "Per attivarlo: configura `aws configure` (o `aws sso login`) oppure imposta `AWS_BEARER_TOKEN_BEDROCK`.",
                        "To enable: run `aws configure` (or `aws sso login`) or set `AWS_BEARER_TOKEN_BEDROCK`.",
                      )}
                </p>
              </div>
            )}

            {kind === "vertex" && (
              <div className="qv-ai-cloud-box">
                <div className="qv-ai-cloud-grid">
                  <label className="qv-ai-field">
                    <span className="qv-ai-field-label">{L("Progetto GCP", "GCP project ID")}</span>
                    <input
                      className="text-input qv-ai-input"
                      type="text"
                      spellCheck={false}
                      value={vertexProject}
                      placeholder={L("auto da gcloud", "auto from gcloud")}
                      onChange={(event) => setVertexProject(event.target.value)}
                      onBlur={() => onConfig({ aiVertexProject: vertexProject.trim() })}
                    />
                  </label>
                  <label className="qv-ai-field">
                    <span className="qv-ai-field-label">{L("Location", "Location")}</span>
                    <input
                      className="text-input qv-ai-input"
                      type="text"
                      list="qv-vertex-locations"
                      spellCheck={false}
                      value={vertexLocation}
                      placeholder="us-central1"
                      onChange={(event) => setVertexLocation(event.target.value)}
                      onBlur={() => onConfig({ aiVertexLocation: vertexLocation.trim() || "us-central1" })}
                    />
                    <datalist id="qv-vertex-locations">
                      {VERTEX_LOCATIONS.map((loc) => (
                        <option key={loc} value={loc} />
                      ))}
                    </datalist>
                  </label>
                </div>
                <p className="qv-ai-meta">
                  {source.available
                    ? L(
                        "Usa automaticamente gcloud ADC (`gcloud auth application-default login`) o `VERTEX_API_KEY`.",
                        "Automatically uses gcloud ADC (`gcloud auth application-default login`) or `VERTEX_API_KEY`.",
                      )
                    : L(
                        "Per attivarlo: installa `gcloud` ed esegui `gcloud auth application-default login`, oppure imposta `VERTEX_API_KEY`.",
                        "To enable: install `gcloud` and run `gcloud auth application-default login`, or set `VERTEX_API_KEY`.",
                      )}
                </p>
              </div>
            )}

            {source.available && (
              <ModelPicker
                models={list}
                value={selectedModel}
                loading={modelsLoading === key}
                onPick={(id) => onConfig({ aiModel: id })}
                onRefresh={() => void loadModels(kind, "")}
                it={it}
                placeholder={
                  kind === "bedrock"
                    ? "es. us.anthropic.claude-haiku-4-5-20251001-v1:0"
                    : kind === "vertex"
                      ? "es. gemini-2.5-flash"
                      : undefined
                }
              />
            )}
          </div>
        )}
      </div>
    );
  };

  useEffect(() => {
    if (requestedLevel) {
      setLevel(requestedLevel);
    }
  }, [requestedLevel]);

  return (
    <div className="qv-ai-tab">
      <Section title={L("ASSISTENTE AI", "AI ASSISTANT")} anchorId="ai.toggle">
        <SettingRow
          anchorId="ai.toggle.row"
          label={L("Attiva assistente AI", "Enable AI assistant")}
          hint={L("Facoltativo e spento di default. Serve solo per estrarre i saldi di provider senza API.", "Optional and off by default. Only used to extract balances from providers without an API.")}
        >
          <Toggle
            checked={aiEnabled}
            label={L("Attiva assistente AI", "Enable AI assistant")}
            onChange={(value) => onConfig({ aiEnabled: value })}
          />
        </SettingRow>

        <div className="qv-ai-privacy" role="note" data-qv-setting="ai.privacy">
          <span className="qv-ai-privacy-icon" aria-hidden="true">
            <svg viewBox="0 0 16 16" width="13" height="13">
              <path
                d="M8 1.6 3.4 3.3v4c0 3 1.9 5.6 4.6 6.9 2.7-1.3 4.6-3.9 4.6-6.9v-4L8 1.6Z"
                fill="none"
                stroke="currentColor"
                strokeWidth="1.2"
                strokeLinejoin="round"
              />
              <path d="m5.8 7.9 1.5 1.5 3-3.1" fill="none" stroke="currentColor" strokeWidth="1.2" strokeLinecap="round" strokeLinejoin="round" />
            </svg>
          </span>
          <div className="qv-ai-privacy-copy">
            <p className="qv-ai-privacy-title">
              {L("Nessun server esterno · chiavi solo sul tuo Mac", "No external server · keys stay on your Mac")}
            </p>
            <p>
              {L(
                "Email, nomi e chiavi vengono rimossi in locale prima dell'invio, e vedi sempre cosa parte.",
                "Emails, names and keys are stripped locally before sending, and you always see what leaves.",
              )}
            </p>
          </div>
        </div>
      </Section>

      {aiEnabled && (
        <>
          <div className={`qv-ai-summary ${isReady ? "is-ready" : "is-pending"}`} role="status">
            <span className={`qv-ai-summary-dot ${isReady ? "is-ready" : "is-pending"}`} aria-hidden="true" />
            <div className="qv-ai-summary-copy">
              <span className="qv-ai-summary-text">
                {isReady
                  ? `${L("Pronto", "Ready")} · ${activeSourceDisplay} · ${selectedModel}`
                  : selectedKind
                    ? `${activeSourceDisplay} · ${L("scegli un modello", "pick a model")}`
                    : L("Scegli una sorgente qui sotto per iniziare", "Pick a source below to get started")}
              </span>
              {isReady && (
                <span className="qv-ai-summary-sub">
                  {L("Vai in Wallet e clicca ✨ su una voce per estrarre il saldo.", "Go to Wallet and click ✨ on any row to extract its balance.")}
                </span>
              )}
            </div>
          </div>

          <div className="qv-ai-level-bar" role="tablist" aria-label={L("Livello sorgente AI", "AI source level")}>
            <button
              type="button"
              role="tab"
              aria-selected={level === "free"}
              className={`qv-ai-level-btn${level === "free" ? " is-active" : ""}`}
              onClick={() => setLevel("free")}
            >
              <span>{L("1 · Gratis", "1 · Free")}</span>
            </button>
            <button
              type="button"
              role="tab"
              aria-selected={level === "vault"}
              className={`qv-ai-level-btn${level === "vault" ? " is-active" : ""}`}
              onClick={() => setLevel("vault")}
            >
              <span>{L("2 · Vault", "2 · Vault")}</span>
              {walletEntries.length > 0 && <span className="qv-ai-level-count">{walletEntries.length}</span>}
            </button>
            <button
              type="button"
              role="tab"
              aria-selected={level === "local"}
              className={`qv-ai-level-btn${level === "local" ? " is-active" : ""}`}
              onClick={() => setLevel("local")}
            >
              <span>{L("3 · CLI & Cloud", "3 · CLI & Cloud")}</span>
              {localReadyCount > 0 && <span className="qv-ai-level-count">{localReadyCount}</span>}
            </button>
          </div>

          {statusError && (
            <p className="qv-ai-error" role="alert">
              {statusError}
            </p>
          )}

          {level === "free" && (
            <Section
              anchorId="ai.level.free"
              title={L("Servizi gratuiti curati", "Curated free services")}
              hint={L(
                "Crea una chiave gratuita sul sito e salvala nel Vault: viene subito configurata.",
                "Create a free key on the site and save it to your Vault: it is wired automatically.",
              )}
            >
              {!status ? (
                <EmptyNote>{L("Carico i servizi…", "Loading services…")}</EmptyNote>
              ) : (
                status.freeProviders.map((provider) => {
                  const steps = it ? provider.stepsIT : provider.stepsEN;
                  const isExpanded = expandedProvider === provider.id;
                  const isConnecting = connectProvider === provider.id;
                  const isSaving = savingProvider === provider.id;
                  const existingEntry = walletEntries.find((entry) => entry.endpoint === provider.endpoint);
                  const isUsingThis = selectedKind === "vault" && existingEntry && selectedEntryId === existingEntry.id;

                  return (
                    <div className={`qv-ai-card${isUsingThis ? " is-selected" : ""}`} key={provider.id}>
                      <div className="qv-ai-card-head">
                        <span className="qv-ai-card-name">{provider.name}</span>
                        <div className="qv-ai-card-badges">
                          {existingEntry && (
                            <span className="qv-ai-badge is-high">
                              {isUsingThis ? L("Attivo", "Active") : L("Nel Vault", "In Vault")}
                            </span>
                          )}
                          <span className="qv-ai-badge">{provider.badge || "Free"}</span>
                        </div>
                      </div>
                      {provider.freeQuota && <p className="qv-ai-card-quota">{provider.freeQuota}</p>}

                      <div className="qv-ai-card-actions">
                        <GhostButton onClick={() => onOpenURL(provider.signupURL)}>
                          {L("Apri sito", "Open site")}
                        </GhostButton>
                        {existingEntry ? (
                          <GhostButton
                            tone="accent"
                            onClick={() => {
                              onConfig({
                                aiSourceKind: "vault",
                                aiWalletEntryId: existingEntry.id,
                                aiModel: selectedModel || provider.suggestedModel,
                              });
                              setLevel("vault");
                              void loadModels("vault", existingEntry.id);
                            }}
                          >
                            {isUsingThis ? L("Scegli modello", "Pick model") : L("Usa chiave salvata", "Use saved key")}
                          </GhostButton>
                        ) : (
                          <GhostButton
                            tone="accent"
                            onClick={() => {
                              setConnectProvider(isConnecting ? null : provider.id);
                              setSecret("");
                            }}
                          >
                            {L("Collega nel Vault", "Connect in Vault")}
                          </GhostButton>
                        )}
                      </div>

                      {steps.length > 0 && (
                        <button
                          type="button"
                          className="qv-ai-steps-toggle"
                          aria-expanded={isExpanded}
                          aria-controls={`qv-ai-steps-${provider.id}`}
                          onClick={() => setExpandedProvider(isExpanded ? null : provider.id)}
                        >
                          <span>{L("Mini guida", "Mini guide")} · {steps.length} {L("passi", "steps")}</span>
                          <span className={`qv-ai-chevron${isExpanded ? " is-open" : ""}`} aria-hidden="true">▾</span>
                        </button>
                      )}
                      {isExpanded && steps.length > 0 && (
                        <ol className="qv-ai-steps" id={`qv-ai-steps-${provider.id}`}>
                          {steps.map((stepText, index) => (
                            <li key={index}>{stepText}</li>
                          ))}
                        </ol>
                      )}

                      {isConnecting && (
                        <div className="qv-ai-inline-form">
                          <label className="qv-ai-field">
                            <span className="qv-ai-field-label">{L("Chiave API (salvata cifrata)", "API key (stored encrypted)")}</span>
                            <input
                              className="text-input qv-ai-input"
                              type="password"
                              autoComplete="off"
                              spellCheck={false}
                              placeholder={L("Incolla la chiave…", "Paste the key…")}
                              value={secret}
                              onChange={(event) => setSecret(event.target.value)}
                              onKeyDown={(event) => {
                                if (event.key === "Enter" && secret.trim()) void connectFreeProvider(provider);
                              }}
                            />
                          </label>
                          <GhostButton
                            tone="accent"
                            disabled={!secret.trim() || isSaving}
                            onClick={() => void connectFreeProvider(provider)}
                          >
                            {isSaving ? L("Salvo…", "Saving…") : L("Salva", "Save")}
                          </GhostButton>
                        </div>
                      )}
                      {providerErrors[provider.id] && (
                        <p className="qv-ai-error" role="alert">
                          {providerErrors[provider.id]}
                        </p>
                      )}
                    </div>
                  );
                })
              )}
            </Section>
          )}

          {level === "vault" && (
            <Section
              anchorId="ai.level.vault"
              title={L("Bring Your Own Key (Vault)", "Bring Your Own Key (Vault)")}
              hint={L(
                "Scegli qualsiasi chiave API salvata nel tuo Vault cifrato (OpenAI-compatibile).",
                "Pick any API key saved in your encrypted Vault (OpenAI-compatible).",
              )}
            >
              {walletEntries.length === 0 ? (
                <div className="qv-ai-empty-wrap">
                  <EmptyNote>
                    {L(
                      "Nessuna chiave nel Vault: aggiungine una dalla scheda Wallet oppure collega un servizio gratuito dal livello 1.",
                      "No keys in the Vault yet: add one in the Wallet tab or connect a free service in Level 1.",
                    )}
                  </EmptyNote>
                  <GhostButton tone="accent" onClick={() => setLevel("free")}>
                    {L("Vai ai servizi gratuiti", "Go to free services")}
                  </GhostButton>
                </div>
              ) : (
                <>
                  <label className="qv-ai-field">
                    <span className="qv-ai-field-label">{L("Chiave del Vault", "Vault key")}</span>
                    <select
                      className="qv-ai-select"
                      value={selectedKind === "vault" ? selectedEntryId : ""}
                      onChange={(event) => {
                        const nextId = event.target.value;
                        onConfig({ aiSourceKind: "vault", aiWalletEntryId: nextId });
                        if (nextId) void loadModels("vault", nextId, true);
                      }}
                    >
                      <option value="">{L("Scegli una chiave…", "Choose a key…")}</option>
                      {walletEntries.map((entry) => (
                        <option key={entry.id} value={entry.id}>
                          {entry.label} · {entry.endpoint}
                        </option>
                      ))}
                    </select>
                  </label>

                  {selectedKind === "vault" && selectedEntryId && (
                    <ModelPicker
                      models={models[`vault:${selectedEntryId}`] ?? []}
                      value={selectedModel}
                      loading={modelsLoading === `vault:${selectedEntryId}`}
                      onPick={(id) => onConfig({ aiModel: id })}
                      onRefresh={() => void loadModels("vault", selectedEntryId)}
                      it={it}
                    />
                  )}
                </>
              )}
            </Section>
          )}

          {level === "local" && (
            <>
              <Section
                anchorId="ai.level.local"
                title={L("Piani già collegati & Ollama locale", "Connected plans & local Ollama")}
                hint={L(
                  "Usa i CLI già autenticati sul Mac o un modello Ollama in locale: nessuna chiave da incollare.",
                  "Use already signed-in CLIs on your Mac or a local Ollama model: no key to paste.",
                )}
              >
                {cliSources.length === 0 ? (
                  <EmptyNote>{L("Controllo sorgenti locali…", "Checking local sources…")}</EmptyNote>
                ) : (
                  cliSources.map(renderSourceRow)
                )}
              </Section>

              <Section
                anchorId="ai.level.cloud"
                title={L("Cloud aziendale · AWS Bedrock & Vertex AI", "Enterprise Cloud · AWS Bedrock & Vertex AI")}
                hint={L(
                  "Per chi usa AWS Bedrock (aws CLI / Bearer token) o Google Vertex AI (gcloud ADC / API key).",
                  "For teams using AWS Bedrock (aws CLI / Bearer token) or Google Vertex AI (gcloud ADC / API key).",
                )}
              >
                {cloudSources.length === 0 ? (
                  <EmptyNote>{L("Controllo provider cloud…", "Checking cloud providers…")}</EmptyNote>
                ) : (
                  cloudSources.map(renderSourceRow)
                )}
              </Section>
            </>
          )}

          {modelsError && (
            <p className="qv-ai-error" role="alert">
              {modelsError}
            </p>
          )}
        </>
      )}
    </div>
  );
}

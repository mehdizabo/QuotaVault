import { useEffect, useMemo, useState } from "react";
import { bridge } from "../api/bridge";
import { formatCreditMoney, parseCloudCreditsText } from "../lib/creditsParser";
import type { BalanceExtractionDTO, BalanceProposalDTO, SanitizePreviewDTO, WalletEntryDTO } from "../types/quotavault";
import { EmptyNote, GhostButton } from "./controls";

interface AIBalanceModalProps {
  entry: WalletEntryDTO;
  aiEnabled: boolean;
  hasAIBalance?: boolean;
  initialProposal?: BalanceProposalDTO;
  isItalian: boolean;
  onOpenURL?: (url: string) => void;
  onClose: () => void;
  onGoToAISettings: () => void;
}

function billingShortcutFor(
  entry: WalletEntryDTO,
  it: boolean,
): { kind: "aws" | "gcp"; label: string; url: string; hint: string } | null {
  const hay = `${entry.endpoint} ${entry.label}`.toLowerCase();
  if (hay.includes("amazonaws.com") || hay.includes("bedrock")) {
    return {
      kind: "aws",
      label: it ? "Apri AWS Credits" : "Open AWS Credits",
      url: "https://console.aws.amazon.com/billing/home#/credits",
      hint: it
        ? "Con AWS Login attivo in Connessioni, QuotaVault legge automaticamente AWS Credits e Budgets via CLI. In alternativa apri la pagina, premi ⌘A ⌘C e torna qui."
        : "With AWS Login active in Connections, QuotaVault reads AWS Credits & Budgets automatically via CLI. Alternatively, open the page, press ⌘A ⌘C and return here.",
    };
  }
  if (
    hay.includes("googleapis.com") ||
    hay.includes("cloud.google.com") ||
    hay.includes("vertex") ||
    hay.includes("gcloud") ||
    hay.includes("gcp")
  ) {
    return {
      kind: "gcp",
      label: it ? "Apri Crediti GCP" : "Open GCP Credits",
      url: "https://console.cloud.google.com/billing/credits",
      hint: it
        ? "Clicca Apri Crediti GCP, premi ⌘A ⌘C nella pagina e torna in QuotaVault: legge gli appunti e somma tutti i crediti attivi in locale (anche senza AI)."
        : "Click Open GCP Credits, press ⌘A ⌘C on the page and return to QuotaVault: it reads your clipboard and sums all active credits locally (even without AI).",
    };
  }
  return null;
}

const CURRENCIES = ["USD", "EUR", "CNY", "GBP", "JPY", "CAD", "AUD", "CHF", "INR", "BRL"];

const REMOVAL_LABELS: Record<string, { it: [string, string]; en: [string, string] }> = {
  emails: { it: ["email rimossa", "email rimosse"], en: ["email removed", "emails removed"] },
  keys: { it: ["chiave rimossa", "chiavi rimosse"], en: ["key removed", "keys removed"] },
  personal: { it: ["dato personale rimosso", "dati personali rimossi"], en: ["personal item removed", "personal items removed"] },
  names: { it: ["nome rimosso", "nomi rimossi"], en: ["name removed", "names removed"] },
  phones: { it: ["telefono rimosso", "telefoni rimossi"], en: ["phone removed", "phones removed"] },
};

function removalChips(preview: SanitizePreviewDTO, it: boolean): string[] {
  const chips: string[] = [];
  for (const [key, count] of Object.entries(preview.removedCounts ?? {})) {
    if (!count) continue;
    const labels = REMOVAL_LABELS[key];
    if (labels) {
      const pair = it ? labels.it : labels.en;
      chips.push(`${count} ${count === 1 ? pair[0] : pair[1]}`);
    } else {
      chips.push(`${count} × ${key}`);
    }
  }
  if (chips.length === 0) {
    chips.push(it ? "nessun dato personale trovato" : "no personal data found");
  }
  chips.push(it ? "0 chiavi inviate" : "0 keys sent");
  return chips;
}

function friendlyError(err: unknown, it: boolean): { message: string; needsConfig: boolean } {
  const raw = err instanceof Error ? err.message : String(err ?? "");
  const lower = raw.toLowerCase();
  if (lower.includes("model is required")) {
    return {
      message: it ? "Seleziona prima un modello nella scheda AI." : "Select a model in the AI tab first.",
      needsConfig: true,
    };
  }
  if (lower.includes("no wallet entry selected") || lower.includes("unknown assistant source")) {
    return {
      message: it ? "Scegli prima una sorgente AI (Gratis, Vault, CLI o Cloud) nella scheda AI." : "Pick an AI source (Free, Vault, CLI or Cloud) in the AI tab first.",
      needsConfig: true,
    };
  }
  if (lower.includes("vertex") && lower.includes("project")) {
    return {
      message: it ? "Inserisci il Progetto GCP per Vertex AI nella scheda AI." : "Enter your GCP Project ID for Vertex AI in the AI tab.",
      needsConfig: true,
    };
  }
  if (lower.includes("no balance-relevant text")) {
    return {
      message: it ? "Nel testo incollato non risultano numeri o etichette di saldo. Prova a copiare la sezione con il credito." : "No numbers or balance labels were found in the pasted text. Copy the section showing your credit.",
      needsConfig: false,
    };
  }
  if (lower.includes("not installed")) {
    return {
      message: it ? "Il CLI selezionato non risulta installato su questo Mac. Cambia sorgente nella scheda AI." : "The selected CLI is not installed on this Mac. Pick another source in the AI tab.",
      needsConfig: true,
    };
  }
  if (lower.includes("timed out")) {
    return {
      message: it ? "Il modello ha impiegato troppo tempo a rispondere. Riprova o scegli un modello più veloce." : "The model timed out. Try again or pick a faster model.",
      needsConfig: false,
    };
  }
  return {
    message: raw
      ? raw.replace(/^aiassistant:\s*/i, "").slice(0, 180)
      : it
        ? "La lettura del saldo non è riuscita. Riprova o incolla più testo."
        : "Balance extraction failed. Try again or paste more text.",
    needsConfig: false,
  };
}

export function AIBalanceModal({
  entry,
  aiEnabled,
  hasAIBalance,
  initialProposal,
  isItalian,
  onOpenURL,
  onClose,
  onGoToAISettings,
}: AIBalanceModalProps) {
  const it = isItalian;
  const L = (itText: string, enText: string) => (it ? itText : enText);

  const [rawText, setRawText] = useState("");
  const [preview, setPreview] = useState<SanitizePreviewDTO | null>(null);
  const [previewError, setPreviewError] = useState("");
  const [extraction, setExtraction] = useState<BalanceExtractionDTO | null>(() => {
    if (!initialProposal) return null;
    const conf =
      initialProposal.confidence === "high" || initialProposal.confidence === "medium"
        ? initialProposal.confidence
        : "low";
    return {
      found: true,
      amount: initialProposal.amount,
      currency: initialProposal.currency || "USD",
      formatted: initialProposal.text,
      confidence: conf,
      note: initialProposal.note ?? "",
      sanitizedText: "",
      removedCounts: {},
      modelUsed: initialProposal.modelUsed ?? "",
      sourceUsed: initialProposal.sourceUsed ?? "",
    };
  });
  const [showInputWhenVerified, setShowInputWhenVerified] = useState(false);
  const [extracting, setExtracting] = useState(false);
  const [errorInfo, setErrorInfo] = useState<{ message: string; needsConfig: boolean } | null>(null);
  const [amountText, setAmountText] = useState(() =>
    initialProposal && Number.isFinite(initialProposal.amount) ? String(initialProposal.amount) : "",
  );
  const [currency, setCurrency] = useState(() => (initialProposal?.currency || "USD").toUpperCase());
  const [saving, setSaving] = useState(false);
  const [clearing, setClearing] = useState(false);
  const [awaitingClipboard, setAwaitingClipboard] = useState(false);
  const [clipboardNotice, setClipboardNotice] = useState("");
  const billingShortcut = billingShortcutFor(entry, it);
  const pastedLooksLikeURL = /^https?:\/\/\S+$/i.test(rawText.trim());
  const localCredits = useMemo(
    () => parseCloudCreditsText(rawText, billingShortcut?.kind ?? "auto"),
    [rawText, billingShortcut?.kind],
  );
  const allowWithoutAI = Boolean(billingShortcut || initialProposal);

  const readClipboardCredits = async (silent: boolean) => {
    try {
      if (!navigator.clipboard?.readText) {
        if (!silent) {
          setClipboardNotice(
            it
              ? "Usa ⌘V nella casella qui sotto per incollare il testo copiato."
              : "Press ⌘V in the box below to paste the copied text.",
          );
        }
        return;
      }
      const clip = await navigator.clipboard.readText();
      if (!clip || !clip.trim()) {
        if (!silent) {
          setClipboardNotice(
            it
              ? "Appunti vuoti: apri la pagina Crediti e premi ⌘A poi ⌘C."
              : "Clipboard is empty: open the Credits page and press ⌘A then ⌘C.",
          );
        }
        return;
      }
      if (silent) {
        const parsed = parseCloudCreditsText(clip, billingShortcut?.kind ?? "auto");
        if (!parsed) return;
        setRawText(clip);
        setExtraction(null);
        setErrorInfo(null);
        setAwaitingClipboard(false);
        setClipboardNotice(
          it
            ? "Crediti rilevati automaticamente dagli appunti."
            : "Credits auto-detected from your clipboard.",
        );
        return;
      }
      setRawText(clip);
      setExtraction(null);
      setErrorInfo(null);
      setAwaitingClipboard(false);
      setClipboardNotice("");
    } catch {
      if (!silent) {
        setClipboardNotice(
          it
            ? "Permesso appunti non disponibile: clicca nella casella qui sotto e premi ⌘V."
            : "Clipboard permission unavailable: click inside the box below and press ⌘V.",
        );
      }
    }
  };

  // Auto-detect copied Credits table when the user returns to QuotaVault after
  // clicking "Open GCP/AWS Credits". Only auto-fills when valid credits are parsed.
  useEffect(() => {
    if (!awaitingClipboard) return;
    const onFocus = () => {
      void readClipboardCredits(true);
    };
    window.addEventListener("focus", onFocus);
    return () => window.removeEventListener("focus", onFocus);
  }, [awaitingClipboard, billingShortcut?.kind, it]);

  const applyLocalCredits = () => {
    if (!localCredits) return;
    const summaryParts = localCredits.items
      .slice(0, 4)
      .map((item) => `${item.name} (${formatCreditMoney(item.amount, item.currency)})`);
    const extra = localCredits.items.length > 4 ? ` +${localCredits.items.length - 4}` : "";
    const note = it
      ? `Somma locale di ${localCredits.items.length} ${localCredits.items.length === 1 ? "credito attivo" : "crediti attivi"}: ${summaryParts.join(" + ")}${extra}${localCredits.skippedCount > 0 ? ` (${localCredits.skippedCount} scaduti/esauriti esclusi)` : ""}.`
      : `Local sum of ${localCredits.items.length} active ${localCredits.items.length === 1 ? "credit" : "credits"}: ${summaryParts.join(" + ")}${extra}${localCredits.skippedCount > 0 ? ` (${localCredits.skippedCount} expired/depleted skipped)` : ""}.`;
    setExtraction({
      found: true,
      amount: localCredits.total,
      currency: localCredits.currency,
      formatted: formatCreditMoney(localCredits.total, localCredits.currency),
      confidence: localCredits.mixedCurrencies ? "medium" : "high",
      note,
      sanitizedText: "",
      modelUsed: it ? "Sommatore locale (0 AI)" : "Local summer (0 AI)",
      sourceUsed: localCredits.source,
    });
    setAmountText(localCredits.total.toFixed(2));
    setCurrency(localCredits.currency.toUpperCase());
    setShowInputWhenVerified(false);
    setErrorInfo(null);
  };

  // Live local sanitization preview: 180 ms debounce, nothing leaves the Mac.
  useEffect(() => {
    if (!aiEnabled) return;
    if (!rawText.trim()) {
      setPreview(null);
      setPreviewError("");
      return;
    }
    let cancelled = false;
    const timer = window.setTimeout(() => {
      bridge
        .previewAISanitize(rawText)
        .then((next) => {
          if (cancelled) return;
          setPreview(next);
          setPreviewError("");
        })
        .catch(() => {
          if (!cancelled) setPreviewError(it ? "Anteprima non disponibile." : "Preview unavailable.");
        });
    }, 180);
    return () => {
      cancelled = true;
      window.clearTimeout(timer);
    };
  }, [rawText, aiEnabled, it]);

  const hasCleanedText = Boolean(preview?.cleaned && preview.cleaned.trim().length > 0);

  const extract = async () => {
    if (!rawText.trim() || !hasCleanedText || extracting) return;
    setExtracting(true);
    setErrorInfo(null);
    try {
      const result = await bridge.extractWalletBalanceWithAI(entry.id, rawText);
      setExtraction(result);
      setShowInputWhenVerified(false);
      setAmountText(result.found && Number.isFinite(result.amount) ? String(result.amount) : "");
      setCurrency((result.currency || "USD").toUpperCase());
    } catch (err) {
      setErrorInfo(friendlyError(err, it));
    } finally {
      setExtracting(false);
    }
  };

  const parsedAmount = Number.parseFloat(amountText.replace(",", "."));
  const canSave = Number.isFinite(parsedAmount) && currency.trim().length >= 3;

  const confirm = async () => {
    if (!canSave || saving) return;
    setSaving(true);
    setErrorInfo(null);
    try {
      await bridge.saveConfirmedWalletBalance(entry.id, parsedAmount, currency.trim().toUpperCase());
      onClose();
    } catch (err) {
      setErrorInfo(friendlyError(err, it));
    } finally {
      setSaving(false);
    }
  };

  const clearSaved = async () => {
    if (clearing) return;
    setClearing(true);
    try {
      await bridge.clearConfirmedWalletBalance(entry.id);
      onClose();
    } finally {
      setClearing(false);
    }
  };

  const title = billingShortcut
    ? `${L("Saldo & Crediti", "Balance & Credits")} · ${entry.label}`
    : aiEnabled
      ? `${L("Estrai saldo con AI", "Extract balance with AI")} · ${entry.label}`
      : `${L("Assistente AI", "AI assistant")} · ${entry.label}`;

  const chips = preview ? removalChips(preview, it) : [];
  const rawConfidence = extraction?.confidence ?? "low";
  const confidence = rawConfidence === "high" || rawConfidence === "medium" ? rawConfidence : "low";
  const activeStep = extraction ? 3 : localCredits || hasCleanedText ? 2 : 1;

  return (
    <section className="qv-balance-panel" aria-label={title}>
      <header className="qv-balance-head">
        <div className="qv-balance-head-copy">
          <h3 className="qv-balance-title">{title}</h3>
          <span className="qv-balance-endpoint">{entry.endpoint}</span>
        </div>
        <button
          type="button"
          className="qv-balance-close"
          aria-label={L("Chiudi", "Close")}
          onClick={onClose}
        >
          <svg viewBox="0 0 12 12" width="11" height="11" aria-hidden="true">
            <path d="M2.5 2.5l7 7M9.5 2.5l-7 7" fill="none" stroke="currentColor" strokeWidth="1.4" strokeLinecap="round" />
          </svg>
        </button>
      </header>

      {!aiEnabled && !allowWithoutAI ? (
        <div className="qv-balance-off">
          <p className="qv-balance-off-title">
            {L("L'assistente AI è opzionale e spento di default.", "The AI assistant is optional and off by default.")}
          </p>
          <p className="qv-balance-off-body">
            {L(
              "Attivalo per estrarre il saldo da pagine o risposte JSON di provider non standard. Prima dell'invio togliamo email, nomi e chiavi sul Mac e ti mostriamo esattamente cosa parte.",
              "Enable it to extract balances from non-standard provider pages or JSON responses. Emails, names and keys are stripped locally on your Mac first, and you always see what leaves.",
            )}
          </p>
          <GhostButton tone="accent" onClick={onGoToAISettings}>
            {L("Attiva e configura Assistente AI", "Enable and configure AI assistant")}
          </GhostButton>
        </div>
      ) : (
        <div className="qv-balance-body">
          <div className="qv-balance-stepper" aria-hidden="true">
            <span className={`qv-step-pill${activeStep === 1 ? " is-active" : activeStep > 1 ? " is-done" : ""}`}>
              1 · {L("Incolla", "Paste")}
            </span>
            <span className={`qv-step-pill${activeStep === 2 ? " is-active" : activeStep > 2 ? " is-done" : ""}`}>
              2 · {L("Anteprima", "Preview")}
            </span>
            <span className={`qv-step-pill${activeStep === 3 ? " is-active" : ""}`}>
              3 · {L("Conferma", "Confirm")}
            </span>
          </div>

          {extraction && !showInputWhenVerified ? (
            <div className="qv-balance-collapsed">
              <span>
                {initialProposal && !preview
                  ? L("Proposta da auto-riparazione AI (parser pagina/API cambiato)", "AI self-healing proposal (page/API parser changed)")
                  : extraction.sourceUsed?.endsWith("-credits")
                    ? L("Totale calcolato in locale dalla tabella Crediti (nessun dato inviato)", "Total summed locally from Credits table (no data sent)")
                    : (() => {
                        const n = preview?.lineCount ?? 1;
                        return `${L("Testo ripulito inviato", "Sanitized text sent")} (${n} ${n === 1 ? L("riga", "line") : L("righe", "lines")})`;
                      })()}
              </span>
              <button
                type="button"
                className="qv-ai-inline-link"
                onClick={() => setShowInputWhenVerified(true)}
              >
                {initialProposal && !preview ? L("Incolla manualmente", "Paste manually") : L("Mostra testo", "Show text")}
              </button>
            </div>
          ) : (
            <>
              {billingShortcut && onOpenURL && (
                <div className="qv-balance-billing-bar">
                  <span className="qv-balance-billing-hint">{billingShortcut.hint}</span>
                  <div className="qv-balance-billing-actions">
                    <GhostButton
                      onClick={() => {
                        setAwaitingClipboard(true);
                        setClipboardNotice(
                          L(
                            "In attesa: nella pagina premi ⌘A ⌘C e torna qui.",
                            "Waiting: press ⌘A ⌘C on the page and switch back here.",
                          ),
                        );
                        onOpenURL(billingShortcut.url);
                      }}
                    >
                      {billingShortcut.label} ↗
                    </GhostButton>
                    <GhostButton onClick={() => void readClipboardCredits(false)}>
                      {L("Leggi appunti", "Read clipboard")}
                    </GhostButton>
                  </div>
                </div>
              )}
              {clipboardNotice && (
                <p className="qv-ai-micro-note" role="status">
                  {clipboardNotice}
                </p>
              )}
              <label className="qv-ai-field">
                <span className="qv-ai-field-label">
                  {L("Incolla testo della pagina saldo, HTML o JSON", "Paste balance page text, HTML or JSON")}
                </span>
                <textarea
                  className="qv-balance-textarea"
                  spellCheck={false}
                  rows={4}
                  placeholder={L(
                    "Copia e incolla qui la parte della pagina dove appare il credito…",
                    "Copy and paste the section showing your balance here…",
                  )}
                  value={rawText}
                  onChange={(event) => {
                    setRawText(event.target.value);
                    setExtraction(null);
                    setErrorInfo(null);
                  }}
                />
              </label>

              {pastedLooksLikeURL && (
                <p className="qv-ai-error" role="status">
                  {L(
                    "Hai incollato un link: apri la pagina nel browser, premi ⌘A poi ⌘C dentro la pagina e incolla qui il testo.",
                    "You pasted a URL: open the page in your browser, press ⌘A then ⌘C inside the page, and paste the text here.",
                  )}
                </p>
              )}

              {localCredits && (
                <div className="qv-credits-summary" role="region" aria-label={L("Riepilogo crediti rilevati", "Detected credits summary")}>
                  <div className="qv-credits-summary-head">
                    <div>
                      <div className="qv-credits-total">
                        {L("Totale crediti attivi", "Active credits total")}:{" "}
                        {formatCreditMoney(localCredits.total, localCredits.currency)}
                      </div>
                      <div className="qv-credits-meta">
                        {localCredits.items.length}{" "}
                        {localCredits.items.length === 1
                          ? L("credito attivo rilevato in locale", "active credit detected locally")
                          : L("crediti attivi sommati in locale", "active credits summed locally")}
                        {localCredits.skippedCount > 0
                          ? ` · ${localCredits.skippedCount} ${L("scaduti/esauriti esclusi", "expired/depleted skipped")}`
                          : ""}
                        {localCredits.mixedCurrencies
                          ? ` · ${L("valute miste (sommata la principale)", "mixed currencies (primary summed)")}`
                          : ""}
                      </div>
                    </div>
                    <GhostButton tone="accent" onClick={applyLocalCredits}>
                      {L("Usa totale", "Use total")} ({formatCreditMoney(localCredits.total, localCredits.currency)})
                    </GhostButton>
                  </div>
                  <ul className="qv-credits-list">
                    {localCredits.items.map((item, idx) => (
                      <li className="qv-credits-item" key={`${item.name}-${idx}`}>
                        <span className="qv-credits-item-name">{item.name}</span>
                        <span className="qv-credits-item-amount">
                          {formatCreditMoney(item.amount, item.currency)}
                        </span>
                      </li>
                    ))}
                  </ul>
                </div>
              )}

              {aiEnabled && rawText.trim() ? (
                <div className="qv-balance-preview">
                  <div className="qv-balance-preview-head">
                    <span className="qv-ai-field-label">{L("Anteprima esatta di cosa parte", "Exact preview of what leaves")}</span>
                    {preview && (
                      <span className="qv-balance-counts">
                        {preview.lineCount} {preview.lineCount === 1 ? L("riga", "line") : L("righe", "lines")} · {preview.charCount} {L("caratteri", "chars")}
                      </span>
                    )}
                  </div>
                  {chips.length > 0 && (
                    <div className="qv-balance-chips">
                      {chips.map((chip) => (
                        <span className="qv-balance-chip" key={chip}>
                          {chip}
                        </span>
                      ))}
                    </div>
                  )}
                  {previewError ? (
                    <p className="qv-ai-error" role="alert">
                      {previewError}
                    </p>
                  ) : (
                    <pre className="qv-balance-pre" aria-live="polite">
                      {hasCleanedText
                        ? preview?.cleaned
                        : L("(nessun numero o saldo rilevato nel testo incollato)", "(no numbers or balance labels found in the pasted text)")}
                    </pre>
                  )}
                  {preview?.truncated && (
                    <p className="qv-ai-meta">{L("Testo lungo: verrà inviata solo la parte rilevante.", "Long text: only the relevant part will be sent.")}</p>
                  )}
                </div>
              ) : (
                <EmptyNote>
                  {L(
                    "Suggerimento: seleziona il testo dalla dashboard del provider e incollalo qui sopra. Email, nomi e chiavi vengono rimossi in locale.",
                    "Tip: select text from the provider's billing dashboard and paste it above. Emails, names and keys are removed locally.",
                  )}
                </EmptyNote>
              )}

              <div className="qv-ai-row">
                {aiEnabled ? (
                  <GhostButton
                    tone={localCredits ? "default" : "accent"}
                    disabled={!hasCleanedText || extracting}
                    onClick={() => void extract()}
                  >
                    {extracting ? L("Cerco il saldo…", "Finding the balance…") : L("Trova saldo con AI", "Find balance with AI")}
                  </GhostButton>
                ) : (
                  <GhostButton onClick={onGoToAISettings}>
                    {L("Attiva AI (opzionale)", "Enable AI (optional)")}
                  </GhostButton>
                )}
                {hasAIBalance && (
                  <button
                    type="button"
                    className="qv-ai-inline-link is-danger"
                    disabled={clearing}
                    onClick={() => void clearSaved()}
                  >
                    {L("Rimuovi saldo salvato", "Clear saved balance")}
                  </button>
                )}
              </div>
            </>
          )}

          {errorInfo && (
            <div className="qv-ai-error-box" role="alert">
              <p className="qv-ai-error">{errorInfo.message}</p>
              {errorInfo.needsConfig && (
                <GhostButton onClick={onGoToAISettings}>
                  {L("Apri scheda AI", "Open AI tab")}
                </GhostButton>
              )}
            </div>
          )}

          {extraction && (
            <div className="qv-balance-verify" role="group" aria-label={L("Controlla se è giusto", "Double-check this")}>
              <div className="qv-balance-verify-head">
                <span className="qv-balance-verify-title">{L("Controlla se è giusto", "Double-check this")}</span>
                <span className={`qv-ai-badge is-${confidence}`}>{confidence}</span>
              </div>
              <p className="qv-balance-warning">
                {L(
                  "Con i soldi un errore costa fiducia: controlla importo e valuta (puoi correggerli qui sotto) prima di salvare.",
                  "With money, a mistake costs trust: verify amount and currency (you can edit them below) before saving.",
                )}
              </p>
              {!extraction.found && (
                <p className="qv-ai-meta">
                  {L("L'AI non è sicura del saldo: inseriscilo a mano qui sotto.", "The AI wasn't sure about the balance: enter it manually below.")}
                </p>
              )}
              <div className="qv-balance-fields">
                <label className="qv-ai-field">
                  <span className="qv-ai-field-label">{L("Importo", "Amount")}</span>
                  <input
                    className="text-input qv-ai-input"
                    type="number"
                    step="0.01"
                    inputMode="decimal"
                    value={amountText}
                    onChange={(event) => setAmountText(event.target.value)}
                  />
                </label>
                <label className="qv-ai-field">
                  <span className="qv-ai-field-label">{L("Valuta", "Currency")}</span>
                  <input
                    className="text-input qv-ai-input"
                    type="text"
                    list="qv-ai-currency-list"
                    maxLength={4}
                    value={currency}
                    onChange={(event) => setCurrency(event.target.value.toUpperCase())}
                  />
                </label>
              </div>
              <datalist id="qv-ai-currency-list">
                {CURRENCIES.map((code) => (
                  <option key={code} value={code} />
                ))}
              </datalist>
              {extraction.note && <p className="qv-balance-note">{extraction.note}</p>}
              <p className="qv-balance-meta">
                {L("Modello", "Model")}: {extraction.modelUsed || "—"}
                {extraction.sourceUsed ? ` · ${extraction.sourceUsed}` : ""}
              </p>
              <div className="qv-balance-actions">
                <GhostButton onClick={() => setExtraction(null)} disabled={saving}>
                  {L("Indietro", "Back")}
                </GhostButton>
                <GhostButton tone="accent" disabled={!canSave || saving} onClick={() => void confirm()}>
                  {saving ? L("Salvo…", "Saving…") : L("Conferma e salva saldo", "Confirm and save balance")}
                </GhostButton>
              </div>
            </div>
          )}
        </div>
      )}
    </section>
  );
}

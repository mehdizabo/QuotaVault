import { useEffect, useRef, useState, type ReactNode } from "react";
import { bridge } from "../api/bridge";
import type { AppSnapshot, TailscaleSetupDTO, WebAccessDTO } from "../types/quotavault";
import { GhostButton } from "./controls";

interface OnboardingGuideProps {
  snapshot: AppSnapshot;
  onComplete: () => void;
  onOpenURL: (url: string) => void;
}

type TailscaleAction = "install" | "connect" | "funnel";

const TOTAL_STEPS = 5;

function LiveBadge({ tone, children }: { tone: "on" | "off" | "wait"; children: ReactNode }) {
  return <span className={`qv-onboarding-badge is-${tone}`}>{children}</span>;
}

export function OnboardingGuide({ snapshot, onComplete, onOpenURL }: OnboardingGuideProps) {
  const it = snapshot.effectiveLanguage.startsWith("it");
  const L = (itText: string, enText: string) => (it ? itText : enText);

  const [step, setStep] = useState(0);
  const [tailscale, setTailscale] = useState<TailscaleSetupDTO | null>(null);
  const [webAccess, setWebAccess] = useState<WebAccessDTO | null>(null);
  const [busy, setBusy] = useState<TailscaleAction | null>(null);
  const [failed, setFailed] = useState(false);
  const [copied, setCopied] = useState("");
  const panelRef = useRef<HTMLDivElement>(null);

  useEffect(() => {
    panelRef.current?.focus();
  }, []);

  // Steps 1, 2 and 4 (indices 0, 1, 3) show live state: poll while they are open.
  useEffect(() => {
    let cancelled = false;
    const load = () => {
      if (document.visibilityState !== "visible") return;
      void bridge
        .getTailscaleSetup()
        .then((next) => {
          if (!cancelled) setTailscale(next);
        })
        .catch(() => {});
      void bridge
        .getWebAccess()
        .then((next) => {
          if (!cancelled) setWebAccess(next);
        })
        .catch(() => {});
    };
    load();
    if (step !== 0 && step !== 1 && step !== 3) {
      return () => {
        cancelled = true;
      };
    }
    const timer = window.setInterval(load, 2500);
    return () => {
      cancelled = true;
      window.clearInterval(timer);
    };
  }, [step]);

  useEffect(() => {
    const onKey = (event: KeyboardEvent) => {
      if (event.key === "Escape") onComplete();
    };
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, [onComplete]);

  const run = async (action: TailscaleAction) => {
    setBusy(action);
    setFailed(false);
    try {
      const next =
        action === "install"
          ? await bridge.installTailscale()
          : action === "connect"
            ? await bridge.connectTailscale()
            : await bridge.enableTailscaleFunnel();
      setTailscale(next);
    } catch {
      setFailed(true);
    } finally {
      setBusy(null);
    }
  };

  const copy = async (value: string) => {
    if (!value) return;
    try {
      await navigator.clipboard.writeText(value);
      setCopied(value);
      window.setTimeout(() => setCopied(""), 1600);
    } catch {
      setCopied("");
    }
  };

  const phoneURL = tailscale?.url || webAccess?.url || webAccess?.localURL || "";
  const accessKey = webAccess?.key || "";
  const funnelReady = Boolean(tailscale?.funnelActive || tailscale?.step === "ready");
  const busyNow = busy !== null || Boolean(tailscale?.busy);

  const stepTitle = [
    L("Installa Tailscale", "Install Tailscale"),
    L("Accedi e attiva il collegamento", "Sign in and enable the link"),
    L("Tieni il Mac sveglio", "Keep the Mac awake"),
    L("Apri dal telefono e salva sulla Home", "Open from your phone and save to Home"),
    L("Non funziona?", "Something not working?"),
  ][step];

  const stepLabels = [
    L("Tailscale", "Tailscale"),
    L("Collega", "Connect"),
    L("Mac sveglio", "Stay awake"),
    L("Telefono", "Phone"),
    L("Aiuto", "Help"),
  ];

  return (
    <div className="qv-onboarding-overlay" role="dialog" aria-modal="true" aria-labelledby="qv-onboarding-title">
      <div className="qv-onboarding-panel" ref={panelRef} tabIndex={-1}>
        <header className="qv-onboarding-head">
          <div className="qv-onboarding-title-row">
            <h2 className="qv-onboarding-title" id="qv-onboarding-title">
              {L("QuotaVault sul telefono", "QuotaVault on your phone")}
            </h2>
            <span className="qv-onboarding-step-label">
              {L(`Passo ${step + 1} di ${TOTAL_STEPS}`, `Step ${step + 1} of ${TOTAL_STEPS}`)}
            </span>
          </div>
          <div
            className="qv-onboarding-progress"
            role="progressbar"
            aria-valuemin={1}
            aria-valuemax={TOTAL_STEPS}
            aria-valuenow={step + 1}
            aria-label={L("Avanzamento", "Progress")}
          >
            <span style={{ width: `${((step + 1) / TOTAL_STEPS) * 100}%` }} />
          </div>
          <nav className="qv-onboarding-nav" aria-label={L("Passi guida", "Guide steps")}>
            {stepLabels.map((label, index) => (
              <button
                key={label}
                type="button"
                className={`qv-onboarding-pill${index === step ? " is-active" : index < step ? " is-done" : ""}`}
                aria-current={index === step ? "step" : undefined}
                onClick={() => setStep(index)}
              >
                {index + 1}. {label}
              </button>
            ))}
          </nav>
        </header>

        <div className="qv-onboarding-body">
          <p className="qv-onboarding-kicker">
            {L(`Passo ${step + 1}`, `Step ${step + 1}`)} · {stepTitle}
          </p>

          {step === 0 && (
            <>
              <p className="qv-onboarding-text">
                {L(
                  "QuotaVault sul telefono è una web app: la salvi sulla Home e si apre come un'app. Tailscale crea un collegamento privato tra Mac e telefono, così la raggiungi anche fuori casa senza esporre nulla a internet.",
                  "QuotaVault on your phone is a web app: save it to your Home Screen and it opens like an app. Tailscale creates a private link between Mac and phone, so you can reach it from anywhere without exposing anything to the internet.",
                )}
              </p>

              <div className="qv-onboarding-status-row">
                {tailscale === null ? (
                  <LiveBadge tone="wait">{L("Controllo…", "Checking…")}</LiveBadge>
                ) : tailscale.installed ? (
                  <LiveBadge tone="on">{L("Tailscale installato", "Tailscale installed")}</LiveBadge>
                ) : (
                  <LiveBadge tone="off">{L("Tailscale non installato", "Tailscale not installed")}</LiveBadge>
                )}
                {tailscale?.backendState && <span className="qv-onboarding-mono">{tailscale.backendState}</span>}
              </div>

              <div className="qv-onboarding-actions">
                <GhostButton
                  tone="accent"
                  disabled={busyNow || tailscale?.canInstall === false}
                  onClick={() => void run("install")}
                >
                  {busy === "install" ? L("Installo…", "Installing…") : L("Installa Tailscale", "Install Tailscale")}
                </GhostButton>
                <GhostButton onClick={() => onOpenURL("https://tailscale.com/download/mac")}>
                  {L("Scarica dal sito", "Download from the site")}
                </GhostButton>
              </div>

              <div className="qv-onboarding-note">
                <span className="qv-onboarding-note-title">{L("Come funziona sul telefono", "How it works on your phone")}</span>
                <p>
                  {L(
                    "Con Tailscale Funnel (passo 2) ti basta Tailscale sul Mac e apri il link HTTPS dal browser del telefono. Se invece preferisci una rete privata solo tua, installa Tailscale anche sul telefono con lo stesso account gratuito.",
                    "With Tailscale Funnel (step 2) you only need Tailscale on your Mac and open the HTTPS link in your phone's browser. If you prefer a private tailnet, install Tailscale on your phone too using the same free account.",
                  )}
                </p>
              </div>

              {failed && (
                <p className="qv-onboarding-error" role="alert">
                  {L("Qualcosa non è andato. Riprova o installa dal sito.", "Something went wrong. Try again or install from the site.")}
                </p>
              )}
            </>
          )}

          {step === 1 && (
            <>
              <p className="qv-onboarding-text">
                {L(
                  "Accedi con lo stesso account su Mac e telefono (il piano gratuito basta), poi attivo il tunnel HTTPS che rende QuotaVault raggiungibile dal telefono.",
                  "Sign in with the same account on Mac and phone (the free plan is enough), then enable the HTTPS tunnel that makes QuotaVault reachable from your phone.",
                )}
              </p>

              <div className="qv-onboarding-status-row">
                <LiveBadge
                  tone={
                    !tailscale?.backendState
                      ? "wait"
                      : tailscale.backendState === "Running"
                        ? "on"
                        : tailscale.backendState === "NeedsLogin"
                          ? "wait"
                          : "off"
                  }
                >
                  {tailscale?.backendState || L("Stato sconosciuto", "Unknown state")}
                </LiveBadge>
                <LiveBadge tone={funnelReady ? "on" : "off"}>
                  {funnelReady ? L("Accesso telefono pronto", "Phone access ready") : L("Accesso telefono non attivo", "Phone access not active")}
                </LiveBadge>
              </div>

              <div className="qv-onboarding-actions">
                <GhostButton tone="accent" disabled={busyNow} onClick={() => void run("connect")}>
                  {busy === "connect" ? L("Apro il browser…", "Opening browser…") : L("Accedi a Tailscale", "Sign in to Tailscale")}
                </GhostButton>
                <GhostButton tone="accent" disabled={busyNow} onClick={() => void run("funnel")}>
                  {busy === "funnel" ? L("Attivo…", "Enabling…") : L("Attiva accesso telefono", "Enable phone access")}
                </GhostButton>
              </div>

              {tailscale?.pendingURL && (
                <div className="qv-onboarding-note">
                  <span className="qv-onboarding-note-title">{L("Conferma nel browser", "Confirm in the browser")}</span>
                  <p>
                    {L(
                      "Tailscale ha aperto (o chiede di aprire) una pagina di conferma.",
                      "Tailscale opened (or asks to open) a confirmation page.",
                    )}
                  </p>
                  <GhostButton onClick={() => onOpenURL(tailscale.pendingURL as string)}>
                    {L("Apri la pagina", "Open the page")}
                  </GhostButton>
                </div>
              )}

              <div className="qv-onboarding-note">
                <span className="qv-onboarding-note-title">{L("Stesso account", "Same account")}</span>
                <p>
                  {L(
                    "Mac e telefono devono usare lo stesso account Tailscale. Sei sulla rete di casa? Va bene comunque: funziona anche fuori.",
                    "Mac and phone must use the same Tailscale account. On your home network? That's fine too: it works outside as well.",
                  )}
                </p>
              </div>

              {failed && (
                <p className="qv-onboarding-error" role="alert">
                  {L("Operazione non riuscita. Riprova tra qualche secondo.", "Operation failed. Try again in a few seconds.")}
                </p>
              )}
            </>
          )}

          {step === 2 && (
            <>
              <p className="qv-onboarding-text">
                {L(
                  "QuotaVault gira sul Mac: se il Mac va in stop, il telefono non riesce a raggiungerlo e la pagina non si carica più. Per usarlo dal telefono devi lasciare il Mac acceso, anche con il display spento.",
                  "QuotaVault runs on your Mac: if the Mac sleeps, the phone cannot reach it and the page stops loading. To use it from your phone, leave the Mac running, even with the display off.",
                )}
              </p>

              <div className="qv-onboarding-option">
                <div className="qv-onboarding-option-head">
                  <span className="qv-onboarding-option-tag">A</span>
                  <span className="qv-onboarding-option-title">Amphetamine</span>
                </div>
                <p>
                  {L(
                    "App gratuita dell'App Store che impedisce al Mac di andare in stop finché la tieni attiva.",
                    "Free App Store app that keeps the Mac from sleeping while it is active.",
                  )}
                </p>
                <GhostButton onClick={() => onOpenURL("https://apps.apple.com/app/amphetamine/id937984704")}>
                  {L("Apri App Store", "Open App Store")}
                </GhostButton>
              </div>

              <div className="qv-onboarding-option">
                <div className="qv-onboarding-option-head">
                  <span className="qv-onboarding-option-tag">B</span>
                  <span className="qv-onboarding-option-title">{L("Impostazioni di Sistema", "System Settings")}</span>
                </div>
                <p>
                  {L(
                    "Vai in Impostazioni di Sistema → Batteria (o Risparmio energia) e attiva «Impedisci lo stop automatico quando il display è spento» quando è collegato alla corrente.",
                    "Go to System Settings → Battery (or Energy Saver) and enable “Prevent automatic sleeping when the display is off” while plugged in.",
                  )}
                </p>
              </div>

              <div className="qv-onboarding-note is-tip">
                <span className="qv-onboarding-note-title">{L("Consiglio", "Tip")}</span>
                <p>
                  {L(
                    "Se lo usi solo a casa, va bene anche tenere il Mac collegato alla corrente. Se invece esci spesso, Amphetamine è la scelta più comoda.",
                    "If you only use it at home, keeping the Mac plugged in is enough. If you are often away, Amphetamine is the handiest choice.",
                  )}
                </p>
              </div>
            </>
          )}

          {step === 3 && (
            <>
              <p className="qv-onboarding-text">
                {L(
                  "Inquadra il codice con il telefono (o apri l'indirizzo) e salva la pagina sulla Home: si aprirà come un'app.",
                  "Scan the code with your phone (or open the address) and save the page to your Home Screen: it will open like an app.",
                )}
              </p>

              {tailscale?.qrDataURL && funnelReady ? (
                <div className="qv-onboarding-qr">
                  <img src={tailscale.qrDataURL} alt={L("Codice QR per aprire QuotaVault sul telefono", "QR code to open QuotaVault on your phone")} width={164} height={164} />
                </div>
              ) : (
                <div className="qv-onboarding-note">
                  <span className="qv-onboarding-note-title">{L("Codice QR in arrivo", "QR code coming")}</span>
                  <p>
                    {L(
                      "Comparirà qui appena l'accesso dal telefono è attivo (passo 2). Puoi comunque usare l'indirizzo qui sotto.",
                      "It will appear here as soon as phone access is active (step 2). You can still use the address below.",
                    )}
                  </p>
                </div>
              )}

              <div className="qv-onboarding-field">
                <span className="qv-ai-field-label">{L("Indirizzo", "Address")}</span>
                {phoneURL ? (
                  <div className="qv-onboarding-code">
                    <code>{phoneURL}</code>
                    <div className="qv-onboarding-code-actions">
                      <button type="button" onClick={() => void copy(phoneURL)}>
                        {copied === phoneURL ? L("Copiato", "Copied") : L("Copia", "Copy")}
                      </button>
                      <button type="button" onClick={() => onOpenURL(phoneURL)}>
                        {L("Apri", "Open")}
                      </button>
                    </div>
                  </div>
                ) : (
                  <p className="qv-ai-meta">{L("Non ancora disponibile.", "Not available yet.")}</p>
                )}
              </div>

              <div className="qv-onboarding-field">
                <span className="qv-ai-field-label">{L("Chiave di accesso", "Access key")}</span>
                {accessKey ? (
                  <div className="qv-onboarding-code">
                    <code>{accessKey}</code>
                    <div className="qv-onboarding-code-actions">
                      <button type="button" onClick={() => void copy(accessKey)}>
                        {copied === accessKey ? L("Copiato", "Copied") : L("Copia", "Copy")}
                      </button>
                    </div>
                  </div>
                ) : (
                  <p className="qv-ai-meta">{L("Non ancora disponibile.", "Not available yet.")}</p>
                )}
                <p className="qv-ai-meta">
                  {L("Serve per il primo accesso dal telefono.", "Needed for the first sign-in from your phone.")}
                </p>
              </div>

              <div className="qv-onboarding-note">
                <span className="qv-onboarding-note-title">{L("Salva sulla Home", "Save to Home Screen")}</span>
                <ul className="qv-onboarding-list">
                  <li>
                    <strong>iPhone / iPad (Safari):</strong>{" "}
                    {L("Condividi → Aggiungi alla schermata Home.", "Share → Add to Home Screen.")}
                  </li>
                  <li>
                    <strong>Android (Chrome):</strong>{" "}
                    {L("Menu ⋮ → Aggiungi a schermata Home.", "Menu ⋮ → Add to Home screen.")}
                  </li>
                </ul>
              </div>

              <div className="qv-onboarding-note is-tip">
                <span className="qv-onboarding-note-title">{L("Face ID / Touch ID", "Face ID / Touch ID")}</span>
                <p>
                  {L(
                    "Dopo il primo accesso, tocca l'icona impronta nella pagina: attiverai Face ID (iPhone) o Touch ID (Mac/Android) per i prossimi ingressi.",
                    "After the first sign-in, tap the fingerprint icon on the page: you will enable Face ID (iPhone) or Touch ID (Mac/Android) for next time.",
                  )}
                </p>
              </div>
            </>
          )}

          {step === 4 && (
            <>
              <p className="qv-onboarding-text">
                {L("I problemi più comuni, con la soluzione:", "The most common problems, with the fix:")}
              </p>

              <details className="qv-onboarding-details">
                <summary>{L("1. Il telefono non carica la pagina", "1. The phone cannot load the page")}</summary>
                <p>
                  {L(
                    "Verifica che il Mac non sia in stop (passo 3) e che QuotaVault sia avviato. Se il Mac è sveglio e l'app è aperta, riprova dal telefono.",
                    "Check that the Mac is not asleep (step 3) and that QuotaVault is running. If the Mac is awake and the app is open, try again from the phone.",
                  )}
                </p>
              </details>

              <details className="qv-onboarding-details">
                <summary>{L("2. Tailscale è scollegato o Funnel non parte", "2. Tailscale is disconnected or Funnel won't start")}</summary>
                <p>
                  {L(
                    "Vai in Impostazioni → Generali e usa «Riavvia procedura»: rifà login e tunnel da capo.",
                    "Go to Settings → General and use “Restart procedure”: it redoes sign-in and the tunnel from scratch.",
                  )}
                </p>
              </details>

              <details className="qv-onboarding-details">
                <summary>{L("3. Face ID / Touch ID non appare", "3. Face ID / Touch ID doesn't appear")}</summary>
                <p>
                  {L(
                    "Apri l'indirizzo HTTPS .ts.net (non l'IP numerico), entra prima con la chiave, poi tocca l'icona impronta nella pagina.",
                    "Open the HTTPS .ts.net address (not the numeric IP), sign in with the key first, then tap the fingerprint icon on the page.",
                  )}
                </p>
              </details>

              <details className="qv-onboarding-details">
                <summary>{L("4. macOS blocca l'app alla prima apertura", "4. macOS blocks the app on first launch")}</summary>
                <p>
                  {L(
                    "L'app non ha firma Apple: fai tasto destro su QuotaVault.app → Apri. Oppure Impostazioni di Sistema → Privacy e sicurezza → Apri comunque.",
                    "The app has no Apple signature: right-click QuotaVault.app → Open. Or System Settings → Privacy & Security → Open Anyway.",
                  )}
                </p>
              </details>

              <details className="qv-onboarding-details">
                <summary>{L("5. Alternativa avanzata", "5. Advanced alternative")}</summary>
                <p>
                  {L(
                    "Cloudflare Tunnel + Cloudflare Access: utile se non vuoi usare Tailscale, ma richiede un account Cloudflare e un dominio.",
                    "Cloudflare Tunnel + Cloudflare Access: handy if you don't want Tailscale, but it needs a Cloudflare account and a domain.",
                  )}
                </p>
              </details>
            </>
          )}
        </div>

        <footer className="qv-onboarding-foot">
          <GhostButton disabled={step === 0} onClick={() => setStep((value) => Math.max(0, value - 1))}>
            {L("Indietro", "Back")}
          </GhostButton>
          <div className="qv-onboarding-foot-right">
            <button type="button" className="qv-onboarding-skip" onClick={onComplete}>
              {L("Salta", "Skip")}
            </button>
            {step < TOTAL_STEPS - 1 ? (
              <GhostButton tone="accent" onClick={() => setStep((value) => Math.min(TOTAL_STEPS - 1, value + 1))}>
                {L("Avanti", "Next")}
              </GhostButton>
            ) : (
              <GhostButton tone="accent" onClick={onComplete}>
                {L("Fine", "Done")}
              </GhostButton>
            )}
          </div>
        </footer>
      </div>
    </div>
  );
}

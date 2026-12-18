// Static, bilingual catalog of every searchable settings destination.
//
// The search engine (settingsSearch.ts) is metadata-first: it scores titles,
// keywords, sections and semantic concept tags before falling back to fuzzy
// matching. Keeping the catalog data-only makes it cheap to index and easy to
// extend when a new settings row is added to SettingsView.

export type SettingsTabId = "general" | "providers" | "wallet" | "ai" | "alerts" | "about";

export interface BilingualText {
  it: string;
  en: string;
}

export interface SettingsSearchEntry {
  /** Stable DOM/scroll anchor used by SettingsView to reveal the row. */
  anchorId: string;
  tab: SettingsTabId;
  /** Group heading the row lives under, in both languages. */
  section: BilingualText;
  title: BilingualText;
  /** One beginner-friendly sentence explaining what the row does. */
  description: BilingualText;
  /** Free-form searchable words (IT and EN mixed is fine). */
  keywords: string[];
  /** Semantic concept keys resolved through CONCEPT_SYNONYMS in settingsSearch. */
  concepts: string[];
}

export function SettingsTabLabel(tab: SettingsTabId, isItalian: boolean): string {
  switch (tab) {
    case "general":
      return isItalian ? "Generale" : "General";
    case "providers":
      return isItalian ? "Provider" : "Providers";
    case "wallet":
      return isItalian ? "Portafoglio" : "Wallet";
    case "ai":
      return isItalian ? "Assistente AI" : "AI Assistant";
    case "alerts":
      return isItalian ? "Avvisi" : "Alerts";
    case "about":
      return isItalian ? "Informazioni" : "About";
  }
}

export const SETTINGS_CATALOG: SettingsSearchEntry[] = [
  // ── General ────────────────────────────────────────────────────────────────
  {
    anchorId: "general.display",
    tab: "general",
    section: { it: "Display e lingua", en: "Display & Language" },
    title: { it: "Display e lingua", en: "Display & Language" },
    description: {
      it: "Scegli la lingua dell'interfaccia, il formato di data e ora, il tema e quanto compatta deve essere la vista.",
      en: "Choose the interface language, date and time format, theme, and how compact the view should look.",
    },
    keywords: ["display", "schermo", "interfaccia", "interface", "aspetto", "appearance", "layout", "lingua", "language", "tema", "theme"],
    concepts: ["display", "language", "theme", "datetime"],
  },
  {
    anchorId: "general.language",
    tab: "general",
    section: { it: "Display e lingua", en: "Display & Language" },
    title: { it: "Lingua", en: "Language" },
    description: {
      it: "Cambia la lingua dell'app: menu, etichette e testi si aggiornano subito.",
      en: "Change the app language: menus, labels and text update right away.",
    },
    keywords: ["language", "lingua", "lingue", "languages", "locale", "italiano", "italian", "inglese", "english", "traduzione", "translation", "idioma"],
    concepts: ["language"],
  },
  {
    anchorId: "general.datetime",
    tab: "general",
    section: { it: "Display e lingua", en: "Display & Language" },
    title: { it: "Formato data e ora", en: "Date & time format" },
    description: {
      it: "Scegli come mostrare date e orari, ad esempio 12 o 24 ore e con o senza il giorno della settimana.",
      en: "Choose how dates and times are shown, for example 12 or 24 hour clock, with or without the weekday.",
    },
    keywords: ["date", "data", "time", "ora", "formato", "format", "12h", "24h", "orologio", "clock", "fuso orario", "timezone", "giorno", "day"],
    concepts: ["datetime"],
  },
  {
    anchorId: "general.theme",
    tab: "general",
    section: { it: "Display e lingua", en: "Display & Language" },
    title: { it: "Tema", en: "Theme" },
    description: {
      it: "Passa dal tema chiaro a quello scuro, oppure segui automaticamente l'aspetto di sistema.",
      en: "Switch between light and dark, or follow the system appearance automatically.",
    },
    keywords: ["theme", "tema", "dark", "scuro", "light", "chiaro", "system", "sistema", "appearance", "aspetto", "colore", "color", "contrasto"],
    concepts: ["theme", "display"],
  },
  {
    anchorId: "general.displayMode",
    tab: "general",
    section: { it: "Display e lingua", en: "Display & Language" },
    title: { it: "Modalità vista", en: "Display mode" },
    description: {
      it: "Scegli quanto grande deve essere il widget: Normale, Compatto o Nano.",
      en: "Choose how large the widget is: Normal, Compact or Nano.",
    },
    keywords: ["display mode", "modalità vista", "modalita", "normal", "normale", "compact", "compatto", "nano", "mini", "tiny", "size", "dimensione", "view", "vista", "layout"],
    concepts: ["displayMode", "display"],
  },
  {
    anchorId: "general.barStyle",
    tab: "general",
    section: { it: "Display e lingua", en: "Display & Language" },
    title: { it: "Stile barre e anelli", en: "Bar style" },
    description: {
      it: "Scegli se il consumo è mostrato con barre, anelli o indicatori circolari.",
      en: "Choose whether usage is drawn with bars, rings or circular gauges.",
    },
    keywords: ["bar", "bars", "barre", "ring", "rings", "anello", "anelli", "gauge", "meter", "progress", "stile", "style", "grafico", "chart"],
    concepts: ["barStyle", "display"],
  },
  {
    anchorId: "general.behavior",
    tab: "general",
    section: { it: "Comportamento generale", en: "General behavior" },
    title: { it: "Comportamento generale", en: "General behavior" },
    description: {
      it: "Le opzioni su come l'app si aggiorna e si avvia: intervallo, avvio automatico e barra dei menu.",
      en: "Options for how the app refreshes and starts: interval, launch at login and menu bar.",
    },
    keywords: ["behavior", "comportamento", "generale", "general", "opzioni", "options", "impostazioni", "preferenze", "preferences"],
    concepts: ["behavior"],
  },
  {
    anchorId: "general.refresh",
    tab: "general",
    section: { it: "Comportamento generale", en: "General behavior" },
    title: { it: "Frequenza aggiornamento", en: "Refresh interval" },
    description: {
      it: "Ogni quanto l'app controlla i nuovi consumi dei provider, in secondi o minuti.",
      en: "How often the app checks providers for new usage, in seconds or minutes.",
    },
    keywords: ["refresh", "aggiornamento", "aggiorna", "intervallo", "interval", "frequenza", "frequency", "secondi", "seconds", "minuti", "minutes", "velocità", "velocita", "rate", "polling", "sync", "sincronizza"],
    concepts: ["refresh", "behavior"],
  },
  {
    anchorId: "general.launchAtLogin",
    tab: "general",
    section: { it: "Comportamento generale", en: "General behavior" },
    title: { it: "Avvio automatico", en: "Launch at login" },
    description: {
      it: "Apre QuotaVault da solo quando accendi il Mac o fai il login.",
      en: "Opens QuotaVault automatically when you turn on the Mac or log in.",
    },
    keywords: ["launch at login", "avvio automatico", "startup", "start", "login", "avvio", "autostart", "boot", "accensione", "all'avvio", "login item"],
    concepts: ["startup", "behavior"],
  },
  {
    anchorId: "general.menubar",
    tab: "general",
    section: { it: "Comportamento generale", en: "General behavior" },
    title: { it: "Barra dei menu", en: "Menu bar" },
    description: {
      it: "Mostra o nascondi l'icona nella barra dei menu del Mac.",
      en: "Show or hide the icon in the macOS menu bar.",
    },
    keywords: ["menu bar", "menubar", "barra dei menu", "tray", "system tray", "icona", "icon", "dock", "taskbar"],
    concepts: ["menubar", "display"],
  },
  {
    anchorId: "general.pace",
    tab: "general",
    section: { it: "Comportamento generale", en: "General behavior" },
    title: { it: "Ritmo di consumo", en: "Usage pace" },
    description: {
      it: "Stima locale di quanto velocemente stai consumando la quota e di quando finirà. Non usa l'AI.",
      en: "A local estimate of how fast you are burning quota and when it will run out. No AI involved.",
    },
    keywords: ["pace", "ritmo", "velocità", "velocita", "previsione", "forecast", "estimate", "stima", "quando finisce", "esaurisce", "burn rate", "consumo", "reset", "tempo rimanente", "time left"],
    concepts: ["pace"],
  },
  {
    anchorId: "general.remote",
    tab: "general",
    section: { it: "Comportamento generale", en: "General behavior" },
    title: { it: "Web remoto e telefono", en: "Mobile & Remote Web" },
    description: {
      it: "Apri QuotaVault dal telefono o dal browser con Tailscale, un codice QR o l'indirizzo di rete.",
      en: "Open QuotaVault from your phone or browser using Tailscale, a QR code or the network address.",
    },
    keywords: ["mobile", "telefono", "phone", "cellulare", "iphone", "ipad", "tailscale", "tailnet", "remote", "remoto", "qr", "qr code", "web", "browser", "accesso remoto", "rete", "network", "funnel", "vpn"],
    concepts: ["mobile", "remote", "network"],
  },
  {
    anchorId: "general.onboarding",
    tab: "general",
    section: { it: "Comportamento generale", en: "General behavior" },
    title: { it: "Guida iniziale", en: "Setup guide" },
    description: {
      it: "Riapri il tour guidato che spiega i primi passi per configurare l'app.",
      en: "Reopen the guided tour that explains the first steps to set up the app.",
    },
    keywords: ["setup", "guida", "guide", "onboarding", "tutorial", "tour", "benvenuto", "welcome", "primi passi", "first steps", "iniziare", "wizard"],
    concepts: ["onboarding", "guide"],
  },

  // ── Providers ──────────────────────────────────────────────────────────────
  {
    anchorId: "providers.usage",
    tab: "providers",
    section: { it: "Provider e account", en: "Provider Display & Accounts" },
    title: { it: "Visualizzazione provider e account", en: "Provider display & accounts" },
    description: {
      it: "Scegli quali provider mostrare e gestisci più account Claude o Codex insieme.",
      en: "Choose which providers to show and manage multiple Claude or Codex accounts side by side.",
    },
    keywords: ["provider", "providers", "account", "accounts", "claude", "codex", "multipli", "multiple", "display", "visualizzazione", "mostra", "show"],
    concepts: ["providers", "usage"],
  },
  {
    anchorId: "providers.order",
    tab: "providers",
    section: { it: "Provider e account", en: "Provider Display & Accounts" },
    title: { it: "Ordine dei provider", en: "Provider order" },
    description: {
      it: "Trascina i provider per decidere in che ordine compaiono nel widget.",
      en: "Drag providers to decide the order they appear in the widget.",
    },
    keywords: ["order", "ordine", "reorder", "riordina", "drag", "trascina", "sort", "priorità", "priority", "posizione", "position", "sposta", "move"],
    concepts: ["order", "providers"],
  },
  {
    anchorId: "providers.connections",
    tab: "providers",
    section: { it: "Connessioni", en: "Connections" },
    title: { it: "Connessioni", en: "Connections" },
    description: {
      it: "Collega i tuoi strumenti con CLI, accesso Auth, OAuth o SSO.",
      en: "Connect your tools using the CLI, Auth login, OAuth or SSO.",
    },
    keywords: ["connections", "connessioni", "connect", "collega", "cli", "auth", "oauth", "sso", "login", "accesso", "sign in", "token", "credenziali", "credentials"],
    concepts: ["connection", "auth", "oauth", "providers"],
  },
  {
    anchorId: "providers.conn.claude",
    tab: "providers",
    section: { it: "Connessioni", en: "Connections" },
    title: { it: "Claude", en: "Claude" },
    description: {
      it: "Collega Claude (Anthropic) con il login OAuth o la CLI.",
      en: "Connect Claude (Anthropic) with the OAuth login or the CLI.",
    },
    keywords: ["claude", "anthropic", "connection", "connessione", "oauth", "login", "cli", "api key"],
    concepts: ["connection", "auth", "oauth", "cli", "providers"],
  },
  {
    anchorId: "providers.conn.codex",
    tab: "providers",
    section: { it: "Connessioni", en: "Connections" },
    title: { it: "Codex / OpenAI", en: "Codex / OpenAI" },
    description: {
      it: "Collega Codex di OpenAI con il login o la CLI.",
      en: "Connect OpenAI Codex with the login or the CLI.",
    },
    keywords: ["codex", "openai", "chatgpt", "gpt", "connection", "connessione", "cli", "login", "oauth", "api key"],
    concepts: ["connection", "auth", "oauth", "cli", "providers"],
  },
  {
    anchorId: "providers.conn.antigravity",
    tab: "providers",
    section: { it: "Connessioni", en: "Connections" },
    title: { it: "Antigravity", en: "Antigravity" },
    description: {
      it: "Collega Antigravity per leggere l'utilizzo di Gemini e Claude.",
      en: "Connect Antigravity to read Gemini and Claude usage.",
    },
    keywords: ["antigravity", "ag", "gemini", "google", "claude", "connection", "connessione", "login"],
    concepts: ["connection", "auth", "providers"],
  },
  {
    anchorId: "providers.conn.grok",
    tab: "providers",
    section: { it: "Connessioni", en: "Connections" },
    title: { it: "Grok / xAI", en: "Grok / xAI" },
    description: {
      it: "Collega Grok di xAI con la chiave API o il login.",
      en: "Connect xAI Grok with the API key or login.",
    },
    keywords: ["grok", "xai", "x.ai", "connection", "connessione", "api key", "login"],
    concepts: ["connection", "auth", "providers"],
  },
  {
    anchorId: "providers.conn.opencode",
    tab: "providers",
    section: { it: "Connessioni", en: "Connections" },
    title: { it: "OpenCode", en: "OpenCode" },
    description: {
      it: "Collega OpenCode per includere i suoi consumi nel riepilogo.",
      en: "Connect OpenCode to include its usage in the summary.",
    },
    keywords: ["opencode", "connection", "connessione", "cli", "login", "api key"],
    concepts: ["connection", "auth", "cli", "providers"],
  },
  {
    anchorId: "providers.conn.tokenharbor",
    tab: "providers",
    section: { it: "Connessioni", en: "Connections" },
    title: { it: "Token Harbor", en: "Token Harbor" },
    description: {
      it: "Collega Token Harbor con la sua chiave API.",
      en: "Connect Token Harbor with its API key.",
    },
    keywords: ["token harbor", "tokenharbor", "connection", "connessione", "api key", "login"],
    concepts: ["connection", "auth", "providers"],
  },
  {
    anchorId: "providers.conn.sideren",
    tab: "providers",
    section: { it: "Connessioni", en: "Connections" },
    title: { it: "Sideren", en: "Sideren" },
    description: {
      it: "Collega Sideren per leggere i suoi consumi.",
      en: "Connect Sideren to read its usage.",
    },
    keywords: ["sideren", "connection", "connessione", "api key", "login"],
    concepts: ["connection", "auth", "providers"],
  },
  {
    anchorId: "providers.conn.opendesign",
    tab: "providers",
    section: { it: "Connessioni", en: "Connections" },
    title: { it: "OpenDesign", en: "OpenDesign" },
    description: {
      it: "Collega OpenDesign per leggere i suoi consumi.",
      en: "Connect OpenDesign to read its usage.",
    },
    keywords: ["opendesign", "connection", "connessione", "api key", "login"],
    concepts: ["connection", "auth", "providers"],
  },
  {
    anchorId: "providers.conn.bedrock",
    tab: "providers",
    section: { it: "Connessioni", en: "Connections" },
    title: { it: "AWS Bedrock", en: "AWS Bedrock" },
    description: {
      it: "Collega AWS Bedrock con SSO, CLI, OAuth o Bearer token e controlla il budget del cloud.",
      en: "Connect AWS Bedrock with SSO, CLI, OAuth or a Bearer token and watch your cloud budget.",
    },
    keywords: ["aws", "amazon", "bedrock", "sso", "cli", "oauth", "bearer token", "budget", "budgets", "cloud", "regione", "region", "credenziali", "credentials"],
    concepts: ["connection", "auth", "oauth", "cloud", "aws", "budget", "money", "providers"],
  },
  {
    anchorId: "providers.conn.vertex",
    tab: "providers",
    section: { it: "Connessioni", en: "Connections" },
    title: { it: "Google Vertex AI", en: "Google Vertex AI" },
    description: {
      it: "Collega Google Vertex AI con gcloud, ADC o OAuth, scegliendo regione e progetto GCP.",
      en: "Connect Google Vertex AI with gcloud, ADC or OAuth, choosing the region and GCP project.",
    },
    keywords: ["google", "google cloud", "gcp", "gemini", "vertex", "vertex ai", "gcloud", "adc", "application default credentials", "oauth", "cloud", "progetto", "project", "regione", "region"],
    concepts: ["connection", "auth", "oauth", "cloud", "google", "providers"],
  },
  {
    anchorId: "providers.colors",
    tab: "providers",
    section: { it: "Aspetto", en: "Appearance" },
    title: { it: "Colori dei provider", en: "Provider colors" },
    description: {
      it: "Personalizza il colore di ogni provider nella palette del widget.",
      en: "Customize each provider's color in the widget palette.",
    },
    keywords: ["colors", "colori", "palette", "colore", "color", "swatch", "personalizza", "customize", "tema", "theme"],
    concepts: ["display", "theme", "providers"],
  },

  // ── Wallet ─────────────────────────────────────────────────────────────────
  {
    anchorId: "wallet.section",
    tab: "wallet",
    section: { it: "Portafoglio", en: "Wallet" },
    title: { it: "Portafoglio", en: "Wallet" },
    description: {
      it: "Tieni insieme saldi, crediti API e informazioni di fatturazione dei servizi che usi.",
      en: "Keep balances, API credits and billing information for the services you use in one place.",
    },
    keywords: ["wallet", "portafoglio", "api", "saldo", "saldi", "balance", "balances", "credito", "crediti", "credits", "fatturazione", "billing", "spesa", "spend", "soldi", "money", "costi", "budget", "prezzo", "price"],
    concepts: ["wallet", "money", "billing", "credits", "budget"],
  },
  {
    anchorId: "wallet.add",
    tab: "wallet",
    section: { it: "Portafoglio", en: "Wallet" },
    title: { it: "Aggiungi chiave API", en: "Add API key" },
    description: {
      it: "Inserisci una nuova chiave, ad esempio OpenRouter, DeepSeek, AWS o Google Cloud.",
      en: "Add a new key, for example OpenRouter, DeepSeek, AWS or Google Cloud.",
    },
    keywords: ["add", "aggiungi", "api key", "chiave api", "openrouter", "deepseek", "aws", "google cloud", "new key", "nuova chiave", "inserisci", "connect", "collega"],
    concepts: ["wallet", "apikey", "providers"],
  },
  {
    anchorId: "wallet.list",
    tab: "wallet",
    section: { it: "Portafoglio", en: "Wallet" },
    title: { it: "Chiavi salvate, saldi e auto-riparazione AI", en: "Saved keys, balances & AI self-healing" },
    description: {
      it: "Rivedi le chiavi salvate con i loro saldi: l'AI può proporre un saldo o riparare un valore mancante.",
      en: "Review saved keys with their balances: AI can suggest a balance or repair a missing value.",
    },
    keywords: ["saved keys", "chiavi salvate", "saldi", "balances", "auto healing", "auto-riparazione", "repair", "ripara", "proposta saldo", "suggested balance", "estrai saldo", "extract balance", "entries", "voci", "elimina", "delete"],
    concepts: ["wallet", "balance", "ai", "credits"],
  },
  {
    anchorId: "wallet.biometric",
    tab: "wallet",
    section: { it: "Sicurezza", en: "Security" },
    title: { it: "Sicurezza del portafoglio", en: "Vault security" },
    description: {
      it: "Proteggi le chiavi con Touch ID, Keychain e la crittografia del Mac.",
      en: "Protect your keys with Touch ID, Keychain and Mac encryption.",
    },
    keywords: ["touch id", "touchid", "keychain", "portachiavi", "biometric", "biometria", "sicurezza", "security", "crittografia", "encryption", "impronta", "fingerprint", "password", "lock", "blocca", "vault"],
    concepts: ["wallet", "security", "biometric", "keychain", "privacy"],
  },

  // ── AI ─────────────────────────────────────────────────────────────────────
  {
    anchorId: "ai.toggle",
    tab: "ai",
    section: { it: "Assistente AI", en: "AI Assistant" },
    title: { it: "Attiva assistente AI", en: "Enable AI Assistant" },
    description: {
      it: "Attiva le funzioni AI opzionali. È disattivato di default: senza AI l'app funziona lo stesso.",
      en: "Turn on the optional AI features. It is off by default: the app works fine without AI.",
    },
    keywords: ["ai", "enable", "abilita", "attiva", "toggle", "assistente", "assistant", "optional", "opzionale", "off", "disattiva", "default"],
    concepts: ["ai"],
  },
  {
    anchorId: "ai.level.free",
    tab: "ai",
    section: { it: "Livelli AI", en: "AI levels" },
    title: { it: "Provider AI gratuiti", en: "Free AI providers" },
    description: {
      it: "Usa provider gratuiti come Groq, Google Gemini, OpenRouter, Mistral o Cerebras.",
      en: "Use free providers such as Groq, Google Gemini, OpenRouter, Mistral or Cerebras.",
    },
    keywords: ["free", "gratis", "gratuito", "groq", "gemini", "google", "openrouter", "mistral", "cerebras", "level", "livello", "providers"],
    concepts: ["ai", "aiFree", "providers"],
  },
  {
    anchorId: "ai.level.vault",
    tab: "ai",
    section: { it: "Livelli AI", en: "AI levels" },
    title: { it: "Chiavi del portafoglio (BYOK)", en: "Vault BYOK keys" },
    description: {
      it: "Riusa una chiave già salvata nel Portafoglio invece di inserirne una nuova.",
      en: "Reuse a key already saved in the Wallet instead of adding a new one.",
    },
    keywords: ["vault", "portafoglio", "byok", "bring your own key", "chiave", "key", "wallet", "usa una chiave", "use wallet key"],
    concepts: ["ai", "aiVault", "wallet", "apikey"],
  },
  {
    anchorId: "ai.level.local",
    tab: "ai",
    section: { it: "Livelli AI", en: "AI levels" },
    title: { it: "CLI locale e Ollama", en: "Local CLI & Ollama" },
    description: {
      it: "Esegui l'AI sul tuo Mac con Claude CLI, Codex CLI o Ollama: funziona anche offline.",
      en: "Run AI on your Mac with Claude CLI, Codex CLI or Ollama: it works offline too.",
    },
    keywords: ["local", "locale", "offline", "claude cli", "codex cli", "ollama", "llama", "on device", "sul dispositivo", "privacy", "no cloud"],
    concepts: ["ai", "aiLocal", "cli"],
  },
  {
    anchorId: "ai.level.cloud",
    tab: "ai",
    section: { it: "Livelli AI", en: "AI levels" },
    title: { it: "AI cloud enterprise", en: "Enterprise Cloud AI" },
    description: {
      it: "Usa AWS Bedrock o Google Vertex AI scegliendo regione e progetto GCP.",
      en: "Use AWS Bedrock or Google Vertex AI, choosing the region and GCP project.",
    },
    keywords: ["cloud", "aws", "bedrock", "google", "vertex", "gcp", "project", "progetto", "region", "regione", "enterprise"],
    concepts: ["ai", "aiCloud", "cloud", "aws", "google"],
  },
  {
    anchorId: "ai.model",
    tab: "ai",
    section: { it: "Assistente AI", en: "AI Assistant" },
    title: { it: "Selettore modello", en: "Model selector" },
    description: {
      it: "Scegli il modello AI da usare e verifica che la connessione funzioni con un test.",
      en: "Pick the AI model to use and check the connection works with a test.",
    },
    keywords: ["model", "modello", "selector", "selettore", "scegli", "choose", "test", "verifica", "connection", "connessione", "prova", "gpt", "claude"],
    concepts: ["ai", "model"],
  },
  {
    anchorId: "ai.privacy",
    tab: "ai",
    section: { it: "Privacy", en: "Privacy" },
    title: { it: "Sanificazione locale e privacy", en: "Local sanitization & privacy" },
    description: {
      it: "Maschera i segreti e i dati sensibili prima che qualsiasi testo venga inviato all'AI.",
      en: "Mask secrets and sensitive data before any text is sent to the AI.",
    },
    keywords: ["privacy", "sanitization", "sanificazione", "mask", "mascheramento", "redact", "redazione", "secret", "segreti", "sensitive", "sensibile", "token", "password", "local", "locale"],
    concepts: ["ai", "privacy", "security", "sanitization"],
  },

  // ── Alerts ─────────────────────────────────────────────────────────────────
  {
    anchorId: "alerts.section",
    tab: "alerts",
    section: { it: "Avvisi", en: "Alerts" },
    title: { it: "Avvisi di utilizzo", en: "Usage alerts" },
    description: {
      it: "Ricevi un avviso quando il consumo di un provider si avvicina al limite.",
      en: "Get a warning when a provider's usage gets close to the limit.",
    },
    keywords: ["alerts", "avvisi", "notifiche", "notifications", "warning", "consumo", "usage", "notifica", "allarme"],
    concepts: ["alerts", "notifications"],
  },
  {
    anchorId: "alerts.threshold",
    tab: "alerts",
    section: { it: "Avvisi", en: "Alerts" },
    title: { it: "Soglia di avviso", en: "Alert threshold" },
    description: {
      it: "Imposta la percentuale oltre la quale compare l'avviso di quota quasi esaurita.",
      en: "Set the percentage above which the almost-out-of-quota warning appears.",
    },
    keywords: ["threshold", "soglia", "percentuale", "percentage", "limit", "limite", "warning", "danger", "pericolo", "quasi esaurito", "almost empty", "low", "basso"],
    concepts: ["alerts", "threshold"],
  },
  {
    anchorId: "alerts.notifications",
    tab: "alerts",
    section: { it: "Avvisi", en: "Alerts" },
    title: { it: "Notifiche di sistema", en: "Desktop notifications" },
    description: {
      it: "Mostra le notifiche native di macOS quando scatta un avviso.",
      en: "Show native macOS notifications when an alert fires.",
    },
    keywords: ["notifications", "notifiche", "desktop", "sistema", "system", "macos", "banner", "popup", "avviso"],
    concepts: ["alerts", "notifications"],
  },

  // ── About ──────────────────────────────────────────────────────────────────
  {
    anchorId: "about.version",
    tab: "about",
    section: { it: "Informazioni", en: "About" },
    title: { it: "Versione e aggiornamenti", en: "Version & updates" },
    description: {
      it: "Controlla la versione installata e cerca se è disponibile un aggiornamento.",
      en: "Check the installed version and look for an available update.",
    },
    keywords: ["version", "versione", "update", "aggiornamento", "aggiorna", "check", "cerca", "about", "info", "build", "release"],
    concepts: ["about", "version", "updates"],
  },
  {
    anchorId: "about.guide",
    tab: "about",
    section: { it: "Informazioni", en: "About" },
    title: { it: "Guida di benvenuto", en: "Welcome guide" },
    description: {
      it: "Riapri la guida introduttiva in 5 passaggi in qualsiasi momento.",
      en: "Reopen the 5-step introduction guide at any time.",
    },
    keywords: ["welcome", "benvenuto", "guide", "guida", "onboarding", "tutorial", "5 step", "passaggi", "riapri", "reopen", "intro"],
    concepts: ["about", "guide", "onboarding"],
  },
  {
    anchorId: "about.credits",
    tab: "about",
    section: { it: "Informazioni", en: "About" },
    title: { it: "Crediti e licenza", en: "Credits & license" },
    description: {
      it: "I crediti a QuotaDock e le note sulla licenza MIT.",
      en: "Credits to QuotaDock and the notes about the MIT license.",
    },
    keywords: ["credits", "crediti", "license", "licenza", "mit", "thanks", "ringraziamenti", "author", "autore", "quotadock", "open source"],
    concepts: ["about", "credits", "license"],
  },
  {
    anchorId: "about.quit",
    tab: "about",
    section: { it: "Informazioni", en: "About" },
    title: { it: "Esci da QuotaVault", en: "Quit QuotaVault" },
    description: {
      it: "Chiude completamente l'app.",
      en: "Fully closes the app.",
    },
    keywords: ["quit", "esci", "exit", "close", "chiudi", "terminate", "spegni", "shutdown"],
    concepts: ["about", "quit"],
  },
];

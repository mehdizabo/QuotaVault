// Metadata-first settings search with bilingual semantic expansion and
// typo tolerance. No dependencies: everything runs locally over the catalog.

import {
  SETTINGS_CATALOG,
  SettingsTabLabel,
  type SettingsSearchEntry,
  type SettingsTabId,
} from "./settingsCatalog";

export interface DynamicSearchItem {
  /** Unique id for React keys (wallet entries, provider labels, ...). */
  id: string;
  title: string;
  subtitle?: string;
  tab?: SettingsTabId;
  section?: string;
  description?: string;
  keywords?: string[];
  concepts?: string[];
  /** Settings row revealed when the item is chosen. */
  anchorId?: string;
}

export type SettingsMatchKind = "title" | "keyword" | "section" | "concept" | "fuzzy" | "description";

export interface SettingsSearchHit {
  anchorId: string;
  tab: SettingsTabId;
  /** Localized title. */
  title: string;
  /** Localized group heading. */
  section: string;
  /** Localized beginner-friendly explanation. */
  description: string;
  score: number;
  matchedVia: SettingsMatchKind;
  /** Present when the hit came from dynamicItems. */
  dynamic?: DynamicSearchItem;
}

// ── Text folding ─────────────────────────────────────────────────────────────

/** Lowercase, strip accents and punctuation: "velocità" === "velocita". */
function foldText(value: string): string {
  return value
    .normalize("NFD")
    .replace(/[\u0300-\u036f]/g, "")
    .toLowerCase()
    .replace(/[’'`]/g, "")
    .replace(/[^a-z0-9]+/g, " ")
    .trim();
}

function words(value: string): string[] {
  const folded = foldText(value);
  return folded ? folded.split(" ") : [];
}

const STOPWORDS = new Set([
  "il", "lo", "la", "i", "gli", "le", "un", "uno", "una",
  "di", "da", "del", "dello", "della", "dei", "degli", "delle",
  "in", "con", "su", "per", "tra", "fra", "e", "ed", "o", "od",
  "a", "ad", "al", "allo", "alla", "ai", "agli", "alle",
  "che", "chi", "cui", "non", "più", "piu", "si", "mi", "ci", "vi", "è",
  "quando", "dove", "come", "cosa",
  "the", "a", "an", "of", "to", "on", "with", "for", "and", "or", "is",
  "it", "my", "i", "how", "do", "does", "can", "when", "where", "what",
  "this", "that",
  "settings", "setting", "impostazioni",
]);

function queryTokens(query: string): string[] {
  const all = words(query);
  const meaningful = all.filter((token) => !STOPWORDS.has(token));
  return meaningful.length ? meaningful : all;
}

// ── Semantic concept synonyms (bidirectional IT ↔ EN) ───────────────────────

const CONCEPT_SYNONYMS: Record<string, string[]> = {
  money: ["money", "cost", "costs", "price", "prices", "spend", "spending", "soldi", "denaro", "costo", "costi", "spesa", "spese", "prezzo", "prezzi", "euro", "dollari", "dollars", "eur", "usd", "quanto costa", "how much"],
  billing: ["billing", "fatturazione", "fattura", "fatture", "invoice", "invoices", "payment", "pagamento", "pagare", "pay", "subscription", "abbonamento", "plan", "piano", "rinnovo", "renewal"],
  credits: ["credits", "credito", "crediti", "credit", "saldo", "saldi", "balance", "balances", "ricarica", "top up", "rimanente", "remaining", "quota", "tokens", "token rimasti"],
  budget: ["budget", "limite", "limit", "spending cap", "cap", "tetto", "massimo", "max"],
  wallet: ["wallet", "portafoglio", "chiavi", "keys", "api key", "chiave api", "byok"],
  oauth: ["oauth", "sso", "login", "log in", "sign in", "accesso", "accedi", "autenticazione", "authentication", "auth", "autorizzazione", "authorization", "token", "bearer", "session", "sessione"],
  cloud: ["cloud", "nuvola", "remote server", "server remoto", "enterprise", "datacenter", "data center", "hosted", "ospitato"],
  google: ["google", "gcp", "google cloud", "gemini", "gcloud", "vertex", "bigquery", "alphabet"],
  aws: ["aws", "amazon", "bedrock", "s3", "iam", "aws sso", "amazon web services"],
  alerts: ["alert", "alerts", "avviso", "avvisi", "allarme", "allarmi", "warning", "warnings", "notifica", "notifiche", "notification", "notifications", "attenzione", "attention"],
  threshold: ["threshold", "soglia", "percentuale", "percentage", "percent", "quasi esaurito", "almost empty", "running low", "in esaurimento", "danger", "pericolo", "critico", "critical"],
  mobile: ["mobile", "telefono", "phone", "cellulare", "iphone", "ipad", "smartphone", "android", "qr", "qr code", "scansiona", "scan"],
  remote: ["remote", "remoto", "remota", "distanza", "web", "browser", "http", "localhost", "indirizzo", "address", "ip", "tailscale", "tailnet", "vpn", "funnel", "porta", "port"],
  network: ["network", "rete", "wifi", "lan", "connessione di rete", "offline", "online"],
  pace: ["pace", "ritmo", "velocita", "velocity", "speed", "burn rate", "burn", "consumo", "consumption", "previsione", "forecast", "estimate", "stima", "proiezione", "projection", "quando finisce", "when does it end", "finisce", "ends", "esaurisce", "runs out", "reset", "ripristino", "riparte", "tempo rimanente", "time left", "quanto dura", "how long"],
  theme: ["theme", "tema", "dark", "scuro", "light", "chiaro", "system", "sistema", "appearance", "aspetto", "colore", "colori", "color", "colors", "palette", "contrasto", "contrast"],
  privacy: ["privacy", "riservatezza", "sicurezza", "security", "secure", "protezione", "protection", "keychain", "portachiavi", "touch id", "touchid", "touch", "biometric", "biometria", "impronta", "fingerprint", "password", "crittografia", "encryption", "encrypted", "cifrato", "sanitize", "sanitization", "sanificazione", "mask", "masking", "mascheramento", "redact", "redaction", "redazione", "secret", "secrets", "segreti", "sensibile", "sensitive"],
  language: ["language", "lingua", "lingue", "languages", "locale", "localization", "localizzazione", "traduzione", "translation", "translate", "italiano", "italian", "english", "inglese", "idioma", "parla"],
  datetime: ["date", "data", "time", "ora", "orologio", "clock", "format", "formato", "12h", "24h", "timezone", "fuso", "giorno", "day", "mese", "month"],
  refresh: ["refresh", "aggiorna", "aggiornamento", "update", "intervallo", "interval", "frequenza", "frequency", "poll", "polling", "sync", "sincronizza", "secondi", "seconds", "minuti", "minutes", "rate", "velocita aggiornamento"],
  startup: ["startup", "start", "avvio", "autostart", "launch", "login item", "avvio automatico", "boot", "accensione", "all'avvio"],
  menubar: ["menu bar", "menubar", "barra dei menu", "tray", "system tray", "icona", "icon", "dock", "taskbar", "barra"],
  display: ["display", "schermo", "screen", "interfaccia", "interface", "ui", "layout", "aspetto", "appearance", "vista", "view", "modalita", "mode"],
  displayMode: ["display mode", "modalita vista", "normal", "normale", "compact", "compatto", "nano", "mini", "tiny", "piccolo", "grande", "big", "size", "dimensione"],
  barStyle: ["bar", "bars", "barre", "ring", "rings", "anello", "anelli", "gauge", "meter", "progress", "stile", "style", "grafico", "chart"],
  ai: ["ai", "assistente", "assistant", "intelligenza artificiale", "artificial intelligence", "llm", "model", "modello", "gpt", "claude", "gemini", "chatbot", "machine learning"],
  model: ["model", "modello", "selector", "selettore", "scegli", "choose", "test", "prova", "verifica", "check", "connessione", "connection"],
  cli: ["cli", "command line", "terminale", "terminal", "shell", "comando", "command"],
  guide: ["guide", "guida", "tutorial", "onboarding", "tour", "benvenuto", "welcome", "aiuto", "help", "come fare", "how to", "intro", "introduzione"],
  version: ["version", "versione", "update", "aggiornamento", "aggiorna", "upgrade", "build", "release", "changelog", "info"],
  quit: ["quit", "esci", "exit", "close", "chiudi", "terminate", "spegni", "shutdown", "kill"],
  onboarding: ["onboarding", "setup", "configurazione", "primo avvio", "first run", "iniziare", "wizard", "guida iniziale", "benvenuto", "welcome"],
  notifications: ["notification", "notifications", "notifica", "notifiche", "desktop notification", "banner", "popup", "macos", "sistema"],
  providers: ["provider", "providers", "servizio", "servizi", "service", "services", "integrazione", "integration"],
  connection: ["connection", "connessione", "connetti", "connect", "collega", "link", "collegamento", "setup", "configura"],
  order: ["order", "ordine", "reorder", "riordina", "sort", "drag", "trascina", "sposta", "move", "priorita", "priority", "posizione", "position"],
  usage: ["usage", "utilizzo", "consumo", "uso", "quota", "limite", "limit", "percentuale", "percent", "utils"],
};

const WORD_CONCEPTS = new Map<string, Set<string>>();
const PHRASE_CONCEPTS: Array<{ phrase: string; concept: string }> = [];

for (const [concept, synonyms] of Object.entries(CONCEPT_SYNONYMS)) {
  for (const synonym of synonyms) {
    const folded = foldText(synonym);
    if (!folded) continue;
    if (folded.includes(" ")) {
      PHRASE_CONCEPTS.push({ phrase: folded, concept });
    } else {
      let set = WORD_CONCEPTS.get(folded);
      if (!set) {
        set = new Set<string>();
        WORD_CONCEPTS.set(folded, set);
      }
      set.add(concept);
    }
  }
}

const EMPTY_CONCEPTS = new Set<string>();

function conceptsForToken(token: string): Set<string> {
  return WORD_CONCEPTS.get(token) ?? EMPTY_CONCEPTS;
}

function conceptsForQuery(normalizedQuery: string): Set<string> {
  const found = new Set<string>();
  if (!normalizedQuery) return found;
  for (const { phrase, concept } of PHRASE_CONCEPTS) {
    if (normalizedQuery === phrase || normalizedQuery.includes(phrase)) found.add(concept);
  }
  return found;
}

// ── Typo tolerance: trigram similarity + bounded Levenshtein ────────────────

function trigrams(value: string): Set<string> {
  const padded = `  ${value} `;
  const set = new Set<string>();
  for (let i = 0; i < padded.length - 2; i++) set.add(padded.slice(i, i + 3));
  return set;
}

function diceCoefficient(a: string, b: string): number {
  if (a === b) return 1;
  const ta = trigrams(a);
  const tb = trigrams(b);
  if (!ta.size || !tb.size) return 0;
  let shared = 0;
  for (const trigram of ta) if (tb.has(trigram)) shared++;
  return (2 * shared) / (ta.size + tb.size);
}

/** Levenshtein distance with early exit once it exceeds max. */
function boundedLevenshtein(a: string, b: string, max: number): number {
  if (Math.abs(a.length - b.length) > max) return max + 1;
  let previous: number[] = new Array(b.length + 1);
  for (let j = 0; j <= b.length; j++) previous[j] = j;
  for (let i = 1; i <= a.length; i++) {
    const current: number[] = [i];
    let rowMin = i;
    for (let j = 1; j <= b.length; j++) {
      const cost = a[i - 1] === b[j - 1] ? 0 : 1;
      current[j] = Math.min(previous[j] + 1, current[j - 1] + 1, previous[j - 1] + cost);
      if (current[j] < rowMin) rowMin = current[j];
    }
    if (rowMin > max) return max + 1;
    previous = current;
  }
  return previous[b.length];
}

function maxTypoDistance(word: string): number {
  if (word.length >= 9) return 2;
  if (word.length >= 5) return 1;
  return 0;
}

// ── Indexed entries ─────────────────────────────────────────────────────────

interface IndexedEntry {
  anchorId: string;
  tab: SettingsTabId;
  titleIt: string;
  titleEn: string;
  sectionIt: string;
  sectionEn: string;
  descIt: string;
  descEn: string;
  titleWords: string[];
  sectionWords: string[];
  descWords: string[];
  keywordFolded: string[];
  keywordWords: string[];
  conceptKeys: Set<string>;
  fuzzyWords: string[];
  raw?: SettingsSearchEntry;
  dynamic?: DynamicSearchItem;
}

function uniqueWords(values: string[]): string[] {
  return Array.from(new Set(values.flatMap(words)));
}

function indexCatalogEntry(entry: SettingsSearchEntry): IndexedEntry {
  const titleIt = foldText(entry.title.it);
  const titleEn = foldText(entry.title.en);
  const sectionIt = foldText(entry.section.it);
  const sectionEn = foldText(entry.section.en);
  const descIt = foldText(entry.description.it);
  const descEn = foldText(entry.description.en);
  const keywordFolded = entry.keywords.map(foldText).filter(Boolean);
  const titleWords = uniqueWords([entry.title.it, entry.title.en]);
  const sectionWords = uniqueWords([entry.section.it, entry.section.en]);
  const keywordWords = uniqueWords(entry.keywords);

  return {
    anchorId: entry.anchorId,
    tab: entry.tab,
    titleIt,
    titleEn,
    sectionIt,
    sectionEn,
    descIt,
    descEn,
    titleWords,
    sectionWords,
    descWords: uniqueWords([entry.description.it, entry.description.en]),
    keywordFolded,
    keywordWords,
    conceptKeys: new Set(entry.concepts),
    fuzzyWords: Array.from(new Set([...titleWords, ...keywordWords, ...sectionWords])),
    raw: entry,
  };
}

function indexDynamicItem(item: DynamicSearchItem, isItalian: boolean): IndexedEntry {
  const tab = item.tab ?? "wallet";
  const title = foldText(item.title);
  const section = foldText(item.section ?? SettingsTabLabel(tab, isItalian));
  const description = foldText([item.subtitle, item.description].filter(Boolean).join(" "));
  const keywords = [...(item.keywords ?? []), item.title, SettingsTabLabel(tab, true), SettingsTabLabel(tab, false), item.anchorId ?? ""];
  const keywordFolded = keywords.map(foldText).filter(Boolean);
  const titleWords = uniqueWords([item.title]);
  const sectionWords = uniqueWords([section]);
  const keywordWords = uniqueWords(keywords);

  return {
    anchorId: item.anchorId ?? `dynamic.${item.id}`,
    tab,
    titleIt: title,
    titleEn: title,
    sectionIt: section,
    sectionEn: section,
    descIt: description,
    descEn: description,
    titleWords,
    sectionWords,
    descWords: uniqueWords([description]),
    keywordFolded,
    keywordWords,
    conceptKeys: new Set(item.concepts ?? []),
    fuzzyWords: Array.from(new Set([...titleWords, ...keywordWords, ...sectionWords])),
    dynamic: item,
  };
}

const CATALOG_INDEX: IndexedEntry[] = SETTINGS_CATALOG.map(indexCatalogEntry);

// ── Scoring ────────────────────────────────────────────────────────────────

const KIND_PRIORITY: SettingsMatchKind[] = ["title", "keyword", "section", "concept", "fuzzy", "description"];

interface TokenMatch {
  score: number;
  kind: SettingsMatchKind;
}

function bestFuzzyMatch(entry: IndexedEntry, token: string): number {
  const allowed = maxTypoDistance(token);
  let best = 0;
  for (const candidate of entry.fuzzyWords) {
    if (candidate.length < 4 || Math.abs(candidate.length - token.length) > allowed) continue;
    const distance = boundedLevenshtein(token, candidate, allowed);
    if (distance <= allowed) {
      // A near-miss on a title word is far more meaningful than on a section word.
      const base = entry.titleWords.includes(candidate) ? 55 : entry.keywordWords.includes(candidate) ? 45 : 35;
      best = Math.max(best, base);
      continue;
    }
    if (diceCoefficient(token, candidate) >= 0.62) best = Math.max(best, 30);
  }
  return best;
}

function matchToken(entry: IndexedEntry, token: string): TokenMatch | null {
  let best: TokenMatch | null = null;
  const consider = (score: number, kind: SettingsMatchKind) => {
    if (!best || score > best.score) best = { score, kind };
  };

  if (entry.titleIt === token || entry.titleEn === token) consider(220, "title");
  else if (entry.titleWords.includes(token)) consider(160, "title");
  else if (token.length >= 3 && (entry.titleIt.includes(token) || entry.titleEn.includes(token))) consider(95, "title");

  if (entry.keywordWords.includes(token)) consider(130, "keyword");
  else if (token.length >= 3 && entry.keywordFolded.some((keyword) => keyword.includes(token))) consider(60, "keyword");

  if (entry.sectionWords.includes(token)) consider(45, "section");

  const concepts = conceptsForToken(token);
  if (concepts.size) {
    let shared = 0;
    for (const concept of concepts) if (entry.conceptKeys.has(concept)) shared++;
    if (shared > 0) consider(75 * Math.min(shared, 3), "concept");
  }

  if (entry.descWords.includes(token)) consider(22, "description");
  else if (token.length >= 4 && (entry.descIt.includes(token) || entry.descEn.includes(token))) consider(14, "description");

  if (!best && token.length >= 4) {
    const fuzzy = bestFuzzyMatch(entry, token);
    if (fuzzy > 0) consider(fuzzy, "fuzzy");
  }

  return best;
}

function rankKind(kind: SettingsMatchKind): number {
  const index = KIND_PRIORITY.indexOf(kind);
  return index < 0 ? KIND_PRIORITY.length : index;
}

const TAB_ORDER: SettingsTabId[] = ["general", "providers", "wallet", "ai", "alerts", "about"];

function scoreEntry(entry: IndexedEntry, normalizedQuery: string, tokens: string[]): { score: number; kind: SettingsMatchKind } | null {
  let score = 0;
  let bestKind: SettingsMatchKind | null = null;

  if (entry.titleIt === normalizedQuery || entry.titleEn === normalizedQuery) score += 1000;
  else if (entry.titleIt.startsWith(normalizedQuery) || entry.titleEn.startsWith(normalizedQuery)) score += 500;

  if (entry.keywordFolded.includes(normalizedQuery)) score += 900;
  if (entry.sectionIt === normalizedQuery || entry.sectionEn === normalizedQuery) score += 350;

  const phraseConcepts = conceptsForQuery(normalizedQuery);
  if (phraseConcepts.size) {
    for (const concept of phraseConcepts) {
      if (entry.conceptKeys.has(concept)) {
        score += 60;
        if (!bestKind) bestKind = "concept";
      }
    }
  }

  for (const token of tokens) {
    const match = matchToken(entry, token);
    if (!match) return null; // every meaningful token must match somewhere
    score += match.score;
    if (!bestKind || rankKind(match.kind) < rankKind(bestKind)) bestKind = match.kind;
  }

  if (!bestKind) bestKind = "description";
  return { score, kind: bestKind };
}

// ── Public API ─────────────────────────────────────────────────────────────

export function searchSettings(
  query: string,
  opts: { isItalian: boolean; dynamicItems?: DynamicSearchItem[]; limit?: number },
): SettingsSearchHit[] {
  const normalizedQuery = foldText(query);
  if (!normalizedQuery) return [];

  const tokens = queryTokens(query);
  const limit = Math.max(1, opts.limit ?? 12);
  const isItalian = opts.isItalian;

  const entries: IndexedEntry[] = [
    ...CATALOG_INDEX,
    ...(opts.dynamicItems ?? []).map((item) => indexDynamicItem(item, isItalian)),
  ];

  const scored: Array<{ entry: IndexedEntry; score: number; kind: SettingsMatchKind }> = [];
  for (const entry of entries) {
    const result = scoreEntry(entry, normalizedQuery, tokens);
    if (result) scored.push({ entry, score: result.score, kind: result.kind });
  }

  scored.sort((a, b) => {
    if (b.score !== a.score) return b.score - a.score;
    const tabDelta = TAB_ORDER.indexOf(a.entry.tab) - TAB_ORDER.indexOf(b.entry.tab);
    if (tabDelta !== 0) return tabDelta;
    return a.entry.anchorId.localeCompare(b.entry.anchorId);
  });

  return scored.slice(0, limit).map(({ entry, score, kind }) => {
    const dynamic = entry.dynamic;
    const raw = entry.raw;
    return {
      anchorId: entry.anchorId,
      tab: entry.tab,
      title: dynamic
        ? dynamic.title
        : raw
          ? isItalian
            ? raw.title.it
            : raw.title.en
          : isItalian
            ? entry.titleIt
            : entry.titleEn,
      section: dynamic
        ? dynamic.section ?? SettingsTabLabel(entry.tab, isItalian)
        : raw
          ? isItalian
            ? raw.section.it
            : raw.section.en
          : isItalian
            ? entry.sectionIt
            : entry.sectionEn,
      description: dynamic
        ? dynamic.subtitle ?? dynamic.description ?? ""
        : raw
          ? isItalian
            ? raw.description.it
            : raw.description.en
          : isItalian
            ? entry.descIt
            : entry.descEn,
      score,
      matchedVia: kind,
      dynamic,
    };
  });
}

// ── Highlighting ───────────────────────────────────────────────────────────

/** Folds text while remembering where every folded character came from. */
function foldWithMap(text: string): { folded: string; map: number[] } {
  let folded = "";
  const map: number[] = [];
  let index = 0;
  for (const char of text) {
    const base = char
      .normalize("NFD")
      .replace(/[\u0300-\u036f]/g, "")
      .toLowerCase();
    if (/^[a-z0-9]+$/.test(base)) {
      for (let i = 0; i < base.length; i++) {
        folded += base[i];
        map.push(index);
      }
    } else if (base !== "") {
      folded += " ";
      map.push(index);
    }
    index += char.length;
  }
  return { folded, map };
}

export function highlightMatches(text: string, query: string): Array<{ text: string; match: boolean }> {
  const tokens = queryTokens(query).filter((token) => token.length > 0);
  if (!text || tokens.length === 0) return [{ text, match: false }];

  const { folded, map } = foldWithMap(text);
  const ranges: Array<[number, number]> = [];

  // Longest tokens first so "touch id" wins over "touch".
  for (const token of [...tokens].sort((a, b) => b.length - a.length)) {
    let from = 0;
    while (from <= folded.length - token.length) {
      const at = folded.indexOf(token, from);
      if (at < 0) break;
      const start = map[at];
      const end = map[at + token.length - 1] + 1;
      ranges.push([start, Math.max(end, start + 1)]);
      from = at + token.length;
    }
  }

  if (ranges.length === 0) return [{ text, match: false }];

  ranges.sort((a, b) => a[0] - b[0]);
  const merged: Array<[number, number]> = [];
  for (const range of ranges) {
    const last = merged[merged.length - 1];
    if (last && range[0] <= last[1]) last[1] = Math.max(last[1], range[1]);
    else merged.push([range[0], range[1]]);
  }

  const segments: Array<{ text: string; match: boolean }> = [];
  let cursor = 0;
  for (const [start, end] of merged) {
    if (start > cursor) segments.push({ text: text.slice(cursor, start), match: false });
    segments.push({ text: text.slice(start, end), match: true });
    cursor = end;
  }
  if (cursor < text.length) segments.push({ text: text.slice(cursor), match: false });
  return segments.length ? segments : [{ text, match: false }];
}

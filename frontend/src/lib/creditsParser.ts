/**
 * Zero-dependency, bilingual (IT/EN) parser for pasted cloud-billing credit
 * tables (Google Cloud Billing -> Credits, AWS Billing -> Credits).
 *
 * Handles tab-separated table copies, "one cell per line" Safari/Chrome pastes,
 * European vs US decimal separators and both "€ 500,00" and "$1,234.56" styles.
 */

export interface ParsedCreditItem {
  name: string;
  amount: number;
  currency: string;
  originalAmount?: number;
  status?: string;
}

export interface CreditsParseResult {
  total: number;
  currency: string;
  items: ParsedCreditItem[];
  skippedCount: number;
  mixedCurrencies: boolean;
  source: "gcp-credits" | "aws-credits" | "generic-credits";
}

type CurrencyHint = "gcp" | "aws" | "auto";

interface MoneyToken {
  amount: number;
  currency: string | null;
}

interface RawRecord {
  name: string;
  status?: string;
  moneys: MoneyToken[];
  /** index in `moneys` of the cell explicitly labeled as the remaining value */
  remainingIndex?: number;
  /** index in `moneys` of the cell explicitly labeled as the original value */
  originalIndex?: number;
}

interface HeaderMap {
  nameIdx?: number;
  statusIdx?: number;
  remainingIdx?: number;
  originalIdx?: number;
}

/* ------------------------------------------------------------------ */
/* Status / date vocabulary                                            */
/* ------------------------------------------------------------------ */

const SKIP_STATUS =
  /expired|scadut|used|esaurit|depleted|canceled|cancelled|annullat|inactive|inattiv|void|revoked|sospeso/i;

const USED_OR_SPENT_LABEL =
  /quantit[àa]\s+totale\s+utilizzata|importo\s+totale\s+stimato\s+usato|total\s+(?:amount\s+)?used|estimated\s+(?:amount\s+)?used|amount\s+used|credit(?:s)?\s+used|totale\s+utilizzat[oi]|totale\s+usat[oi]/i;

// Official full-page summary labels (e.g. AWS Credits "Riepilogo" / "Summary"),
// ordered by freshness: estimated remaining (updated ~24h) beats invoiced available.
const OFFICIAL_SUMMARY_ESTIMATED =
  /^(?:importo\s+totale\s+stimato\s+rimanente|totale\s+stimato\s+rimanente|total\s+estimated\s+remaining(?:\s+amount)?|estimated\s+remaining\s+(?:credit|amount|total))$/i;

const OFFICIAL_SUMMARY_AVAILABLE =
  /^(?:total\s+available\s+credit(?:s)?|credito\s+totale\s+disponibile|crediti\s+totali\s+disponibili|total\s+remaining\s+credit(?:s)?|totale\s+crediti\s+rimanenti)$/i;

// Consoles paste statuses as their own line, often with padding (" Disponibile\t"),
// so always test the trimmed text.
const STATUS_WORD =
  /^(active|attivo|attiva|attivi|available|disponibile|in use|in uso|expired|scaduto|scaduta|used|esaurito|esaurita|depleted|canceled|cancelled|annullato|annullata|inactive|inattivo|inattiva|pending|in sospeso)$/i;

function isStatus(text: string): boolean {
  return STATUS_WORD.test(text.trim());
}

// The "Percentuale rimanente" column pasted alone ("92%", "100%"): it is neither
// a name nor a money cell, and it must never end the record being collected.
const PERCENT_ONLY = /^\d{1,3}\s*%$/;

const MONTH_WORD = /^[A-Za-zÀ-ÿ]{3,}$/;

function isDateLike(text: string): boolean {
  const t = text.trim();
  if (!t) return false;
  if (/^\d{4}-\d{2}-\d{2}$/.test(t)) return true; // 2027-06-30
  if (/^\d{1,2}[/.\-]\d{1,2}[/.\-]\d{2,4}$/.test(t)) return true; // 30/06/2027
  if (/^\d{4}$/.test(t)) return true; // bare year
  const parts = t.replace(/,/g, " ").split(/\s+/);
  if (parts.length === 3) {
    // "1 dic 2026" / "Dec 1 2026"
    if (/^\d{1,2}$/.test(parts[0]) && MONTH_WORD.test(parts[1]) && /^\d{4}$/.test(parts[2])) return true;
    if (MONTH_WORD.test(parts[0]) && /^\d{1,2}$/.test(parts[1]) && /^\d{4}$/.test(parts[2])) return true;
  }
  return false;
}

/* ------------------------------------------------------------------ */
/* Currency detection                                                  */
/* ------------------------------------------------------------------ */

function detectCurrency(text: string): string | null {
  const upper = text.toUpperCase();
  if (/US\$|USD/.test(upper)) return "USD";
  if (/CHF/.test(upper)) return "CHF";
  if (/CAD/.test(upper)) return "CAD";
  if (/AUD/.test(upper)) return "AUD";
  if (/CNY|RMB/.test(upper)) return "CNY";
  if (/JPY/.test(upper)) return "JPY";
  if (/€|EUR/.test(upper)) return "EUR";
  if (/£|GBP/.test(upper)) return "GBP";
  if (/¥/.test(upper)) return "CNY";
  if (/\$/.test(upper)) return "USD";
  return null;
}

/* ------------------------------------------------------------------ */
/* Amount parsing (US + European decimals)                             */
/* ------------------------------------------------------------------ */

function parseAmountNumber(input: string): number | null {
  let s = input.replace(/[\s\u00a0]/g, "").replace(/['’‘]/g, "");
  s = s.replace(/[^\d.,-]/g, "");
  if (!/\d/.test(s)) return null;

  let negative = false;
  if (s.startsWith("-")) {
    negative = true;
    s = s.slice(1);
  }
  if (s.endsWith("-")) {
    negative = true;
    s = s.slice(0, -1);
  }
  s = s.replace(/-/g, "");
  if (!s) return null;

  const lastDot = s.lastIndexOf(".");
  const lastComma = s.lastIndexOf(",");
  let decimalSep: "." | "," | null = null;

  if (lastDot !== -1 && lastComma !== -1) {
    // both present: the rightmost one is the decimal separator
    decimalSep = lastDot > lastComma ? "." : ",";
  } else if (lastDot !== -1 || lastComma !== -1) {
    const sep: "." | "," = lastDot !== -1 ? "." : ",";
    const parts = s.split(sep);
    if (parts.length > 2) {
      // "1.234.567" -> thousands, "1.234.56" -> last one decimal
      const allThree = parts.slice(1).every((p) => p.length === 3);
      decimalSep = allThree ? null : sep;
    } else {
      const frac = parts[1] ?? "";
      if (frac.length === 0) decimalSep = null;
      else if (frac.length === 3 && parts[0].length <= 3) decimalSep = null; // "1,234" / "1.234"
      else decimalSep = sep;
    }
  }

  let normalized: string;
  if (decimalSep) {
    const other = decimalSep === "." ? "," : ".";
    const withoutOther = s.split(other).join("");
    const idx = withoutOther.lastIndexOf(decimalSep);
    normalized =
      withoutOther.slice(0, idx).split(decimalSep).join("") + "." + withoutOther.slice(idx + 1);
  } else {
    normalized = s.replace(/[.,]/g, "");
  }

  const value = Number(normalized);
  if (!Number.isFinite(value)) return null;
  return negative ? -value : value;
}

/**
 * Parse a whole cell/token as a money value.
 * `allowPlain` permits a bare, clearly decimal-formatted number (used for a
 * column that was explicitly detected as "Remaining value").
 */
function parseMoneyCell(cell: string, allowPlain = false): MoneyToken | null {
  const text = cell.trim();
  if (!text) return null;
  if (isDateLike(text)) return null;
  if (!/\d/.test(text)) return null;

  const currency = detectCurrency(text);
  let numberPart = text;
  if (currency) {
    numberPart = text.replace(
      /US\$|USD|EUR|GBP|CHF|CAD|AUD|CNY|RMB|JPY|[$€£¥]/gi,
      " ",
    );
  } else if (!allowPlain) {
    return null;
  }

  numberPart = numberPart.replace(/\u00a0/g, " ").trim();
  if (!/\d/.test(numberPart)) return null;
  // only digits, separators and a sign may remain (rejects IDs like 01A2B3-4C5D6E)
  if (!/^[\s\d.,'’‘+-]+$/.test(numberPart)) return null;
  if (!currency && !/[.,]\d{1,2}$/.test(numberPart)) return null; // require a clear decimal

  const amount = parseAmountNumber(numberPart);
  if (amount === null) return null;
  return { amount, currency };
}

/** Find an embedded money value inside a free-text line ("Remaining credits: €276,40"). */
function findMoneyInText(text: string): MoneyToken | null {
  const currency = detectCurrency(text);
  if (!currency) return null;
  if (isDateLike(text)) return null;
  const stripped = text
    .replace(/\b(?:USD|EUR|GBP|CHF|CAD|AUD|CNY|RMB|JPY)\b/gi, " ")
    .replace(/US\$/gi, " ")
    .replace(/[A-Za-zÀ-ÿ]+/g, " ");
  const match = stripped.match(/\d[\d.,'’\s]*/);
  if (!match) return null;
  const amount = parseAmountNumber(match[0]);
  if (amount === null) return null;
  return { amount, currency };
}

const CURRENCY_TOKEN = "(?:[$€£¥]|USD|EUR|GBP|CHF|CAD|AUD|CNY|RMB|JPY)";
const MONEY_THEN_END = new RegExp(`(?:${CURRENCY_TOKEN})\\s*[\\d.,'’\\s]*\\d\\s*$`, "i");
const NUMBER_THEN_CURRENCY_END = new RegExp(`\\d[\\d.,'’]*\\s*(?:${CURRENCY_TOKEN})\\s*$`, "i");

/**
 * True when the line *ends* with a money value ("Remaining credits: €276,40").
 * A credit name may embed an amount in the middle ("Explore AWS: $20 credit"):
 * that is a name, not a one-line summary.
 */
function moneyAtLineEnd(text: string): boolean {
  const t = text.trim();
  return MONEY_THEN_END.test(t) || NUMBER_THEN_CURRENCY_END.test(t);
}

/* ------------------------------------------------------------------ */
/* Table structure                                                     */
/* ------------------------------------------------------------------ */

function splitCells(line: string): string[] | null {
  if (line.includes("\t")) return line.split("\t").map((c) => c.trim());
  if (/\s{2,}/.test(line)) {
    const cells = line
      .split(/\s{2,}/)
      .map((c) => c.trim())
      .filter((c) => c.length > 0);
    if (cells.length >= 2) return cells;
  }
  return null;
}

// "Tipo" labels that share a pasted row with a trailing money cell, e.g.
// "264,00 €\tOccasionale\t" (Valore originale + Tipo) or "$9.11\tRecurring".
const CREDIT_TYPE_WORD =
  /^(occasionale|ricorrente|one[- ]?time|recurring|monthly|mensile|promotional|promozionale|free trial|prova gratuita|grant|sovvenzione)$/i;

/**
 * A row shaped like "money \t type-word(s)" is NOT a new table row: it is the
 * "Valore originale" cell of the credit record already being collected.
 */
function isContinuationRow(cells: string[]): boolean {
  if (cells.length < 2 || !parseMoneyCell(cells[0], false)) return false;
  return cells.slice(1).every((c) => {
    const t = c.trim();
    return !t || CREDIT_TYPE_WORD.test(t);
  });
}

const HEADER_WORD =
  /^(name|nome|credit name|description|descrizione|status|stato|original value|valore originale|original amount|importo originale|remaining value|valore rimanente|amount remaining|residuo|remaining|rimanente|importo residuo|start date|end date|expiration date|data|data di inizio|data di scadenza|credits?)$/i;

function isHeaderRow(cells: string[]): boolean {
  if (cells.length < 2) return false;
  if (cells.some((c) => parseMoneyCell(c, true))) return false;
  const keywords = cells.filter((c) => HEADER_WORD.test(c.trim()));
  return keywords.length >= 2;
}

function parseHeader(cells: string[]): HeaderMap {
  const header: HeaderMap = {};
  cells.forEach((cell, i) => {
    const t = cell.trim();
    if (header.nameIdx == null && /^(name|nome|credit name|description|descrizione)/i.test(t)) {
      header.nameIdx = i;
    }
    if (header.statusIdx == null && /^(status|stato)/i.test(t)) header.statusIdx = i;
    if (
      header.remainingIdx == null &&
      /remaining value|valore rimanente|amount remaining|importo residuo|residuo|remaining|rimanente/i.test(t)
    ) {
      header.remainingIdx = i;
    }
    if (
      header.originalIdx == null &&
      /original value|valore originale|original amount|importo originale|^original$|^originale$/i.test(t)
    ) {
      header.originalIdx = i;
    }
  });
  return header;
}

function parseTableRow(cells: string[], header: HeaderMap | null): RawRecord | null {
  const trimmed = cells.map((c) => c.trim());
  const moneys: MoneyToken[] = [];
  let remainingIndex: number | undefined;
  let originalIndex: number | undefined;

  trimmed.forEach((cell, i) => {
    if (!cell) return;
    const token = parseMoneyCell(cell, header?.remainingIdx === i);
    if (!token) return;
    if (header?.remainingIdx === i) remainingIndex = moneys.length;
    if (header?.originalIdx === i) originalIndex = moneys.length;
    moneys.push(token);
  });

  if (moneys.length === 0) return null;

  let name = header?.nameIdx != null ? trimmed[header.nameIdx] : "";
  if (!name) {
    name =
      trimmed.find(
        (c) => c.length > 0 && !isDateLike(c) && !isStatus(c) && !parseMoneyCell(c, true),
      ) ?? "Credit";
  }
  let status = header?.statusIdx != null ? trimmed[header.statusIdx] : "";
  if (!status) status = trimmed.find((c) => isStatus(c)) ?? "";

  return {
    name,
    status: status || undefined,
    moneys,
    remainingIndex,
    originalIndex,
  };
}

/* ------------------------------------------------------------------ */
/* Record -> item                                                      */
/* ------------------------------------------------------------------ */

function round2(value: number): number {
  return Math.round(value * 100) / 100;
}

function recordToItem(rec: RawRecord, docCurrency: string | null): ParsedCreditItem | null {
  if (rec.moneys.length === 0) return null;

  let remaining: MoneyToken;
  let original: MoneyToken | undefined;

  if (rec.remainingIndex != null && rec.moneys[rec.remainingIndex]) {
    remaining = rec.moneys[rec.remainingIndex];
    if (rec.originalIndex != null && rec.originalIndex !== rec.remainingIndex) {
      original = rec.moneys[rec.originalIndex];
    } else if (rec.moneys.length > 1) {
      original = rec.moneys.find((_, i) => i !== rec.remainingIndex);
    }
  } else if (rec.moneys.length === 1) {
    remaining = rec.moneys[0];
  } else if (rec.moneys.length >= 4) {
    // AWS Credits row layout when pasted one cell per line:
    // [issued, used, available, estimatedUsed, estimatedRemaining] (or 4-col variant).
    // The final money token is the live estimated remaining balance; first is issued.
    original = rec.moneys[0];
    remaining = rec.moneys[rec.moneys.length - 1];
  } else {
    const first = rec.moneys[0];
    const second = rec.moneys[1];
    // Remaining is never larger than the original: keep the smaller one.
    if (second.amount <= first.amount) {
      remaining = second;
      original = first;
    } else {
      remaining = first;
      original = second;
    }
  }

  const currency = remaining.currency ?? docCurrency ?? "USD";
  return {
    name: rec.name,
    amount: round2(remaining.amount),
    currency,
    originalAmount: original ? round2(original.amount) : undefined,
    status: rec.status,
  };
}

/* ------------------------------------------------------------------ */
/* Source detection                                                    */
/* ------------------------------------------------------------------ */

function detectSource(
  raw: string,
  hint: CurrencyHint | undefined,
): CreditsParseResult["source"] {
  if (hint === "gcp") return "gcp-credits";
  if (hint === "aws") return "aws-credits";
  if (/\baws\b|amazon|amount remaining|expiration date/i.test(raw)) return "aws-credits";
  if (/google|gcp|cloud billing|valore rimanente|remaining value/i.test(raw)) return "gcp-credits";
  return "generic-credits";
}

/* ------------------------------------------------------------------ */
/* Official page summary extraction (AWS / GCP full-page paste)        */
/* ------------------------------------------------------------------ */

function extractOfficialSummary(
  lines: string[],
  raw: string,
  hint: CurrencyHint,
): CreditsParseResult | null {
  const nonEmpty = lines.map((l) => l.trim()).filter(Boolean);
  let estimated: { label: string; token: MoneyToken } | null = null;
  let available: { label: string; token: MoneyToken } | null = null;

  for (let i = 0; i < nonEmpty.length; i++) {
    const line = nonEmpty[i];
    const isEst = OFFICIAL_SUMMARY_ESTIMATED.test(line);
    const isAvail = !isEst && OFFICIAL_SUMMARY_AVAILABLE.test(line);
    if (!isEst && !isAvail) continue;

    // Look for the amount on the same line (tab-separated) or immediately following line.
    let token: MoneyToken | null = null;
    const next = nonEmpty[i + 1];
    if (next) token = parseMoneyCell(next, false);
    if (!token) continue;

    if (isEst && !estimated) estimated = { label: line, token };
    if (isAvail && !available) available = { label: line, token };
  }

  const chosen = estimated ?? available;
  if (!chosen || chosen.token.amount <= 0) return null;

  const currency = chosen.token.currency ?? detectCurrency(raw) ?? "USD";
  const amount = round2(chosen.token.amount);
  return {
    total: amount,
    currency,
    items: [
      {
        name: chosen.label,
        amount,
        currency,
        status: "Active",
      },
    ],
    skippedCount: 0,
    mixedCurrencies: false,
    source: detectSource(raw, hint),
  };
}

/* ------------------------------------------------------------------ */
/* Main entry point                                                    */
/* ------------------------------------------------------------------ */

export function parseCloudCreditsText(
  raw: string,
  hint: CurrencyHint = "auto",
): CreditsParseResult | null {
  if (!raw || !raw.trim()) return null;

  const lines = raw.split(/\r?\n/);

  // Full-page pastes from AWS Credits include an official Summary/Riepilogo
  // that already totals all active credits across every page (and distinguishes
  // invoiced vs 24h estimated remaining). Prefer that authoritative single figure.
  const officialSummary = extractOfficialSummary(lines, raw, hint);
  if (officialSummary) return officialSummary;

  const records: RawRecord[] = [];
  let header: HeaderMap | null = null;
  let current: RawRecord | null = null;

  const flush = () => {
    if (current) {
      records.push(current);
      current = null;
    }
  };

  for (const rawLine of lines) {
    const line = rawLine.trim();
    if (!line) continue;

    const cells = splitCells(line);
    if (cells && cells.length >= 2) {
      if (current && isContinuationRow(cells)) {
        // "264,00 €\tOccasionale\t" -> append the original-value cell to the
        // record in progress instead of starting a bogus "Occasionale" row.
        const token = parseMoneyCell(cells[0], false);
        if (token) current.moneys.push(token);
        continue;
      }
      if (isHeaderRow(cells)) {
        flush();
        header = parseHeader(cells);
        continue;
      }
      const rec = parseTableRow(cells, header);
      flush();
      if (rec) records.push(rec);
      continue;
    }

    if (isStatus(line)) {
      if (current) current.status = line;
      continue;
    }
    if (isDateLike(line)) continue;
    if (PERCENT_ONLY.test(line)) continue;

    const pureMoney = parseMoneyCell(line, false);
    if (pureMoney) {
      if (current) {
        current.moneys.push(pureMoney);
      } else {
        records.push({ name: "Credit", moneys: [pureMoney] });
      }
      continue;
    }

    const embedded = findMoneyInText(line);
    if (embedded && moneyAtLineEnd(line)) {
      flush();
      const label = line
        .replace(new RegExp(`[:：]?\\s*[^:：]*$`), "")
        .replace(/[:：\s]+$/, "")
        .trim();
      records.push({ name: label || "Credits", moneys: [embedded] });
      continue;
    }

    // A name / label line. Keep only the closest meaningful label before the
    // first money cell so full-page navigation chrome does not pollute names.
    if (current && current.moneys.length > 0) flush();
    if (/^\d{6,}$/.test(line)) {
      // Bare numeric credit ID (e.g. AWS "10069571407") starts a new record cleanly.
      flush();
      continue;
    }
    if (current) {
      current.name = line;
    } else {
      current = { name: line, moneys: [] };
    }
  }
  flush();

  const docCurrency = detectCurrency(raw);
  const items: ParsedCreditItem[] = [];
  let skippedCount = 0;

  for (const rec of records) {
    if (USED_OR_SPENT_LABEL.test(rec.name)) continue;
    const item = recordToItem(rec, docCurrency);
    if (!item) continue;
    if ((item.status && SKIP_STATUS.test(item.status)) || item.amount <= 0) {
      skippedCount += 1;
      continue;
    }
    items.push(item);
  }

  if (items.length === 0) return null;

  const currencyCounts = new Map<string, number>();
  for (const item of items) {
    currencyCounts.set(item.currency, (currencyCounts.get(item.currency) ?? 0) + 1);
  }
  let dominant = "";
  let best = -1;
  for (const [currency, count] of currencyCounts) {
    if (count > best) {
      best = count;
      dominant = currency;
    }
  }

  let sum = 0;
  for (const item of items) {
    if (item.currency === dominant) sum += item.amount;
  }

  return {
    total: round2(sum),
    currency: dominant,
    items,
    skippedCount,
    mixedCurrencies: currencyCounts.size > 1,
    source: detectSource(raw, hint),
  };
}

/* ------------------------------------------------------------------ */
/* Formatting                                                          */
/* ------------------------------------------------------------------ */

const CURRENCY_SYMBOLS: Record<string, string> = {
  USD: "$",
  EUR: "€",
  GBP: "£",
  JPY: "¥",
  CNY: "¥",
};

export function formatCreditMoney(amount: number, currency: string): string {
  const code = (currency || "USD").toUpperCase();
  const negative = amount < 0;
  const abs = Math.abs(amount);
  const [intPart, fracPart] = abs.toFixed(2).split(".");
  const grouped = intPart.replace(/\B(?=(\d{3})+(?!\d))/g, ",");
  const number = `${grouped}.${fracPart}`;
  const symbol = CURRENCY_SYMBOLS[code];
  const body = symbol ? `${symbol}${number}` : `${code} ${number}`;
  return negative ? `-${body}` : body;
}

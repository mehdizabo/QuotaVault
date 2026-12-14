import en from "./locales/en.json";
import it from "./locales/it.json";

export type LocaleStrings = Record<string, string>;

// The Go backend always sends the active catalog in AppSnapshot.strings. The
// bundled English copy is the safety net for first paint, a missing key, and
// browser-only previews.
export const FALLBACK_STRINGS: LocaleStrings = en as LocaleStrings;

export const MOCK_LOCALES: Record<string, LocaleStrings> = {
  en: en as LocaleStrings,
  it: it as LocaleStrings,
};

export type Translator = (
  key: string,
  fallback?: string,
  ...args: Array<string | number>
) => string;

/** Builds the %s/%d interpolating lookup used by every view. */
export function makeTranslator(strings?: LocaleStrings): Translator {
  return (key, fallback, ...args) => {
    let template = strings?.[key] ?? FALLBACK_STRINGS[key] ?? fallback ?? key;
    let index = 0;
    template = template.replace(/%[sd]/g, () => {
      const value = args[index++];
      return value === undefined || value === null ? "" : String(value);
    });
    return template;
  };
}

const ENDONYMS: Array<[string, string]> = [
  ["de", "Deutsch"],
  ["en", "English"],
  ["es-419", "Español (Latinoamérica)"],
  ["es-ES", "Español (España)"],
  ["fr", "Français"],
  ["id", "Bahasa Indonesia"],
  ["it", "Italiano"],
  ["ja", "日本語"],
  ["ko", "한국어"],
  ["pt-BR", "Português (Brasil)"],
  ["zh-Hans", "简体中文"],
  ["zh-Hant", "繁體中文"],
];

export const FALLBACK_LANGUAGES = ENDONYMS.map(([code, endonym]) => ({
  code,
  endonym,
}));

export const DATE_TIME_FORMATS = [
  "12h-date",
  "12h-date-day",
  "24h-date",
  "24h-date-day",
] as const;

export function dateTimeFormatKey(value: string): string {
  return `datetime.${value.replace(/-/g, "_")}`;
}

/** Full BCP-47 tag for Intl formatting from a QuotaVault locale code. */
export function intlLocale(code: string): string {
  switch (code) {
    case "es-419":
      return "es-419";
    case "es-ES":
      return "es-ES";
    case "pt-BR":
      return "pt-BR";
    case "zh-Hans":
      return "zh-Hans";
    case "zh-Hant":
      return "zh-Hant";
    default:
      return code || "en";
  }
}

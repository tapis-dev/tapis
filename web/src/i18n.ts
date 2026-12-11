import enMessages from "./locales/en.json";
import {
  DEFAULT_LOCALE,
  SUPPORTED_LOCALES,
  getLocaleMeta,
  mergeWithFallback,
  normalizeLocaleTag,
  resolveBrowserLocale,
  type Locale,
  type LocaleMeta,
} from "./lib/i18nCore";

export { DEFAULT_LOCALE, SUPPORTED_LOCALES, getLocaleMeta, normalizeLocaleTag, resolveBrowserLocale };
export type { Locale, LocaleMeta };

/**
 * Authoritative UI dictionary shape derived directly from web/src/locales/en.json.
 * English is the single source of truth for both compile-time types and runtime fallback.
 */
export type UIStrings = typeof enMessages;

const STORAGE_KEY = "tapis_locale";

const LOCALE_LOADERS: Record<Locale, () => Promise<{ default: Record<string, unknown> }>> = {
  en: async () => ({ default: enMessages as unknown as Record<string, unknown> }),
  "zh-CN": () => import("./locales/zh-CN.json") as Promise<{ default: Record<string, unknown> }>,
  ms: () => import("./locales/ms.json") as Promise<{ default: Record<string, unknown> }>,
};

const localeCache: Partial<Record<Locale, UIStrings>> = {
  en: enMessages,
};

/**
 * Returns the cached dictionary for `locale`, or English synchronously if the locale chunk
 * has not finished loading yet. Safe to call in synchronous render paths such as ErrorBoundary.
 */
export function getCachedMessages(locale: Locale): UIStrings {
  return localeCache[locale] ?? enMessages;
}

/**
 * Dynamically loads a locale JSON chunk on demand and merges it with the English fallback chain.
 */
export async function loadLocaleMessages(locale: Locale): Promise<UIStrings> {
  const cached = localeCache[locale];
  if (cached) return cached;

  const loader = LOCALE_LOADERS[locale];
  if (!loader) return enMessages;

  try {
    const mod = await loader();
    const raw = (mod && "default" in mod ? mod.default : mod) as Record<string, unknown>;
    const merged = mergeWithFallback(enMessages as unknown as Record<string, unknown>, raw) as UIStrings;
    localeCache[locale] = merged;
    return merged;
  } catch {
    return enMessages;
  }
}

export function readSavedLocale(): Locale {
  if (typeof window === "undefined") return DEFAULT_LOCALE;
  try {
    const raw = window.localStorage.getItem(STORAGE_KEY);
    if (raw) {
      const normalized = normalizeLocaleTag(raw);
      if (normalized) {
        // Migrate legacy stored values (e.g. "zh" -> "zh-CN") silently.
        if (raw !== normalized) {
          window.localStorage.setItem(STORAGE_KEY, normalized);
        }
        return normalized;
      }
    }
  } catch {
    // Ignore storage errors
  }

  try {
    const navLangs =
      Array.isArray(window.navigator?.languages) && window.navigator.languages.length > 0
        ? window.navigator.languages
        : window.navigator?.language
          ? [window.navigator.language]
          : [];
    return resolveBrowserLocale(navLangs);
  } catch {
    return DEFAULT_LOCALE;
  }
}

export function saveLocale(loc: Locale): void {
  if (typeof window === "undefined") return;
  try {
    window.localStorage.setItem(STORAGE_KEY, loc);
  } catch {
    // Ignore storage errors
  }
}

export function applyDocumentLocale(loc: Locale): void {
  if (typeof document === "undefined") return;
  const meta = getLocaleMeta(loc);
  document.documentElement.lang = meta.code;
  document.documentElement.dir = meta.dir;
}

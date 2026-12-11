export type Locale = "en" | "zh-CN" | "ms";

export interface LocaleMeta {
  code: Locale;
  /** Native language name (autonym). Never use country flags for language labels. */
  autonym: string;
  dir: "ltr" | "rtl";
}

export const DEFAULT_LOCALE: Locale = "en";

export const SUPPORTED_LOCALES: readonly LocaleMeta[] = [
  { code: "en", autonym: "English", dir: "ltr" },
  { code: "zh-CN", autonym: "简体中文", dir: "ltr" },
  { code: "ms", autonym: "Bahasa Melayu", dir: "ltr" },
] as const;

const SUPPORTED_BY_LOWER: Record<string, Locale> = Object.fromEntries(
  SUPPORTED_LOCALES.map((item) => [item.code.toLowerCase(), item.code])
) as Record<string, Locale>;

/**
 * Normalizes a BCP-47 language tag (or legacy saved value such as "zh") into a supported Locale.
 * Returns null if no supported locale matches.
 */
export function normalizeLocaleTag(raw: string | null | undefined): Locale | null {
  if (!raw) return null;
  const cleaned = raw.trim().replace(/_/g, "-").toLowerCase();
  if (!cleaned) return null;

  const exact = SUPPORTED_BY_LOWER[cleaned];
  if (exact) return exact;

  // Match base language or script prefixes (BCP-47 fallback rules).
  if (cleaned === "zh" || cleaned.startsWith("zh-cn") || cleaned.startsWith("zh-sg") || cleaned.startsWith("zh-hans")) {
    return "zh-CN";
  }
  if (cleaned === "ms" || cleaned.startsWith("ms-")) {
    return "ms";
  }
  if (cleaned === "en" || cleaned.startsWith("en-")) {
    return "en";
  }

  return null;
}

/**
 * Resolves the best supported locale from a browser language preference list (e.g. navigator.languages).
 * Falls back to DEFAULT_LOCALE ("en") when none match.
 */
export function resolveBrowserLocale(languages: readonly string[] | null | undefined): Locale {
  if (!languages || languages.length === 0) return DEFAULT_LOCALE;
  for (const tag of languages) {
    const matched = normalizeLocaleTag(tag);
    if (matched) return matched;
  }
  return DEFAULT_LOCALE;
}

export function getLocaleMeta(locale: Locale): LocaleMeta {
  return SUPPORTED_LOCALES.find((item) => item.code === locale) ?? SUPPORTED_LOCALES[0];
}

/**
 * Deeply merges a partial translation object onto the authoritative English dictionary.
 * Missing keys or empty/non-string leaf values automatically fall back to English.
 */
export function mergeWithFallback<T extends Record<string, unknown>>(base: T, override: unknown): T {
  if (!override || typeof override !== "object" || Array.isArray(override)) {
    return base;
  }
  const source = override as Record<string, unknown>;
  const out: Record<string, unknown> = {};

  for (const key of Object.keys(base)) {
    const baseVal = base[key];
    const overrideVal = source[key];

    if (typeof baseVal === "string") {
      out[key] = typeof overrideVal === "string" && overrideVal.trim() !== "" ? overrideVal : baseVal;
    } else if (Array.isArray(baseVal)) {
      if (
        Array.isArray(overrideVal) &&
        overrideVal.length > 0 &&
        overrideVal.every((item) => typeof item === "string" && item.trim() !== "")
      ) {
        out[key] = overrideVal;
      } else {
        out[key] = baseVal;
      }
    } else if (baseVal && typeof baseVal === "object") {
      out[key] = mergeWithFallback(baseVal as Record<string, unknown>, overrideVal);
    } else {
      out[key] = baseVal;
    }
  }

  return out as T;
}

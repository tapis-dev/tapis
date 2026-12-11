import assert from "node:assert/strict";
import test from "node:test";
import {
  DEFAULT_LOCALE,
  SUPPORTED_LOCALES,
  mergeWithFallback,
  normalizeLocaleTag,
  resolveBrowserLocale,
} from "../src/lib/i18nCore.ts";

test("normalizeLocaleTag handles BCP-47 codes, regional subtags, and legacy storage values", () => {
  assert.equal(normalizeLocaleTag("en"), "en");
  assert.equal(normalizeLocaleTag("en-US"), "en");
  assert.equal(normalizeLocaleTag("en_GB"), "en");
  assert.equal(normalizeLocaleTag("zh"), "zh-CN");
  assert.equal(normalizeLocaleTag("zh-CN"), "zh-CN");
  assert.equal(normalizeLocaleTag("zh-SG"), "zh-CN");
  assert.equal(normalizeLocaleTag("zh-Hans-MY"), "zh-CN");
  assert.equal(normalizeLocaleTag("ms"), "ms");
  assert.equal(normalizeLocaleTag("ms-MY"), "ms");
  assert.equal(normalizeLocaleTag("ms_SG"), "ms");
  assert.equal(normalizeLocaleTag("fr-FR"), null);
  assert.equal(normalizeLocaleTag(""), null);
  assert.equal(normalizeLocaleTag(null), null);
});

test("resolveBrowserLocale selects first matching supported preference or falls back to en", () => {
  assert.equal(resolveBrowserLocale(["zh-SG", "en-US"]), "zh-CN");
  assert.equal(resolveBrowserLocale(["fr-FR", "ms-MY", "en"]), "ms");
  assert.equal(resolveBrowserLocale(["de-DE", "ja-JP"]), DEFAULT_LOCALE);
  assert.equal(resolveBrowserLocale([]), DEFAULT_LOCALE);
  assert.equal(resolveBrowserLocale(undefined), DEFAULT_LOCALE);
});

test("mergeWithFallback falls back to English for missing or empty nested keys and drops unknown keys", () => {
  const base = {
    tabs: { workbench: "Review Inbox", settings: "AI Models & Settings" },
    hero: { title: "Drop a document" },
    loading: { tips: ["Tip 1", "Tip 2"] },
  };
  const partial = {
    tabs: { workbench: "审核收件箱", settings: "   ", extra: "ignored" },
    loading: { tips: [] },
    unknownGroup: { foo: "bar" },
  };

  const merged = mergeWithFallback(base, partial);
  assert.deepEqual(merged, {
    tabs: { workbench: "审核收件箱", settings: "AI Models & Settings" },
    hero: { title: "Drop a document" },
    loading: { tips: ["Tip 1", "Tip 2"] },
  });
});

test("SUPPORTED_LOCALES uses native autonyms without country flag emoji", () => {
  const flagRe = /[\u{1F1E6}-\u{1F1FF}]/u;
  assert.ok(SUPPORTED_LOCALES.length >= 3);
  for (const item of SUPPORTED_LOCALES) {
    assert.ok(item.autonym.trim().length > 0);
    assert.equal(flagRe.test(item.autonym), false, `Locale ${item.code} must not use flag emoji`);
  }
});

#!/usr/bin/env node
/**
 * Automated i18n Parity & Placeholder Guardrail for Tapis Studio.
 *
 * Enforces global OSS localization hygiene:
 * 1. web/src/locales/en.json is the authoritative schema (Single Source of Truth).
 * 2. Every locale file in web/src/locales/*.json uses a valid BCP-47 code and matches
 *    SUPPORTED_LOCALES in web/src/lib/i18nCore.ts.
 * 3. Every locale has 100% key-tree parity with en.json (no missing keys, no stale extra keys).
 * 4. Every leaf string is non-empty and preserves interpolation placeholders ({name}, {{x}}, %s, %d).
 */

import fs from "node:fs";
import path from "node:path";
import { fileURLToPath } from "node:url";

const __dirname = path.dirname(fileURLToPath(import.meta.url));
const LOCALES_DIR = path.resolve(__dirname, "../src/locales");
const I18N_CORE_FILE = path.resolve(__dirname, "../src/lib/i18nCore.ts");
const BASE_LOCALE = "en";
const BCP47_RE = /^[a-z]{2,3}(?:-[A-Z][a-z]{3})?(?:-(?:[A-Z]{2}|\d{3}))?$/;
const PLACEHOLDER_RE = /(\{\{[a-zA-Z0-9_]+\}\}|\{[a-zA-Z0-9_]+\}|%[sd])/g;

function flattenStrings(obj, prefix = "", out = new Map()) {
  if (!obj || typeof obj !== "object" || Array.isArray(obj)) {
    return out;
  }
  for (const [k, v] of Object.entries(obj)) {
    const key = prefix ? `${prefix}.${k}` : k;
    if (typeof v === "string" || Array.isArray(v)) {
      out.set(key, v);
    } else if (v && typeof v === "object") {
      flattenStrings(v, key, out);
    } else {
      out.set(key, v);
    }
  }
  return out;
}

function isNonEmptyStringArray(v) {
  return Array.isArray(v) && v.length > 0 && v.every((item) => typeof item === "string" && item.trim() !== "");
}

function extractPlaceholders(str) {
  const matches = str.match(PLACEHOLDER_RE);
  if (!matches) return [];
  return [...matches].sort();
}

function parseRegisteredLocales(source) {
  const blockMatch = source.match(/SUPPORTED_LOCALES[^=]*=\s*\[([\s\S]*?)\]\s*as const/);
  if (!blockMatch) return [];
  const codes = [];
  const codeRe = /\bcode\s*:\s*"([^"]+)"/g;
  let m;
  while ((m = codeRe.exec(blockMatch[1])) !== null) {
    codes.push(m[1]);
  }
  return codes;
}

const errors = [];

if (!fs.existsSync(LOCALES_DIR)) {
  errors.push(`Missing locales directory: ${path.relative(process.cwd(), LOCALES_DIR)}`);
} else {
  const files = fs
    .readdirSync(LOCALES_DIR)
    .filter((f) => f.endsWith(".json"))
    .sort();

  const localeCodes = files.map((f) => f.replace(/\.json$/, ""));
  const basePath = path.join(LOCALES_DIR, `${BASE_LOCALE}.json`);

  if (!fs.existsSync(basePath)) {
    errors.push(`Missing authoritative base locale: web/src/locales/${BASE_LOCALE}.json`);
  } else {
    const baseData = JSON.parse(fs.readFileSync(basePath, "utf8"));
    const baseFlat = flattenStrings(baseData);

    for (const [k, v] of baseFlat.entries()) {
      if (Array.isArray(v)) {
        if (!isNonEmptyStringArray(v)) {
          errors.push(`web/src/locales/${BASE_LOCALE}.json: array key "${k}" must contain non-empty strings.`);
        }
      } else if (typeof v !== "string" || v.trim() === "") {
        errors.push(`web/src/locales/${BASE_LOCALE}.json: key "${k}" must be a non-empty string.`);
      }
    }

    // Verify SUPPORTED_LOCALES registration parity
    if (fs.existsSync(I18N_CORE_FILE)) {
      const coreSrc = fs.readFileSync(I18N_CORE_FILE, "utf8");
      const registered = parseRegisteredLocales(coreSrc);
      for (const code of localeCodes) {
        if (!registered.includes(code)) {
          errors.push(`Locale file "${code}.json" is not registered in SUPPORTED_LOCALES (web/src/lib/i18nCore.ts).`);
        }
      }
      for (const code of registered) {
        if (!localeCodes.includes(code)) {
          errors.push(`SUPPORTED_LOCALES registers "${code}" but web/src/locales/${code}.json does not exist.`);
        }
      }
    }

    // Validate every locale file against en.json
    for (const code of localeCodes) {
      if (!BCP47_RE.test(code)) {
        errors.push(`Locale filename "${code}.json" does not follow BCP-47 format (e.g. en, zh-CN, ms, ja, es).`);
      }
      if (code === BASE_LOCALE) continue;

      const fullPath = path.join(LOCALES_DIR, `${code}.json`);
      let parsed;
      try {
        parsed = JSON.parse(fs.readFileSync(fullPath, "utf8"));
      } catch (err) {
        errors.push(`web/src/locales/${code}.json: invalid JSON (${err.message}).`);
        continue;
      }

      const flat = flattenStrings(parsed);

      for (const [key, baseVal] of baseFlat.entries()) {
        if (!flat.has(key)) {
          errors.push(`web/src/locales/${code}.json: missing key "${key}".`);
          continue;
        }
        const val = flat.get(key);
        if (Array.isArray(baseVal)) {
          if (!isNonEmptyStringArray(val)) {
            errors.push(`web/src/locales/${code}.json: key "${key}" must be a non-empty string array.`);
          }
          continue;
        }
        if (typeof val !== "string" || val.trim() === "") {
          errors.push(`web/src/locales/${code}.json: key "${key}" must be a non-empty string.`);
          continue;
        }
        if (typeof baseVal === "string") {
          const basePh = extractPlaceholders(baseVal);
          const curPh = extractPlaceholders(val);
          if (basePh.join("|") !== curPh.join("|")) {
            errors.push(
              `web/src/locales/${code}.json: placeholder mismatch on "${key}" (expected [${basePh.join(", ")}], got [${curPh.join(", ")}]).`
            );
          }
        }
      }

      for (const key of flat.keys()) {
        if (!baseFlat.has(key)) {
          errors.push(`web/src/locales/${code}.json: stale/unknown key "${key}" not present in ${BASE_LOCALE}.json.`);
        }
      }
    }

    if (errors.length === 0) {
      console.log(
        `[check:i18n] OK: ${localeCodes.length} BCP-47 locales (${localeCodes.join(", ")}) verified with 100% parity (${baseFlat.size} keys each).`
      );
    }
  }
}

if (errors.length > 0) {
  console.error("\n[check:i18n] i18n Parity Check FAILED:\n");
  for (const err of errors) {
    console.error(`  - ${err}`);
  }
  console.error("");
  process.exit(1);
}

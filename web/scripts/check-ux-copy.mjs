#!/usr/bin/env node
/**
 * Automated UX Copy & i18n Guardrail for Tapis Web Workbench.
 *
 * Enforces docs/ux-copy-guidelines.md:
 * 1. Ensures en, zh-CN, and ms locale JSON dictionaries exist in web/src/locales/ with no empty strings.
 * 2. Blocks banned backend/AI jargon in all locale JSON files and JSX visible text/labels.
 * 3. Blocks raw database status enums (NEEDS_REVIEW, DELIVERY_FAILED, etc.) rendered in UI text.
 */

import fs from "node:fs";
import path from "node:path";
import { fileURLToPath } from "node:url";

const __dirname = path.dirname(fileURLToPath(import.meta.url));
const SRC_DIR = path.resolve(__dirname, "../src");
const LOCALES_DIR = path.join(SRC_DIR, "locales");

const BANNED_UI_TERMS = [
  { pattern: /\bIdempoten(?:t|cy)\b/i, hint: 'Use "Safe Sync" / "No duplicates" instead.' },
  { pattern: /\bFew[- ]Shot\b/i, hint: 'Use "Vendor Learning Rules" / "Learning Examples" instead.' },
  { pattern: /\bFlywheel\b/i, hint: 'Use "Auto-Improve" / "Vendor Learning" instead.' },
  { pattern: /\bDeterministic Guardrail\b/i, hint: 'Use "Math & Policy Check" instead.' },
  { pattern: /\bGuardrails?\b/i, hint: 'Use "Validation Check" / "Checks Flagged Before Sync" instead.' },
  { pattern: /\bDry[- ]Run\b/i, hint: 'Use "Test with Sample" / "Test Preview (Not Saved)" instead.' },
  { pattern: /\bBYOK\b/, hint: 'Use "AI Model" / "Your API Key" instead.' },
  { pattern: /\bVLM\b/, hint: 'Use "AI Model" / "AI Connection" instead.' },
  { pattern: /\bStraight[- ]Through\b/i, hint: 'Use "Auto-Approved Rate" instead.' },
  { pattern: /\bSTP\b/, hint: 'Use "Auto-Approved Rate" instead.' },
  { pattern: /\bDelivered to Sink\b/i, hint: 'Use "Synced & Exported" instead.' },
  { pattern: /\bPurge Expired Blobs\b/i, hint: 'Use "Delete Expired Files" instead.' },
  { pattern: /\bStructured Inspector\b/i, hint: 'Use "Extracted Fields" instead.' },
  { pattern: /\bX-Ray\b/i, hint: 'Use "Highlight Fields" instead.' },
  { pattern: /\bTamper[- ]Proof\b/i, hint: 'Use "Tamper-Evident" instead (accurate cryptographic audit terminology).' },
  { pattern: /\bFlat (?:Accounting )?CSV\b/i, hint: 'Use "Accounting CSV" instead.' },
  { pattern: /扁平会计/, hint: 'Use "财务表格 CSV" instead.' },
  { pattern: /自动直通率/, hint: 'Use "自动通过率" instead.' },
  { pattern: /自动自愈/, hint: 'Use "自动修正" instead.' },
];

// Terms banned specifically inside i18n user-facing dictionary values.
const BANNED_I18N_ONLY_TERMS = [
  { pattern: /\bSinks?\b/, hint: 'Use "Destination", "Sync", or "Export" instead.' },
  { pattern: /\bBlobs?\b/i, hint: 'Use "Files" / "Original Files" instead.' },
  { pattern: /\b(?:NEEDS_REVIEW|DELIVERY_FAILED|AUTO_APPROVED|DELIVERED|EXTRACTED|PENDING)\b/, hint: 'Use plain-language status labels instead of raw DB enums.' },
];

function walkFiles(dir) {
  const results = [];
  for (const entry of fs.readdirSync(dir, { withFileTypes: true })) {
    const full = path.join(dir, entry.name);
    if (entry.isDirectory()) {
      results.push(...walkFiles(full));
    } else if (entry.isFile() && /\.(ts|tsx)$/.test(entry.name)) {
      results.push(full);
    }
  }
  return results;
}

function walkJSONStrings(obj, prefix, onLeaf) {
  if (!obj || typeof obj !== "object" || Array.isArray(obj)) return;
  for (const [k, v] of Object.entries(obj)) {
    const key = prefix ? `${prefix}.${k}` : k;
    if (typeof v === "string") {
      onLeaf(key, v);
    } else if (Array.isArray(v)) {
      v.forEach((item, idx) => {
        if (typeof item === "string") {
          onLeaf(`${key}[${idx}]`, item);
        }
      });
    } else if (v && typeof v === "object") {
      walkJSONStrings(v, key, onLeaf);
    }
  }
}

function stripComments(source) {
  // Replace comments with same number of newlines to preserve line numbers.
  return source
    .replace(/\/\*[\s\S]*?\*\//g, (m) => m.replace(/[^\n]/g, " "))
    .replace(/(^|[^:\\])\/\/[^\n]*/g, (m, prefix) => prefix + " ".repeat(m.length - prefix.length));
}

function lineNumberAt(text, index) {
  let line = 1;
  for (let i = 0; i < index; i++) {
    if (text.charCodeAt(i) === 10) line++;
  }
  return line;
}

const errors = [];
let localeCount = 0;

// 1. Validate all JSON dictionaries in web/src/locales/
if (!fs.existsSync(LOCALES_DIR)) {
  errors.push(`Missing required locales directory: ${path.relative(process.cwd(), LOCALES_DIR)}`);
} else {
  const localeFiles = fs.readdirSync(LOCALES_DIR).filter((f) => f.endsWith(".json")).sort();
  localeCount = localeFiles.length;

  for (const required of ["en.json", "zh-CN.json", "ms.json"]) {
    if (!localeFiles.includes(required)) {
      errors.push(`web/src/locales/${required}: missing required locale dictionary.`);
    }
  }

  for (const file of localeFiles) {
    const full = path.join(LOCALES_DIR, file);
    const rel = `web/src/locales/${file}`;
    let parsed;
    try {
      parsed = JSON.parse(fs.readFileSync(full, "utf8"));
    } catch (err) {
      errors.push(`${rel}: invalid JSON (${err.message}).`);
      continue;
    }

    walkJSONStrings(parsed, "", (key, val) => {
      if (val.trim() === "") {
        errors.push(`${rel} (${key}): empty translation string is not allowed.`);
        return;
      }
      for (const rule of [...BANNED_UI_TERMS, ...BANNED_I18N_ONLY_TERMS]) {
        if (rule.pattern.test(val)) {
          errors.push(`${rel} (${key}): banned UI jargon "${val.match(rule.pattern)[0]}" in "${val}". ${rule.hint}`);
        }
      }
    });
  }
}

// 2. Scan all TSX components for hardcoded UI jargon or raw status enums in JSX text/attrs
for (const file of walkFiles(SRC_DIR)) {
  if (!file.endsWith(".tsx")) continue;

  const rel = path.relative(path.resolve(SRC_DIR, ".."), file);
  const raw = fs.readFileSync(file, "utf8");
  const clean = stripComments(raw);

  // Check JSX element text nodes (`<Tag ...>visible text</Tag>`)
  const jsxTextRe = /<[A-Za-z][A-Za-z0-9._-]*(?:\s[^<>]*)?>([^<>{};=]+)<\/[A-Za-z]/g;
  let match;
  while ((match = jsxTextRe.exec(clean)) !== null) {
    const text = match[1].replace(/\s+/g, " ").trim();
    if (!text) continue;
    const line = lineNumberAt(clean, match.index);

    for (const rule of BANNED_UI_TERMS) {
      if (rule.pattern.test(text)) {
        errors.push(`${rel}:${line}: banned UI jargon "${text.match(rule.pattern)[0]}" in JSX text "${text}". ${rule.hint}`);
      }
    }

    if (/\b(?:NEEDS_REVIEW|DELIVERY_FAILED|AUTO_APPROVED)\b/.test(text)) {
      errors.push(`${rel}:${line}: raw DB status enum rendered in JSX text "${text}". Use DocStatusBadge / t.statuses.`);
    }
  }

  // Check UI-facing attributes (`title="..."`, `placeholder="..."`, `aria-label="..."`)
  const attrRe = /\b(?:title|placeholder|aria-label)\s*=\s*(["'])((?:\\.|(?!\1)[^\\\n])*)\1/g;
  while ((match = attrRe.exec(clean)) !== null) {
    const val = match[2];
    const line = lineNumberAt(clean, match.index);
    for (const rule of BANNED_UI_TERMS) {
      if (rule.pattern.test(val)) {
        errors.push(`${rel}:${line}: banned UI jargon "${val.match(rule.pattern)[0]}" in attribute "${val}". ${rule.hint}`);
      }
    }
  }

  // Catch direct raw rendering of `{doc.status}` or `{selected.status}` in JSX
  const rawStatusExprRe = />\{\s*(?:doc|selected|item|d)\.status\s*\}</g;
  while ((match = rawStatusExprRe.exec(clean)) !== null) {
    const line = lineNumberAt(clean, match.index);
    errors.push(`${rel}:${line}: raw status expression "${match[0]}" renders DB enum directly. Use DocStatusBadge / t.statuses.`);
  }
}

if (errors.length > 0) {
  console.error("\n[check:copy] UX Copy & i18n Guardrail FAILED:\n");
  for (const err of errors) {
    console.error(`  - ${err}`);
  }
  console.error("\nSee docs/ux-copy-guidelines.md for the approved plain-language vocabulary.\n");
  process.exit(1);
}

console.log(`[check:copy] OK: ${localeCount} locale dictionaries verified and 0 banned UI jargon terms found.`);

#!/usr/bin/env node
/**
 * Automated UX Copy & i18n Guardrail for Tapis Web Workbench.
 *
 * Enforces docs/ux-copy-guidelines.md:
 * 1. Ensures en, zh, and ms locales exist in web/src/i18n.ts with no empty strings.
 * 2. Blocks banned backend/AI jargon in i18n strings and JSX visible text/labels.
 * 3. Blocks raw database status enums (NEEDS_REVIEW, DELIVERY_FAILED, etc.) rendered in UI text.
 */

import fs from "node:fs";
import path from "node:path";
import { fileURLToPath } from "node:url";

const __dirname = path.dirname(fileURLToPath(import.meta.url));
const SRC_DIR = path.resolve(__dirname, "../src");
const I18N_FILE = path.join(SRC_DIR, "i18n.ts");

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

// 1. Validate web/src/i18n.ts
if (!fs.existsSync(I18N_FILE)) {
  errors.push(`Missing required i18n dictionary: ${path.relative(process.cwd(), I18N_FILE)}`);
} else {
  const raw = fs.readFileSync(I18N_FILE, "utf8");
  const clean = stripComments(raw);

  for (const locale of ["en", "zh", "ms"]) {
    const localePattern = new RegExp(`^\\s*${locale}\\s*:\\s*\\{`, "m");
    if (!localePattern.test(clean)) {
      errors.push(`web/src/i18n.ts: missing "${locale}" locale definition block in MESSAGES.`);
    }
  }

  // Extract string literals inside MESSAGES (after `export const MESSAGES`)
  const messagesStart = clean.indexOf("export const MESSAGES");
  if (messagesStart === -1) {
    errors.push("web/src/i18n.ts: missing `export const MESSAGES`.");
  } else {
    const messagesBody = clean.slice(messagesStart);
    const stringRe = /(["'])((?:\\.|(?!\1)[^\\\n])*)\1/g;
    let match;
    while ((match = stringRe.exec(messagesBody)) !== null) {
      const val = match[2];
      const absIdx = messagesStart + match.index;
      const line = lineNumberAt(clean, absIdx);

      if (val.trim() === "") {
        errors.push(`web/src/i18n.ts:${line}: empty translation string literal is not allowed.`);
        continue;
      }

      for (const rule of [...BANNED_UI_TERMS, ...BANNED_I18N_ONLY_TERMS]) {
        if (rule.pattern.test(val)) {
          errors.push(`web/src/i18n.ts:${line}: banned UI jargon "${val.match(rule.pattern)[0]}" in "${val}". ${rule.hint}`);
        }
      }
    }
  }
}

// 2. Scan all TSX components for hardcoded UI jargon or raw status enums in JSX text/attrs
for (const file of walkFiles(SRC_DIR)) {
  if (file === I18N_FILE) continue;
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

console.log("[check:copy] OK: 3-locale dictionary verified and 0 banned UI jargon terms found.");

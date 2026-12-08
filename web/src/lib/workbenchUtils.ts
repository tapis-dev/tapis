import type { ConditionSpec, FieldSpec, PipelineConfig } from "../types";

export const ORDERED_FIELDS = [
  "vendor_name",
  "invoice_no",
  "do_number",
  "po_number",
  "receipt_no",
  "invoice_date",
  "delivery_date",
  "receipt_date",
  "currency",
  "subtotal",
  "tax",
  "total",
  "total_qty",
];

const ORDERED_ARRAY_COLS = [
  "tx_date",
  "container_no",
  "seal_no",
  "size_type",
  "classification_code",
  "sku",
  "reference",
  "description",
  "packages",
  "qty",
  "unit_price",
  "weight_kg",
  "amount",
  "running_balance",
];

const ACRONYM_MAP: Record<string, string> = {
  tin: "TIN",
  brn: "BRN",
  uen: "UEN",
  vat: "VAT",
  iban: "IBAN",
  sst: "SST",
  gst: "GST",
  iva: "IVA",
  icms: "ICMS",
  cuit: "CUIT",
  cae: "CAE",
  cnpj: "CNPJ",
  cpf: "CPF",
  nfe: "NF-e",
  ein: "EIN",
  zatca: "ZATCA",
  afip: "AFIP",
  abn: "ABN",
  nip: "NIP",
  rfc: "RFC",
  cfdi: "CFDI",
  po: "PO",
  do: "DO",
  bl: "B/L",
  uuid: "UUID",
  id: "ID",
  sku: "SKU",
  acv: "ACV",
  qr: "QR",
  einvoice: "e-Invoice",
  no: "No.",
  qty: "Qty",
  kg: "(kg)",
};

export function orderedItemColumns(items?: Record<string, FieldSpec>): Array<[string, FieldSpec]> {
  if (!items) return [];
  const keys = Object.keys(items);
  const sorted = [
    ...ORDERED_ARRAY_COLS.filter((k) => keys.includes(k)),
    ...keys.filter((k) => !ORDERED_ARRAY_COLS.includes(k)).sort(),
  ];
  return sorted.map((k) => [k, items[k]]);
}

export function toBool(v: unknown): boolean {
  if (typeof v === "boolean") return v;
  if (typeof v === "string") return v.trim().toLowerCase() === "true" || v.trim() === "1";
  if (typeof v === "number") return v !== 0;
  return false;
}

export function humanizeField(name: string): string {
  return name
    .split("_")
    .filter(Boolean)
    .map((part) => {
      const lower = part.toLowerCase();
      if (ACRONYM_MAP[lower]) return ACRONYM_MAP[lower];
      return lower.charAt(0).toUpperCase() + lower.slice(1);
    })
    .join(" ");
}

const ISO_DATE_RE = /^(\d{4})-(\d{2})-(\d{2})$/;

/** Returns true only when `v` is a valid Gregorian YYYY-MM-DD string safe for `<input type="date">`. */
export function isValidISODate(v: unknown): boolean {
  if (typeof v !== "string") return false;
  const m = ISO_DATE_RE.exec(v.trim());
  if (!m) return false;
  const yr = Number(m[1]);
  const mon = Number(m[2]);
  const day = Number(m[3]);
  if (yr < 1900 || yr > 2200 || mon < 1 || mon > 12 || day < 1 || day > 31) return false;
  const d = new Date(Date.UTC(yr, mon - 1, day));
  return d.getUTCFullYear() === yr && d.getUTCMonth() + 1 === mon && d.getUTCDate() === day;
}

export function isEUFieldSpec(spec?: FieldSpec): boolean {
  return Boolean(spec?.normalize?.some((op) => op.trim().toLowerCase() === "number_clean_eu"));
}

function foldUnicodeDigits(raw: string): string {
  let out = "";
  for (const ch of raw.normalize("NFC")) {
    const cp = ch.codePointAt(0) ?? 0;
    if (
      cp === 0 || cp === 0xfeff || cp === 0x00ad || cp === 0x061c ||
      cp === 0x200b || cp === 0x200e || cp === 0x200f || cp === 0x2060 ||
      (cp >= 0x202a && cp <= 0x202e) || (cp >= 0x2066 && cp <= 0x2069)
    ) {
      continue;
    }
    if (cp === 0x3000 || cp === 0x00a0 || cp === 0x202f || cp === 0x2009 || cp === 0x2007) {
      out += " ";
    } else if (cp >= 0xff01 && cp <= 0xff5e) {
      out += String.fromCodePoint(cp - 0xfee0);
    } else if (cp >= 0x0660 && cp <= 0x0669) {
      out += String(cp - 0x0660);
    } else if (cp >= 0x06f0 && cp <= 0x06f9) {
      out += String(cp - 0x06f0);
    } else if (cp >= 0x0e50 && cp <= 0x0e59) {
      out += String(cp - 0x0e50);
    } else if (cp >= 0x0966 && cp <= 0x096f) {
      out += String(cp - 0x0966);
    } else if (cp >= 0x09e6 && cp <= 0x09ef) {
      out += String(cp - 0x09e6);
    } else if (cp === 0x066b) {
      out += ".";
    } else if (cp === 0x066c) {
      out += ",";
    } else if (cp === 0x2212) {
      out += "-";
    } else {
      out += ch;
    }
  }
  return out;
}

const CURRENCY_EDGE_RE = /^(?:(?:MYR|SGD|USD|EUR|GBP|AUD|CAD|NZD|JPY|KRW|CNY|RMB|HKD|TWD|THB|IDR|VND|PHP|INR|ARS|BRL|MXN|CLP|COP|PEN|CHF|PLN|CZK|SEK|NOK|DKK|HUF|RON|TRY|RUB|UAH|SAR|AED|QAR|KWD|EGP|ILS|ZAR|NGN|U\$S|US\$|AR\$|SG\$|AU\$|CA\$|NZ\$|HK\$|NT\$|MX\$|R\$|S\$|A\$|RM|RP\.?|RS\.?|S\/\.?|FR\.?|SFR\.?|ZŁ|KČ|TL|ر\.س\.?|د\.إ\.?|ريال|درهم|บาท|[$€£¥₩฿₫₱₹₺₽₴₪₦৳﷼⃀円원元])(?:\s+|$|(?=[-+(\d.,]))|R\s+)|(?:\s+|^|(?<=[)\d]))(?:MYR|SGD|USD|EUR|GBP|AUD|CAD|NZD|JPY|KRW|CNY|RMB|HKD|TWD|THB|IDR|VND|PHP|INR|ARS|BRL|MXN|CLP|COP|PEN|CHF|PLN|CZK|SEK|NOK|DKK|HUF|RON|TRY|RUB|UAH|SAR|AED|QAR|KWD|EGP|ILS|ZAR|NGN|ZŁ|KČ|TL|ر\.س\.?|د\.إ\.?|ريال|درهم|บาท|[$€£¥₩฿₫₱₹₺₽₴₪₦৳﷼⃀円원元])$/i;

function expandDashCents(s: string): string {
  return s.replace(/(\d)([.,])[-–—]$/, "$1$200");
}

/**
 * Lossless global locale number parser matching Go `internal/textnorm.CleanNumber` / `CleanNumberEU`.
 * Returns `null` when empty or unparseable instead of silently coercing to `0`.
 */
export function parseLocaleNumber(v: unknown, preferEU = false): number | null {
  if (typeof v === "number") return Number.isFinite(v) ? v : null;
  if (typeof v !== "string") return null;

  let s = foldUnicodeDigits(v).trim();
  if (!s) return null;

  let neg = false;
  const stripSigns = (input: string): string => {
    let cur = expandDashCents(input.trim());
    for (;;) {
      const before = cur;
      if (cur.startsWith("(") && cur.endsWith(")") && cur.length > 2) {
        neg = true;
        cur = expandDashCents(cur.slice(1, -1).trim());
      }
      if (cur.startsWith("-")) {
        neg = true;
        cur = cur.slice(1).trim();
      } else if (cur.startsWith("+")) {
        cur = cur.slice(1).trim();
      }
      cur = expandDashCents(cur);
      if (/\d-$/.test(cur)) {
        neg = true;
        cur = cur.slice(0, -1).trim();
      }
      if (cur === before) break;
    }
    return cur;
  };

  s = stripSigns(s);
  for (let pass = 0; pass < 3; pass++) {
    const next = stripSigns(s.replace(CURRENCY_EDGE_RE, "").trim());
    if (next === s) break;
    s = next;
  }

  s = s.replace(/[\s'\u2019\u2018\u02bc\u2032]/g, "");
  if (!s || /[_xXpP]/.test(s)) return null;

  const dotCount = (s.match(/\./g) ?? []).length;
  const commaCount = (s.match(/,/g) ?? []).length;
  if (dotCount > 0 && commaCount > 0) {
    s = s.lastIndexOf(",") > s.lastIndexOf(".")
      ? s.replace(/\./g, "").replace(",", ".")
      : s.replace(/,/g, "");
  } else if (commaCount > 1) {
    const parts = s.split(",");
    const validFirst = parts[0].length >= 1 && parts[0].length <= 3 && /^\d+$/.test(parts[0]);
    const validLast = parts[parts.length - 1].length === 3 && /^\d+$/.test(parts[parts.length - 1]);
    const middle = parts.slice(1, -1);
    const validMid = middle.every((p) => p.length === 3 && /^\d+$/.test(p)) ||
      middle.every((p) => p.length === 2 && /^\d+$/.test(p));
    if (validFirst && validLast && validMid) {
      s = parts.join("");
    }
  } else if (commaCount === 1) {
    const [intPart, fracPart] = s.split(",");
    s = !preferEU && fracPart.length === 3 && intPart.length >= 1 && intPart.length <= 3 && intPart !== "0" && /^\d+$/.test(intPart) && /^\d+$/.test(fracPart)
      ? `${intPart}${fracPart}`
      : `${intPart}.${fracPart}`;
  } else if (dotCount > 1) {
    const parts = s.split(".");
    if (parts[0].length >= 1 && parts[0].length <= 3 && parts.every((p) => /^\d+$/.test(p)) && parts.slice(1).every((p) => p.length === 3)) {
      s = parts.join("");
    }
  } else if (dotCount === 1 && preferEU) {
    const [intPart, fracPart] = s.split(".");
    if (fracPart.length === 3 && intPart.length >= 1 && intPart.length <= 3 && intPart !== "0" && /^\d+$/.test(intPart) && /^\d+$/.test(fracPart)) {
      s = `${intPart}${fracPart}`;
    }
  }

  if (!/^\d*(?:\.\d+)?(?:[eE][+-]?\d+)?$/.test(s) || s === "." || s === "") return null;
  const n = Number(s);
  if (!Number.isFinite(n)) return null;
  return neg ? -n : n;
}

export function toNum(v: unknown, preferEU = false): number {
  return parseLocaleNumber(v, preferEU) ?? 0;
}

export function formatDiffValue(val: unknown): string {
  if (val === undefined || val === null || val === "") return "(empty)";
  if (Array.isArray(val)) return `[${val.length} item${val.length === 1 ? "" : "s"}]`;
  if (typeof val === "object") {
    try {
      const s = JSON.stringify(val);
      return s.length > 64 ? `${s.slice(0, 61)}...` : s;
    } catch {
      return "[object]";
    }
  }
  const s = String(val);
  return s.length > 64 ? `${s.slice(0, 61)}...` : s;
}

export function isModifiedValue(a: unknown, b: unknown, preferEU = false): boolean {
  if (a === b) return false;
  if ((a === undefined || a === null || a === "") && (b === undefined || b === null || b === "")) {
    return false;
  }
  if (typeof a === "number" || typeof b === "number") {
    const na = parseLocaleNumber(a, preferEU);
    const nb = parseLocaleNumber(b, preferEU);
    if (na !== null && nb !== null && Math.abs(na - nb) < 1e-9) {
      return false;
    }
  }
  return JSON.stringify(a ?? null) !== JSON.stringify(b ?? null);
}

function conditionMatches(
  cond: ConditionSpec | undefined,
  data: Record<string, unknown>,
  schema?: Record<string, FieldSpec>,
): boolean {
  if (!cond || !cond.field?.trim()) return true;
  const raw = data[cond.field];
  if (raw === undefined || raw === null) return false;
  const strVal = String(raw).trim();
  if (cond.equals && strVal.toLowerCase() !== cond.equals.trim().toLowerCase()) return false;
  if (cond.not_equals && strVal.toLowerCase() === cond.not_equals.trim().toLowerCase()) return false;
  if (Array.isArray(cond.in) && cond.in.length > 0) {
    if (!cond.in.some((item) => item.trim().toLowerCase() === strVal.toLowerCase())) return false;
  }
  const preferEU = isEUFieldSpec(schema?.[cond.field]);
  if (typeof cond.gt === "number") {
    const v = parseLocaleNumber(raw, preferEU);
    if (v === null || v <= cond.gt) return false;
  }
  if (typeof cond.gte === "number") {
    const v = parseLocaleNumber(raw, preferEU);
    if (v === null || v < cond.gte) return false;
  }
  if (typeof cond.lt === "number") {
    const v = parseLocaleNumber(raw, preferEU);
    if (v === null || v >= cond.lt) return false;
  }
  if (typeof cond.lte === "number") {
    const v = parseLocaleNumber(raw, preferEU);
    if (v === null || v > cond.lte) return false;
  }
  return true;
}

export interface MathProofResult {
  ruleName: string;
  fixField: string;
  suggestedValue: number;
  formattedSuggested: string;
  matched: boolean;
  summary: string;
}

/**
 * Dynamically derives a live math reconciliation strip directly from the active
 * pipeline's declarative `add_match` / `sum_match` validator rules (respecting `when`
 * conditions and EU `number_clean_eu` field specs).
 */
export function computeMathProof(
  pipeline: PipelineConfig | undefined,
  formData: Record<string, unknown>,
): MathProofResult | null {
  const validators = pipeline?.validators ?? [];
  const schema = pipeline?.schema;
  if (validators.length === 0) return null;

  const activeValidators = validators.filter((v) => conditionMatches(v.when, formData, schema));

  // Prefer an active add_match rule first (e.g. subtotal + tax - discount = total, net + tare = gross)
  const addRule = activeValidators.find(
    (v) =>
      v.type === "add_match" &&
      Array.isArray(v.left_fields) &&
      v.left_fields.length + (Array.isArray(v.subtract_fields) ? v.subtract_fields.length : 0) >= 2 &&
      Boolean(v.target_field),
  );
  if (addRule && addRule.left_fields && addRule.target_field) {
    const leftFields = addRule.left_fields;
    const subtractFields = Array.isArray(addRule.subtract_fields) ? addRule.subtract_fields : [];
    const targetField = addRule.target_field;
    const tol = typeof addRule.tolerance === "number" && addRule.tolerance > 0 ? addRule.tolerance : 0.02;
    const leftVals = leftFields.map((f) => toNum(formData[f], isEUFieldSpec(schema?.[f])));
    const subVals = subtractFields.map((f) => toNum(formData[f], isEUFieldSpec(schema?.[f])));
    const sumLeft = +(leftVals.reduce((a, b) => a + b, 0) - subVals.reduce((a, b) => a + b, 0)).toFixed(2);
    const targetVal = toNum(formData[targetField], isEUFieldSpec(schema?.[targetField]));
    const diff = +(targetVal - sumLeft).toFixed(2);

    // Also check if a companion sum_match validates the first left field against an array
    let lineMismatch = false;
    let lineRowSum = 0;
    const sumRule = activeValidators.find(
      (v) => v.type === "sum_match" && v.target_field === leftFields[0] && Boolean(v.array_field) && Boolean(v.item_field),
    );
    if (sumRule && sumRule.array_field && sumRule.item_field) {
      const rows = Array.isArray(formData[sumRule.array_field])
        ? (formData[sumRule.array_field] as Array<Record<string, unknown>>)
        : [];
      const itemEU = isEUFieldSpec(schema?.[sumRule.array_field]?.items?.[sumRule.item_field]);
      if (rows.length > 0) {
        lineRowSum = +rows.reduce((acc, r) => acc + toNum(r[sumRule.item_field!], itemEU), 0).toFixed(2);
        const sumTol = typeof sumRule.tolerance === "number" && sumRule.tolerance > 0 ? sumRule.tolerance : 0.02;
        if (Math.abs(lineRowSum - leftVals[0]) > sumTol) {
          lineMismatch = true;
        }
      }
    }

    let fixField = subtractFields.length > 0 ? subtractFields[subtractFields.length - 1] : leftFields[leftFields.length - 1];
    let suggestedValue =
      subtractFields.length > 0
        ? +(leftVals.reduce((a, b) => a + b, 0) - subVals.slice(0, -1).reduce((a, b) => a + b, 0) - targetVal).toFixed(2)
        : +(targetVal - leftVals.slice(0, -1).reduce((a, b) => a + b, 0)).toFixed(2);
    let ruleName = addRule.name;
    const leftExpr = leftFields.map((f, i) => `${humanizeField(f)} ${leftVals[i].toFixed(2)}`).join(" + ");
    const subExpr =
      subtractFields.length > 0
        ? ` - ${subtractFields.map((f, i) => `${humanizeField(f)} ${subVals[i].toFixed(2)}`).join(" - ")}`
        : "";
    let summary = `${leftExpr}${subExpr} = ${sumLeft.toFixed(2)} vs ${humanizeField(targetField)} ${targetVal.toFixed(2)}`;

    // If header addition matches but line items don't match leftFields[0], offer fixing leftFields[0] instead of a no-op!
    if (Math.abs(diff) <= tol && lineMismatch && sumRule) {
      fixField = leftFields[0];
      suggestedValue = lineRowSum;
      ruleName = sumRule.name;
      summary = `${humanizeField(sumRule.item_field!)} sum ${lineRowSum.toFixed(2)} vs ${humanizeField(leftFields[0])} ${leftVals[0].toFixed(2)}`;
    }

    return {
      ruleName,
      fixField,
      suggestedValue,
      formattedSuggested: suggestedValue.toFixed(2),
      matched: Math.abs(diff) <= tol && !lineMismatch,
      summary,
    };
  }

  // Otherwise fall back to the first active sum_match rule
  const sumRule = activeValidators.find(
    (v) => v.type === "sum_match" && Boolean(v.array_field) && Boolean(v.item_field) && Boolean(v.target_field),
  );
  if (sumRule && sumRule.array_field && sumRule.item_field && sumRule.target_field) {
    const rows = Array.isArray(formData[sumRule.array_field])
      ? (formData[sumRule.array_field] as Array<Record<string, unknown>>)
      : [];
    if (rows.length === 0) return null;
    const tol = typeof sumRule.tolerance === "number" && sumRule.tolerance > 0 ? sumRule.tolerance : 0.01;
    const itemEU = isEUFieldSpec(schema?.[sumRule.array_field]?.items?.[sumRule.item_field]);
    const itemSum = +rows.reduce((acc, r) => acc + toNum(r[sumRule.item_field!], itemEU), 0).toFixed(2);
    const targetVal = toNum(formData[sumRule.target_field], isEUFieldSpec(schema?.[sumRule.target_field]));
    const isInt = Number.isInteger(itemSum) && Number.isInteger(targetVal);
    return {
      ruleName: sumRule.name,
      fixField: sumRule.target_field,
      suggestedValue: itemSum,
      formattedSuggested: isInt ? String(itemSum) : itemSum.toFixed(2),
      matched: Math.abs(itemSum - targetVal) <= tol,
      summary: `${humanizeField(sumRule.item_field)} sum ${isInt ? itemSum : itemSum.toFixed(2)} vs ${humanizeField(sumRule.target_field)} ${isInt ? targetVal : targetVal.toFixed(2)}`,
    };
  }

  return null;
}

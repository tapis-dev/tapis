import type { FieldSpec, PipelineConfig } from "../types";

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

export function toNum(v: unknown): number {
  if (typeof v === "number") return Number.isFinite(v) ? v : 0;
  if (typeof v === "string") {
    let s = v
      .trim()
      .replace(/[\u00A0\u202F\u2009\u2007\u3000\s'\u2019]/g, "")
      .replace(/\u2212/g, "-")
      .replace(/\u066B/g, ".")
      .replace(/\u066C/g, ",");
    if (!s) return 0;
    const dotCount = (s.match(/\./g) ?? []).length;
    const commaCount = (s.match(/,/g) ?? []).length;
    if (dotCount > 0 && commaCount > 0) {
      s = s.lastIndexOf(",") > s.lastIndexOf(".")
        ? s.replace(/\./g, "").replace(",", ".")
        : s.replace(/,/g, "");
    } else if (commaCount > 1) {
      s = s.replace(/,/g, "");
    } else if (commaCount === 1) {
      const [intPart, fracPart] = s.split(",");
      s = fracPart.length === 3 && intPart !== "" && intPart !== "0" && intPart !== "-0"
        ? `${intPart}${fracPart}`
        : `${intPart}.${fracPart}`;
    } else if (dotCount > 1) {
      const parts = s.split(".");
      if (parts.slice(1).every((p) => p.length === 3)) {
        s = parts.join("");
      }
    }
    const n = Number(s);
    return Number.isFinite(n) ? n : 0;
  }
  return 0;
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

export function isModifiedValue(a: unknown, b: unknown): boolean {
  if (a === b) return false;
  if ((a === undefined || a === null || a === "") && (b === undefined || b === null || b === "")) {
    return false;
  }
  if (typeof a === "number" || typeof b === "number") {
    const na = toNum(a);
    const nb = toNum(b);
    if (Number.isFinite(na) && Number.isFinite(nb) && Math.abs(na - nb) < 1e-9) {
      return false;
    }
  }
  return JSON.stringify(a ?? null) !== JSON.stringify(b ?? null);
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
 * pipeline's declarative `add_match` / `sum_match` validator rules (zero hardcoded
 * invoice or delivery-order field assumptions).
 */
export function computeMathProof(
  pipeline: PipelineConfig | undefined,
  formData: Record<string, unknown>,
): MathProofResult | null {
  const validators = pipeline?.validators ?? [];
  if (validators.length === 0) return null;

  // Prefer an active add_match rule first (e.g. subtotal + tax = total, net + tare = gross)
  const addRule = validators.find(
    (v) => v.type === "add_match" && Array.isArray(v.left_fields) && v.left_fields.length >= 2 && Boolean(v.target_field),
  );
  if (addRule && addRule.left_fields && addRule.target_field) {
    const leftFields = addRule.left_fields;
    const targetField = addRule.target_field;
    const tol = typeof addRule.tolerance === "number" && addRule.tolerance > 0 ? addRule.tolerance : 0.02;
    const leftVals = leftFields.map((f) => toNum(formData[f]));
    const sumLeft = +leftVals.reduce((a, b) => a + b, 0).toFixed(2);
    const targetVal = toNum(formData[targetField]);
    const diff = +(targetVal - sumLeft).toFixed(2);

    // Also check if a companion sum_match validates the first left field against an array
    let lineMismatch = false;
    const sumRule = validators.find(
      (v) => v.type === "sum_match" && v.target_field === leftFields[0] && Boolean(v.array_field) && Boolean(v.item_field),
    );
    if (sumRule && sumRule.array_field && sumRule.item_field) {
      const rows = Array.isArray(formData[sumRule.array_field])
        ? (formData[sumRule.array_field] as Array<Record<string, unknown>>)
        : [];
      if (rows.length > 0) {
        const rowSum = +rows.reduce((acc, r) => acc + toNum(r[sumRule.item_field!]), 0).toFixed(2);
        const sumTol = typeof sumRule.tolerance === "number" && sumRule.tolerance > 0 ? sumRule.tolerance : 0.02;
        if (Math.abs(rowSum - leftVals[0]) > sumTol) {
          lineMismatch = true;
        }
      }
    }

    const fixField = leftFields[leftFields.length - 1];
    const otherLeftSum = leftVals.slice(0, -1).reduce((a, b) => a + b, 0);
    const suggestedValue = +(targetVal - otherLeftSum).toFixed(2);
    const lhsExpr = leftFields.map((f, i) => `${humanizeField(f)} ${leftVals[i].toFixed(2)}`).join(" + ");

    return {
      ruleName: addRule.name,
      fixField,
      suggestedValue,
      formattedSuggested: suggestedValue.toFixed(2),
      matched: Math.abs(diff) <= tol && !lineMismatch,
      summary: `${lhsExpr} = ${sumLeft.toFixed(2)} vs ${humanizeField(targetField)} ${targetVal.toFixed(2)}`,
    };
  }

  // Otherwise fall back to the first sum_match rule (e.g. containers[].weight_kg -> total_gross_weight_kg, line_items[].qty -> total_qty)
  const sumRule = validators.find(
    (v) => v.type === "sum_match" && Boolean(v.array_field) && Boolean(v.item_field) && Boolean(v.target_field),
  );
  if (sumRule && sumRule.array_field && sumRule.item_field && sumRule.target_field) {
    const rows = Array.isArray(formData[sumRule.array_field])
      ? (formData[sumRule.array_field] as Array<Record<string, unknown>>)
      : [];
    if (rows.length === 0) return null;
    const tol = typeof sumRule.tolerance === "number" && sumRule.tolerance > 0 ? sumRule.tolerance : 0.01;
    const itemSum = +rows.reduce((acc, r) => acc + toNum(r[sumRule.item_field!]), 0).toFixed(2);
    const targetVal = toNum(formData[sumRule.target_field]);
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

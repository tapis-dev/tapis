# Google CEL Cookbook for Tapis

Tapis embeds a pure-Go, sandboxed **Google CEL (`cel.dev/cel-go`)** compiler and evaluator in `internal/expr`. CEL expressions can be used in:

1. **Validators**: `validators[].type: expr` (returns `true` to pass, `false` to flag a validation error).
2. **Policy Review Triggers**: `routing.require_review_if[].expr` (returns `true` to route the document to human manager review).

## Safety & Execution Guarantees

- **Static YAML-time compilation**: Invalid syntax, unknown functions, or non-boolean return types are rejected immediately by `tapis validate`, `POST /api/v1/pipelines`, and `tapis mcp`.
- **Bounded CPU & memory**: Every evaluation runs with `CostLimit(50000)`, max expression length `4096` bytes, and a bounded compiled program cache (`1024` entries).
- **Null & NaN safety**: `has_field`, `str`, `num`, and `get_*` handle missing keys, `null` (`structpb.NullValue`), and `NaN`/`Inf` cleanly without crashing.

## Built-In Functions

Every expression receives a single root variable: `doc` (`map<string, dyn>` containing the normalized document fields plus `_qr_codes` / `_qr_first` when QR codes are decoded).

| Function | Signature | Description |
| :--- | :--- | :--- |
| `has_field(doc, key)` | `(map, string) -> bool` | `true` if `key` exists, is non-null, and is not whitespace-only |
| `get_str(doc, key)` | `(map, string) -> string` | Null-safe string lookup (returns `""` when missing/null) |
| `get_num(doc, key)` | `(map, string) -> double` | Null-safe numeric lookup (parses comma strings; returns `0.0` on missing/NaN) |
| `get_bool(doc, key)` | `(map, string) -> bool` | Null-safe boolean lookup (`true`, `"true"`, `"yes"`, `"1"`, non-zero) |
| `get_list(doc, key)` | `(map, string) -> list<dyn>` | Null-safe array lookup (returns `[]` when missing/null) |
| `num(val)` | `(dyn) -> double` | Coerces any value to double (`0.0` on null/NaN) |
| `str(val)` | `(dyn) -> string` | Coerces any value to string (`""` on null) |
| `abs(val)` | `(dyn) -> double` | Absolute numeric value (accepts int, double, or dyn) |
| `round2(val)` | `(dyn) -> double` | Rounds numeric value to 2 decimal places |
| `sum_by(list, field)` | `(dyn, string) -> double` | Sums `item[field]` across a list of maps |
| `sum_product(list, fieldA, fieldB)` | `(dyn, string, string) -> double` | Sums `item[fieldA] * item[fieldB]` across a list of maps |
| `iban_valid(iban)` | `(string) -> bool` | Validates ISO 13616 Mod-97 IBAN checksum and length |
| `luhn_valid(digits)` | `(string) -> bool` | Validates ISO/IEC 7812 Luhn check digit and rejects all-identical-digit placeholders (`"0000000000"`) |
| `luhn_mod_n(str, alphabet)` | `(string, string) -> bool` | Validates ISO/IEC 7064 Luhn Mod N over any alphabet (e.g. Base-36 for India 15-char GSTIN) and rejects all-identical-char placeholders |
| `qr_contains(doc, substr)` | `(map, string) -> bool` | Case-insensitive substring check across decoded `_qr_codes` |
| `digit_at(str, idx)` | `(string, int) -> int` | Extracts the `idx`-th digit (`0`..`9`, `-1` if out of range) after folding regional Unicode numerals (Fullwidth, Arabic-Indic, Persian, Thai, Devanagari, Bengali) |
| `digits_only(str)` | `(string) -> string` | Folds regional Unicode numerals and strips all non-digit characters (`30-71234567-1` -> `"30712345671"`) |
| `weighted_sum(str, weights)` | `(string, list<int>) -> int` | Computes the weighted digit dot-product over extracted digits (pass weight `0` to skip leading check digits) for any country's Mod-11 / Mod-10 / Mod-9 tax ID checksum |
| `weighted_sum_alphabet(str, alphabet, weights)` | `(string, string, list<int>) -> int` | Computes weighted character dot-product over any custom alphabet (China 18-char USCC Base-31, Brazil Alphanumeric CNPJ, alphanumeric national IDs) |
| `char_at(str, idx)` | `(string, int) -> string` | Rune-safe 1-character lookup at `idx` (e.g. Spain NIF Mod-23, Chile RUT `K` check char) |
| `distinct_chars(str)` | `(string) -> int` | Counts unique characters in a folded string (use `distinct_chars(...) > 1` to reject `"00.000.000/0000-00"` placeholder tax IDs) |

---

## Copy-Paste Recipes

### 1. Mixed Per-Line Tax Rates (`sum_product`)

Verify header tax when line items carry different tax rates (for example 0%, 7%, and 19% VAT):

```yaml
- name: mixed_vat_total
  type: expr
  field: tax
  expr: 'abs(sum_product(get_list(doc, "line_items"), "net_amount", "tax_rate") - get_num(doc, "tax")) <= 0.02'
  message: "Sum of per-line VAT does not match header tax"
```

### 2. Bank Statement Opening + Credits - Debits = Closing Balance

```yaml
- name: statement_balance_reconciliation
  type: expr
  field: closing_balance
  expr: 'abs((get_num(doc, "opening_balance") + sum_by(get_list(doc, "transactions"), "credit") - sum_by(get_list(doc, "transactions"), "debit")) - get_num(doc, "closing_balance")) <= 0.02'
  message: "Opening balance + credits - debits does not equal closing balance"
```

### 3. Conditional EU Reverse-Charge VAT & Optional SEPA IBAN

```yaml
- name: reverse_charge_zero_vat
  type: expr
  field: vat_amount
  expr: '!get_bool(doc, "reverse_charge") || get_num(doc, "vat_amount") <= 0.001'
  message: "Reverse-charge EU invoices must have 0 VAT"

- name: optional_sepa_iban
  type: expr
  field: supplier_iban
  expr: '!has_field(doc, "supplier_iban") || iban_valid(get_str(doc, "supplier_iban"))'
  message: "Supplier IBAN failed ISO 13616 Mod-97 checksum"
```

### 4. Verify Government e-Invoice QR Code Domain

```yaml
- name: lhdn_myinvois_qr
  type: expr
  field: einvoice_uuid
  expr: '!has_field(doc, "_qr_first") || qr_contains(doc, "myinvois.hasil.gov.my")'
  message: "Embedded QR code does not point to official LHDN MyInvois domain"
```

### 5. Receipt Service Charge + Tax + 5-Sen Cash Rounding Bounds

```yaml
- name: five_sen_rounding_bounds
  type: expr
  field: rounding_adjustment
  expr: 'abs(get_num(doc, "rounding_adjustment")) <= 0.05'
  message: "Cash rounding adjustment must be within +/- 0.05"

- name: receipt_grand_total
  type: expr
  field: total
  expr: 'abs((get_num(doc, "subtotal") + get_num(doc, "service_charge") + get_num(doc, "tax") + get_num(doc, "rounding_adjustment")) - get_num(doc, "total")) <= 0.01'
  message: "Subtotal + service charge + tax + rounding does not match total"
```

### 6. Due Date Must Not Precede Invoice Date (ISO `YYYY-MM-DD`)

```yaml
- name: due_date_after_invoice_date
  type: expr
  field: due_date
  expr: '!has_field(doc, "due_date") || get_str(doc, "due_date") >= get_str(doc, "invoice_date")'
  message: "Due date cannot be earlier than invoice date"
```

### 7. Payment Slip Must Confirm Successful Settlement

```yaml
- name: payment_must_succeed
  type: expr
  field: payment_status
  expr: 'get_str(doc, "payment_status").lowerAscii() in ["successful", "completed", "accepted", "paid"]'
  message: "Payment slip status is not confirmed successful"
```

### 8. Policy Trigger (`routing.require_review_if`)

Force human manager approval for high-value contracts OR auto-renewing clauses:

```yaml
routing:
  require_review_if:
    - expr: 'get_num(doc, "annual_contract_value") >= 50000 || get_bool(doc, "auto_renew")'
      message: "Contracts >= $50k or with auto-renewal require legal/finance review"
```

### 9. National Tax ID Checksums (`weighted_sum` + `digits_only`)

Verify Argentina CUIT (Mod-11), Brazil CNPJ (dual Mod-11), Japan Corporate Number (Mod-9), or any weighted national ID purely in YAML:

```yaml
# Argentina CUIT Mod-11 (weights [5,4,3,2,7,6,5,4,3,2])
- name: ar_issuer_cuit_mod11
  type: expr
  field: issuer_cuit
  expr: >-
    size(digits_only(get_str(doc, "issuer_cuit"))) == 11 &&
    ((weighted_sum(get_str(doc, "issuer_cuit"), [5,4,3,2,7,6,5,4,3,2]) % 11 == 0 ? 0 :
      (weighted_sum(get_str(doc, "issuer_cuit"), [5,4,3,2,7,6,5,4,3,2]) % 11 == 1 ? 9 :
      11 - (weighted_sum(get_str(doc, "issuer_cuit"), [5,4,3,2,7,6,5,4,3,2]) % 11)))
      == digit_at(get_str(doc, "issuer_cuit"), 10))

# Japan NTA Corporate Number Mod-9 (weight 0 skips leading check digit at index 0)
- name: jp_corporate_number_mod9
  type: expr
  field: registration_number
  expr: 'digit_at(get_str(doc, "registration_number"), 0) == 9 - (weighted_sum(get_str(doc, "registration_number"), [0,2,1,2,1,2,1,2,1,2,1,2,1]) % 9)'
```

### 10. Testing CEL Expressions Deterministically

Create a JSON fixture suite and run `tapis test --fixture` in CI:

```bash
tapis test --pipeline ./my_pipeline.yaml --fixture ./my_fixture.json
```

See [`templates/fixtures/`](../templates/fixtures/) for 28 complete pass/fail/trigger/normalization fixture suites.

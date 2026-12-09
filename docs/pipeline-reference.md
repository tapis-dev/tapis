# Declarative Pipeline YAML Reference

Every Tapis workflow is a single Git-friendly YAML file validated strictly (`KnownFields(true)`, single YAML document, `version: 1`) at load time against both structural invariants and [`schemas/pipeline.schema.json`](../schemas/pipeline.schema.json). Unknown or misspelled keys are rejected immediately so typos never silently disable compliance checks. You can also generate a compiler-verified starter YAML from any sample document or plain-language description via **Draft with AI** in Workflow Studio (`POST /api/v1/pipelines/draft`).

## IDE Autocomplete

Add this comment as line 1 of any pipeline YAML for instant VS Code / Cursor autocomplete and inline validation (requires the Red Hat YAML extension):

```yaml
# yaml-language-server: $schema=./schemas/pipeline.schema.json
```

Validate any pipeline locally via CLI:

```bash
tapis validate ./my_pipeline.yaml
```

## Top-Level Structure

```yaml
pipeline: supplier_invoices      # Required: ^[a-z0-9][a-z0-9_-]{1,63}$
version: 1                       # Optional integer (defaults to 1)
description: "Human summary"     # Optional description (also used by Auto-Router)

source: { ... }                  # Optional (defaults to type: upload)
extractor: { ... }               # Required
compliance: { ... }              # Optional (retention_days, pii_fields, local_only)
schema: { ... }                  # Required (at least 1 field)
validators: [ ... ]              # Optional list of L1 / L2 / L3 deterministic rules
routing: { ... }                 # Optional confidence, dedup, keywords, policy triggers
sink: { ... }                    # Optional (defaults to jsonl at ./data/<pipeline>.jsonl)
```

---

## `extractor`

```yaml
extractor:
  provider: auto                  # auto | demo | gemini | anthropic | openai | azure | openrouter | meta | litellm | huggingface | mistral | dashscope | zhipu | moonshot | volcengine | minimax | cohere | deepseek | xai | groq | siliconflow | together | fireworks | nvidia | ollama | lmstudio | vllm | llamacpp | openai_compat
  model: ""                       # Optional pipeline override; omit to inherit Studio Settings / TAPIS_MODEL
  fallback_model: ""              # Optional escalation model, or "none" / "off" to disable second-pass calls
  reasoning_effort: auto          # Optional: auto | none | minimal | low | medium | high | xhigh
  fallback_reasoning_effort: auto # Optional effort override used only during self-correction / escalation
  base_url: ""                    # Optional per-pipeline API endpoint (e.g. local vLLM for sensitive docs)
  api_key_env: ""                 # Optional TAPIS_EXTRACTOR_* / TAPIS_SECRET_* env var holding a pipeline-specific API key
  use_vendor_memory: true         # Inject entity-isolated historical corrections as few-shot hints
  memory_key_field: carrier_name  # Optional schema field used to group learned rules (any domain)
  instructions: |                 # Optional domain prompt guidance passed to the extractor
    Extract totals strictly excluding deposits. Preserve exact supplier TIN formatting.
```

- When `provider: auto` and `model` is omitted (the default across all 28 embedded templates), Tapis strictly honors the user's configured Studio Settings or `TAPIS_MODEL` / `TAPIS_FALLBACK_MODEL` / `TAPIS_REASONING_EFFORT` verbatim without silently rewriting model IDs.
- When `provider: auto`, Tapis picks explicitly configured credentials in order: runtime Settings / `GEMINI_API_KEY` -> `ANTHROPIC_API_KEY` -> `TAPIS_API_KEY` (`openai_compat`) -> built-in `demo`.
- Explicit provider presets across all **28 built-in providers** (`openai`, `azure`, `openrouter`, `meta`/`muse`, `huggingface`/`hf`, `litellm`, `mistral`, `dashscope`/`qwen`, `zhipu`/`glm`, `moonshot`/`kimi`, `volcengine`/`doubao`, `minimax`, `cohere`, `deepseek`, `xai`, `groq`, `siliconflow`, `together`, `fireworks`, `nvidia`/`nim`, `ollama`, `lmstudio`, `vllm`, `llamacpp`, etc.) automatically resolve their official default base URL and provider-specific env var (`OPENAI_API_KEY`, `META_API_KEY`, `MINIMAX_API_KEY`, `COHERE_API_KEY`, `HF_TOKEN`, `AZURE_OPENAI_API_KEY`, `OPENROUTER_API_KEY`, `DASHSCOPE_API_KEY`, etc.). See [LLM & Vision Model Providers Catalog](providers.md).
- Loopback OpenAI-compatible endpoints (`127.0.0.1` / `localhost` Ollama, LM Studio, vLLM, or llama.cpp) are automatically billed at `$0.00` and permitted under `compliance.local_only: true`.
- Optional top-level `meta:` block (`title`, `region`, `industry`, `tags`, `languages`, `author`) makes custom or community templates searchable across `tapis templates`, Studio Workflow Gallery, and MCP `list_templates`.

---

## `compliance`

```yaml
compliance:
  local_only: true               # Blocks cloud VLMs, remote webhooks, remote alerts, and cloud evals
  retention_days: 30             # Hourly background shredder deletes raw uploaded blobs after N days
  pii_fields:                    # Masked in dry-run previews, vendor learning rules, MCP & non-admin API
    - bank_account
    - tax_id
    - phone_number
```

---

## `schema`

Supported field `type` values: `string`, `number`, `date`, `boolean`, `array`. Both top-level fields and nested `array.items` sub-fields enforce `required`, strict scalar `type` (`date`, `number`, `boolean`), and `enum` membership automatically during validation.

```yaml
schema:
  vendor_name:
    type: string
    required: true
    description: "Legal supplier name"
    normalize: [trim]
  currency:
    type: string
    required: true
    default: "USD"
    enum: ["USD", "EUR", "MYR", "SGD"]   # Renders accessible <select> in Studio + validates membership
    normalize: [currency_code]
  invoice_date:
    type: date
    required: true
    normalize: [date_dmy_to_iso]
  is_credit_note:
    type: boolean
    default: false
  subtotal:
    type: number
    required: true
    normalize: [number_clean, round2]
  line_items:
    type: array                           # Renders dynamic editable table in Studio
    items:
      description: { type: string, normalize: [trim] }
      qty:         { type: number, normalize: [number_clean] }
      unit_price:  { type: number, normalize: [number_clean, round2] }
      amount:      { type: number, normalize: [number_clean, round2] }
```

### Supported Field Normalizers (`normalize: [...]`)

Normalizers execute in declared order after extraction and before validation (works on both scalar fields and `array.items` sub-fields):

| Normalizer | Behavior |
| :--- | :--- |
| `trim` | Trims leading and trailing whitespace |
| `uppercase` | Trims and uppercases string (`inv-01` -> `INV-01`) |
| `lowercase` | Trims and lowercases string |
| `nfkc` | Runs full Unicode NFKC compatibility normalization (halfwidth Katakana, ligatures, superscripts), strips invisible BiDi/BOM/NUL control marks, folds fullwidth ASCII & regional digits (Arabic-Indic, Persian, Thai, Devanagari, Bengali), Arabic decimal/thousands (`٫`/`٬`), and Unicode minus (`−`) |
| `strip_spaces` | Removes all internal and surrounding whitespace (after Unicode folding) |
| `strip_non_alnum` | Strips everything except letters and digits |
| `digits_only` | Folds regional Unicode digits to ASCII and strips all non-digit characters (`30-71234567-1` -> `30712345671`, `٣٠٠٠١٢٣٤٥٦٠٠٠٠٣` -> `300012345600003`) |
| `currency_code` | Maps global symbols/aliases across Americas, Europe, MEA, and APAC (`AR$`, `U$S`, `R$`, `MX$`, `S/.`, `US$`, `USD ($)`, `€`, `£`, `CHF`/`Fr.`, `zł`, `Kč`, `₺`, `₽`, `₴`, `ر.س`/`⃀`/`SAR`, `د.إ`/`AED`, `₪`, `ZAR`/`R`, `₦`, `RM`, `S$`, `¥`/`円`, `₩`/`원`, `฿`/`บาท`, `Rp`, `₫`, `₱`, `₹`/`Rs.`, `৳`, etc.) to ISO 4217 codes |
| `date_to_iso` / `date_dmy_to_iso` | Parses `DD/MM/YYYY`, `YYYY/MM/DD`, `YYYY.MM.DD.` (trailing dot), compact `YYYYMMDD`, CJK (`2026年12月8日(火)`, `2026년 12월 8일 (화)`), Japanese Wareki (`令和8年12月8日`, `R.8.12.8`, `R元.5.1`), Taiwan ROC Minguo (`民國115年12月8日`), Thai Buddhist Era (`08/12/2569`, `8 ธ.ค. 69`, `8 ธันวาคม พ.ศ. 2569`), Vietnamese, Arabic Gregorian/Levantine (hamza-tolerant), Cyrillic (`г.`/`р.`), Hebrew, Greek, Hungarian, and NFD-safe European month dates to `YYYY-MM-DD` |
| `date_mdy_to_iso` | Parses US/North American `MM/DD/YYYY` (`07/08/2026` -> `2026-07-08`, with unambiguous `DD/MM/YYYY` fallback) plus all ISO, CJK, and multilingual word dates |
| `number_clean` | Parses Anglo (`$1,240.50`), EU/LATAM (`AR$ 1.240,50`, `1.234.567,89 €`), DACH/Swiss dash-cents (`1.250,- €`, `CHF 1'250.-`), French NBSP (`1 234,50 €`), Swiss apostrophe (`CHF 1'234'567.89`), multi-dot integer (`Rp 1.250.000`), Indian (`₹ 12,34,567.89`), Arabic-Indic (`١٬٢٥٠٫٥٠ ر.س`), parenthesized negatives `(1.240,50)`, and SAP/German trailing minus (`1.240,50-`) |
| `number_clean_eu` | Explicit EU/LATAM parser where ambiguous single-dot 3-digit groups (`1.250`) are thousands (`1250`) and single commas (`1,250`) are decimals (`1.25`) |
| `round2` | Rounds numbers to 2 decimal places |
| `round_5sen` | Rounds numbers to the nearest `0.05` (cash rounding) |

---

## `validators` (3-Layer Compliance Engine)

Every validator accepts an optional conditional `when` guard:

```yaml
when:
  field: invoice_type     # Field to inspect
  equals: "A"             # Optional exact string match (case-insensitive)
  not_equals: "C"         # Optional negated string match
  in: ["A", "M"]          # Optional set membership match
  gt: 0                   # Optional numeric > threshold
  gte: 100                # Optional numeric >= threshold
  lt: 5000                # Optional numeric < threshold
  lte: 10000              # Optional numeric <= threshold
```

### L1 Declarative Validators

| `type` | Required Keys | Optional Keys | Purpose |
| :--- | :--- | :--- | :--- |
| `sum_match` | `array_field`, `item_field`, `target_field` | `tolerance`, `when`, `message` | Sum of `array_field[].item_field` equals `target_field` |
| `add_match` | `left_fields`, `target_field` | `subtract_fields`, `tolerance`, `when`, `message` | `sum(left_fields) - sum(subtract_fields)` equals `target_field` (supports discounts, withholding tax, deductions) |
| `ratio_in` | `field`, `denominator_field`, `allowed_ratios` | `tolerance`, `when`, `message` | `field / denominator_field` matches one of `allowed_ratios` (e.g. `[0.06, 0.08, 0.10]`) |
| `in_set` | `field`, `allowed_values` | `when`, `message` | Case-insensitive membership check |
| `required` | `field` | `when`, `message` | Conditional mandatory field (pair with `when` for B2B/regional mandatory rules) |
| `gt` / `gte` / `lt` / `lte` | `field` | `value`, `when`, `message` | Numeric field `>`, `>=`, `<`, or `<=` `value` |
| `regex` | `field`, `pattern` | `when`, `message` | Go RE2 regular expression match (skips empty optional fields) |
| `date_range` | `field` | `max_past_days`, `max_future_days`, `when`, `message` | Bounds ISO date relative to today |
| `date_compare` | `field`, `op`, `compare_field` | `when`, `message` | Cross-field ISO date ordering (`op`: `lt`, `lte`, `gt`, `gte`, `eq`, e.g. `due_date >= invoice_date`) |
| `lookup` | `field`, `target_pipeline`, `match_field` | `compare_field`, `compare_target`, `tolerance_pct`, `when`, `message` | Cross-document 2-way / 3-way match against approved records in another pipeline |

### L2 Sandboxed Google CEL (`type: expr`)

```yaml
- name: mixed_vat_math
  type: expr
  field: tax
  expr: 'abs(sum_product(get_list(doc, "line_items"), "net_amount", "tax_rate") - get_num(doc, "tax")) <= 0.02'
  message: "Calculated per-line tax does not match header tax"
```

Expressions are statically compiled at YAML load time and bounded by `CostLimit(50000)`. See [CEL Cookbook](cel-cookbook.md) for all built-in functions and recipes.

### L3 External Compliance Webhook (`type: webhook`)

```yaml
- name: erp_vendor_check
  type: webhook
  field: supplier_tin
  url: "https://compliance.internal/verify-tin"
  secret_env: TAPIS_COMPLIANCE_HMAC_SECRET   # Optional HMAC-SHA256 X-Tapis-Signature header (safe prefix or TAPIS_ALLOWED_SECRET_ENVS)
  headers_env:                               # Optional sandboxed auth headers resolved via pathguard
    Authorization: TAPIS_COMPLIANCE_API_KEY
  timeout_ms: 4000                           # 100..15000ms (defaults to 5000ms)
  fail_open: false                     # Fail-closed routes to NEEDS_REVIEW on network error
  message: "External supplier registry verification failed"
```

Blocked automatically when `compliance.local_only: true`. Protected against SSRF via `internal/netguard`.

---

## `routing`

```yaml
routing:
  min_confidence: 0.92                 # Below this -> NEEDS_REVIEW (default 0.90)
  on_duplicate: review_queue           # review_queue (default) | skip (marks duplicate REJECTED and skips queue/delivery)
  match_keywords:                      # Used by POST /api/v1/route/ingest & tapis ingest --auto
    - "tax invoice"
    - "sst"
  require_review_if:                   # Policy triggers force manager/admin review even when math passes
    - field: total
      op: gte                          # gt | gte | lt | lte | eq
      value: 10000
      message: "Invoices >= 10,000 require finance manager sign-off"
    - expr: 'get_bool(doc, "auto_renew") && get_num(doc, "annual_value") >= 25000'
      message: "High-value auto-renewing contract requires legal review"
```

---

## `source` & `sink`

See [Connectors Reference](connectors.md) for full configuration keys and examples for all Sources (`upload`, `folder`, `email_imap`, `s3`, webhooks) and Sinks (`jsonl`, `csv`, `csv_flat`, `postgres`, `mysql`, `mssql`, `webhook`).

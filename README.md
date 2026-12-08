# Tapis

> **Open-source document-to-database sync engine with deterministic validation, embedded regional workflow templates, and visual Human-in-the-Loop (HITL) review.**

*Tapis* (Malay for *"sift"* or *"filter"*) turns messy PDFs, scanned invoices, bank statements, bills of lading, contracts, and receipts into strictly validated, idempotently synced database records. Instead of blindly trusting LLM confidence scores, Tapis runs deterministic math, tax-ratio, regex, enum, and cross-document lookup rules on every extraction, intercepts anomalies into a fast keyboard-first review workbench, and remembers every human correction to drive up Straight-Through Processing (STP) automatically.

![Tapis Visual HITL Review Workbench with X-Ray bounding boxes and deterministic math guardrails](docs/assets/workbench-preview.png)

```text
  [Messy PDFs / Photos / Folder / IMAP / S3 / Inbound Email Webhook]
                                 |
                                 v
        +--------------------------------------------------+
        |  BYOK Multimodal VLM Extract                     |
        |  (Gemini / Anthropic / OpenAI / OpenRouter /     |
        |   Ollama + PDF Bridge + Automatic Fallback)      |
        +--------------------------------------------------+
                                 |
                                 v
        +--------------------------------------------------+
        |  3-Layer Deterministic Compliance Engine         |
        |  L1: sum_match, add_match, ratio_in, regex, enum |
        |  L2: Sandboxed Google CEL expr (iban_valid,      |
        |      luhn_valid, sum_product, mixed tax rates)   |
        |  L3: External Compliance Webhooks (VIES / ERP)   |
        +--------------------------------------------------+
                     /                        \
                [Pass]                   [Fail / Policy Trigger / Duplicate]
                  /                              \
                 v                                v
          [Auto Approve]            [Visual HITL Review Workbench]
                 \                    (PDF.js + X-Ray bbox + Dynamic Tables)
                  \                              /  -> Vendor Memory Flywheel
                   v                            v
        +--------------------------------------------------+
        |  Idempotent Sinks                                |
        |  (PostgreSQL Parent/Child ACID / Signed Webhook  |
        |   / CSV / JSONL + 1-Click Dead-Letter Replay)    |
        +--------------------------------------------------+
```

## How Tapis Compares

| Capability | Cloud OCR SaaS (Rossum / Mindee) | Document Parse APIs (LlamaParse / Reducto) | Workflow Glue (`n8n` + LLM) | **Tapis** |
| :--- | :--- | :--- | :--- | :--- |
| **Deterministic math, tax & 3-way match guardrails** | Partial templates, costly customization | None (text/JSON only) | Fragile hand-wired nodes | **3-layer engine (L1 YAML + L2 CEL + L3 Webhook)** |
| **Keyboard-first Visual HITL Review Studio** | Paid per-seat SaaS | None | None | **Built-in (`EN / 中文 / BM`, X-Ray bbox, 1-click fix)** |
| **Per-vendor correction memory flywheel** | Locked inside SaaS | None | None | **Local SQLite + portable JSON/Markdown rules** |
| **Model independence & offline air-gap** | Vendor-locked | API-locked | Manual wiring, no evals | **BYOK (Gemini/Claude/OpenAI/Ollama) + `tapis eval`** |
| **Interoperable Agent Context (zero cloud login)** | Cloud login gate | No context layer | Proprietary JSON | **MCP (12 tools + `tapis://` resources) + `context` bundles + `SKILL.md`** |

## Reproducible Guardrail Benchmark (`make bench`)

Run `make bench` (zero API keys required) to reproduce all **24 hard-document scenarios** across global, APAC, EU, and logistics templates ([`benchmarks/README.md`](benchmarks/README.md)):

| Metric | Raw High-Confidence VLM -> DB | **Tapis Guardrails** |
| :--- | :---: | :---: |
| **Dirty-Record Leakage** (math errors, wrong SST/GST/VAT, spoofed QR, bad IBAN, duplicates, 3-way overbills) | `13 / 13` (`100.0%` leaked) | **`0 / 13` (`0.0%` leaked)** |
| **Policy Sign-Off Enforced** (`>= SGD 10k` high-value, IMDG hazmat cargo) | `0 / 2` | **`2 / 2` (`100%` held for human review)** |
| **Regional Normalization Recovery** (Malay/ordinal dates, `MYR (RM)`, 5-sen rounding) | Manual cleanup | **`4 / 4` (`100%` auto-normalized)** |
| **Clean Straight-Through STP** (zero false positives) | `9 / 9` | **`9 / 9` (`100%` auto-approved)** |
| **Deterministic Guardrail Latency Overhead** | N/A | **`~42 us` avg / `< 0.1 ms` p95 per doc** |

## Why Tapis?

- **3-layer deterministic compliance (L1 YAML + L2 Google CEL + L3 Compliance Webhooks)**: Catch a `$0.01` subtotal/discount/withholding mismatch (`add_match` with `subtract_fields`), invalid array row fields, conditional mandatory fields (`when` + `required`), date ordering (`date_compare`), numeric bounds (`gt`/`gte`/`lt`/`lte`), invalid regional tax rates (`ratio_in`), mixed per-line tax totals (`sum_product`), bad SEPA IBAN (`iban_valid`), Luhn/ISO 7064 Mod-N digits (`luhn_valid`/`luhn_mod_n`), weighted country tax ID checksums (`weighted_sum`/`weighted_sum_alphabet`), authenticated external VIES/ERP API checks (`type: webhook` with `headers_env`), or high-value sign-off triggers (`routing.require_review_if`) before dirty data ever touches your database.
- **Strict YAML + IDE Autocomplete + 18/18 Template Verification Fixtures**: Enforces strict `KnownFields(true)` YAML parsing, [`schemas/pipeline.schema.json`](schemas/pipeline.schema.json) IDE autocomplete + 24/24 CI JSON Schema parity, and recursive `templates/fixtures/**/*.json` regression suites covering 100% of embedded templates (`make test-fixtures`).
- **Dual-Audience Visual HITL Review Studio (`EN / 中文 / BM`)**: Define any workflow in plain YAML (`string`, `number`, `date`, `boolean`, `enum`, and arbitrary `array` tables such as `line_items`, `transactions`, or `containers`). Finance/ops reviewers get plain-language controls, multi-page PDF.js auto-page jump, 90/180/270 rotation-aligned bounding boxes, drag-to-pan + Ctrl/Cmd-wheel zoom, per-field AI diff/reset pills, unsaved-change & destructive-action confirmation guards, and keyboard shortcuts (`Tab`, `J`/`K`, `X`, `Cmd/Ctrl + Enter`), while developers retain raw `snake_case` schema keys on hover and full YAML rule access.
- **Global & regional workflow templates built in**: Scaffold production pipelines for any country or enterprise workflow in one command (`tapis templates`, `tapis init --template ...`) or 1-click from the **Workflow Template Gallery** inside the UI.
- **Vendor Learning Rules + Accuracy Benchmark**: Opt-in per-vendor human corrections (`vendor_key` isolated, PII-masked, multi-field diff expansion) auto-inject as targeted few-shot hints on future extractions. Run `tapis eval` or the Accuracy Benchmark UI (with expandable per-document mismatch diagnostics and monthly spend caps) before switching AI models.
- **Declarative Normalizers, QR Decoding & Multi-Page PDF Splitting**: Built-in post-extraction field normalizers (`date_dmy_to_iso`, `currency_code`, `number_clean`, `round2`, `round_5sen`, `trim`, `uppercase`), pure-Go QR code decoding (`_qr_codes` + CEL `qr_contains` with 25 MP decompression guard), pipeline-level `extractor.instructions`, and pure-Go multi-page copier PDF splitting (`split_pdf_pages` / `?split=true`).
- **Declarative Auto-Router & Messaging Webhooks**: Route mixed incoming documents automatically via YAML `routing.match_keywords` (`POST /api/v1/route/ingest`, `tapis ingest --auto`), plus verified Telegram Bot and WhatsApp Cloud API inbound webhooks alongside Email IMAP (`UID BODY.PEEK[]`), AWS SigV4 S3, and folder watchers.
- **Enterprise Governance, RBAC, Dry-Run & Alerts**: In-memory **Test Preview Sandbox** inside Workflow Studio (`POST /api/v1/pipelines/dry-run`), optional single-token (`TAPIS_AUTH_TOKEN`) or multi-user RBAC (`TAPIS_USERS` with `admin` / `manager` / `clerk` tiered approvals & `422` Exception Override flow), GDPR/PDPA controls (`compliance.retention_days` auto-shredding, `pii_fields` masking, full-egress `local_only` blocker), AES-256-GCM at-rest key encryption (`TAPIS_MASTER_KEY`), Master+Detail `csv_flat` accounting export with CSV formula-injection protection, and Slack / MS Teams / JSON alert webhooks.
- **16 Built-in LLM & Vision Providers + Live Model Discovery ([`docs/providers.md`](docs/providers.md))**: Native multimodal PDF/image adapters for **Google Gemini** (`gemini-3.8-flash`, `gemini-3.5-flash-lite`, `x-goog-api-key` header auth, thinking-part filtering) and **Anthropic Claude** (`claude-sonnet-5-5`, `claude-haiku-5-5`, `claude-opus-5-5`), plus zero-config presets for **OpenAI** (`gpt-6.2-sol`, `gpt-6.1-terra`), **OpenRouter**, **Mistral AI**, **Alibaba Qwen (DashScope)**, **DeepSeek**, **xAI Grok**, **Groq**, **Together AI**, **Fireworks AI**, **Ollama** (`qwen3-vl:8b`, `gemma4:12b`, `glm-ocr`), **LM Studio**, **vLLM / SGLang**, and custom OpenAI-compatible gateways, plus 1-click **Fetch Live Models** (`POST /api/v1/settings/models`), `tapis providers` CLI, `fallback_model` auto-escalation, and zero-key `demo` mode.

## Quickstart (30 Seconds, Zero API Key Required)

### Option 1: Docker Compose (Fastest, zero Go/Node install, `poppler-utils` preinstalled)

```bash
git clone https://github.com/tapis-dev/tapis.git && cd tapis
docker compose up --build
```

Open **http://127.0.0.1:8080** in your browser and click **"Load Sample"** in the top bar (or drag-and-drop any PDF/PNG/JPG) to watch Tapis extract fields, catch a deterministic math discrepancy, highlight bounding boxes in X-Ray mode, save your fix into Vendor Memory, and sync idempotently to the sink.

Want a public self-resetting sandbox (e.g. `demo.tapis.dev` on Fly.io or Railway)? See [`examples/demo-sandbox/`](examples/demo-sandbox/).

### Option 2: Build single binary from source (Go 1.26+ & pnpm 10+)

```bash
make build
./bin/tapis up --pipeline examples/pipelines/supplier_invoices.yaml
```

### Option 3: Scaffold from the Embedded Global Template Registry

```bash
# List all 18 built-in multi-continent & industry templates
./bin/tapis templates

# Scaffold a template locally and launch it immediately
./bin/tapis init --template apac/my-sst-einvoice --out ./my_invoice.yaml
./bin/tapis up --pipeline ./my_invoice.yaml
```

Built-in templates (also installable with 1 click in **YAML Pipeline Studio -> Workflow Template Gallery**):

| Template ID | Category | Highlights |
| :--- | :--- | :--- |
| `global/ap-invoice` | Global | AP invoice with `line_items`, `currency` enum, `sum_match`, `add_match`, high-value sign-off |
| `global/purchase-order` | Global | Procurement PO with `incoterms` enum, `urgent_order` boolean review trigger |
| `global/bank-statement` | Global | Dynamic `transactions` ledger array table, multi-currency balance fields |
| `global/contract-summary` | Global | SaaS/MSA contract metadata with `auto_renew` boolean & ACV threshold triggers |
| `apac/my-sst-einvoice` | APAC | Malaysia LHDN TIN regex, conditional `when` + `ratio_in` 6%/8%/10% SST check, RM 10k trigger |
| `apac/my-myinvois-full` | APAC | Full LHDN MyInvois with 12-digit SSM/BRN, Classification Code, DMY/Malay date normalizer, QR domain check, `csv_flat` export |
| `apac/sg-gst-invoice` | APAC | Singapore ACRA UEN regex, conditional 9% IRAS GST `ratio_in` verification |
| `apac/my-sg-payment-slip` | APAC | DuitNow / IBG / PayNow / FAST bank transfer slip with DMY dates & status CEL guard |
| `apac/my-expense-receipt` | APAC | MY/SG staff expense receipt with 5-sen cash rounding & service charge CEL math |
| `apac/my-sg-3way-invoice` | APAC | 3-Way Match AP Invoice demonstrating cross-document `lookup` against PO & DO |
| `ar/afip-factura` | LATAM / AR | Argentina AFIP/ARCA Factura (A/B/C/M): Spanish dates, `AR$` EU decimals, Mod-11 CUIT CEL, `when.in` IVA rates |
| `br/nfe-invoice` | LATAM / BR | Brazil NF-e / DANFE: Portuguese dates, `R$` EU decimals, dual Mod-11 CNPJ CEL, 44-digit Chave de Acesso |
| `eu/eu-vat-invoice` | EU | EU/UK/CH VAT invoice with EU/Swiss number normalizers, `reverse_charge` boolean, full EU VAT bands, Mod-97 SEPA IBAN |
| `jp/qualified-invoice` | APAC / JP | Japan NTA Qualified Invoice (適格請求書): fullwidth `nfkc`, Wareki (`令和`) date, T-number Mod-9 CEL, mixed 8%/10% tax |
| `kr/tax-invoice` | APAC / KR | Korea NTS Electronic Tax Invoice (전자세금계산서): Korean date/KRW, 10-digit BRN weighted CEL checksum, 10% VAT |
| `logistics/bill-of-lading` | Global | Ocean B/L with dynamic `containers` table, `freight_terms` enum, `memory_key_field: carrier_name`, hazmat review trigger |
| `sa/zatca-einvoice` | MEA / SA | Saudi ZATCA Fatoora e-Invoice: Arabic-Indic digits, Arabic dates, `ر.س`/`⃀` SAR, 15-digit VAT ID, 15% VAT |
| `us/sales-invoice` | North America / US | US/CA Sales & AP Invoice: `date_mdy_to_iso` (`MM/DD/YYYY`), IRS EIN regex, multi-state sales tax |

Community templates are auto-discovered from any `templates/<region-or-industry>/*.yaml` directory with zero Go/UI edits, and external community packs can be loaded via `TAPIS_TEMPLATE_DIRS` or installed directly via `tapis init --from https://.../pipeline.yaml`.

### Option 4: Enable a Real VLM (BYOK) & Optional Self-Hosted Auth Lock

Configure keys in the **Settings** tab at runtime or via environment variables:

```bash
# Option A: Google Gemini (native PDF & image vision)
export GEMINI_API_KEY="AIza..."

# Option B: Anthropic Claude (native PDF & image vision)
export ANTHROPIC_API_KEY="sk-ant-..."

# Option C: OpenAI / OpenRouter / local Ollama (auto-rasterizes PDFs via pdftoppm or pure-Go text fallback)
export TAPIS_API_BASE="https://api.openai.com/v1"
export TAPIS_API_KEY="sk-..."
export TAPIS_MODEL="gpt-4o-mini"

# Optional: Encrypt stored BYOK keys at rest in SQLite with AES-256-GCM
# export TAPIS_MASTER_KEY="replace-with-strong-32-char-master-key"
# Optional: Single admin token OR multi-user RBAC (admin / manager / clerk)
export TAPIS_AUTH_TOKEN="replace-with-strong-random-token"
# export TAPIS_USERS="alice:admin-secret:admin,bob:mgr-secret:manager,claire:clerk-secret:clerk"
# export TAPIS_ALERT_WEBHOOK_URL="https://hooks.slack.com/services/..."

./bin/tapis up
```

## CLI Commands

```bash
tapis up [--addr :8080] [--db ./data/tapis.db] [--auth-token ...] [--users "alice:pass:admin,..."] [--pipeline ./pipeline.yaml]
tapis templates [--region JP] [--industry finance] [--query invoice]
tapis providers [--category cloud|gateway|local|builtin] [--json]
tapis init --template jp/qualified-invoice [--out ./my_invoice.yaml] [--force]
tapis init --from https://raw.githubusercontent.com/.../pipeline.yaml [--out ./custom.yaml]
tapis validate examples/pipelines/*.yaml templates/*/*.yaml
tapis test --fixture templates/fixtures/eu-vat-invoice.json [--pipeline ./custom.yaml]
tapis ingest --auto --split --dir ./scans --concurrency 4 [--server http://localhost:8080] [--token ...] [--user ...]
tapis eval --pipeline supplier_invoices [--provider gemini --model gemini-3.8-flash]
tapis mcp [--db ./data/tapis.db] [--pipeline ./pipeline.yaml] [--read-only]
tapis context export --out ./tapis-context [--include-records]
tapis context import --dir ./tapis-context [--dry-run]
tapis version
```

## SDKs, MCP Server, OpenAPI & Documentation

- **Model Context Protocol (MCP) Server (`tapis mcp`)**: Zero-dependency stdio JSON-RPC server exposing 12 deterministic tools (including `list_vendor_rules`) and standard `tapis://` MCP `resources` for Claude Desktop, Cursor, Antigravity, and AI agents with automatic PII masking and policy guardrails: [`docs/mcp.md`](docs/mcp.md)
- **Sovereign Interoperable Context & Portable Agent Skill**: Export/import all pipelines and learned vendor rules as Git-friendly plain text (`tapis context export` / `import`), plus a reusable end-user Agent Skill at [`skills/tapis/SKILL.md`](skills/tapis/SKILL.md): [`docs/interoperable-context.md`](docs/interoperable-context.md)
- **TypeScript / JavaScript SDK** (zero dependencies, `Bearer` + multi-user RBAC auth, typed `TapisError`): [`sdk/typescript/`](sdk/typescript/)
- **Python SDK** (zero dependencies, `Bearer` + multi-user RBAC auth, typed `TapisAPIError`): [`sdk/python/`](sdk/python/)
- **OpenAPI 3.1 Specification**: [`docs/openapi.yaml`](docs/openapi.yaml) and live `GET /api/v1/openapi.json`
- **Complete Developer Reference Docs**:
  - [Declarative Pipeline YAML Reference](docs/pipeline-reference.md)
  - [Google CEL Cookbook](docs/cel-cookbook.md)
  - [Connectors Reference (Sources & Sinks)](docs/connectors.md)
  - [Self-Hosting & Security Guide](docs/self-hosting.md)
  - [Architecture Overview](docs/architecture.md)
  - [UX Copy Guidelines & Guardrail Linter](docs/ux-copy-guidelines.md) (`pnpm check:copy`)
- **Reproducible Benchmark Pack**: [`benchmarks/`](benchmarks/) (`make bench`: 24 hard-document scenarios proving 0% dirty-record leakage vs 100% raw confidence-only VLM leakage at `< 0.1 ms` overhead)
- **Ready-to-Run Integration & Demo Stacks**: [`examples/integrations/`](examples/integrations/) (PostgreSQL ACID stack, 100% air-gapped Ollama offline stack, Xero HMAC webhook bridge, TS/Python batch SDK scripts) and [`examples/demo-sandbox/`](examples/demo-sandbox/) (public zero-egress hourly-reset sandbox)
- **Homebrew Formula**: [`packaging/homebrew/tapis.rb`](packaging/homebrew/tapis.rb)

## Declarative Pipeline YAML

Pipelines are plain Git-friendly YAML files with conditional rules, enums, booleans, dynamic arrays, and risk triggers:

```yaml
pipeline: my_sst_einvoice
version: 1
description: "Malaysia LHDN MyInvois / SST tax invoice with conditional rate and policy checks"

extractor:
  provider: auto
  model: gemini-3.5-flash-lite
  fallback_model: gemini-3.8-flash
  use_vendor_memory: true

schema:
  supplier_name: { type: string, required: true }
  supplier_tin:  { type: string, required: true }
  invoice_number:{ type: string, required: true }
  invoice_date:  { type: date,   required: true }
  currency:      { type: string, required: true, default: "MYR", enum: ["MYR", "USD", "SGD", "EUR"] }
  is_einvoice_validated: { type: boolean, default: false }
  subtotal:      { type: number, required: true }
  sst_amount:    { type: number, default: 0 }
  total:         { type: number, required: true }
  line_items:
    type: array
    items:
      description: { type: string }
      qty:         { type: number }
      unit_price:  { type: number }
      amount:      { type: number }

validators:
  - name: lhdn_tin_format
    type: regex
    field: supplier_tin
    pattern: "^[A-Z]{1,2}[0-9]{10,12}$"
  - name: malaysia_sst_rate_check
    type: ratio_in
    when: { field: sst_amount, gt: 0 }
    field: sst_amount
    denominator_field: subtotal
    allowed_ratios: [0.06, 0.08, 0.10]
    tolerance: 0.005
  - name: sepa_iban_check_example
    type: expr
    field: supplier_iban
    expr: '!has_field(doc, "supplier_iban") || iban_valid(get_str(doc, "supplier_iban"))'
    message: "Optional SEPA IBAN failed ISO 13616 Mod-97 check"

routing:
  min_confidence: 0.92
  on_duplicate: review_queue
  require_review_if:
    - field: total
      op: gte
      value: 10000
      message: "Invoices >= RM 10,000 require finance manager sign-off"

sink:
  type: jsonl
  path: ./data/my_sst_einvoice.jsonl
  idempotency_key: "{{ supplier_tin }}::{{ invoice_number }}"
```

## Project Layout

See [docs/architecture.md](docs/architecture.md) for the full state machine, storage schema, and plugin boundaries, and [docs/self-hosting.md](docs/self-hosting.md) for production deployment and security hardening.

```text
cmd/tapis/            Minimalist CLI entrypoint (up, templates, init, validate, test, ingest, eval, version)
schemas/              JSON Schema (pipeline.schema.json) for VS Code / Cursor YAML autocomplete
templates/            18 auto-discovered global templates (AR, BR, EU, JP, KR, MY, SA, SG, US, Global) + 18/18 fixtures
internal/textnorm/    Shared zero-dependency Unicode numeral folding and global locale number parser
internal/expr/        Sandboxed Google CEL compiler & evaluator (CostLimit + financial/IBAN/Luhn/weighted_sum helpers)
internal/netguard/    SSRF-safe outbound HTTP client (blocks IMDS/private ranges, disables unsafe redirects)
internal/plugin/      Public Go interfaces: Source, Extractor, Validator, Sink
internal/pipeline/    YAML pipeline parser, schema verifier, and idempotency key renderer
internal/store/       Pure-Go SQLite persistence (WAL mode, embedded SQL migrations)
internal/validator/   Deterministic math, ratio_in, in_set, regex, date_range, lookup, and policy triggers
internal/extractor/   Built-in demo, Gemini, Anthropic, OpenAI-compat + hardened PDF rasterizer/text bridge
internal/source/      Folder watcher, TLS IMAP poller, and pure-Go AWS SigV4 S3 poller
internal/sink/        Process-locked CSV/Flat CSV/JSONL, PostgreSQL Parent/Child ACID, Signed Webhook
internal/eval/        Golden dataset regression runner (accuracy, validator pass, cost, latency)
internal/engine/      Document state machine + Vendor Learning Rules Flywheel + Compliance controls
internal/api/         REST API server, RBAC/Auth, SSE live stream, OpenAPI 3.1 schema, health & metrics
internal/ctxbundle/   Sovereign plain-text context bundle exporter & idempotent importer (YAML + JSON + Markdown)
internal/mcp/         Zero-dependency Model Context Protocol (MCP) stdio server (12 tools + tapis:// resources)
internal/webui/       Go embed wrapper serving the code-split Acid-Swiss React Review Studio
skills/tapis/         Portable end-user Agent Skill (SKILL.md) for any Agent Skills-compatible client
web/                  React + Vite + TypeScript Visual HITL Review Studio (EN / 中文 / BM)
sdk/                  Zero-dependency TypeScript and Python SDKs with auth & tests
examples/             Starter YAML pipelines + ready-to-run integration stacks
```

## Contributing

Contributions are very welcome! Whether you want to add a regional/industry workflow template under `templates/`, build a new Sink/Source plugin, improve the review UI, or challenge Tapis with a notoriously messy document sample, please read [CONTRIBUTING.md](CONTRIBUTING.md).

Have a gnarly invoice, skewed photo, or multilingual receipt? Open a [Hard Document Challenge](.github/ISSUE_TEMPLATE/hard_document.yml) issue.

## License

Licensed under the [Apache License 2.0](LICENSE).

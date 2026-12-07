# Tapis

> **Open-source document-to-database sync engine with deterministic validation and visual Human-in-the-Loop (HITL) review.**

*Tapis* (Malay for *"sift"* or *"filter"*) turns messy PDFs, scanned invoices, delivery orders, and receipts into strictly validated, idempotently synced database records. Instead of blindly trusting LLM confidence scores, Tapis runs deterministic math and business rules on every extraction, intercepts anomalies into a fast keyboard-first review workbench, and remembers every human correction to improve future accuracy.

```text
  [Messy PDFs / Photos / Uploads]
                 |
                 v
        +------------------+
        |  BYOK VLM Extract |  (Gemini / OpenAI / Anthropic / Ollama / Built-in Demo)
        +------------------+
                 |
                 v
        +------------------+
        |  Deterministic   |  (Line-item math, subtotal + tax == total, date bounds,
        |    Validators    |   required fields, business-key duplicate detection)
        +------------------+
           /            \
      [Pass]           [Fail / Low Confidence / Duplicate]
        /                  \
       v                    v
  [Auto Approve]     [Visual HITL Review Workbench]
        \              (Split-pane preview + bbox highlight + Tab / Cmd+Enter)
         \            /  -> Saves Vendor Correction Memory (Few-Shot Flywheel)
          v          v
        +------------------+
        | Idempotent Sinks |  (SQLite / Webhook / JSONL / Postgres-ready interface)
        +------------------+
```

## Why Tapis?

- **Deterministic guardrails over LLM guesswork**: Catch a `$0.01` subtotal mismatch, missing tax line, or duplicate invoice number before it ever touches your database.
- **Keyboard-first Visual Review Workbench**: Inspect the source document side-by-side with flagged fields pinned at the top. Navigate with `Tab`, approve with `Cmd/Ctrl + Enter`, and reject with `Cmd/Ctrl + Backspace`.
- **Vendor Correction Flywheel**: Every human fix is recorded per vendor fingerprint and injected as targeted few-shot hints on future documents from the same vendor, driving up Straight-Through Processing (STP) rate automatically.
- **Single-binary, zero-CGO self-hosting**: Pure Go + embedded SQLite (WAL mode) + embedded React UI. Run `tapis up` and open `http://localhost:8080` in seconds.
- **Native multimodal BYOK extractors**: Built-in adapters for **Gemini** (native PDF/image), **Anthropic** (native PDF/image), **OpenAI-compatible** (OpenAI, OpenRouter, Ollama, vLLM), plus a zero-API-key Demo extractor and automatic `fallback_model` escalation.
- **Production sources & idempotent sinks**: Ingest via Web drag-and-drop, REST API, `tapis ingest`, local `folder` watch, or `email_imap` attachment polling; deliver idempotently to `postgres`, `webhook`, `csv`, or `jsonl` with 1-click dead-letter replay.

## Quickstart (30 Seconds)

### Option 1: Run from source (Go 1.24+)

```bash
git clone https://github.com/tapis-dev/tapis.git
cd tapis
make build
./bin/tapis up --pipeline examples/pipelines/supplier_invoices.yaml
```

Open **http://localhost:8080** in your browser.

No API key is required to try it out: click **"Load Sample Messy Invoice"** in the top bar (or upload any PDF/PNG/JPG) to see Tapis extract fields, catch a deterministic math discrepancy, route it into the split-pane Review Workbench, save your correction to Vendor Memory, and deliver idempotently to the sink.

### Option 2: Docker Compose

```bash
docker compose up --build
```

### Option 3: Enable a real VLM (BYOK)

Tapis works with any OpenAI-compatible vision endpoint (OpenAI, Gemini OpenAI-compat, OpenRouter, or local Ollama):

```bash
# Option A: Google Gemini (native PDF & image vision)
export GEMINI_API_KEY="AIza..."

# Option B: Anthropic Claude (native PDF & image vision)
export ANTHROPIC_API_KEY="sk-ant-..."

# Option C: OpenAI / OpenRouter / local Ollama (OpenAI-compatible)
export TAPIS_API_BASE="https://api.openai.com/v1"
export TAPIS_API_KEY="sk-..."
export TAPIS_MODEL="gpt-4o-mini"

./bin/tapis up
```

## CLI Commands

```bash
tapis up [--addr :8080] [--db ./data/tapis.db] [--pipeline examples/pipelines/supplier_invoices.yaml]
tapis validate examples/pipelines/*.yaml
tapis ingest --pipeline supplier_invoices --file ./invoice.pdf [--server http://localhost:8080]
tapis ingest --pipeline supplier_invoices --dir ./invoices --concurrency 4 [--server http://localhost:8080]
tapis eval --pipeline supplier_invoices [--provider gemini --model gemini-2.5-flash]
tapis version
```

## SDKs & Integrations

- **TypeScript / JavaScript SDK** (zero dependencies): [`sdk/typescript/`](sdk/typescript/)
- **Python SDK** (zero dependencies): [`sdk/python/`](sdk/python/)
- **Inbound Email Webhook**: `POST /api/v1/pipelines/{name}/inbound-email` (Postmark / Resend / Mailgun / generic base64 JSON attachments)
- **Homebrew Formula**: [`packaging/homebrew/tapis.rb`](packaging/homebrew/tapis.rb)

## Declarative Pipeline YAML

Pipelines are plain Git-friendly YAML files:

```yaml
pipeline: supplier_invoices
version: 1

extractor:
  provider: auto          # auto (uses BYOK env if set, else built-in demo) | openai_compat | demo
  model: gpt-4o-mini
  use_vendor_memory: true

schema:
  vendor_name:  { type: string, required: true }
  invoice_no:   { type: string, required: true }
  invoice_date: { type: date,   required: true }
  currency:     { type: string, default: "USD" }
  line_items:
    type: array
    items:
      description: { type: string }
      qty:         { type: number }
      unit_price:  { type: number }
      amount:      { type: number }
  subtotal:     { type: number, required: true }
  tax:          { type: number, default: 0 }
  total:        { type: number, required: true }

validators:
  - name: line_items_match_subtotal
    type: sum_match
    array_field: line_items
    item_field: amount
    target_field: subtotal
    tolerance: 0.01
    message: "Line item amounts do not sum to subtotal"
  - name: grand_total_math
    type: add_match
    left_fields: [subtotal, tax]
    target_field: total
    tolerance: 0.01
    message: "Subtotal + tax does not equal grand total"
  - name: positive_total
    type: gt
    field: total
    value: 0
    message: "Grand total must be greater than zero"

routing:
  min_confidence: 0.90
  on_duplicate: review_queue

sink:
  type: jsonl             # jsonl | webhook
  path: ./data/delivered_invoices.jsonl
  idempotency_key: "{{vendor_name}}:{{invoice_no}}"
```

## Project Layout

See [docs/architecture.md](docs/architecture.md) for the full state machine, storage schema, and plugin boundaries.

```text
cmd/tapis/            Minimalist CLI entrypoint (up, validate, ingest, version)
internal/plugin/      Public Go interfaces: Source, Extractor, Validator, Sink
internal/pipeline/    YAML pipeline parser and schema verifier
internal/store/       Pure-Go SQLite persistence (5 core tables, embedded migrations)
internal/validator/   Deterministic math, format, and duplicate validators
internal/extractor/   Built-in demo extractor + BYOK OpenAI-compatible VLM extractor
internal/sink/        Idempotent Webhook and JSONL sinks
internal/engine/      Document state machine + Vendor Correction Few-Shot Flywheel
internal/api/         REST API server and health/metrics endpoints
internal/webui/       Go embed wrapper serving the React Review Workbench
web/                  React + Vite + TypeScript Visual HITL Review UI
examples/pipelines/   Ready-to-run YAML pipeline examples
```

## Contributing

Contributions are very welcome! Whether you want to add a new Sink/Source plugin, improve the review UI, or challenge Tapis with a notoriously messy document sample, please read [CONTRIBUTING.md](CONTRIBUTING.md).

Have a gnarly invoice, skewed photo, or multilingual receipt? Open a [Hard Document Challenge](.github/ISSUE_TEMPLATE/hard_document.yml) issue.

## License

Licensed under the [Apache License 2.0](LICENSE).

# Tapis Architecture

Tapis is a single-binary, zero-CGO document-to-database sync engine designed around **deterministic validation**, **declarative global workflow templates**, and **visual Human-in-the-Loop (HITL) review**.

## Core Pipeline Flow

1. **Ingest & Deduplicate**: Every file entering a pipeline (via Web upload, REST API, `tapis ingest --dir`, `folder` watcher, `email_imap`, `s3` SigV4 poller, or `inbound-email` webhook) is hashed (`SHA-256`). Exact file duplicates are returned idempotently without re-incurring model extraction costs.
2. **Extract (BYOK VLM / Demo)**: The configured `ExtractorPlugin` extracts typed JSON fields, per-field confidence scores, and optional normalized bounding boxes (`0.0..1.0`).
   - Native REST adapters for Google Gemini and Anthropic send PDFs and images directly.
   - `openai_compat` (OpenAI, OpenRouter, Ollama, vLLM) automatically bridges PDFs via `pdftoppm` rasterization (up to 4 PNG pages) or a pure-Go PDF text-stream extraction fallback.
   - When `use_vendor_memory: true`, recent human corrections for the same vendor fingerprint are injected as few-shot hints.
   - When `fallback_model` is configured and primary extraction fails validation or confidence, Tapis automatically escalates once to the fallback model.
3. **3-Layer Deterministic Validate & Policy Triggers**: The `validator` engine evaluates:
   - **L1 (Declarative Core)**: Schema required + `enum` checks, conditional `when` guards, `sum_match`, `add_match`, `ratio_in`, `in_set`, `gt`, `gte`, `regex`, `date_range`, and cross-document `lookup` (2-way/3-way matching).
   - **L2 (Sandboxed CEL Expressions)**: `type: expr` and `routing.require_review_if[].expr` powered by pure-Go `cel.dev/cel-go` (`internal/expr`), compiled statically at YAML load time with `CostLimit(50000)` and built-in financial/compliance pure functions (`sum_product` for mixed line-item tax rates, `iban_valid` ISO 13616 Mod-97, `luhn_valid`, `has_field`, `get_num`/`get_str`/`get_bool`).
   - **L3 (External Compliance Webhooks)**: `type: webhook` calls external verification endpoints (VIES / LHDN / internal ERP) with optional `HMAC-SHA256` signing and fail-closed routing to `NEEDS_REVIEW` when unavailable.
   - Cross-document business-key duplicate checks (`idempotency_key`) and risk policy triggers (`routing.require_review_if`).
4. **Route**:
   - All deterministic rules pass AND no `require_review_if` triggers fire AND `min_confidence >= routing.min_confidence` -> `APPROVED_AUTO` -> `DELIVERING` -> `DELIVERED`.
   - Any rule fails, policy trigger fires, confidence is below threshold, or business key duplicates an existing record -> `NEEDS_REVIEW`.
5. **Visual HITL Review & Correction Flywheel**: Reviewers inspect the source image or multi-page PDF.js canvas side-by-side with dynamic schema-driven fields (`enum` dropdowns, `boolean` toggles, and arbitrary `type: "array"` tables) and X-Ray bounding boxes. Approving edited values re-runs deterministic validators, records the diff in `corrections` (keyed by `vendor_key`), and delivers idempotently to the configured `SinkPlugin`.

## Security & Optional Self-Hosted Auth Lock

- On `localhost`, Tapis defaults to zero-auth single-user developer mode (`tapis up`).
- When `TAPIS_AUTH_TOKEN` (or `--auth-token`) is set, all `/api/v1/*` endpoints (except `/api/v1/health` and `/api/v1/auth/*`) require constant-time verification via `Authorization: Bearer`, `X-Tapis-Token`, HTTP Basic password, or an HMAC-SHA256 signed `HttpOnly` `SameSite=Lax` session cookie issued by `POST /api/v1/auth/login`.

## Storage Schema (SQLite WAL Mode)

All state lives in SQLite (`WAL` mode, `busy_timeout=5000`, foreign keys enforced) via embedded SQL migrations (`internal/store/migrations/`):

- `pipelines`: Declarative YAML pipeline definitions and version metadata.
- `documents`: Document metadata, SHA-256 dedup index, lifecycle state, vendor key, and final approved payload.
- `extractions`: Per-attempt model output, confidence map, bounding boxes, validation errors, token cost, and latency.
- `corrections`: Human edit diffs and reviewer notes driving the Vendor Correction Few-Shot Flywheel.
- `deliveries`: Idempotent sink delivery audit trail keyed by `(idempotency_key, sink_type)`.
- `runtime_settings`: Runtime BYOK provider configuration and monthly USD spend guardrail.
- `eval_runs`: Golden dataset regression run metrics and per-document accuracy diffs.

## Embedded Template Registry (`templates/`), JSON Schema & Fixtures

Workflow templates live under `templates/{global,apac,eu,logistics}/*.yaml` (linked to `schemas/pipeline.schema.json` for IDE intellisense) and are embedded directly into the Go binary via `//go:embed`. Pass/fail regression suites under `templates/fixtures/*.json` are executed automatically during `go test ./...`, `tapis test --fixture`, and GitHub Actions CI.

## Plugin Extension Boundaries

Keep core orchestration vendor-agnostic by implementing the 4 interfaces in `internal/plugin/interfaces.go`:

- `SourcePlugin`: Watch external inputs (local folders, S3, IMAP, webhooks, messaging channels).
- `ExtractorPlugin`: Plug in cloud VLMs, local Ollama/vLLM models, or dedicated OCR/layout parsers.
- `ValidatorPlugin`: Add domain-specific deterministic or compliance rules.
- `SinkPlugin`: Deliver idempotently to PostgreSQL (JSONB or Parent/Child ACID), HMAC-signed webhooks, CSV, JSONL, or ERP/accounting APIs.

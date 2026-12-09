# Tapis Architecture

Tapis is a single-binary, zero-CGO document-to-database sync engine designed around **deterministic validation**, **declarative global workflow templates**, and **visual Human-in-the-Loop (HITL) review**.

## Core Pipeline Flow

1. **Ingest, Split, Route & Deduplicate**: Every file entering a pipeline (via Web upload, Auto-Router `POST /api/v1/route/ingest` using declarative YAML `routing.match_keywords`, Telegram/WhatsApp webhooks, `inbound-email`, `tapis ingest --auto --split`, `folder`, `email_imap`, or `s3` SigV4 poller) can optionally be split page-by-page (`pdfcpu`) and is deduplicated via `SHA-256`.
2. **Universal Format Bridge, Extract, Prompt-Injection Isolation, QR Decode & Normalize**:
   - Converts unstructured formats in pure Go (`internal/extractor/doc_bridge.go`: `.xlsx`, `.docx`, `.pptx`, `.eml`, `.html`, `.csv`/`.tsv`, `.xml`, `.json`, `.tiff`/`.bmp` -> PNG, plus optional HEIC and 12-to-24-page PDF bridge).
   - Enforces `compliance.local_only` and bounded extraction concurrency (`TAPIS_MAX_CONCURRENT_INGEST`, default 8) before calling any VLM over `netguard.SafeHTTPClient`.
   - Wraps untrusted document text in per-call randomized nonce-bounded `<untrusted_document_data>` delimiters (`internal/extractor/prompt_guard.go`), injects pipeline-level `extractor.instructions` and historical Vendor Memory hints, decodes embedded QR codes (`gozxing` -> `_qr_codes` / `_qr_first`), scans both raw payloads and VLM-extracted field values for hidden-HTML smuggling / instruction overrides / zero-width steganography (`_security_flags`), and applies declarative `schema.<field>.normalize` pipelines prior to validation.
3. **3-Layer Deterministic Validate, Error-Feedback Self-Correction & Policy Triggers**: The `validator` engine evaluates:
   - **L1 (Declarative Core)**: Top-level and nested `array.items` schema checks (`required`, strict `date`/`number`/`boolean`/`array` types, `enum`), conditional `when` guards (`equals`, `not_equals`, `in`, `gt`/`gte`/`lt`/`lte`), `required`, `sum_match`, `add_match` (with optional `subtract_fields`), `ratio_in`, `in_set`, `gt`, `gte`, `lt`, `lte`, `regex` (bounded cache), `date_range`, `date_compare`, and cross-document `lookup` (2-way/3-way matching).
   - **L2 (Sandboxed CEL Expressions)**: `type: expr` and `routing.require_review_if[].expr` powered by pure-Go `cel.dev/cel-go` (`internal/expr`), compiled statically at YAML load time with `CostLimit(50000)` and 21 built-in financial/compliance pure functions (`sum_product`, `iban_valid`, `luhn_valid`, `luhn_mod_n`, `weighted_sum`, `weighted_sum_alphabet`, `digits_only`, `digit_at`, `char_at`, `distinct_chars`, `qr_contains`, `has_field`, `get_*`).
   - **L3 (External Compliance Webhooks)**: `type: webhook` calls external verification endpoints (VIES / LHDN / internal ERP) with optional `HMAC-SHA256` signing (`secret_env`), sandboxed auth headers (`headers_env`), and fail-closed routing to `NEEDS_REVIEW` when unavailable.
   - **Deterministic Self-Correction Loop & Verified Auto-Learning**: When a real VLM fails validation on attempt 1 (non-duplicate, non-quarantined), Tapis feeds exact failed rule names, fields, and messages back into the VLM (`SELF-CORRECTION FEEDBACK FROM DETERMINISTIC VALIDATOR`) for a single targeted repair pass (escalating to `fallback_model` if configured). When attempt 2 passes all validators and confidence checks with zero security flags, Tapis automatically promotes the deduplicated, PII-masked Attempt 1 -> Attempt 2 diff into a vendor learning rule (`reviewer: "auto-self-correction"`, opt-out via `TAPIS_DISABLE_AUTO_LEARNING=true`, audited as `self_correction_rule_learned`) so future documents from that vendor pass on attempt 1.
   - Cross-document business-key duplicate checks (`idempotency_key`) and risk policy triggers (`routing.require_review_if`).
4. **Route**:
   - All deterministic rules pass AND no `require_review_if` triggers fire AND `min_confidence >= routing.min_confidence` -> `APPROVED_AUTO` -> `DELIVERING` -> `DELIVERED`.
   - Any rule fails, policy trigger fires, confidence is below threshold, or business key duplicates an existing record -> `NEEDS_REVIEW`.
5. **Visual HITL Review, Cross-Vendor Insights & Eval-Guided Instruction Optimization**: Reviewers inspect the source image or multi-page PDF.js canvas side-by-side with dynamic schema-driven fields (`enum` dropdowns, `boolean` toggles, and arbitrary `type: "array"` tables) and X-Ray bounding boxes. Approving edited values re-runs deterministic validators, records the diff in `corrections` (keyed by `vendor_key`), and delivers idempotently to the configured `SinkPlugin`. `GET /api/v1/pipelines/{name}/insights` aggregates cross-vendor recurring field mistakes at zero LLM cost, and admin-gated `POST /api/v1/pipelines/{name}/optimize-instructions` combines golden `eval_runs` mismatches with recurring field insights to propose a compiler-verified `extractor.instructions` YAML patch for human review (never auto-applied).

## Security, Multi-User RBAC, Compliance & Alerts

- On `localhost`, Tapis defaults to zero-auth single-user developer mode (`tapis up`).
- Set `TAPIS_AUTH_TOKEN` for single-admin token protection or `TAPIS_USERS` (`user:secret:role,...`) for multi-user RBAC (`admin`, `manager`, `clerk`):
  - Only `manager`/`admin` can approve `require_review_if` policy-flagged documents (triggers are re-evaluated on submitted edits during approval) or submit `422` exception overrides (`force: true`).
  - Admin-only boundaries protect settings, dry-run, evals, workflow mutations, compliance purges, and unredacted `sink.dsn`/`sink.headers`/`raw_yaml`.
- `/api/v1/auth/login` enforces sliding-window IP & account brute-force rate limiting (`X-Forwarded-For` trusted only when `TAPIS_TRUST_PROXY=true` or loopback), browser mutations check `Sec-Fetch-Site` / `Origin` CSRF invariants, `/documents/{id}/file` enforces a strict inline MIME allowlist with sandboxed attachment fallback to prevent stored XSS, and `TAPIS_MASTER_KEY` enables optional AES-256-GCM encryption at rest for stored BYOK API keys in SQLite.
- Outbound HTTP requests and network dialers (webhook validators, webhook sinks, operational alerts, remote template imports, PostgreSQL/IMAP/S3 connectors, and WhatsApp media fetches) pass through `internal/netguard` (`SafeHTTPClient`, `PublicHTTPSClient`, `SafeDialContext`) to block cloud metadata/private IP SSRF, enforce `compliance.local_only`, and prevent unsafe redirect chains.
- `internal/pathguard` confines file sinks, `folder` sources, `LocalBlobStore`, and MCP `file_path` reads to approved workspace roots (rejecting symlinks and escapes) and restricts YAML `*_env` secret references to safe connector prefixes while hard-denying core AI/auth secrets.
- `internal/webui/embed.go` serves code-split hashed assets with `Cache-Control: public, max-age=31536000, immutable`, `index.html` with `no-cache`, and a strict zero-egress Content-Security-Policy.
- `GET /api/v1/events` streams real-time Server-Sent Events (SSE) to open Review Studio tabs and terminates cleanly on server `SIGTERM` via `http.Server.BaseContext`.
- Declarative `compliance` block supports `retention_days` (paginated error-checked hourly raw blob shredder + manual purge API), UTF-8-safe `pii_fields` masking across dry-run previews, vendor learning rules, and non-admin API/exports, and full-egress `local_only` enforcement across extractors, webhooks, alerts, and evals.
- Operational alerts (`internal/alerts`) dispatch to Slack, Microsoft Teams, or custom JSON webhooks on `DELIVERY_FAILED` and `require_review_if` events (with `/?doc=<id>` deep-links that auto-select the document in the Studio).

See [docs/self-hosting.md](self-hosting.md) for reverse proxy configs, TLS, backup/restore, and hardened Docker deployment.

## Storage Schema (SQLite WAL Mode)

All state lives in SQLite (`WAL` mode, `busy_timeout=5000`, foreign keys enforced) via version-tracked embedded SQL migrations (`internal/store/migrations/` + `schema_migrations` table preventing older binaries from opening newer schemas):

- `schema_migrations`: Applied SQL migration versions and timestamps.
- `pipelines`: Declarative YAML pipeline definitions and version metadata.
- `documents`: Document metadata, SHA-256 dedup index, lifecycle state, vendor key, and final approved payload.
- `extractions`: Per-attempt model output, confidence map, bounding boxes, validation errors, token cost, and latency.
- `corrections`: Human edit diffs and reviewer notes driving the Vendor Correction Few-Shot Flywheel.
- `deliveries`: Idempotent sink delivery audit trail keyed by `(idempotency_key, sink_type)`.
- `settings`: Runtime BYOK provider configuration (AES-256-GCM encrypted when `TAPIS_MASTER_KEY` is set) and monthly USD spend guardrail.
- `eval_runs`: Golden dataset regression run metrics and per-document accuracy diffs.
- `audit_events`: Cross-process serialized (`BEGIN IMMEDIATE`) SHA-256 hash-chained compliance ledger (`prev_hash -> entry_hash`) covering ingestion, quarantine, self-correction, approvals, rejections, settings/pipeline edits, and deliveries.
- `document_lookup_index`: Composite B-tree inverted index (`pipeline_name, field_name, norm_value`) synced atomically on document approval/delivery for O(log N) cross-document 2-way/3-way lookups with no row cap.
- `usage_ledger`: Unified spend ledger tracking non-document VLM calls (`draft`, `dry_run`, `provider_test`) alongside `extractions` and `eval_runs` for airtight `MonthlySpendUSD` budget enforcement.
- **SQLite WAL Read/Write Split & SQL Sink Connection Pool**: File-backed SQLite uses a dedicated single-writer pool (`MaxOpenConns(1)`) paired with a 4-connection `query_only=ON` reader pool; PostgreSQL (`pgxpool`), MySQL, and SQL Server sinks reuse process-wide idle-evicted connection pools with table-schema DDL caching (`internal/sink/pool.go`).
- **Async Ingestion (`?async=true`), Crash Recovery & Persistent Delivery Outbox (`internal/engine/reliability.go`)**: Supports immediate `202 Accepted` background extraction with SSE progress updates, automatic startup recovery of stranded `EXTRACTING`/`DELIVERING` documents, and exponential-backoff background outbox retries for transient sink failures.
- **Exact Financial Arithmetic (`math/big.Rat`), Fuzzy Vendor Memory & Native Structured Outputs**: `sum_match`, `add_match`, and `ratio_in` use zero-dependency `math/big.Rat` rational decimal arithmetic; Vendor Memory combines exact lookup with corporate-suffix-normalized entity fingerprint Jaccard matching (`>= 0.70`); Gemini compiles Tapis YAML schemas into native `generationConfig.responseSchema` with automatic 400 fallback.

## Embedded Template Registry (`templates/`), JSON Schema & 28/28 Fixtures

Self-describing workflow templates live under `templates/*/*.yaml` (spanning Manufacturing, Insurance, Construction, Logistics, Real Estate, Healthcare, HR, Education, Commodities, Global, APAC, CN, EU, JP, KR, AR, BR, US, and SA, linked to `schemas/pipeline.schema.json` for IDE intellisense) and are auto-discovered into the Go binary via `//go:embed */*.yaml`. Strict `KnownFields(true)` YAML decoding, 34/34 CI JSON Schema parity (`templates/schema_parity_test.go`), and recursive pass/fail regression suites under `templates/fixtures/**/*.json` cover 100% of embedded templates (enforced by `templates/registry_test.go`) and run automatically during `go test ./...`, `make test-fixtures`, and GitHub Actions CI.

## Plugin & Storage Extension Boundaries

Keep core orchestration vendor- and domain-agnostic through clean internal interfaces:

- **Plugin Interfaces (`internal/plugin/interfaces.go`)**:
  - `SourcePlugin`: Watch external inputs (local folders, S3, IMAP, webhooks, messaging channels).
  - `ExtractorPlugin`: Plug in cloud VLMs, local Ollama/vLLM models, or dedicated OCR/layout parsers.
  - `ValidatorPlugin`: Add domain-specific deterministic or compliance rules.
  - `SinkPlugin`: Deliver idempotently to PostgreSQL, MySQL / MariaDB / TiDB, or Microsoft SQL Server / Azure SQL (JSON or Parent/Child ACID), HMAC-signed webhooks, CSV, JSONL, or ERP/accounting APIs.
- **Storage Interfaces (`internal/store/repository.go`, `internal/store/blob.go`)**:
  - `store.Repository`: Persistence interface backed by single-binary SQLite WAL by default, keeping `Engine`, `API`, `MCP`, `Eval`, and `CtxBundle` decoupled from concrete database drivers.
  - `store.BlobStore`: Raw document binary storage interface backed by `LocalBlobStore` by default.
- **Unified Policy Guard (`internal/engine/policy.go`)**:
  - Centralizes approval governance (`EvaluateApprovalPolicy` for `require_review_if` triggers, RBAC roles, and `force` override restrictions) plus PII masking and sink secret redaction (`SanitizeDocumentDetail`, `SanitizeDocumentRecord`, `SanitizeCorrectionRecord`) across REST API and MCP.

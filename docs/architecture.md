# Tapis Architecture

Tapis is a single-binary, zero-CGO document-to-database sync engine designed around **deterministic validation** and **visual Human-in-the-Loop (HITL) review**.

## Core Pipeline Flow

1. **Ingest & Deduplicate**: Every file entering a pipeline is hashed (`SHA-256`). Exact file duplicates are returned idempotently without re-incurring model extraction costs.
2. **Extract (BYOK VLM / Demo)**: The configured `ExtractorPlugin` extracts typed JSON fields, per-field confidence scores, and optional normalized bounding boxes (`0.0..1.0`). When `use_vendor_memory: true`, recent human corrections for the same vendor fingerprint are injected as few-shot hints.
3. **Deterministic Validate**: The `validator` engine evaluates schema requirements and deterministic invariants (`sum_match`, `add_match`, `gt`, `gte`, `regex`, `date_range`) plus cross-document business-key duplicate checks (`idempotency_key`).
4. **Route**:
   - All deterministic rules pass AND `min_confidence >= routing.min_confidence` -> `APPROVED_AUTO` -> `DELIVERING` -> `DELIVERED`.
   - Any rule fails, confidence is below threshold, or business key duplicates an existing record -> `NEEDS_REVIEW`.
5. **Visual HITL Review & Correction Flywheel**: Reviewers inspect the source image/PDF side-by-side with flagged fields pinned to the top. Approving edited values re-runs deterministic validators, records the diff in `corrections` (keyed by `vendor_key`), and delivers idempotently to the configured `SinkPlugin`.

## Storage Schema (5 Tables)

All state lives in SQLite (WAL mode, `busy_timeout=5000`, foreign keys enforced) via embedded SQL migrations (`internal/store/migrations/001_init.sql`):

- `pipelines`: Declarative YAML pipeline definitions and version metadata.
- `documents`: Document metadata, SHA-256 dedup index, lifecycle state, vendor key, and final approved payload.
- `extractions`: Per-attempt model output, confidence map, bounding boxes, validation errors, token cost, and latency.
- `corrections`: Human edit diffs and reviewer notes driving the Vendor Correction Few-Shot Flywheel.
- `deliveries`: Idempotent sink delivery audit trail keyed by `(idempotency_key, sink_type)`.

## Plugin Extension Boundaries

Keep core orchestration vendor-agnostic by implementing the 4 interfaces in `internal/plugin/interfaces.go`:

- `SourcePlugin`: Watch external inputs (local folders, S3, IMAP, webhooks, messaging channels).
- `ExtractorPlugin`: Plug in cloud VLMs, local Ollama/vLLM models, or dedicated OCR/layout parsers.
- `ValidatorPlugin`: Add domain-specific deterministic or compliance rules.
- `SinkPlugin`: Deliver idempotently to PostgreSQL, webhooks, JSONL, or ERP/accounting APIs.

# Changelog

All notable changes to Tapis will be documented in this file.

The format is based on [Keep a Changelog](https://keepachangelog.com/en/1.1.0/),
and this project adheres to [Semantic Versioning](https://semver.org/spec/v2.0.0.html).

## [Unreleased]

### Added
- **Milestone A (Real-World PDF & Live Studio)**:
  - Multi-page **PDF.js (`pdfjs-dist`) canvas viewer** with page navigation and field bounding-box overlays directly on PDF pages.
  - **Live YAML Pipeline Studio** (`POST /api/v1/pipelines`, `DELETE /api/v1/pipelines/{name}`): create, validate, persist, and hot-reload pipelines live without restarting Tapis.
  - **Runtime BYOK Providers & Spend Guardrails** (`002_settings_and_evals.sql`, `GET/PUT /api/v1/settings`, `POST /api/v1/settings/test`): configure Gemini, Anthropic, and OpenAI-compatible/Ollama keys, set monthly USD spend caps, and test provider connectivity directly in the UI.
- **Milestone B (Relational DB, Cross-Doc Matching & Golden Evals)**:
  - **Relational Parent + Child ACID PostgreSQL Sink** (`column_map`, `child_table`, `child_array_field`, `child_foreign_key`, `child_columns`) alongside JSONB mode.
  - **Cross-Document Lookup Validator (`type: lookup`)**: deterministic 2-way/3-way matching against approved records in another pipeline with configurable percentage variance tolerance (`tolerance_pct`).
  - **Signed Webhooks**: `HMAC-SHA256` payload signatures (`X-Tapis-Signature`) via `sink.secret_env`.
  - **Golden Dataset Regression Runner** (`tapis eval` CLI + `internal/eval` + Golden Evals UI): evaluate any candidate provider/model against approved golden documents for field accuracy, validator pass rate, cost, and latency.
- **Milestone C (Production Sources, Batch CLI, SDKs & Packaging)**:
  - Pure-Go **S3-compatible Bucket Poller (`source.type: s3`)** using AWS SigV4 (works with AWS S3, Cloudflare R2, MinIO).
  - **Inbound Email Webhook** (`POST /api/v1/pipelines/{name}/inbound-email`) accepting Postmark / Resend / Mailgun / generic base64 JSON attachments.
  - **Parallel Directory Batch Ingestion** (`tapis ingest --dir ./folder --concurrency 4`).
  - Zero-dependency **TypeScript SDK** (`sdk/typescript`) and **Python SDK** (`sdk/python`), **Homebrew Formula** (`packaging/homebrew/tapis.rb`), and cross-platform **Release workflow** (`.github/workflows/release.yml`).
- **Prior MVP Foundation**:
  - Acid-Swiss + Electric Neon Green (`#52ff00`) + Obsidian Vertical Rail workbench UI (`lucide-react`).
  - Native `gemini`, `anthropic`, `openai_compat`, and zero-key `demo` extractors with automatic `fallback_model` escalation.
  - Background `folder` and `email_imap` sources, `csv`/`jsonl`/`webhook` sinks, 5-table SQLite WAL store, and Vendor Correction Few-Shot Flywheel.

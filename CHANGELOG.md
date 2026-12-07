# Changelog

All notable changes to Tapis will be documented in this file.

The format is based on [Keep a Changelog](https://keepachangelog.com/en/1.1.0/),
and this project adheres to [Semantic Versioning](https://semver.org/spec/v2.0.0.html).

## [Unreleased]

### Added
- **Plain-Language Dual-Audience UX, 100% 3-Language Parity & Automated Copy Guardrails**:
  - **Zero-Jargon UI Across All 6 Views**: Rewrote all navigation tabs, KPI cards, status badges, buttons, empty states, and tooltips in `web/src/` so finance/ops reviewers immediately understand every screen (`Review Inbox`, `Vendor Learning Rules`, `Sync & Export History`, `Workflow Templates & Rules`, `Accuracy Benchmark`, `AI Models & Settings`, `Highlight Fields`, `Test with Sample`, `Delete Expired Files`) while developers retain exact `snake_case` schema keys on hover (`title={field}`) and full YAML rule access.
  - **100% `EN / 中文 / BM` Localization Parity**: Expanded `web/src/i18n.ts` into a single strongly typed `UIStrings` dictionary covering all 6 views, human-readable status badges (`Needs Review`, `Synced`, `Sync Failed`, etc.), keyboard shortcut hints, loading tips, crash recovery screen, and action toasts.
  - **Permanent UX Copy Guardrails**: Added `docs/ux-copy-guidelines.md` (linked from `CONTRIBUTING.md`), repository-level `AGENTS.md`, and automated zero-dependency linter `web/scripts/check-ux-copy.mjs` (`pnpm check:copy`, wired into `web/package.json` `build`, `Makefile` `check`, and `.github/workflows/ci.yml`) to block banned backend/AI jargon and raw status enums from entering future UI commits.
- **UX Polish & Production Resilience**:
  - **Real-Time Live Updates (SSE)**: Added `GET /api/v1/events` Server-Sent Events stream wired into `Engine` mutations so background folder/IMAP/S3/Telegram/WhatsApp/CLI ingests appear automatically in the Review Inbox with a live connection indicator.
  - **Review Inbox Ergonomics**: Added real-time queue search (`filename`, `vendor_key`, `id`, `idempotency_key`), sort toggle (`Newest` / `Name`), `/?doc=<id>` alert deep-link resolution with automatic pipeline switching and mobile scroll-to-inspector, structured `LoadingIndicator` with keyboard shortcut tips, accessible `PasswordInput` visibility toggles, inline SVG `ProviderLogos`, and a zero-dependency `EN / 中文 / BM` language switcher.
  - **Frontend Crash & Network Resilience**: Added React `ErrorBoundary` crash recovery screen and unified `apiFetch` client (`AbortController` timeout, non-JSON proxy error protection, global `401` session-expiry redirect).
  - **Backend Hardening & Zero-Egress Asset Caching**: Added `X-Request-ID` + `log/slog` structured API access logs, sliding-window brute-force rate limiting on `/api/v1/auth/login`, browser `Sec-Fetch-Site`/`Origin` CSRF guard, optional AES-256-GCM encryption at rest (`TAPIS_MASTER_KEY`) for stored BYOK API keys, immutable `/assets/*` caching, `no-cache` `index.html`, and strict zero-egress CSP in `internal/webui/embed.go`.
- **Enterprise Developer Primitives (100% Region-Agnostic Core Engine + Reference Packs)**:
  - **Declarative Field Normalizers & Prompt Instructions (`internal/normalizer`)**: Ordered per-field normalizers (`trim`, `uppercase`, `lowercase`, `strip_spaces`, `strip_non_alnum`, `currency_code`, `date_dmy_to_iso` including English/Malay months, `number_clean`, `round2`, `round_5sen`) plus pipeline-level `extractor.instructions`.
  - **Pure-Go QR Code Decoder & Multi-Page PDF Splitter**: Built-in `gozxing` QR decoding injecting `_qr_codes` / `_qr_first` (exposed to CEL via `qr_contains(doc, substr)`) and pure-Go `pdfcpu` multi-page batch splitting (`source.split_pdf_pages` / `?split=true` / `tapis ingest --split`).
  - **Declarative Auto-Router & Messaging Webhooks**: `POST /api/v1/route/ingest` and `tapis ingest --auto` route incoming documents purely via YAML `routing.match_keywords`, description, and schema clues (zero hardcoded country/vendor rules in Go), plus Telegram Bot and HMAC-verified WhatsApp Cloud API inbound webhooks.
  - **Master+Detail Flat Accounting CSV Export (`csv_flat`)**: Idempotent `csv_flat` sink and `GET /api/v1/pipelines/{name}/export?format=csv_flat` + Workbench download button expanding header + line items for direct ERP/accounting import (AutoCount, SQL Accounting, Xero, Bukku).
  - **YAML Studio Dry-Run Sandbox**: `POST /api/v1/pipelines/dry-run` + Studio Dry-Run controls simulate extraction, normalization, QR decode, CEL/webhook validators, and review triggers entirely in memory with zero DB or sink writes.
  - **Multi-User RBAC (`TAPIS_USERS` / `--users`)**: Tiered `admin`, `manager`, and `clerk` roles with policy-flagged approval guards (`manager`/`admin` required for `require_review_if` documents) and real authenticated reviewer attribution in audit trails.
  - **GDPR/PDPA Compliance Controls & Operational Alerts (`internal/alerts`)**: Declarative `compliance.retention_days` hourly blob shredder (+ `POST /api/v1/compliance/purge-expired`), `compliance.pii_fields` masking, `compliance.local_only` cloud-VLM blocker, and Slack/MS Teams/JSON alert webhooks on delivery failures and policy review triggers.
  - **4 New Reference Templates + Verification Fixtures**: Added `apac/my-myinvois-full`, `apac/my-sg-payment-slip`, `apac/my-expense-receipt`, and `apac/my-sg-3way-invoice` with self-testing JSON fixtures (12 embedded templates and 7 fixture suites total).
- **3-Layer Compliance Engine (L2 Google CEL Sandbox, L3 External Compliance Webhooks, JSON Schema & Template Fixtures)**:
  - **Sandboxed Google CEL Expression Engine (`internal/expr`, `type: expr` & `routing.require_review_if[].expr`)**: Pure-Go `cel.dev/cel-go` compiler/evaluator with static YAML-time AST validation, `CostLimit(50000)` DoS guard, and built-in financial/compliance helpers (`num`, `str`, `abs`, `round2`, `has_field`, `get_num`, `get_str`, `get_bool`, `sum_by`, `sum_product`, `iban_valid` ISO 13616 Mod-97, `luhn_valid`).
  - **External Compliance Webhook Validator (`type: webhook`)**: Call external real-time verification services (e.g., EU VIES, LHDN MyInvois, internal ERP) with `HMAC-SHA256` `X-Tapis-Signature`, configurable `timeout_ms`, and fail-closed (`fail_open: false`) HITL fallback.
  - **IDE Intellisense JSON Schema (`schemas/pipeline.schema.json`)**: Complete Draft 2020-12 schema linked in all templates via `# yaml-language-server: $schema=...`.
  - **Template Verification Fixtures & `tapis test` CLI**: Added pass/fail/trigger regression suites under `templates/fixtures/*.json`, wired into `go test ./...`, `tapis test --fixture`, and GitHub Actions CI.
- **Global Open-Source Launch Sprint (Universal Templates, Conditional Rules, Auth Lock & PDF Bridge)**:
  - **Universal Schema & Conditional Rules Engine**: Added `enum` schema constraints, conditional `when` guards on any validator, `ratio_in` tax/rate band checks, `in_set` membership validators, and `routing.require_review_if` policy risk triggers (forces HITL review on thresholds like `total >= 10000` or `hazardous_cargo == true` even when math passes).
  - **Embedded Global Workflow Template Registry (`templates/`)**: Shipped 8 validated templates across `global/` (`ap-invoice`, `purchase-order`, `bank-statement`, `contract-summary`), `apac/` (`my-sst-einvoice`, `sg-gst-invoice`), `eu/` (`eu-vat-invoice`), and `logistics/` (`bill-of-lading`), exposed via `GET /api/v1/templates`, CLI (`tapis templates`, `tapis init --template <id>`), and an interactive **Workflow Template Gallery** in YAML Pipeline Studio.
  - **Universal Schema-Driven Frontend (`web/`)**: Replaced hardcoded `line_items` table with dynamic editable tables for any `type: "array"` schema field (`transactions`, `containers`, `line_items`, etc.), accessible `<select>` controls for `enum` fields, and checkbox toggles for `boolean` fields.
  - **Optional Self-Hosted Auth Lock (`TAPIS_AUTH_TOKEN` / `--auth-token`)**: Zero-auth localhost mode by default; constant-time Bearer, `X-Tapis-Token`, HTTP Basic, and HMAC-SHA256 signed HttpOnly session cookie auth + Acid-Swiss Unlock screen when configured.
  - **OpenAI-Compatible PDF Rasterizer & Pure-Go Text Bridge**: Automatically rasterizes up to 4 PDF pages via `pdftoppm` (`poppler-utils` preinstalled in `Dockerfile`) into PNG `image_url` blocks for OpenAI/OpenRouter/Ollama, with a pure-Go PDF FlateDecode text-stream extraction fallback when `pdftoppm` is absent.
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

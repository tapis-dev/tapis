# Changelog

All notable changes to Tapis will be documented in this file.

The format is based on [Keep a Changelog](https://keepachangelog.com/en/1.1.0/),
and this project adheres to [Semantic Versioning](https://semver.org/spec/v2.0.0.html).

## [Unreleased]

### Added
- **Sources (`internal/source/`)**: Added background local `folder` watcher and TLS/plain `email_imap` attachment poller wired into `tapis up` graceful lifecycle.
- **Sinks (`internal/sink/`)**: Added idempotent `postgres` UPSERT sink (`pgx/v5`, strict SQL identifier validation) and idempotent `csv` sink alongside `jsonl` and `webhook`.
- **Native Multimodal Extractors (`internal/extractor/`)**: Added native Google `gemini` and `anthropic` REST extractors with inline PDF/image vision, flexible bounding-box normalization, and automatic `fallback_model` escalation before human review.
- **Delivery Audit & Replay**: Added `POST /api/v1/documents/{id}/retry-delivery`, `GET /api/v1/deliveries`, `GET /api/v1/corrections`, and `DELETE /api/v1/corrections/{id}`.
- **Additional Example Pipelines**: Added `examples/pipelines/delivery_orders.yaml` (multilingual DO quantity validation) and `examples/pipelines/receipts.yaml` (CSV expense ledger).
- **Acid-Swiss + Electric Neon Green Workbench UI (`web/`)**: Unified Obsidian vertical icon rail, Bento KPI telemetry strip, dot-grid spatial document inspector with X-Ray bounding boxes, live deterministic math proof bar with 1-click balance helpers, inline editable line items table, drag-and-drop multi-file upload, Vendor Correction Flywheel manager, and Deliveries audit & replay table.
- Initial open-source MVP of **Tapis** (`tapis.dev`): Go CLI (`up`, `validate`, `ingest`, `version`), YAML pipeline loader, 5-table SQLite WAL store, deterministic validators, and demo extractor.

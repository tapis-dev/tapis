# Changelog

All notable changes to Tapis will be documented in this file.

The format is based on [Keep a Changelog](https://keepachangelog.com/en/1.1.0/),
and this project adheres to [Semantic Versioning](https://semver.org/spec/v2.0.0.html).

## [Unreleased]

### Added
- Initial open-source MVP of **Tapis** (`tapis.dev`).
- Minimalist CLI (`tapis up`, `tapis validate`, `tapis ingest`, `tapis version`).
- Declarative YAML pipeline loader and schema validator.
- Pure-Go SQLite persistence with 5 core tables (`pipelines`, `documents`, `extractions`, `corrections`, `deliveries`) and WAL concurrency mode.
- Deterministic validation engine (`required`, `sum_match`, `add_match`, `gt`, `gte`, `regex`, `date_range`, and duplicate business-key detection).
- Built-in Demo Extractor (zero API key required) + BYOK OpenAI-compatible Vision Extractor with Vendor Correction Few-Shot Flywheel.
- Idempotent JSONL and Webhook sinks.
- Embedded split-pane Visual HITL Review Workbench with bounding-box highlight, keyboard-first review (`Tab`, `Cmd+Enter`, `Cmd+Backspace`), and live STP metrics.

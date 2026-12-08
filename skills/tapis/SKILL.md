---
name: tapis
description: Operate a user's local Tapis sovereign document-to-database sync engine via MCP (resources & tools) or CLI. Use when ingesting PDFs/invoices/receipts, authoring or validating declarative pipeline YAML and CEL rules, reading learned vendor conventions (Vendor Memory), reviewing extracted documents, exporting accounting CSV/JSONL, or exporting/importing plain-text Tapis context bundles.
---

# Tapis Agent Skill

Use this skill to collaborate with a user's local **Tapis** instance (`tapis.dev`, Apache-2.0) without vendor lock-in or third-party cloud logins. All schemas, validation rules, documents, and learned vendor conventions remain on the user's machine.

## Core Operating Principles

1. **Never bypass deterministic guardrails**:
   - Do not fabricate extracted numbers or force-approve documents that fail L1 YAML checks, L2 Google CEL expressions, or L3 external compliance webhooks.
   - If a document triggers `routing.require_review_if` (for example, high-value manager sign-off or hazmat cargo), stop and direct the human reviewer to approve it in Tapis Studio (`tapis up`).
2. **Respect data sovereignty and privacy**:
   - Never expose secrets (`sink.dsn`, `sink.headers`, API keys) or unmask fields declared in `compliance.pii_fields`.
   - When a pipeline sets `compliance.local_only: true`, do not route documents or prompts to remote cloud APIs.
3. **Validate before persisting**:
   - Always run `validate_pipeline_yaml` and `dry_run_pipeline` (or `tapis validate` + `tapis test --fixture`) before saving or modifying a workflow pipeline.

## Preferred Access Path 1: MCP (`tapis mcp`)

If the user has connected `tapis mcp` as an MCP server, read live context through standard **MCP Resources** first, then invoke **MCP Tools** for actions.

### Read Context via MCP Resources (`tapis://`)

- `tapis://context/overview` (`application/json`): Workspace pipelines, KPIs, and vendor rule counts.
- `tapis://pipelines/{name}/schema` (`application/json`): Redacted pipeline schema, normalizers, validators, routing, and `extractor.instructions`.
- `tapis://pipelines/{name}/vendor-rules.md` (`text/markdown`): Human- and LLM-ready Markdown summary of learned per-vendor corrections (PII masked).
- `tapis://pipelines/{name}/vendor-rules` (`application/json`): Machine-readable vendor learning rules (PII masked).
- `tapis://pipelines/{name}/records.jsonl` (`application/x-ndjson`): Delivered structured records (PII masked).
- `tapis://documents/{document_id}` (`application/json`): Single document fields, confidences, and validation errors (PII masked).
- `tapis://templates/{category}/{slug}` (`application/yaml`): Any of the 28 built-in cross-industry and regional workflow template YAML files (Manufacturing, Insurance, Construction, Logistics, Real Estate, Healthcare, HR, Education, Commodities, Legal, Global, APAC, CN, EU, JP, KR, AR, BR, US, SA).

### Act via MCP Tools

Read-only tools (available even with `--read-only`):
- `list_pipelines`, `list_templates`, `validate_pipeline_yaml`, `dry_run_pipeline`, `list_documents`, `get_document`, `list_vendor_rules`, `export_pipeline`, `get_metrics`, `verify_audit_chain`.

Mutating tools (omitted when `--read-only` is set):
- `ingest_file`: Ingest a local regular file (`pipeline` or `auto_route: true`, optional `split_pdf: true`).
- `approve_document`: Validate corrected fields and sync a clean document (`save_memory: true` only when the human explicitly wants to remember a recurring vendor convention). When blocked by a policy trigger, prompt-injection quarantine, or deterministic validation error, inspect the returned structured JSON (`allowed: false`, `blocked_by`, `required_role`, `suggested_action`, `review_url`) and direct the human reviewer to Tapis Studio.
- `reject_document`: Reject a pending document with a clear audit `reason`.

## Preferred Access Path 2: Local CLI & Sovereign Context Bundles

When operating in a shell without MCP attached, use the `tapis` binary directly:

```bash
# Inspect built-in templates and scaffold a workflow
tapis templates
tapis init --template apac/my-myinvois-full --out ./my_invoice.yaml

# Statically validate YAML + CEL expressions and run fixture regression tests
tapis validate ./my_invoice.yaml
tapis test --fixture templates/fixtures/my-myinvois-full.json --pipeline ./my_invoice.yaml

# Export or import all pipelines + vendor learning rules as plain text (Git-safe)
tapis context export --out ./tapis-context [--include-records]
tapis context import --dir ./tapis-context [--dry-run]

# Batch ingest local files, evaluate candidate AI models, or verify audit chain integrity
tapis ingest --auto --split --dir ./scans --concurrency 4
tapis eval --pipeline supplier_invoices --provider demo
tapis audit verify --db ./data/tapis.db
```

## Typical End-to-End Agent Workflow

1. Read `tapis://context/overview` (or `CONTEXT.md` inside an exported context bundle) to learn which pipelines and vendor rules exist.
2. Read `tapis://pipelines/{name}/schema` and `tapis://pipelines/{name}/vendor-rules.md` before interpreting or authoring rules for that workflow.
3. For new rules or edits, validate via `validate_pipeline_yaml` and test via `dry_run_pipeline` before asking the user to deploy.
4. For document queues, inspect `NEEDS_REVIEW` items via `list_documents` + `get_document`, explain exact mathematical or compliance discrepancies clearly, and only call `approve_document` once every deterministic check passes and no human-only policy trigger applies.
5. To move context between environments or share it with another AI agent, run `tapis context export --out ./tapis-context` so the user keeps plain-text YAML, JSON, and Markdown files under their own version control.

# Tapis MCP Server (`tapis mcp`)

Tapis ships with a built-in, zero-dependency **Model Context Protocol (MCP)** stdio server (`tapis mcp`). Connect Claude Desktop, Cursor, Antigravity, or any MCP-compatible AI agent directly to Tapis so agents can ingest PDFs, validate declarative YAML rules, inspect the review queue, and export clean accounting CSV/JSONL without risking hallucinated database writes.

## Why Use Tapis as an MCP Guardrail?

When AI agents parse PDFs and write directly to databases, silent math errors, duplicate invoices, or PII leaks are hard to prevent. Routing document workflows through `tapis mcp` enforces deterministic guardrails automatically:

- **Deterministic validation before sync**: `approve_document` re-runs every L1 YAML rule, L2 Google CEL expression, and L3 compliance webhook. AI agents can never pass `force: true` to override failed checks.
- **Policy sign-off & prompt-injection quarantine protection**: Documents matching `routing.require_review_if` (such as high-value approvals or hazmat cargo) or quarantined by the indirect prompt-injection scanner (`_security_flags`) are blocked from agent approval and return a structured JSON rejection payload (`allowed: false`, `blocked_by`, `required_role`, `suggested_action`, `review_url`, `validation_errors`) so agents escalate cleanly to a human reviewer in Tapis Studio.
- **Tamper-evident audit chain verification**: Agents and compliance monitors can call `verify_audit_chain` (read-only safe) to verify the cryptographic SHA-256 hash chain (`prev_hash -> entry_hash`) covering every ingestion, quarantine, self-correction, approval, and delivery event.
- **Automatic PII masking & secret redaction**: `compliance.pii_fields` are masked before returning data into LLM context, and `sink.dsn` / `sink.headers` / `raw_yaml` are redacted in `list_pipelines` and `get_document`.
- **Safe local file ingestion**: `ingest_file` and `dry_run_pipeline` reject symlinks, special files, files outside allowed workspace directories (`internal/pathguard`), and files exceeding `25 MiB`.
- **Optional `--read-only` mode**: Omit and block all mutating tools (`ingest_file`, `approve_document`, `reject_document`) and disable outbound webhook validators during `dry_run_pipeline` for audit or reporting agents.

## CLI Usage

```bash
tapis mcp \
  --db ./data/tapis.db \
  --data-dir ./data \
  --pipeline ./examples/pipelines/supplier_invoices.yaml
```

Optional flags:

| Flag | Default | Description |
| :--- | :--- | :--- |
| `--db` | `./data/tapis.db` | SQLite WAL database shared with `tapis up` |
| `--data-dir` | `./data` | Directory for uploaded blobs and local sinks |
| `--pipeline` | `examples/pipelines/*.yaml` | Repeatable path(s) to declarative pipeline YAML files |
| `--read-only` | `false` | Expose only read, validate, dry-run, and export tools |
| `--allow-policy-approval` | `false` | Allow agents to approve documents flagged by `require_review_if` |

`tapis mcp` reserves `stdout` strictly for newline-delimited JSON-RPC 2.0 frames and writes diagnostic logs exclusively to `stderr`.

## Client Configuration Examples

### Claude Desktop (`claude_desktop_config.json`)

```json
{
  "mcpServers": {
    "tapis": {
      "command": "/usr/local/bin/tapis",
      "args": [
        "mcp",
        "--db", "/path/to/tapis/data/tapis.db",
        "--data-dir", "/path/to/tapis/data",
        "--pipeline", "/path/to/tapis/examples/pipelines/supplier_invoices.yaml"
      ],
      "env": {
        "GEMINI_API_KEY": "AIza..."
      }
    }
  }
}
```

### Cursor / Antigravity / Generic MCP JSON

```json
{
  "mcpServers": {
    "tapis-readonly": {
      "command": "tapis",
      "args": ["mcp", "--read-only", "--db", "./data/tapis.db"]
    }
  }
}
```

## Available Tools (13)

| Tool | Read-Only Safe | Description |
| :--- | :---: | :--- |
| `list_pipelines` | Yes | List registered pipelines (sink DSNs, auth headers, and raw YAML redacted) |
| `list_templates` | Yes | List all 28 embedded cross-industry & regional templates (filterable by `region`, `industry`, `query`, or `category`) |
| `validate_pipeline_yaml` | Yes | Statically validate pipeline YAML, regexes, and sandboxed CEL expressions |
| `dry_run_pipeline` | Yes | Simulate extraction, normalization, QR decode, and validators in memory |
| `list_documents` | Yes | Query documents by `pipeline`, `status`, and `limit` (PII masked) |
| `get_document` | Yes | Fetch full extracted fields, confidence scores, and validation errors (PII masked) |
| `list_vendor_rules` | Yes | List learned per-vendor human correction rules (Vendor Memory, PII masked) |
| `export_pipeline` | Yes | Export synced records as `csv_flat` or `jsonl` (PII masked) |
| `get_metrics` | Yes | Read STP auto-approved rate, pending review count, synced count, and AI spend |
| `verify_audit_chain` | Yes | Cryptographically verify the SHA-256 hash-chained `audit_events` ledger for tampering |
| `ingest_file` | No | Ingest a regular local file into a pipeline or `auto_route: true` (+ `split_pdf: true`) |
| `approve_document` | No | Validate edited fields and sync a clean document (returns structured JSON rejection on policy, prompt-injection, or validation blocks) |
| `reject_document` | No | Reject a pending document with a required audit `reason` |

### Structured Rejection Protocol

When a mutating guardrail blocks an AI agent (such as `read_only_mode`, `prompt_injection_quarantined`, `approval_policy`, or `validation_rules`), `tapis mcp` returns `isError: true` with a structured JSON payload instead of an opaque error string:

```json
{
  "allowed": false,
  "blocked_by": "prompt_injection_quarantined",
  "document_id": "doc_1234abcd",
  "required_role": "human_reviewer",
  "suggested_action": "request_human_review",
  "review_url": "/?doc=doc_1234abcd",
  "message": "document is quarantined for suspected indirect prompt injection; a human reviewer must inspect and approve it in Tapis Studio"
}
```

## Available MCP Resources (`resources/list`, `resources/templates/list`, `resources/read`)

All `tapis://` resources automatically redact sink secrets and mask configured `compliance.pii_fields`:

| Resource URI / Template | MIME Type | Description |
| :--- | :--- | :--- |
| `tapis://context/overview` | `application/json` | Workspace summary: pipelines, KPIs, and vendor rule counts |
| `tapis://pipelines/{name}/schema` | `application/json` | Redacted pipeline schema, normalizers, validators, routing, and instructions |
| `tapis://pipelines/{name}/vendor-rules` | `application/json` | PII-masked vendor learning rules for the pipeline |
| `tapis://pipelines/{name}/vendor-rules.md` | `text/markdown` | Portable Markdown knowledge sheet of learned vendor conventions |
| `tapis://pipelines/{name}/records.jsonl` | `application/x-ndjson` | PII-masked `DELIVERED` structured records |
| `tapis://documents/{document_id}` | `application/json` | PII-masked document fields, latest extraction, and validation errors |
| `tapis://templates/{category}/{slug}` | `application/yaml` | Any of the 28 embedded cross-industry & regional YAML workflow templates |

## Smoke-Testing Over Stdio

```bash
printf '%s\n%s\n%s\n' \
  '{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-03-26"}}' \
  '{"jsonrpc":"2.0","id":2,"method":"tools/list"}' \
  '{"jsonrpc":"2.0","id":3,"method":"resources/list"}' \
  | ./bin/tapis mcp --read-only
```

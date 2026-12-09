# Sovereign Interoperable Context in Tapis

Tapis is built on a simple principle: **your business context belongs to you, not to any AI model vendor, agent host, or cloud control plane.**

If a platform requires you to log into a third-party cloud account to access your own schemas, vendor rules, or verified records, you do not truly own that context; you are renting permission to read it. Tapis takes a stricter local-first approach: every piece of context lives on your machine in open, plain-text, standard formats and is shared with any AI agent you choose over open protocols.

## The Four Pillars of Tapis Interoperability

### 1. Local Physical Ownership (Zero Cloud Lock-In)
- **Single binary, zero cloud account**: Run `tapis up` locally with no sign-up, no telemetry, and no hosted control panel. Optional auth (`TAPIS_AUTH_TOKEN` / `TAPIS_USERS`) is controlled solely by you on your own infrastructure.
- **Open storage**: Workflows are plain YAML validated by [`schemas/pipeline.schema.json`](../schemas/pipeline.schema.json); runtime state is stored in standard SQLite WAL (`tapis.db`, readable directly with `sqlite3` even without Tapis running); outputs write to standard `PostgreSQL`, `MySQL / MariaDB`, `Microsoft SQL Server`, `JSONL`, `CSV`, or `csv_flat`.
- **Model & agent independence**: Switch freely between Gemini, Claude, OpenAI, OpenRouter, or 100% air-gapped local Ollama (`compliance.local_only: true`) without losing a single validation rule or learned vendor convention.

### 2. Model Context Protocol: Tools + Resources (`tapis mcp`)
Connect Claude Desktop, Cursor, Antigravity, or any MCP-compatible agent directly to your local database with zero cloud relay:
- **13 deterministic MCP tools** (including `list_vendor_rules`, `verify_audit_chain`, `validate_pipeline_yaml`, `dry_run_pipeline`, `ingest_file`, `approve_document`, `export_pipeline`) with built-in PII masking, secret redaction, `--read-only` mode, prompt-injection quarantine enforcement, structured JSON rejections, and human policy sign-off guardrails.
- **Standard MCP `resources` (`tapis://...`)**: Any external agent can read your live workspace overview, redacted pipeline schemas, PII-masked vendor learning rules (both JSON and LLM-ready Markdown), delivered JSONL records, individual documents, and all 28 built-in cross-industry & regional YAML templates.

See [`docs/mcp.md`](mcp.md) for the complete URI table and client setup examples.

### 3. Plain-Text Context Bundles (`tapis context export` / `import`)
Move your entire operational context into Git, another server, an Obsidian vault, or a different AI agent without depending on SQLite:

```bash
# Export all pipelines + learned vendor rules to a Git-safe directory
tapis context export --out ./tapis-context

# Include PII-masked DELIVERED records as open JSONL
tapis context export --out ./tapis-context --include-records

# Validate before importing into a brand-new or existing Tapis instance
tapis context import --dir ./tapis-context --dry-run
tapis context import --dir ./tapis-context --db ./data/tapis.db
```

Directory layout of an exported bundle (`format: "tapis-interoperable-context/v1"`):

```text
tapis-context/
├── manifest.json                 # Bundle metadata, counts, and redaction flags
├── CONTEXT.md                    # Human- and agent-ready overview of all workflows
├── pipelines/
│   └── supplier_invoices.yaml    # Valid YAML (inline secrets redacted by default)
├── vendor_rules/
│   ├── supplier_invoices.json    # Portable JSON array of PII-masked vendor rules
│   └── supplier_invoices.md      # Markdown knowledge sheet for any agent or wiki
└── records/                      # Optional (--include-records)
    └── supplier_invoices.jsonl   # PII-masked DELIVERED structured records
```

Safety defaults on export and import:
- **Secrets redacted by default**: Literal `sink.dsn` values are replaced with the matching `dsn_env` (`TAPIS_POSTGRES_DSN`, `TAPIS_MYSQL_DSN`, or `TAPIS_MSSQL_DSN`, keeping exported YAML valid and importable) and non-`${ENV}` `sink.headers` values become `<REDACTED>`. Pass `--include-secrets` only for private infrastructure migration.
- **PII masked by default**: Fields listed in `compliance.pii_fields` are masked across `vendor_rules/*.json`, `vendor_rules/*.md`, and `records/*.jsonl`. Pass `--include-pii` only for private sovereign backups.
- **Idempotent fresh-DB import**: `tapis context import` validates every YAML/CEL file before writing, rejects symlinks, and upserts pipelines and vendor rules cleanly into brand-new or existing SQLite databases without requiring source document blobs.

### 4. Portable End-User Agent Skill (`skills/tapis/SKILL.md`)
Tapis ships an open-format Agent Skill at [`skills/tapis/SKILL.md`](../skills/tapis/SKILL.md) so any client supporting the Agent Skills convention (Antigravity, Claude Code, Cursor, Codex, etc.) immediately knows how to read `tapis://` resources, respect deterministic validation and policy guardrails, and export/import sovereign context bundles.

Install it into your local skills directory by copying or symlinking `skills/tapis/` into your agent's skill folder (for example `~/.agents/skills/tapis`).

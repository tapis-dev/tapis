# Connectors Reference (Sources & Sinks)

Tapis decouples document ingestion (`SourcePlugin`) and idempotent delivery (`SinkPlugin`) from extraction and validation so every connector works identically across all pipelines.

---

## Ingestion Sources

### 1. Web Upload & REST API (`type: upload`, default)

Upload directly through Tapis Studio, SDKs, CLI, or `curl`:

```bash
# Direct pipeline upload
curl -X POST http://localhost:8080/api/v1/pipelines/supplier_invoices/ingest \
  -F "file=@./invoice.pdf"

# Auto-route across registered pipelines via routing.match_keywords + split multi-page PDF
curl -X POST "http://localhost:8080/api/v1/route/ingest?split=true" \
  -F "file=@./copier_batch.pdf"

# Parallel CLI directory batch upload
tapis ingest --auto --split --dir ./inbox --concurrency 4 --server http://localhost:8080
```

### 2. Local Folder Watcher (`type: folder`)

Continuously polls a directory, skips hidden files, symlinks, non-regular files, files exceeding `25 MiB`, and half-written files (verifies stable file size/mtime across polls before ingesting):

```yaml
source:
  type: folder
  path: /srv/scans/invoices
  poll_interval_seconds: 5
  accept: [".pdf", ".png", ".jpg", ".jpeg"]
  split_pdf_pages: true
  split_pages_per_doc: 1
```

### 3. Email IMAP Poller (`type: email_imap`)

Connects over TLS (`993` default), uses `UID SEARCH UNSEEN` + `UID FETCH (BODY.PEEK[])` so attachments are never silently marked `\Seen` if ingestion fails, decodes nested MIME / `quoted-printable` / `base64` attachments, and marks `\Seen` only after successful processing:

```yaml
source:
  type: email_imap
  imap_host: imap.gmail.com
  imap_port: 993
  imap_username: ap-inbox@example.com
  imap_password_env: TAPIS_IMAP_PASSWORD
  imap_mailbox: INBOX
  imap_tls: true
  poll_interval_seconds: 30
  accept: [".pdf", ".png", ".jpg"]
```

### 4. S3 / Cloudflare R2 / MinIO Bucket Poller (`type: s3`)

Pure-Go AWS SigV4 (RFC 3986 canonical encoding) poller with full `ListObjectsV2` continuation-token pagination:

```yaml
source:
  type: s3
  s3_endpoint: https://s3.us-east-1.amazonaws.com   # Or MinIO / Cloudflare R2 endpoint
  s3_bucket: finance-documents
  s3_prefix: incoming/invoices/
  s3_region: us-east-1
  s3_access_key_env: TAPIS_S3_ACCESS_KEY_ID
  s3_secret_key_env: TAPIS_S3_SECRET_ACCESS_KEY
  poll_interval_seconds: 30
  accept: [".pdf", ".png", ".jpg"]
```

### 5. Inbound Webhooks (Email, Telegram, WhatsApp)

All inbound webhooks accept documents for a specific pipeline (`/api/v1/pipelines/{name}/inbound-*`) or via the declarative Auto-Router (`/api/v1/route/inbound-*`):

| Channel | Endpoint | Verification Secret Env | Notes |
| :--- | :--- | :--- | :--- |
| Inbound Email | `POST /api/v1/pipelines/{name}/inbound-email` | `INBOUND_EMAIL_SECRET` | Supports Postmark, Resend, Mailgun, and generic base64 JSON attachments plus attachment-less HTML/text email body fallback; respects `source.accept` |
| Telegram Bot | `POST /api/v1/route/inbound-telegram` | `TELEGRAM_WEBHOOK_SECRET` + `TELEGRAM_BOT_TOKEN` | Validates `X-Telegram-Bot-Api-Secret-Token`; downloads photo/document attachments safely |
| WhatsApp Cloud API | `GET`/`POST /api/v1/route/inbound-whatsapp` | `WHATSAPP_VERIFY_TOKEN`, `WHATSAPP_APP_SECRET`, `WHATSAPP_ACCESS_TOKEN` | Verifies `X-Hub-Signature-256`; media fetch pinned to Meta CDN HTTPS allowlist via `netguard` |

Provider-native webhook authentication works seamlessly even when `TAPIS_AUTH_TOKEN` or `TAPIS_USERS` is enabled.

### Universal Unstructured Document Format Support (`doc_bridge`)

All ingestion sources (Web upload, Auto-Router, Folder watcher, IMAP, S3, Inbound Email, MCP) support the built-in zero-CGO universal format bridge:

- **PDFs & Images**: Native multi-page `.pdf` (up to `TAPIS_PDF_MAX_PAGES` default 12 / max 24 rasterized pages via `pdftoppm`, with automatic remaining-page text append), `.png`, `.jpg`/`.jpeg`, `.webp`, `.gif`, `.svg`, plus pure-Go 25 MP-capped `.tif`/`.tiff` and `.bmp` -> PNG transcoding (and optional `.heic`/`.heif` via `heif-convert` or macOS `sips`).
- **Microsoft Office (Zip-Bomb Safe Pure Go)**: `.xlsx` (multi-sheet Markdown tables), `.docx` (paragraphs, headers/footers, and tables), and `.pptx` (ordered slides).
- **Emails, Web & Semi-Structured Text**: `.eml` (RFC 5322 + MIME), `.html`/`.htm` (tag-cleaned with table preservation), `.csv`, `.tsv`, `.xml`, `.json`, `.md`, and `.txt` (all previewable inside Review Inbox via `GET /api/v1/documents/{id}/preview`).

---

## Delivery Sinks

Every sink is **idempotent** using `sink.idempotency_key` (template syntax `{{field_name}}`, normalized lowercase, fallback `<pipeline>:<doc_id>`).

### 1. JSON Lines (`type: jsonl`)

Process-locked idempotent upsert per `idempotency_key` (up to `16 MiB` per line):

```yaml
sink:
  type: jsonl
  path: ./data/supplier_invoices.jsonl
  idempotency_key: "{{vendor_name}}:{{invoice_no}}"
```

### 2. Standard CSV (`type: csv`)

One row per document with process-wide file locking, spreadsheet CSV formula-injection neutralization (preserves negative numbers like `-125.50`), and non-scientific decimal formatting:

```yaml
sink:
  type: csv
  path: ./data/expense_receipts.csv
  columns: [receipt_date, merchant, category, currency, total]
  idempotency_key: "{{merchant}}:{{receipt_date}}:{{total}}"
```

### 3. Master+Detail Flat Accounting CSV (`type: csv_flat`)

Expands header fields + each line item row into flat rows ready for direct ERP / accounting import (Xero, AutoCount, SQL Accounting, Bukku). Also available on-demand via `GET /api/v1/pipelines/{name}/export?format=csv_flat`:

```yaml
sink:
  type: csv_flat
  path: ./data/ap_flat.csv
  idempotency_key: "{{vendor_name}}:{{invoice_no}}"
```

### 4. PostgreSQL ACID Sink (`type: postgres`)

Supports two modes (auto-creates tables with `pgx.Identifier` quoting and evolves newly added mapped columns via `ALTER TABLE ... ADD COLUMN IF NOT EXISTS`):

**Mode A: JSONB Upsert** (omit `column_map` and `child_table`):

```yaml
sink:
  type: postgres
  dsn_env: TAPIS_PG_DSN
  table: supplier_invoices
  idempotency_key: "{{vendor_name}}:{{invoice_no}}"
```

**Mode B: Normalized Parent + Child Relational ACID Upsert**:

```yaml
sink:
  type: postgres
  dsn_env: TAPIS_PG_DSN
  table: invoices
  idempotency_key: "{{vendor_name}}:{{invoice_no}}"
  column_map:
    vendor_name: vendor_name
    invoice_no: invoice_no
    invoice_date: invoice_date
    total: total
  child_table: invoice_line_items
  child_array_field: line_items
  child_foreign_key: invoice_id
  child_columns:
    description: description
    qty: qty
    unit_price: unit_price
    amount: amount
```

See [`examples/integrations/postgres-stack/`](../examples/integrations/postgres-stack/) for a full runnable Compose stack.

### 5. MySQL / MariaDB / TiDB ACID Sink (`type: mysql`)

Pure-Go zero-CGO idempotent upsert (`INSERT ... ON DUPLICATE KEY UPDATE`) with `utf8mb4` InnoDB tables, automatic missing-column evolution via `information_schema`, optional Parent + Child relational ACID transactions, and `netguard.SafeDialContext` (`compliance.local_only` safe). Accepts either `mysql://user:pass@host:3306/db` URIs or standard Go MySQL DSNs:

```yaml
sink:
  type: mysql
  dsn_env: TAPIS_MYSQL_DSN       # e.g. mysql://tapis:secret@127.0.0.1:3306/finance_db
  table: invoices
  idempotency_key: "{{vendor_name}}:{{invoice_no}}"
  column_map:
    vendor_name: vendor_name
    invoice_no: invoice_no
    total: total
  child_table: invoice_line_items
  child_array_field: line_items
  child_foreign_key: invoice_key
  child_columns:
    description: description
    amount: amount
```

### 6. Microsoft SQL Server / Azure SQL ACID Sink (`type: mssql`)

Pure-Go zero-CGO idempotent T-SQL `MERGE ... WITH (HOLDLOCK)` sink with automatic `OBJECT_ID` / `COL_LENGTH` table and column evolution, optional Parent + Child relational ACID transactions, and `netguard.SafeDialContext` (`compliance.local_only` safe):

```yaml
sink:
  type: mssql
  dsn_env: TAPIS_MSSQL_DSN       # e.g. sqlserver://sa:StrongPass!@127.0.0.1:1433?database=erp_db
  table: invoices
  idempotency_key: "{{vendor_name}}:{{invoice_no}}"
  column_map:
    vendor_name: vendor_name
    invoice_no: invoice_no
    total: total
  child_table: invoice_line_items
  child_array_field: line_items
  child_foreign_key: invoice_key
  child_columns:
    description: description
    amount: amount
```

### 7. HMAC-Signed Webhook (`type: webhook`)

Posts validated JSON payloads with optional `HMAC-SHA256` signature (`X-Tapis-Signature: sha256=<hex>`), `X-Tapis-Idempotency-Key`, and SSRF protection (`netguard.SafeHTTPClient`; blocked when `compliance.local_only: true`):

```yaml
sink:
  type: webhook
  url: https://erp.example.com/webhooks/tapis
  secret_env: TAPIS_WEBHOOK_ERP_SECRET
  headers:
    X-Environment: production
  idempotency_key: "{{vendor_name}}:{{invoice_no}}"
```

## Troubleshooting Tips

- **Delivery failed after approval**: Inspect the error in **Sync & Export History**, fix the target DB/webhook, and click **Re-sync** (or call `POST /api/v1/documents/{id}/retry-delivery`). Tapis replays the exact `idempotency_key` safely.
- **Docker relative file paths (`./data/...`)**: The official image symlinks `/app/data -> /data` owned by `tapis` (UID `10001`), so default `./data/*.jsonl` and `./data/*.csv` sink paths persist automatically inside your `/data` volume.
- **Secret environment variable sandboxing (`internal/pathguard`)**: Pipeline YAML `secret_env`, `dsn_env`, `api_key_env`, `imap_password_env`, `s3_access_key_env`, and `s3_secret_key_env` references are restricted to safe prefixes (`TAPIS_SECRET_*`, `TAPIS_EXTRACTOR_*`, `TAPIS_SINK_*`, `TAPIS_SOURCE_*`, `TAPIS_PG_*`, `TAPIS_POSTGRES_*`, `TAPIS_MYSQL_*`, `TAPIS_MSSQL_*`, `TAPIS_IMAP_*`, `TAPIS_S3_*`, `TAPIS_WEBHOOK_*`, `TAPIS_XERO_*`, `TAPIS_COMPLIANCE_*`) by default, and sensitive core keys (`GEMINI_API_KEY`, `ANTHROPIC_API_KEY`, `OPENAI_API_KEY`, `TAPIS_AUTH_TOKEN`, `TAPIS_MASTER_KEY`, `TAPIS_USERS`, etc.) can never be read by pipelines. To permit additional custom connector env var names, list them in `TAPIS_ALLOWED_SECRET_ENVS` (comma-separated).
- **Path confinement (`internal/pathguard`)**: File sinks (`jsonl`, `csv`, `csv_flat`) are confined to `--data-dir` and `./data` (extend via `TAPIS_ALLOWED_SINK_DIRS`), and `folder` sources are confined to `--data-dir`, `./data`, and `./inbox` (extend via `TAPIS_ALLOWED_SOURCE_DIRS`). Set `TAPIS_ALLOW_UNRESTRICTED_PATHS=true` only in fully trusted single-tenant hosts.
- **Local-only air-gapped errors**: When `compliance.local_only: true`, remote webhook sinks, remote webhook validators, remote IMAP/S3/PostgreSQL endpoints, and remote alert webhooks are intentionally blocked. Use `jsonl`, `csv`, `csv_flat`, or loopback (`127.0.0.1` / `localhost`) services.

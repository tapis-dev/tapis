# Self-Hosting & Production Deployment Guide

Tapis ships as a single zero-CGO static binary with an embedded SQLite WAL database and React Review Studio. On `localhost`, Tapis runs in zero-config single-user developer mode (`tapis up`). When deploying on a shared LAN, VPC, or public domain, follow this checklist.

## 1. Enable Authentication & RBAC

Choose either single-admin token protection or multi-user Role-Based Access Control (`admin`, `manager`, `clerk`):

```bash
# Option A: Single admin token (suitable for solo teams or internal automation)
export TAPIS_AUTH_TOKEN="$(openssl rand -hex 32)"

# Option B: Multi-user RBAC (admin | manager | clerk)
# - admin   : full access (settings, workflows, dry-run, evals, compliance purge, overrides)
# - manager : review, approve/override policy-flagged documents, retry syncs
# - clerk   : review and approve clean documents; blocked from overriding require_review_if policies
export TAPIS_USERS="alice:$(openssl rand -hex 24):admin,bob:$(openssl rand -hex 24):manager,claire:$(openssl rand -hex 24):clerk"
```

Authentication supports:
- Signed `HttpOnly` session cookies (`SameSite=Lax`, auto-`Secure` over HTTPS) via the Studio Unlock screen (`POST /api/v1/auth/login`) with sliding-window brute-force rate limiting.
- `Authorization: Bearer <token>` (single-token or unambiguous user token).
- `X-Tapis-User: <username>` + `X-Tapis-Token: <token>` (explicit multi-user SDK/CLI auth).

## 2. Encrypt Stored BYOK API Keys at Rest

If operators configure Gemini, Anthropic, or OpenAI-compatible API keys via the **AI Models & Settings** screen, set a 32+ character master secret so keys are encrypted in SQLite with AES-256-GCM:

```bash
export TAPIS_MASTER_KEY="$(openssl rand -hex 32)"
```

Keep `TAPIS_MASTER_KEY` backed up safely in your secret manager. Rotating or losing it requires re-saving stored keys in Settings.

## 3. Reverse Proxy, TLS & `TAPIS_TRUST_PROXY`

Keep Tapis bound to loopback (`127.0.0.1:8080`) behind a TLS-terminating reverse proxy (Caddy or Nginx).

### Caddy Example (Automatic HTTPS)

```caddyfile
tapis.example.com {
    reverse_proxy 127.0.0.1:8080 {
        flush_interval -1
    }
}
```

### Nginx Example (SSE-Safe)

```nginx
server {
    listen 443 ssl http2;
    server_name tapis.example.com;

    client_max_body_size 30m;

    location / {
        proxy_pass http://127.0.0.1:8080;
        proxy_http_version 1.1;
        proxy_set_header Host $host;
        proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;
        proxy_set_header X-Forwarded-Proto $scheme;
        proxy_buffering off;       # Required for /api/v1/events SSE stream
        proxy_read_timeout 3600s;
    }
}
```

Set these environment variables when running behind a reverse proxy:

```bash
export TAPIS_PUBLIC_URL="https://tapis.example.com"
export TAPIS_TRUST_PROXY="true"   # Only trust X-Forwarded-For when Tapis is reachable exclusively via your proxy
```

## 4. Docker Hardened Deployment

The official [`Dockerfile`](../Dockerfile) runs as non-root user `tapis` (UID `10001`), includes `poppler-utils` (`pdftoppm`) for PDF rasterization, exposes `VOLUME ["/data"]`, and defines a built-in `/api/v1/health` `HEALTHCHECK`.

[`docker-compose.yml`](../docker-compose.yml) binds to `127.0.0.1:8080` by default with `no-new-privileges:true` and `cap_drop: [ALL]`:

```bash
cp .env.example .env 2>/dev/null || true
# Configure TAPIS_AUTH_TOKEN or TAPIS_USERS, TAPIS_MASTER_KEY, and optional BYOK keys
docker compose up -d --build
docker compose ps   # Verify status transitions to (healthy)
```

## 5. Privacy & Air-Gapped Local Deployment (`compliance.local_only`)

For sensitive financial, legal, or healthcare documents that must never leave your network:

1. Point `TAPIS_API_BASE` to a loopback or private Ollama / vLLM vision server (for example `http://127.0.0.1:11434/v1` with `qwen3-vl:8b-instruct` or `gemma4:12b`). Set `TAPIS_FORCE_LOCAL_ONLY=true` to lock an entire Tapis instance into global zero-egress air-gapped mode regardless of individual pipeline YAML settings.
2. Add a `compliance` block to your pipeline YAML:

```yaml
compliance:
  local_only: true           # Blocks all cloud VLMs, remote webhook validators/sinks, and remote alerts
  retention_days: 30         # Hourly background shredder deletes raw original files after 30 days
  pii_fields:                # Redacted in previews, vendor learning rules, and non-admin API/exports
    - bank_account
    - tax_id
    - phone_number
```

See [`examples/integrations/ollama-offline/`](../examples/integrations/ollama-offline/) for a complete ready-to-run Compose stack.

## 6. SQLite WAL Backup & Recovery

Tapis runs SQLite in `WAL` mode (`busy_timeout=5000`, foreign keys enforced). Never copy only `tapis.db` while ignoring `-wal`/`-shm`; use SQLite's online backup command or stop Tapis cleanly (`SIGTERM` drains HTTP + SSE streams cleanly):

```bash
# Hot online backup (zero downtime)
sqlite3 /data/tapis.db ".backup '/backups/tapis-$(date +%F).db'"

# Also back up uploaded original files if retention_days is disabled
tar -czf "/backups/tapis-uploads-$(date +%F).tar.gz" -C /data uploads
```

## 7. Operational Alerts & Webhook Security

- **Alerts**: Set `TAPIS_ALERT_WEBHOOK_URL` (Slack, MS Teams, or custom HTTPS endpoint) to receive instant notifications with `/?doc=<id>` deep-links on `DELIVERY_FAILED` and `require_review_if` triggers. When all registered pipelines enable `compliance.local_only: true`, remote test alerts are blocked (`403`).
- **Inbound Messaging Webhooks**: Always set provider-native verification secrets (`WHATSAPP_APP_SECRET`, `TELEGRAM_WEBHOOK_SECRET`, `INBOUND_EMAIL_SECRET`) when exposing `/inbound-*` endpoints.
- **SSRF Protection**: Outbound webhooks, alerts, remote template imports (`tapis init --from https://...`), PostgreSQL/IMAP dialers, and media fetches enforce `internal/netguard` (blocks cloud metadata IPs `169.254.169.254`, blocks LAN/loopback on public HTTPS fetches, disables automatic redirect following to internal hosts, and validates allowed CDN origins).
- **Path & Secret Env Sandboxing**: `internal/pathguard` confines file sinks (`TAPIS_ALLOWED_SINK_DIRS`), `folder` sources (`TAPIS_ALLOWED_SOURCE_DIRS`), `LocalBlobStore`, and MCP `file_path` reads (rejecting symlinks, workspace escapes, `.env*`, and `*.db*`), and restricts YAML `*_env` references to safe prefixes (`TAPIS_SECRET_*`, `TAPIS_EXTRACTOR_*`, `TAPIS_PG_*`, `TAPIS_MYSQL_*`, `TAPIS_MSSQL_*`, `TAPIS_IMAP_*`, `TAPIS_S3_*`, `TAPIS_WEBHOOK_*`, `TAPIS_COMPLIANCE_*`, or explicit `TAPIS_ALLOWED_SECRET_ENVS`) while hard-denying core AI/auth secrets (`GEMINI_API_KEY`, `TAPIS_AUTH_TOKEN`, `TAPIS_MASTER_KEY`, etc.).

## 8. Tamper-Evident Audit Ledger & Indirect Prompt-Injection Defense

- **Cryptographic SHA-256 Audit Chain**: Every document ingestion, prompt-injection quarantine, deterministic self-correction retry, approval, override, rejection, and delivery is written to `audit_events` with sequential SHA-256 hash chaining (`prev_hash -> entry_hash`). Verify chain integrity at any time in CI/cron or compliance audits:

```bash
# Verify entire audit chain (exits non-zero if any row was modified or deleted)
tapis audit verify --db /data/tapis.db

# Inspect recent chained audit entries
tapis audit list --db /data/tapis.db --limit 50
```

  Admin-authenticated clients can also query `GET /api/v1/audit/verify` (returns `200 OK` when intact or `409 Conflict` with `first_tampered_seq` on tampering) and `GET /api/v1/audit/events`.
- **Untrusted Document Prompt-Injection Isolation**: Tapis automatically scans incoming text/HTML/Office/email payloads for hidden CSS/HTML smuggling, instruction-override/approval-bypass patterns, and invisible zero-width/Unicode Tag characters, wraps untrusted document text in per-call nonce-bounded `<untrusted_document_data>` delimiters before invoking any VLM, quarantines flagged documents into `NEEDS_REVIEW`, and prevents AI agents from approving quarantined documents over MCP.
- **Deterministic Error-Feedback Self-Correction**: When a real VLM fails L1/L2/L3 deterministic validation on attempt 1, Tapis runs a single targeted self-correction pass injecting exact validator error feedback (using `fallback_model` if configured). Set `TAPIS_DISABLE_SELF_CORRECTION=true` if you prefer single-pass extraction with immediate HITL routing.

## 9. Observability, Readiness & Structured Logging

- **Readiness & Health Probes**: Use `GET /api/v1/health` for liveness and `GET /api/v1/readyz` (pings SQLite, returns `503` if DB unavailable) for Kubernetes / load balancer readiness checks.
- **Prometheus / OpenMetrics**: Scrape `GET /api/v1/metrics/prometheus` (authenticated via `Bearer` token when auth is enabled) for `tapis_http_requests_total`, `tapis_http_server_errors_total`, `tapis_http_auth_failures_total`, `tapis_documents_total{status=...}`, `tapis_stp_rate`, `tapis_prompt_injection_quarantined_documents`, `tapis_self_corrected_documents`, `tapis_extraction_cost_usd_total`, and `tapis_audit_chain_valid`.
- **JSON Logging & Concurrency Limits**: Set `TAPIS_LOG_FORMAT=json` and `TAPIS_LOG_LEVEL=info` (or `debug`/`warn`/`error`) for log aggregators, and `TAPIS_MAX_CONCURRENT_INGEST=8` to cap simultaneous `pdftoppm` / VLM extractions.

## 10. Safe Upgrades & Rollbacks

Tapis tracks applied SQLite schema versions inside the `schema_migrations` table and prevents older binaries from accidentally opening a database migrated by a newer version:

1. Take an online SQLite backup (`sqlite3 /data/tapis.db ".backup '/backups/tapis-pre-upgrade.db'"`) and verify `tapis audit verify --db /data/tapis.db`.
2. Replace the static `tapis` binary (or pull the new GHCR container tag `ghcr.io/tapis-dev/tapis:<version>`) and restart the process (`SIGTERM` drains active requests and SSE streams cleanly).
3. Verify `/api/v1/readyz` returns `200 ready` and `tapis audit verify` exits `0`.
4. To roll back across a schema migration, restore `/backups/tapis-pre-upgrade.db` alongside the previous binary.

## 11. Quick Troubleshooting FAQ

- **OpenAI / Ollama fails on scanned PDFs on bare metal**: Install `poppler-utils` (`brew install poppler` on macOS, `apt-get install poppler-utils` on Debian/Ubuntu) so `pdftoppm` is on `$PATH` (already preinstalled in the official Docker image).
- **Live queue updates do not arrive behind Nginx/Caddy**: Disable proxy buffering (`proxy_buffering off;` in Nginx or `flush_interval -1` in Caddy) for `/api/v1/events`.
- **File sink or folder source rejected by `pathguard`**: Paths must stay inside `--data-dir` / `./data` / `./inbox` (or explicitly allowlisted roots via `TAPIS_ALLOWED_SINK_DIRS` / `TAPIS_ALLOWED_SOURCE_DIRS`) with no symlink escapes.
- **Approve returns `403` vs `422`**: `422` means deterministic validation rules still fail (fix fields or submit an exception override as `manager`/`admin`); `403` means the caller's role (`clerk` or MCP agent) cannot approve a `require_review_if` policy-flagged or `prompt_injection_guard` quarantined document.

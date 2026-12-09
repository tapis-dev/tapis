# Tapis Integration Examples

Ready-to-run stacks and scripts demonstrating how to deploy and integrate Tapis into production systems:

| Example | Description |
| :--- | :--- |
| [`postgres-stack/`](postgres-stack/) | PostgreSQL 16 + Tapis with ACID Parent/Child relational UPSERT (`invoices` + `invoice_line_items`) |
| [`ollama-offline/`](ollama-offline/) | 100% air-gapped local vision extraction (`compliance.local_only: true`) using Ollama + Qwen3-VL (`qwen3-vl:8b-instruct`) |
| [`sdk-batch/`](sdk-batch/) | TypeScript & Python zero-dependency SDK scripts for authenticated batch ingestion, review, and CSV export |
| [`xero-webhook/`](xero-webhook/) | Zero-dependency HMAC-SHA256 verified webhook bridge posting validated Tapis bills to Xero Accounting (`ACCPAY` Draft Bills, easily adaptable to Bukku / QuickBooks) |

Also see [`examples/demo-sandbox/`](../demo-sandbox/) for a zero-egress, hourly auto-resetting public interactive sandbox deployment (`Docker`, `Fly.io`, `Railway`).

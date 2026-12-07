# PostgreSQL Relational Parent/Child ACID Stack

Runs Tapis alongside PostgreSQL 16 and syncs validated invoices into two normalized relational tables (`invoices` + `invoice_line_items`) inside a single ACID transaction with automatic schema creation and idempotent UPSERTs.

## Quick Start

```bash
docker compose up -d --build
```

1. Open **http://localhost:8080** in your browser.
2. Click **Load Sample**, fix the flagged tax discrepancy (`Set Tax = 74.40`), and click **Approve & Sync**.
3. Inspect the synced parent and child rows in PostgreSQL:

```bash
docker compose exec postgres psql -U tapis -d tapis_ap -c "SELECT vendor_name, invoice_no, total FROM invoices;"
docker compose exec postgres psql -U tapis -d tapis_ap -c "SELECT description, qty, unit_price, amount FROM invoice_line_items;"
```

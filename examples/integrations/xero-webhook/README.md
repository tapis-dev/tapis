# Xero Accounting Webhook Integration (ACCPAY Draft Bills)

This zero-dependency integration stack connects Tapis directly to **Xero Accounting** (or any cloud accounting API such as **Bukku**, **QuickBooks Online**, or **SQL Accounting**) without bloating the core Tapis binary with vendor-specific OAuth SDKs.

## How It Works

1. Tapis validates every supplier invoice deterministically (`sum_match`, `add_match`, duplicate `idempotency_key`, and `>= 10,000` manager sign-off).
2. On approval, Tapis delivers the clean JSON record via a signed `webhook` sink (`X-Tapis-Signature: sha256=...` + `Idempotency-Key`).
3. `bridge.mjs` verifies the HMAC-SHA256 signature in constant time, maps the invoice into a Xero `ACCPAY` **Draft Bill**, and forwards it to `POST https://api.xero.com/api.xro/2.0/Invoices` with Xero's `Idempotency-Key` header.
4. When `XERO_ACCESS_TOKEN` is unset (default `XERO_DRY_RUN=true`), the bridge validates the signature and returns the mapped Xero JSON safely without making external API calls.

## Quickstart (Dry-Run Mode, Zero Xero Account Needed)

```bash
cd examples/integrations/xero-webhook
docker compose up --build
```

Open **http://127.0.0.1:8080**, load or upload an invoice, approve it, and inspect the delivery detail in **Sync & Export History** to see the mapped Xero `ACCPAY` bill response.

> Note: Tapis's `netguard.SafeHTTPClient` blocks link-local / cloud metadata (`169.254.0.0/16`) and redirects by default while allowing trusted localhost/RFC1918 LAN targets for self-hosted ERP bridges. In production with `compliance.local_only: true`, only loopback webhook destinations are permitted.

## Live Xero Mode

```bash
export TAPIS_XERO_WEBHOOK_SECRET="replace-with-random-secret"
export XERO_DRY_RUN="false"
export XERO_ACCESS_TOKEN="eyJ..."
export XERO_TENANT_ID="your-xero-org-tenant-uuid"
export XERO_DEFAULT_ACCOUNT_CODE="400"
node bridge.mjs
```

## Run Unit Tests (Zero Dependencies)

```bash
node --test examples/integrations/xero-webhook/bridge.test.mjs
```

## Adapting for Bukku, QuickBooks Online, or AutoCount

Replace the 35-line `mapTapisInvoiceToXeroBill` function in `bridge.mjs` with your target accounting API's purchase-bill schema (for example Bukku's `POST /purchases/bills` or QuickBooks Online's `POST /v3/company/{realmId}/bill`). The HMAC-SHA256 verification and `Idempotency-Key` pass-through stay identical.

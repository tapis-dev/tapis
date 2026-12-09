# Tapis Hard-Document Deterministic Guardrail Benchmark

This benchmark measures what happens when a high-confidence multimodal LLM (`confidence >= 0.94`) extracts 24 realistic messy business documents across global, APAC, EU, and logistics templates, comparing:

1. **Raw Confidence-Only VLM -> DB** (trusting LLM confidence scores >= 0.90 directly)
2. **Tapis Deterministic Guardrails** (14 declarative normalizers + L1 YAML validators + L2 sandboxed Google CEL + cross-doc 3-way lookup + idempotency duplicate check + policy sign-off triggers + Vendor Memory flywheel)

## Run It Yourself (Zero API Keys Required)

```bash
make bench
# Or emit machine-readable JSON:
go run ./benchmarks/cmd/bench --json
```

All 24 scenarios execute directly against Tapis's production `templates`, `internal/normalizer`, `internal/validator`, `internal/expr` (CEL), and `internal/store` (SQLite WAL) packages, and are enforced continuously in `go test -race ./...`.

## Measured Results (`make bench`)

| Metric | Raw Confidence-Only VLM -> DB | **Tapis Guardrails** |
| :--- | :---: | :---: |
| **Dirty-Record Leakage** (math errors, wrong SST/GST/VAT, spoofed QR, bad IBAN, duplicate, 3-way overbill) | `13 / 13` (**100.0% leaked**) | **`0 / 13` (0.0% leaked)** |
| **Policy Sign-Off Enforced** (high-value `>= SGD 10k`, IMDG hazardous cargo) | `0 / 2` (bypassed) | **`2 / 2` (100% held for human review)** |
| **Regional Format Recovery** (`15 Dis 2026`, `07 Ogos 2026`, `7th Dec 2026`, `MYR (RM)`, 5-sen cash rounding) | Manual cleanup required | **`4 / 4` (100% auto-normalized)** |
| **Clean Straight-Through Processing (STP)** (zero false positives) | `9 / 9` | **`9 / 9` (100% auto-approved)** |
| **Vendor Memory Flywheel** (Day-1 SST footer omission -> 1 human fix -> Day-2) | Repeats same mistake forever | **Day-1 intercepted -> 1 hint injected -> Day-2 STP pass** |
| **Deterministic Guardrail Latency Overhead** | N/A | **~42 us avg / < 0.1 ms p95 per document** |

## Scenario Coverage (24 Cases)

- **Math & Tax Traps (`M01`–`M06`)**: `0.05` grand-total rounding discrepancy, missing 6% SST line, wrong 7% SG GST rate (must be 9%), line-item sum mismatch, EU reverse-charge invoice charging VAT (CEL), Malaysian receipt exceeding 5-sen cash rounding bounds.
- **Regional & Multilingual Normalization (`N01`–`N04`)**: Malay month names (`Dis`, `Ogos`), ordinal English dates (`7th Dec 2026`), `RM` / `MYR (RM)` currency normalization, spaced TIN cleanup, lowercase PO/DO normalization.
- **Compliance, Fraud & Policy Triggers (`C01`–`C06`)**: Spoofed phishing QR domain (`qr_contains`), 1-digit tampered SEPA IBAN (`iban_valid` ISO 13616 Mod-97), malformed ACRA UEN regex, high-value SGD 16,350 sign-off trigger, IMDG hazardous cargo trigger, rejected bank transfer slip.
- **Duplicate & 3-Way Match (`D01`–`D04`)**: Duplicate invoice resent via WhatsApp after email delivery (`idempotency_key`), 15% overbill vs approved PO (> 2% tolerance), missing PO reference, and 0.5% variance within 2% tolerance (clean pass).
- **Clean Straight-Through (`S01`–`S04`)**: Malaysia 8% SST, Singapore 9% GST, German 19% VAT with verified SEPA IBAN, dry-container Ocean Bill of Lading.

## Evaluating Live VLMs on Your Own Golden Documents

To benchmark real multimodal models (Gemini, Claude, OpenAI, OpenRouter, or local Ollama) against your own approved documents for field accuracy, cost, and latency:

```bash
tapis eval --pipeline supplier_invoices --provider gemini --model gemini-3.8-flash
tapis eval --pipeline supplier_invoices --provider ollama --model qwen3-vl:8b-instruct
```

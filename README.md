# Tapis

[![CI](https://github.com/tapis-dev/tapis/actions/workflows/ci.yml/badge.svg)](https://github.com/tapis-dev/tapis/actions/workflows/ci.yml)
[![License: Apache-2.0](https://img.shields.io/badge/License-Apache--2.0-52ff00?labelColor=0a120c)](LICENSE)
[![Go 1.26+](https://img.shields.io/badge/Go-1.26%2B-00ADD8?logo=go&logoColor=white&labelColor=0a120c)](go.mod)
[![Templates: 28](https://img.shields.io/badge/Templates-28%20Industries%20%26%20Regions-52ff00?labelColor=0a120c)](#built-for-real-industries-not-just-another-invoice-ocr)
[![Dirty-Record Leakage: 0%](https://img.shields.io/badge/Dirty--Record%20Leakage-0%25%20(24%2F24%20Bench)-52ff00?labelColor=0a120c)](#reproducible-guardrail-benchmark-make-bench)
[![MCP: 13 Tools](https://img.shields.io/badge/MCP-13%20Tools%20%2B%20Resources-0a120c)](docs/mcp.md)

**English** | [简体中文](README.zh-CN.md)

> **Open-source deterministic AI-to-database sync and guardrail engine. Turn messy PDFs, scans, Office docs, emails, and chat attachments into strictly verified database rows with zero hallucinated writes, prompt-injection defense, tamper-evident SHA-256 audit logs, and 100% data sovereignty.**

*Tapis* (Malay for *"sift"* or *"filter"*) is **not another cloud OCR wrapper**. It sits as a self-hosted, air-gappable **deterministic verification and security boundary** between any multimodal AI model (28 cloud & local providers, Bring Your Own Key / BYOK) and your production systems of record. Whether you process manufacturing Certificates of Analysis (COA), construction progress claims, insurance claims, customs packing lists, commercial leases, healthcare lab panels, or global tax invoices, Tapis never trusts raw LLM confidence scores alone: it isolates untrusted documents against indirect prompt injection, enforces deterministic math/spec/CEL/webhook rules, auto-repairs validation failures via deterministic error feedback, routes true exceptions into a keyboard-first Visual Human-in-the-Loop (HITL) Review Studio, records every decision in a SHA-256 hash-chained audit ledger, and remembers every human correction to drive up Straight-Through Processing (STP).

![Tapis Studio visual review screen with field highlight overlays and deterministic math checks](docs/assets/workbench-preview.png)

```text
  [PDF / Scans / XLSX / DOCX / PPTX / EML / HTML / Folder / IMAP / S3 / Chat]
                                 |
                                 v
        +--------------------------------------------------+
        |  1. Universal Zero-CGO Format Bridge & Isolation |
        |     Nonce-bounded <untrusted_document_data> +    |
        |     Indirect Prompt-Injection & Stego Scanner    |
        +--------------------------------------------------+
                                 |
                                 v
        +--------------------------------------------------+
        |  2. BYOK Multimodal VLM Extract (28 Providers)   |
        |     Gemini / Claude / OpenAI / Azure / Qwen /    |
        |     Ollama / vLLM + Vendor Memory Hints          |
        +--------------------------------------------------+
                                 |
                                 v
        +--------------------------------------------------+
        |  3. 3-Layer Deterministic Compliance Engine      |
        |     L1: sum_match, add_match, ratio_in, regex    |
        |     L2: Sandboxed Google CEL (IBAN/Luhn/USCC)    |
        |     L3: External Compliance Webhooks (VIES/ERP)  |
        |     + 1-Shot Error-Feedback Self-Correction Loop |
        +--------------------------------------------------+
                     /                        \
                [Pass]             [Fail / Policy / Injection Hold]
                  /                              \
                 v                                v
          [Auto Approve]            [Visual HITL Review Studio]
                 \                 (PDF.js + Security Hold + Diff Fix)
                  \                              /  -> Vendor Memory Flywheel
                   v                            v
        +--------------------------------------------------+
        |  4. Idempotent Sinks + SHA-256 Audit Hash Chain  |
        |     PostgreSQL / MySQL / SQL Server ACID /       |
        |     Retrying HMAC Webhook / CSV / JSONL + MCP    |
        +--------------------------------------------------+
```

## Built for Real Industries (Not Just Another Invoice OCR)

Standard SaaS ERPs only handle generic invoices inside their own cloud. Tapis is 100% schema-driven and enforces deterministic rules across any industry where a single silent AI mistake is unacceptable:

| Industry Workflow | Template | Deterministic Guardrails Enforced Before DB Write | Data Sovereignty |
| :--- | :--- | :--- | :--- |
| **Manufacturing / E&E / Petrochem / Bio** | `manufacturing/coa-quality-report` | Every lab test row verified inside `[min_spec, max_spec]` via CEL; expiry > manufacture date; hazmat & >=5,000 kg QA sign-off | `local_only: true` (specs never leave VPC) |
| **Finance & Insurance** | `insurance/claim-intake` | Incident date within `[policy_start, policy_end]`; `claimed_gross - deductible == net_payable`; `net_payable <= coverage_limit` | `local_only: true`, 90d retention, PII masked |
| **Construction & Data Centers** | `construction/progress-claim` | BOQ cumulative sum reconciliation; `cumulative - prev_certified - retention == net_claim`; cap at `contract + variations`; 10% retention guard | Self-hosted Postgres / Webhook / JSONL |
| **Wholesale Trade & Logistics** | `logistics/customs-packing-list` & `bill-of-lading` | Carton unit/weight sums; `gross_weight >= net_weight` on every box; 6-to-10-digit HS Code check; controlled-goods & hazmat hold | Air-gap Ollama/vLLM or BYOK |
| **Real Estate & REITs** | `realestate/commercial-lease` | `lease_end > lease_start`; `base_rent + service_charge == total`; deposit 1-6x rent band; `<= 15%` escalation cap; auto-renew hold | Tenant/landlord/guarantor PII masked |
| **Healthcare & Clinical Labs** | `healthcare/lab-medical-report` | Every panel verified for valid `[ref_low, ref_high]` and abnormal-flag consistency; critical/abnormal physician hold | `local_only: true`, 30d retention, patient PII masked |
| **HR & Payroll Operations** | `hr/payroll-payslip` | `basic + allowances + OT == gross`; `gross - tax - statutory - deductions == net`; OT >= 50% & executive payout audit | `local_only: true`, 90d retention, ID/bank PII masked |
| **Education & Commodities** | `education/transcript-admission` & `commodities/weighbridge-ticket` | Course credits sum + GPA scale bounds; weighbridge `gross - tare == net`, moisture/impurity spec limits, downgrade hold | Student PII masked; offline mill/campus ready |
| **Global & Regional Finance / Tax** | 14 regional templates (MY, SG, CN, EU, JP, KR, AR, BR, US, SA) | LHDN MyInvois QR, IRAS 9% GST, China GB 32100 USCC Base-31 Fapiao, EU Mod-97 IBAN, JP NTA Mod-9, KR BRN, AR CUIT, BR CNPJ, SA ZATCA, 3-Way Match | Zero cloud lock-in, portable context bundles |

## How Tapis Compares

| Capability | Cloud OCR SaaS (Rossum / Mindee) | Document Parse APIs (LlamaParse / Reducto) | Workflow Glue (`n8n` + LLM) | **Tapis** |
| :--- | :--- | :--- | :--- | :--- |
| **Deterministic math, tax & 3-way match guardrails** | Partial templates, costly customization | None (text/JSON only) | Fragile hand-wired nodes | **3-layer engine (L1 YAML + L2 CEL + L3 Webhook)** |
| **Keyboard-first Visual HITL Review Studio** | Paid per-seat SaaS | None | None | **Built-in (`EN / 中文 / BM`, X-Ray bbox, 1-click fix)** |
| **Per-vendor correction memory flywheel** | Locked inside SaaS | None | None | **Local SQLite + portable JSON/Markdown rules** |
| **Model independence & offline air-gap** | Vendor-locked | API-locked | Manual wiring, no evals | **BYOK (Gemini/Claude/OpenAI/Ollama) + `tapis eval`** |
| **Interoperable Agent Context (zero cloud login)** | Cloud login gate | No context layer | Proprietary JSON | **Model Context Protocol / MCP (13 tools + `tapis://` resources) + `context` bundles + `SKILL.md`** |

## FAQ: Why Not Just ...?

<details>
<summary><strong>Why not just write an Agent Skill (<code>SKILL.md</code>) + 50-line Python script?</strong></summary>

A `SKILL.md` is a **probabilistic soft prompt** running inside the agent's context, not a non-bypassable enforcement boundary. Hidden prompt injections inside supplier HTML/PDFs, context drift, or uncensored local models can cause an agent to ignore prompt instructions and write dirty data directly into your database. Keep database write credentials **out of the agent**: orchestrate with your own Agent/Skill, and connect it to [`tapis mcp`](docs/mcp.md) (plus [`skills/tapis/SKILL.md`](skills/tapis/SKILL.md)) as the hard deterministic verification, visual HITL, and SHA-256 audit gate.

</details>

<details>
<summary><strong>Why not just use LLM Structured Outputs (<code>json_schema</code>) or Pydantic?</strong></summary>

`json_schema` and Pydantic guarantee **syntactic validity** (the fields are numbers and strings), not **business or mathematical truth**. A model with Structured Outputs still confidently emits `subtotal: 1000, tax: 80, total: 1090`, wrong country VAT/SST/GST rates, a 1-digit IBAN fraud swap, a spoofed QR URL, a duplicate bill, or a 15% PO overbill. Tapis enforces cross-field math, sandboxed Google CEL checksums, 3-way PO lookups, external VIES/ERP webhooks, prompt-injection quarantine, and human sign-off before any database write.

</details>

<details>
<summary><strong>Won't next-generation frontier models make this obsolete?</strong></summary>

No. Even a **100.00% accurate** model cannot solve three permanent non-model problems: (1) **source documents themselves contain real vendor math mistakes, duplicates, expired specs, or adversarial prompt injections**; (2) **compliance and separation of duties** require manager/QA sign-off and a tamper-evident SHA-256 audit chain for high-value or regulated records; and (3) **cross-system state** (whether a bill duplicates last week's payment or exceeds your ERP Purchase Order). Stronger models make Tapis faster and increase Straight-Through Processing (STP) without removing the need for a deterministic policy boundary.

</details>

<details>
<summary><strong>Why not build this in <code>n8n</code> / Dify, or rely on Docling / Reducto / ERP OCR?</strong></summary>

Each solves a different layer and pairs cleanly with Tapis:
- **Parse engines (`Docling`, `Reducto`, `LlamaParse`)** stop at Step 1 (PDF -> Markdown/JSON); Tapis owns the verification, self-correction, visual HITL, vendor memory, idempotent DB sync, and audit chain after extraction.
- **Workflow glue (`n8n`, `Dify`)** excels at upstream/downstream orchestration, not side-by-side PDF.js bounding-box review, Git-tested YAML rule fixtures (`tapis test`), or golden-dataset model regression (`tapis eval`). Trigger Tapis from `n8n` via REST/Webhook.
- **SaaS ERP OCR (`Xero`, `Odoo`, `SAP`)** covers generic AP bills inside a vendor cloud; Tapis covers non-ERP industrial workflows (COA lab specs, BOQ progress claims, insurance claims, customs packing lists, leases, clinical labs) with `compliance.local_only: true` data sovereignty.

</details>

<details>
<summary><strong>Why SQLite? Can this run in real enterprise environments?</strong></summary>

SQLite WAL (zero-CGO single binary, version-tracked `schema_migrations`, indexed) stores only Tapis's operational queue, vendor rules, and SHA-256 audit ledger so teams can self-host in 30 seconds with zero infra overhead, while **production outputs sync directly to PostgreSQL, MySQL / MariaDB, or Microsoft SQL Server (Parent/Child ACID), retrying HMAC Webhooks, or accounting CSV/JSONL**. Under the hood, `store.Repository` and `store.BlobStore` are decoupled Go interfaces and every pipeline and vendor rule exports cleanly as plain text via `tapis context export`.

</details>

## Reproducible Guardrail Benchmark (`make bench`)

Run `make bench` (zero API keys required) to reproduce all **24 hard-document scenarios** across global, APAC, EU, and logistics templates ([`benchmarks/README.md`](benchmarks/README.md)):

| Metric | Raw High-Confidence VLM -> DB | **Tapis Guardrails** |
| :--- | :---: | :---: |
| **Dirty-Record Leakage** (math errors, wrong SST/GST/VAT, spoofed QR, bad IBAN, duplicates, 3-way overbills) | `13 / 13` (`100.0%` leaked) | **`0 / 13` (`0.0%` leaked)** |
| **Policy Sign-Off Enforced** (`>= SGD 10k` high-value, IMDG hazmat cargo) | `0 / 2` | **`2 / 2` (`100%` held for human review)** |
| **Regional Normalization Recovery** (Malay/ordinal dates, `MYR (RM)`, 5-sen rounding) | Manual cleanup | **`4 / 4` (`100%` auto-normalized)** |
| **Clean Straight-Through STP** (zero false positives) | `9 / 9` | **`9 / 9` (`100%` auto-approved)** |
| **Deterministic Guardrail Latency Overhead** | N/A | **`~42 us` (~0.04 ms) avg / `< 0.1 ms` p95 per doc** |

## Why Tapis?

- **3-layer deterministic compliance (L1 YAML + L2 Google CEL + L3 Compliance Webhooks)**: Catch a `$0.01` subtotal/discount/withholding mismatch (`add_match` with `subtract_fields`), invalid array row fields, conditional mandatory fields (`when` + `required`), date ordering (`date_compare`), numeric bounds (`gt`/`gte`/`lt`/`lte`), invalid regional tax rates (`ratio_in`), mixed per-line tax totals (`sum_product`), bad SEPA IBAN (`iban_valid`), Luhn/ISO 7064 Mod-N digits (`luhn_valid`/`luhn_mod_n`), weighted country tax ID checksums (`weighted_sum`/`weighted_sum_alphabet`), authenticated external VIES/ERP API checks (`type: webhook` with `headers_env`), or high-value sign-off triggers (`routing.require_review_if`) before dirty data ever touches your database.
- **Strict YAML + IDE Autocomplete + 28/28 Template Verification Fixtures**: Enforces strict `KnownFields(true)` YAML parsing, [`schemas/pipeline.schema.json`](schemas/pipeline.schema.json) IDE autocomplete + 34/34 CI JSON Schema parity, and recursive `templates/fixtures/**/*.json` regression suites covering 100% of embedded templates (`make test-fixtures`).
- **Dual-Audience Visual HITL Review Studio (`EN / 中文 / BM`)**: Define any workflow in plain YAML (`string`, `number`, `date`, `boolean`, `enum`, and arbitrary `array` tables such as `line_items`, `transactions`, or `containers`). Finance/ops reviewers get plain-language controls, multi-page PDF.js auto-page jump, 90/180/270 rotation-aligned bounding boxes, drag-to-pan + Ctrl/Cmd-wheel zoom, per-field AI diff/reset pills, unsaved-change & destructive-action confirmation guards, and keyboard shortcuts (`Tab`, `J`/`K`, `X`, `Cmd/Ctrl + Enter`), while developers retain raw `snake_case` schema keys on hover and full YAML rule access.
- **Global & regional workflow templates built in**: Scaffold production pipelines for any country or enterprise workflow in one command (`tapis templates`, `tapis init --template ...`) or 1-click from the **Workflow Template Gallery** inside the UI.
- **Vendor Learning Rules + Accuracy Benchmark**: Opt-in per-vendor human corrections (`vendor_key` isolated, PII-masked, multi-field diff expansion) auto-inject as targeted few-shot hints on future extractions. Run `tapis eval` or the Accuracy Benchmark UI (with expandable per-document mismatch diagnostics and monthly spend caps) before switching AI models.
- **Universal Unstructured Format Bridge (Zero CGO)**: Ingests native multi-page **PDFs** (configurable `TAPIS_PDF_MAX_PAGES`, default 12 up to 24, with automatic remaining-page text append so long contracts/BOQs never silently drop pages), **PNG/JPEG/WebP/GIF**, scanner **TIFF & BMP** (pure-Go auto-transcoded to PNG with 25 MP bomb cap + QR decoding), iPhone **HEIC/HEIF** (via `heif-convert`/`sips` when present), **Microsoft Office** (`.xlsx` multi-sheet Markdown tables, `.docx` paragraphs/tables, `.pptx` slides via zip-bomb-safe pure Go), **Raw Emails & HTML** (`.eml`, `.html`, plus attachment-less HTML/text inbound email bodies), and semi-structured **`.csv` / `.tsv` / `.xml` / `.json`**, all previewable directly inside Review Inbox (`GET /api/v1/documents/{id}/preview`).
- **Declarative Normalizers, QR Decoding & Multi-Page PDF Splitting**: Built-in post-extraction field normalizers (`date_dmy_to_iso`, `currency_code`, `number_clean`, `round2`, `round_5sen`, `trim`, `uppercase`), pure-Go QR code decoding (`_qr_codes` + CEL `qr_contains` with 25 MP decompression guard), pipeline-level `extractor.instructions`, and pure-Go multi-page copier PDF splitting (`split_pdf_pages` / `?split=true`).
- **Declarative Auto-Router & Messaging Webhooks**: Route mixed incoming documents automatically via YAML `routing.match_keywords` (`POST /api/v1/route/ingest`, `tapis ingest --auto`), plus verified Telegram Bot and WhatsApp Cloud API inbound webhooks alongside Email IMAP (`UID BODY.PEEK[]`), AWS SigV4 S3, and folder watchers.
- **Enterprise Governance, RBAC, AI Workflow Drafts, Dry-Run & Alerts**: Generate compiler-verified starter YAML pipelines directly from any sample document or plain-language description (`POST /api/v1/pipelines/draft` + Workflow Studio **Draft with AI**, checked by Tapis's strict YAML/CEL compiler with 1-shot auto-repair and safe `./data/` sink enforcement), test live in the in-memory **Test Preview Sandbox** (`POST /api/v1/pipelines/dry-run`), lock with optional single-token (`TAPIS_AUTH_TOKEN`) or multi-user RBAC (`TAPIS_USERS` with `admin` / `manager` / `clerk` tiered approvals & `422` Exception Override flow), GDPR/PDPA controls (`compliance.retention_days` auto-shredding, `pii_fields` masking, full-egress `local_only` blocker), AES-256-GCM at-rest key encryption (`TAPIS_MASTER_KEY`), Master+Detail `csv_flat` accounting export with CSV formula-injection protection, and Slack / MS Teams / JSON alert webhooks.
- **Indirect Prompt-Injection Scanner & Data/Control Plane Isolation (`internal/extractor/prompt_guard.go`)**: Automatically scans untrusted documents for hidden HTML/CSS smuggling (`display:none`, `opacity:0`, `font-size:0`), multilingual instruction-override and approval-bypass attacks (English, Chinese, Japanese, Korean, Malay/Indonesian, Spanish, French, German), and invisible zero-width/Unicode Tag steganography; wraps untrusted document text in randomized nonce-bounded `<untrusted_document_data>` blocks across Gemini, Anthropic, and OpenAI-compatible adapters; automatically quarantines flagged documents into `NEEDS_REVIEW` (`_security_flags`) and blocks AI agents from approving them via MCP.
- **Deterministic Error-Feedback Self-Correction Loop (`internal/engine/orchestrator.go`)**: When a real VLM fails deterministic L1/L2/L3 validation on attempt 1 (e.g. a `$0.01` subtotal/tax misread), Tapis feeds the exact failed rule names, fields, and messages back into the VLM (`SELF-CORRECTION FEEDBACK FROM DETERMINISTIC VALIDATOR`) for a single targeted repair pass (escalating to `fallback_model` when configured, or repairing on the same model), turning near-misses into verified Straight-Through Processing automatically.
- **Tamper-Evident SHA-256 Hash-Chained Audit Ledger & Structured MCP Rejections (`internal/store/audit.go`, `tapis audit`)**: Every ingestion, prompt-injection quarantine, self-correction pass, approval, override, rejection, and delivery is appended to a sequential SHA-256 hash chain (`prev_hash -> entry_hash`) verifiable via `tapis audit verify`, `tapis audit list`, `GET /api/v1/audit/verify` (`409 Conflict` on tampering), and the `verify_audit_chain` MCP tool. Blocked MCP approvals return structured machine-readable JSON (`allowed: false`, `blocked_by`, `required_role`, `suggested_action`, `review_url`, `validation_errors`) so downstream agents escalate cleanly to human reviewers.
- **User-Owned Model, Effort & Endpoint Freedom Across 28 Providers ([`docs/providers.md`](docs/providers.md))**: You own the API bill, so Tapis never locks you into a model allowlist. All 28 embedded templates default to `provider: auto` with zero hardcoded models, forwarding any primary model, `fallback_model` (or `none` for single-pass budget control), `reasoning_effort` / `fallback_reasoning_effort` (`auto` / `none` / `minimal` / `low` / `medium` / `high` / `xhigh`), and optional per-pipeline `base_url` / `api_key_env` verbatim across **Google Gemini**, **Anthropic Claude**, **OpenAI**, **Azure OpenAI / AI Foundry**, **OpenRouter**, **Meta AI (Muse)**, **Hugging Face Inference Providers**, **LiteLLM Proxy** (AWS Bedrock / GCP Vertex AI), **Mistral AI**, **Cohere**, **Alibaba Qwen (DashScope)**, **Zhipu AI (GLM)**, **Moonshot AI (Kimi)**, **BytePlus / Volcengine Ark**, **MiniMax**, **DeepSeek**, **xAI Grok**, **Groq**, **SiliconFlow**, **Together AI**, **Fireworks AI**, **NVIDIA NIM**, **Ollama**, **LM Studio**, **vLLM / SGLang**, **llama.cpp Server**, custom OpenAI-compatible endpoints, and zero-key `demo` mode, with 1-click **Fetch Live Models** (`POST /api/v1/settings/models`) and `tapis providers` CLI.

## Quickstart (30 Seconds, Zero API Key Required)

### Option 1: Docker Compose (Fastest, zero Go/Node install, `poppler-utils` preinstalled)

```bash
git clone https://github.com/tapis-dev/tapis.git && cd tapis
docker compose up --build
```

Open **http://127.0.0.1:8080** in your browser and click **"Load Sample"** in the top bar (or drag-and-drop any PDF/PNG/JPG) to watch Tapis extract fields, catch a deterministic math discrepancy, highlight bounding boxes in X-Ray mode, save your fix into Vendor Memory, and sync idempotently to the sink.

Want a public self-resetting sandbox (e.g. `demo.tapis.dev` on Fly.io or Railway)? See [`examples/demo-sandbox/`](examples/demo-sandbox/).

### Option 2: Build single binary from source (Go 1.26+ & pnpm 10+) or Installer Script

```bash
# Build from source (embeds the full Visual HITL Review Studio)
make build
./bin/tapis up --pipeline examples/pipelines/supplier_invoices.yaml

# Or once a tagged GitHub Release is published, install with SHA-256 verification:
# curl -fsSL https://raw.githubusercontent.com/tapis-dev/tapis/main/scripts/install.sh | sh
```

### Option 3: Scaffold from the Embedded Global Template Registry

```bash
# List all 28 built-in cross-industry & multi-continent templates
./bin/tapis templates

# Scaffold any industry or regional template locally and launch it immediately
./bin/tapis init --template manufacturing/coa-quality-report --out ./my_coa.yaml
./bin/tapis up --pipeline ./my_coa.yaml
```

Built-in templates (also installable with 1 click in **Workflow Templates & Rules -> Workflow Template Gallery**):

| Template ID | Domain / Region | Highlights |
| :--- | :--- | :--- |
| `manufacturing/coa-quality-report` | Manufacturing | Supplier COA lab assay table, CEL `[min_spec, max_spec]` check, expiry > mfg date, `local_only: true`, hazmat EHS review |
| `insurance/claim-intake` | Insurance | Policy period `date_compare`, `claimed_gross - deductible == net_payable`, coverage cap, 90d retention, PII masking, `local_only: true` |
| `construction/progress-claim` | Construction | Subcontractor IPC: BOQ cumulative sum, `cumulative - prev_certified - retention == net_claim`, contract+VO cap, 10% retention guard |
| `logistics/customs-packing-list` | Trade & Logistics | Export/import packing manifest: unit/weight sums, `gross >= net` per carton, 6-10 digit HS code check, controlled-goods hold |
| `logistics/bill-of-lading` | Logistics | Ocean B/L with dynamic `containers` table, `freight_terms` enum, `memory_key_field: carrier_name`, hazmat review trigger |
| `realestate/commercial-lease` | Real Estate | Tenancy schedule: `end > start`, `rent + service_charge == total`, 1-6x deposit band, `<= 15%` escalation cap, PII masking |
| `healthcare/lab-medical-report` | Healthcare | Pathology panels: `[ref_low, ref_high]` & abnormal-flag CEL consistency, `local_only: true`, 30d retention, patient PII masking |
| `hr/payroll-payslip` | HR / Payroll | Earnings + deduction `add_match.subtract_fields`, `local_only: true`, 90d retention, ID/bank PII masking, OT/exec audit |
| `education/transcript-admission` | Education | Course credit `sum_match`, GPA scale bounds, `issue >= term_end`, student PII masking, scholarship/conditional hold |
| `commodities/weighbridge-ticket` | Commodities / Agri | Palm oil / mining mill weighbridge: `gross - tare == net`, quality deduction, moisture/impurity spec bounds, downgrade hold |
| `global/contract-summary` | Legal | SaaS/MSA contract metadata with `auto_renew` boolean & ACV threshold triggers |
| `global/purchase-order` | Procurement | Procurement PO with `incoterms` enum, `urgent_order` boolean review trigger |
| `global/bank-statement` | Treasury | Dynamic `transactions` ledger array table, multi-currency balance fields, CEL closing-balance proof |
| `global/ap-invoice` | Global AP | AP invoice with `line_items`, `currency` enum, `sum_match`, `add_match`, high-value sign-off |
| `apac/my-sst-einvoice` | APAC / MY | Malaysia LHDN TIN regex, conditional `when` + `ratio_in` 6%/8%/10% SST check, RM 10k trigger |
| `apac/my-myinvois-full` | APAC / MY | Full LHDN MyInvois with 12-digit SSM/BRN, Classification Code, DMY/Malay date normalizer, QR domain check, `csv_flat` export |
| `apac/sg-gst-invoice` | APAC / SG | Singapore ACRA UEN regex, conditional 9% IRAS GST `ratio_in` verification |
| `apac/my-sg-payment-slip` | APAC / MY-SG | DuitNow / IBG / PayNow / FAST bank transfer slip with DMY dates & status CEL guard |
| `apac/my-expense-receipt` | APAC / MY-SG | MY/SG staff expense receipt with 5-sen cash rounding & service charge CEL math |
| `apac/my-sg-3way-invoice` | APAC / MY-SG | 3-Way Match AP Invoice demonstrating cross-document `lookup` against PO & DO |
| `ar/afip-factura` | LATAM / AR | Argentina AFIP/ARCA Factura (A/B/C/M): Spanish dates, `AR$` EU decimals, Mod-11 CUIT CEL, `when.in` IVA rates |
| `br/nfe-invoice` | LATAM / BR | Brazil NF-e / DANFE: Portuguese dates, `R$` EU decimals, dual Mod-11 CNPJ CEL, 44-digit Chave de Acesso |
| `cn/vat-fapiao` | APAC / CN | China Digital VAT Fapiao (数电发票): GB 32100 18-char USCC Base-31 CEL checksum, Chinese dates, 1/3/5/6/9/13% VAT |
| `eu/eu-vat-invoice` | Europe / EU | EU/UK/CH VAT invoice with EU/Swiss number normalizers, `reverse_charge` boolean, full EU VAT bands, Mod-97 SEPA IBAN |
| `jp/qualified-invoice` | APAC / JP | Japan NTA Qualified Invoice (適格請求書): fullwidth `nfkc`, Wareki (`令和`) date, T-number Mod-9 CEL, mixed 8%/10% tax |
| `kr/tax-invoice` | APAC / KR | Korea NTS Electronic Tax Invoice (전자세금계산서): Korean date/KRW, 10-digit BRN weighted CEL checksum, 10% VAT |
| `sa/zatca-einvoice` | MEA / SA | Saudi ZATCA Fatoora e-Invoice: Arabic-Indic digits, Arabic dates, `ر.س`/`⃀` SAR, 15-digit VAT ID, 15% VAT |
| `us/sales-invoice` | North America / US | US/CA Sales & AP Invoice: `date_mdy_to_iso` (`MM/DD/YYYY`), IRS EIN regex, multi-state sales tax |

**Zero-Go-Code Community PR Flywheel:** Every template in `templates/<region-or-industry>/*.yaml` is auto-discovered by the CLI, Studio gallery, MCP server, and CI JSON Schema verifier with zero Go or React edits. Add 1 YAML template + 1 JSON fixture under `templates/fixtures/`, run `make test-fixtures`, and open a PR to bring your industry or country into Tapis. External packs can also be loaded via `TAPIS_TEMPLATE_DIRS` or installed directly via `tapis init --from https://.../pipeline.yaml`.

### Option 4: Enable a Real VLM (BYOK) & Optional Self-Hosted Auth Lock

Configure keys in the **Settings** tab at runtime or via environment variables:

```bash
# Option A: Google Gemini (native PDF & image vision)
export GEMINI_API_KEY="AIza..."

# Option B: Anthropic Claude (native PDF & image vision)
export ANTHROPIC_API_KEY="sk-ant-..."

# Option C: Any OpenAI-compatible endpoint (OpenAI / DeepSeek / OpenRouter / local Ollama / vLLM)
export TAPIS_API_BASE="https://api.openai.com/v1"
export TAPIS_API_KEY="sk-..."
export TAPIS_MODEL="gpt-6-luna"
# Optional: pick any fallback model (or "none" for single-pass budget control) & reasoning effort (auto|none|low|medium|high|xhigh)
# export TAPIS_FALLBACK_MODEL="none"
# export TAPIS_REASONING_EFFORT="low"
# export TAPIS_FALLBACK_REASONING_EFFORT="high"

# Optional: Encrypt stored BYOK keys at rest in SQLite with AES-256-GCM
# export TAPIS_MASTER_KEY="replace-with-strong-32-char-master-key"
# Optional: Single admin token OR multi-user RBAC (admin / manager / clerk)
export TAPIS_AUTH_TOKEN="replace-with-strong-random-token"
# export TAPIS_USERS="alice:admin-secret:admin,bob:mgr-secret:manager,claire:clerk-secret:clerk"
# export TAPIS_ALERT_WEBHOOK_URL="https://hooks.slack.com/services/..."

./bin/tapis up
```

## CLI Commands

```bash
tapis up [--addr :8080] [--db ./data/tapis.db] [--auth-token ...] [--users "alice:pass:admin,..."] [--pipeline ./pipeline.yaml]
tapis templates [--region JP] [--industry finance] [--query invoice]
tapis providers [--category cloud|gateway|local|builtin] [--json]
tapis init --template jp/qualified-invoice [--out ./my_invoice.yaml] [--force]
tapis init --from https://raw.githubusercontent.com/.../pipeline.yaml [--out ./custom.yaml]
tapis validate examples/pipelines/*.yaml templates/*/*.yaml
tapis test --fixture templates/fixtures/eu-vat-invoice.json [--pipeline ./custom.yaml]
tapis ingest --auto --split --dir ./scans --concurrency 4 [--server http://localhost:8080] [--token ...] [--user ...]
tapis eval --pipeline supplier_invoices [--provider gemini --model gemini-3.8-flash]
tapis mcp [--db ./data/tapis.db] [--pipeline ./pipeline.yaml] [--read-only]
tapis context export --out ./tapis-context [--include-records]
tapis context import --dir ./tapis-context [--dry-run]
tapis audit verify [--db ./data/tapis.db] [--json]
tapis audit list [--db ./data/tapis.db] [--document <id>] [--limit 50] [--json]
tapis version
```

## SDKs, MCP Server, OpenAPI & Documentation

- **Model Context Protocol (MCP) Server (`tapis mcp`)**: Zero-dependency stdio JSON-RPC server exposing 13 deterministic tools (including `list_vendor_rules` and `verify_audit_chain`) and standard `tapis://` MCP `resources` for Claude Desktop, Cursor, Antigravity, and AI agents with automatic PII masking, structured JSON policy rejections, and prompt-injection quarantine guardrails: [`docs/mcp.md`](docs/mcp.md)
- **Sovereign Interoperable Context & Portable Agent Skill**: Export/import all pipelines and learned vendor rules as Git-friendly plain text (`tapis context export` / `import`), plus a reusable end-user Agent Skill at [`skills/tapis/SKILL.md`](skills/tapis/SKILL.md): [`docs/interoperable-context.md`](docs/interoperable-context.md)
- **TypeScript / JavaScript SDK** (zero dependencies, `Bearer` + multi-user RBAC auth, typed `TapisError`): [`sdk/typescript/`](sdk/typescript/)
- **Python SDK** (zero dependencies, `Bearer` + multi-user RBAC auth, typed `TapisAPIError`): [`sdk/python/`](sdk/python/)
- **OpenAPI 3.1 Specification**: [`docs/openapi.yaml`](docs/openapi.yaml) and live `GET /api/v1/openapi.json`
- **Complete Developer Reference Docs**:
  - [Declarative Pipeline YAML Reference](docs/pipeline-reference.md)
  - [Google CEL Cookbook](docs/cel-cookbook.md)
  - [Connectors Reference (Sources & Sinks)](docs/connectors.md)
  - [Self-Hosting & Security Guide](docs/self-hosting.md)
  - [Architecture Overview](docs/architecture.md)
  - [UX Copy Guidelines & i18n Guardrail Linters](docs/ux-copy-guidelines.md) (`pnpm check:copy`, `pnpm check:i18n`)
- **Reproducible Benchmark Pack**: [`benchmarks/`](benchmarks/) (`make bench`: 24 hard-document scenarios proving 0% dirty-record leakage vs 100% raw confidence-only VLM leakage at `< 0.1 ms` overhead)
- **Ready-to-Run Integration & Demo Stacks**: [`examples/integrations/`](examples/integrations/) (PostgreSQL ACID stack, 100% air-gapped Ollama offline stack, Xero HMAC webhook bridge, TS/Python batch SDK scripts) and [`examples/demo-sandbox/`](examples/demo-sandbox/) (public zero-egress hourly-reset sandbox)
- **Homebrew Formula**: [`packaging/homebrew/tapis.rb`](packaging/homebrew/tapis.rb)

## Declarative Pipeline YAML

Pipelines are plain Git-friendly YAML files with conditional rules, enums, booleans, dynamic arrays, and risk triggers:

```yaml
pipeline: my_sst_einvoice
version: 1
description: "Malaysia LHDN MyInvois / SST tax invoice with conditional rate and policy checks"

extractor:
  provider: auto                  # Uses your Studio Settings / .env model choice
  # Optional per-pipeline overrides: model, fallback_model (or "none"), reasoning_effort, base_url
  use_vendor_memory: true

schema:
  supplier_name: { type: string, required: true }
  supplier_tin:  { type: string, required: true }
  invoice_number:{ type: string, required: true }
  invoice_date:  { type: date,   required: true }
  currency:      { type: string, required: true, default: "MYR", enum: ["MYR", "USD", "SGD", "EUR"] }
  is_einvoice_validated: { type: boolean, default: false }
  subtotal:      { type: number, required: true }
  sst_amount:    { type: number, default: 0 }
  total:         { type: number, required: true }
  line_items:
    type: array
    items:
      description: { type: string }
      qty:         { type: number }
      unit_price:  { type: number }
      amount:      { type: number }

validators:
  - name: lhdn_tin_format
    type: regex
    field: supplier_tin
    pattern: "^[A-Z]{1,2}[0-9]{10,12}$"
  - name: malaysia_sst_rate_check
    type: ratio_in
    when: { field: sst_amount, gt: 0 }
    field: sst_amount
    denominator_field: subtotal
    allowed_ratios: [0.06, 0.08, 0.10]
    tolerance: 0.005
  - name: sepa_iban_check_example
    type: expr
    field: supplier_iban
    expr: '!has_field(doc, "supplier_iban") || iban_valid(get_str(doc, "supplier_iban"))'
    message: "Optional SEPA IBAN failed ISO 13616 Mod-97 check"

routing:
  min_confidence: 0.92
  on_duplicate: review_queue
  require_review_if:
    - field: total
      op: gte
      value: 10000
      message: "Invoices >= RM 10,000 require finance manager sign-off"

sink:
  type: jsonl
  path: ./data/my_sst_einvoice.jsonl
  idempotency_key: "{{ supplier_tin }}::{{ invoice_number }}"
```

## Project Layout

See [docs/architecture.md](docs/architecture.md) for the full state machine, storage schema, and plugin boundaries, and [docs/self-hosting.md](docs/self-hosting.md) for production deployment and security hardening.

```text
cmd/tapis/            Minimalist CLI entrypoint (up, templates, providers, init, validate, test, ingest, eval, mcp, context, audit, version)
schemas/              JSON Schema (pipeline.schema.json) for VS Code / Cursor YAML autocomplete
templates/            28 auto-discovered cross-industry & regional templates (Manufacturing, Insurance, Construction, Logistics, Real Estate, Healthcare, HR, Education, Commodities, Legal, Global/Regional Finance) + 28/28 fixtures
internal/textnorm/    Shared zero-dependency Unicode numeral folding and global locale number parser
internal/expr/        Sandboxed Google CEL compiler & evaluator (CostLimit + financial/IBAN/Luhn/weighted_sum helpers)
internal/netguard/    SSRF-safe outbound HTTP client (blocks IMDS/private ranges, disables unsafe redirects)
internal/plugin/      Public Go interfaces: Source, Extractor, Validator, Sink
internal/pipeline/    YAML pipeline parser, schema verifier, and idempotency key renderer
internal/store/       Pure-Go SQLite persistence (WAL mode, embedded SQL migrations)
internal/validator/   Deterministic math, ratio_in, in_set, regex, date_range, lookup, and policy triggers
internal/extractor/   Built-in demo, Gemini, Anthropic, OpenAI-compat + hardened PDF rasterizer/text bridge
internal/source/      Folder watcher, TLS IMAP poller, and pure-Go AWS SigV4 S3 poller
internal/sink/        Process-locked CSV/Flat CSV/JSONL, PostgreSQL / MySQL / SQL Server Parent/Child ACID, Retrying HMAC Webhook
internal/eval/        Golden dataset regression runner (accuracy, validator pass, cost, latency)
internal/engine/      Document state machine + Vendor Learning Rules Flywheel + Compliance controls
internal/api/         REST API server, RBAC/Auth, SSE live stream, OpenAPI 3.1 schema, health & metrics
internal/ctxbundle/   Sovereign plain-text context bundle exporter & idempotent importer (YAML + JSON + Markdown)
internal/mcp/         Zero-dependency Model Context Protocol (MCP) stdio server (13 tools + tapis:// resources)
internal/webui/       Go embed wrapper serving the code-split Acid-Swiss React Review Studio
skills/tapis/         Portable end-user Agent Skill (SKILL.md) for any Agent Skills-compatible client
web/                  React + Vite + TypeScript Visual HITL Review Studio (BCP-47 lazy JSON locales: en, zh-CN, ms)
sdk/                  Zero-dependency TypeScript and Python SDKs with auth & tests
examples/             Starter YAML pipelines + ready-to-run integration stacks
```

## Contributing

Contributions are very welcome! The fastest way to contribute is adding a new industry or regional workflow template (1 YAML file + 1 JSON fixture, zero Go code required) under `templates/`, or building a new Sink/Source plugin, improving the review UI, or challenging Tapis with a notoriously messy document sample. See [CONTRIBUTING.md](CONTRIBUTING.md) for the 3-step template PR checklist.

Want to request a workflow for your industry or country? Open a [Template Request](.github/ISSUE_TEMPLATE/template_request.yml) or a [Hard Document Challenge](.github/ISSUE_TEMPLATE/hard_document.yml) issue.

## License

Licensed under the [Apache License 2.0](LICENSE).

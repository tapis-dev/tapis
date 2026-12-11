# Tapis UI Copy & Plain-Language Guidelines

Tapis serves **two audiences in the same workspace**:

1. **Finance, operations, and compliance reviewers** (non-technical daily users) who review flagged documents, fix extracted numbers, and approve records for sync or export.
2. **Enterprise developers and platform engineers** who write YAML pipelines, CEL validation rules, webhooks, and custom sinks.

Every visible label in the Tapis Web Workbench (`web/src/`) must be immediately clear to a non-technical reviewer without sacrificing technical precision for engineers.

---

## Core Rules

### 1. Lead with human intent; keep technical keys one hover away
- Display humanized field labels (`Vendor Name`, `Invoice No.`, `Invoice Date`, `Total`) in forms and tables.
- Preserve exact schema keys (`vendor_name`, `invoice_number`, `invoice_date`, `total`) on hover via the HTML `title` attribute so developers can still map fields to YAML and SQL/ERP columns instantly.
- Never render raw database enum states (`NEEDS_REVIEW`, `DELIVERY_FAILED`, `AUTO_APPROVED`, `DELIVERED`) directly to users. Always render localized badges via `t.statuses` in `web/src/locales/*.json`.

### 2. No backend, infrastructure, or AI-research jargon in user-facing UI
Use the replacement table below for all navigation items, headings, KPI cards, buttons, empty states, tooltips, and error banners:

| Avoid in UI Copy | Use Instead (EN) | 中文 | Bahasa Melayu |
| :--- | :--- | :--- | :--- |
| `NEEDS_REVIEW` / `DELIVERY_FAILED` | `Needs Review` / `Sync Failed` | `待审核` / `同步失败` | `Perlu Semakan` / `Gagal Segerak` |
| `Straight-Through (STP)` | `Auto-Approved Rate` | `自动通过率` | `Kadar Lulus Auto` |
| `Delivered to Sink` / `Sink` | `Synced & Exported` / `Sync & Export History` | `已同步与导出` / `同步与导出记录` | `Disegerak & Dieksport` / `Rekod Segerak & Eksport` |
| `Idempotent` / `Idempotency` | `Safe Sync` / `No duplicates` | `安全同步` / `防重复写入` | `Segerak Selamat` / `Tiada pendua` |
| `Few-Shot` / `Flywheel` / `Correction Memory` | `Vendor Rules` / `Auto-Learning` | `供应商规则` | `Peraturan Pembekal` |
| `Deterministic Guardrail` | `Math & Policy Check` / `Checks Flagged Before Sync` | `金额与规则校验` / `同步前校验提醒` | `Semakan Matematik & Polisi` |
| `Structured Inspector` | `Extracted Fields` | `识别结果核对` | `Medan Diekstrak` |
| `X-Ray` / `Bounding Box` | `Highlight Fields` | `高亮原图位置` | `Serlahkan Medan` |
| `Dry-Run` | `Test with Sample` / `Test Preview (Not Saved)` | `用样例试跑` / `试跑预览（不写入数据库）` | `Uji Dengan Sampel` / `Pratonton Ujian (Tidak Disimpan)` |
| `BYOK` / `VLM` | `AI Model` / `Test AI Connection` | `AI 模型` / `测试模型连接` | `Model AI` / `Uji Sambungan AI` |
| `Purge Expired Blobs` / `Blob` | `Delete Expired Files` / `Uploaded Files` | `清理过期原件` / `已上传原件` | `Padam Fail Tamat Tempoh` / `Fail Dimuat Naik` |
| `Tamper-Proof` | `Tamper-Evident Audit Log` | `防篡改审计日志` | `Log Audit Kesan Usik` |
| `Flat CSV` / `自动直通率` / `自动自愈` | `Accounting CSV (Excel)` / `Auto-Approved Rate` / `Auto-Fixed` | `财务表格 (CSV)` / `自动通过率` / `自动修正` | `CSV Perakaunan (Excel)` / `Kadar Lulus Auto` / `Dibetulkan Auto` |

> **Exception**: Developer-scoped technical artifacts such as YAML file contents, API endpoint paths (`/api/v1/webhooks/...`), CLI commands (`tapis up`), and field-key hover tooltips (`title={field}`) intentionally keep exact technical identifiers.

### 3. Global OSS i18n architecture (`web/src/locales/*.json`, English SSOT)
- English ([`web/src/locales/en.json`](../web/src/locales/en.json)) is the single source of truth for both compile-time TypeScript types (`UIStrings`) and runtime fallback merging (`mergeWithFallback`).
- Every user-facing string in `web/src/` must live in BCP-47 JSON dictionaries under `web/src/locales/` (`en.json`, `zh-CN.json`, `ms.json`, plus any community-contributed locale), dynamically lazy-loaded on demand with browser language auto-detection (`navigator.languages`).
- Language selector labels must use native language autonyms (`English`, `简体中文`, `Bahasa Melayu`, `日本語`, `Español`), never country flag emojis.
- Do not hardcode English-only headings, buttons, or status labels inside React components.

### 4. Actionable, calm error messages
- State what happened and what the user can do next (for example: `Could not connect to AI model. Check your API key and Base URL, then try again.`).
- Do not expose raw stack traces or internal Go/SQL terms in UI toasts or empty states.

---

## Automated Enforcement

Tapis enforces these rules automatically in local builds and GitHub Actions CI:

1. **Automated i18n parity & placeholder linter**: `pnpm check:i18n` (runs `web/scripts/check-i18n.mjs`) verifies BCP-47 filenames, `SUPPORTED_LOCALES` sync, 100% key-tree parity with `en.json`, and interpolation placeholder parity across every locale JSON file.
2. **Automated UX copy & jargon linter**: `pnpm check:copy` (runs `web/scripts/check-ux-copy.mjs`) scans all `web/src/locales/*.json` files and React components for banned jargon, raw status enums rendered in JSX, and empty translation values.
3. **Frontend unit tests & CI gate**: `pnpm test` runs `i18n.test.mjs` and `workbenchUtils.test.mjs`; `.github/workflows/ci.yml` and `Makefile` run `pnpm check:copy`, `pnpm check:i18n`, `pnpm test`, and `pnpm build` before embedding the Web UI binary.

Run locally before opening a Pull Request:

```bash
cd web && pnpm check:copy && pnpm check:i18n && pnpm test && pnpm build
```

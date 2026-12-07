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
- Never render raw database enum states (`NEEDS_REVIEW`, `DELIVERY_FAILED`, `AUTO_APPROVED`, `DELIVERED`) directly to users. Always render localized badges via `t.statuses` in `web/src/i18n.ts`.

### 2. No backend, infrastructure, or AI-research jargon in user-facing UI
Use the replacement table below for all navigation items, headings, KPI cards, buttons, empty states, tooltips, and error banners:

| Avoid in UI Copy | Use Instead (EN) | 中文 | Bahasa Melayu |
| :--- | :--- | :--- | :--- |
| `NEEDS_REVIEW` / `DELIVERY_FAILED` | `Needs Review` / `Sync Failed` | `待审核` / `同步失败` | `Perlu Semakan` / `Gagal Segerak` |
| `Straight-Through (STP)` | `Auto-Approved Rate` | `自动通过率` | `Kadar Lulus Auto` |
| `Delivered to Sink` / `Sink` | `Synced & Exported` / `Sync & Export History` | `已同步与导出` / `同步与导出记录` | `Disegerak & Dieksport` / `Rekod Segerak & Eksport` |
| `Idempotent` / `Idempotency` | `Safe Sync` / `No duplicates` | `安全同步` / `防重复写入` | `Segerak Selamat` / `Tiada pendua` |
| `Few-Shot` / `Flywheel` / `Correction Memory` | `Vendor Learning Rules` / `Auto-Improve` | `供应商纠错记忆` / `越用越准` | `Memori Pembetulan Pembekal` |
| `Deterministic Guardrail` | `Math & Policy Check` / `Checks Flagged Before Sync` | `金额与规则校验` / `同步前拦截的异常项` | `Semakan Matematik & Polisi` |
| `Structured Inspector` | `Extracted Fields` | `提取字段明细` | `Medan Diekstrak` |
| `X-Ray` / `Bounding Box` | `Highlight Fields` | `字段高亮标注` | `Serlahkan Medan` |
| `Dry-Run` | `Test with Sample` / `Test Preview (Not Saved)` | `用样例试跑` / `试跑预览（不入库）` | `Uji dengan Sampel` / `Pratonton Ujian (Tidak Disimpan)` |
| `BYOK` / `VLM` | `AI Model` / `Test AI Connection` | `AI 模型` / `测试 AI 连接` | `Model AI` / `Uji Sambungan AI` |
| `Purge Expired Blobs` / `Blob` | `Delete Expired Files` / `Uploaded Files` | `清理过期文件` / `已上传原件` | `Padam Fail Luput` / `Fail Dimuat Naik` |

> **Exception**: Developer-scoped technical artifacts such as YAML file contents, API endpoint paths (`/api/v1/webhooks/...`), CLI commands (`tapis up`), and field-key hover tooltips (`title={field}`) intentionally keep exact technical identifiers.

### 3. Mandatory 3-language parity (`EN`, `中文`, `BM`)
- Every user-facing string in `web/src/` must live in `web/src/i18n.ts` under the strongly typed `UIStrings` interface (`MESSAGES: Record<Locale, UIStrings>`).
- Do not hardcode English-only headings, buttons, or status labels inside React components.
- Because `MESSAGES` is typed against `UIStrings`, TypeScript (`tsc -b`) fails the build immediately if any key is missing from `en`, `zh`, or `ms`.

### 4. Actionable, calm error messages
- State what happened and what the user can do next (for example: `Could not connect to AI model. Check your API key and Base URL, then try again.`).
- Do not expose raw stack traces or internal Go/SQL terms in UI toasts or empty states.

---

## Automated Enforcement

Tapis enforces these rules automatically in local builds and GitHub Actions CI:

1. **TypeScript 3-locale parity check**: `pnpm build` runs `tsc -b`, rejecting any missing key across `en`, `zh`, and `ms`.
2. **Automated UX copy & jargon linter**: `pnpm check:copy` (runs `web/scripts/check-ux-copy.mjs`) scans `web/src/i18n.ts` and all React components for banned jargon, raw status enums rendered in JSX, empty translation values, and missing locale blocks.
3. **CI gate**: `.github/workflows/ci.yml` and `Makefile` run `pnpm check:copy` before building the embedded Web UI binary.

Run locally before opening a Pull Request:

```bash
cd web && pnpm check:copy && pnpm build
```

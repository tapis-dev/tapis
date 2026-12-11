# Contributing to Tapis

Thank you for considering contributing to **Tapis** (`tapis.dev`)!

We welcome bug reports, hard document test cases, UI improvements, documentation fixes, and new plugins (`SourcePlugin`, `ExtractorPlugin`, `ValidatorPlugin`, `SinkPlugin`).

## Local Development Setup

Requirements:
- Go 1.26+
- Node.js 22+ and `pnpm` 10+ (only needed when editing `web/`)

```bash
# 1. Clone the repository
git clone https://github.com/tapis-dev/tapis.git
cd tapis

# 2. Run all Go tests with the race detector
make test

# 3. Build frontend + single Go binary
make build

# 4. Start Tapis locally with the sample invoice pipeline
./bin/tapis up --pipeline examples/pipelines/supplier_invoices.yaml
```

For frontend hot-reload during UI development:

```bash
# Terminal 1: Go API server on :8080
go run ./cmd/tapis up --pipeline examples/pipelines/supplier_invoices.yaml

# Terminal 2: Vite dev server on :5173 (proxies /api to :8080)
cd web && pnpm install && pnpm dev
```

## Architectural Principles

To keep Tapis clean, fast, and universally useful:

1. **Keep the core vendor-agnostic**: Region-specific tax rules, ERP adapters, or proprietary connectors belong in plugins implementing `internal/plugin/interfaces.go`, never hardcoded inside the core state machine.
2. **Deterministic validation first**: Never rely solely on an LLM's self-reported confidence score when a mathematical or structural invariant can be checked deterministically.
3. **Zero-CGO single binary**: Keep `go build ./cmd/tapis` working without C toolchains (`CGO_ENABLED=0`).
4. **Tests required**: Every bug fix or new validator/sink must include table-driven unit tests passing under `go test -race ./...`.
5. **Dual-audience plain-language UI**: All user-facing copy in `web/src/` must follow [docs/ux-copy-guidelines.md](docs/ux-copy-guidelines.md) (no backend or AI jargon on reviewer screens, humanized field labels with raw keys on hover, and 100% BCP-47 key parity against `web/src/locales/en.json`).

## Contributing a Country or Industry Workflow Template (Zero Go/TS Edits!)

Adding a new regional or industry template requires **zero changes to Go or frontend code**:

1. Create a self-describing YAML file under `templates/<region-or-industry>/<slug>.yaml` (for example `templates/jp/qualified-invoice.yaml` or `templates/healthcare/lab-report.yaml`) with a `meta:` block (`title`, `region`, `industry`, `tags`, `languages`).
2. Express country-specific tax IDs, checksums, and rate rules declaratively using L1 validators (`required`, `add_match` with `subtract_fields`, `sum_match`, `ratio_in`, `date_compare`, `gt`/`gte`/`lt`/`lte`, `regex`, `lookup`) and L2 sandboxed Google CEL (`weighted_sum`, `weighted_sum_alphabet`, `digits_only`, `digit_at`, `iban_valid`, `luhn_valid`, `luhn_mod_n`, `sum_product`, `qr_contains`) rather than hardcoding country logic in Go.
3. Add a matching pass/fail verification fixture under `templates/fixtures/<region-or-industry>/<slug>.json` referencing `"template_id": "<region-or-industry>/<slug>"`.
4. Run `go test -race ./templates/...` and `make test-fixtures`: both the Go template registry (including JSON Schema parity) and the Studio Template Gallery auto-discover your template, region, and industry automatically!

## Contributing a Studio UI Translation (BCP-47 JSON)

English ([`web/src/locales/en.json`](web/src/locales/en.json)) is the single source of truth for Tapis Studio UI strings, API errors, CLI help, and technical docs. Community UI translations follow standard open-source i18n conventions:

1. Copy `web/src/locales/en.json` to `web/src/locales/<bcp47>.json` (for example `ja.json`, `ko.json`, `id.json`, `th.json`, `es.json`, `de.json`, `fr.json`, or `zh-TW.json`).
2. Translate all string values while keeping JSON keys and any interpolation placeholders (such as `{count}` or `{name}`) untouched. Avoid backend/AI jargon per [docs/ux-copy-guidelines.md](docs/ux-copy-guidelines.md).
3. Register the new locale in `SUPPORTED_LOCALES` (using the native language autonym such as `"日本語"` or `"Español"`, never country flag emojis) inside `web/src/lib/i18nCore.ts`, add its dynamic `import()` entry to `LOCALE_LOADERS` in `web/src/i18n.ts`, and add its BCP-47 prefix rule in `normalizeLocaleTag`.
4. Verify 100% key parity, placeholder parity, and zero banned jargon before opening your PR:
   ```bash
   cd web && pnpm check:copy && pnpm check:i18n && pnpm test && pnpm build
   ```

## Pull Request Workflow

1. Fork the repo and create a descriptive branch (`feat/postgres-sink`, `fix/subtotal-tolerance`).
2. Keep commits focused and well-scoped.
3. Run `cd web && pnpm check:copy && pnpm check:i18n && pnpm test` (when editing `web/`) and `make check` (`go vet ./...`, `go test -race ./...`, and web typecheck/build).
4. Open a Pull Request using the PR template and link any related issue.

## Challenging Tapis with Messy Documents

Real-world messy PDFs and mobile photos are the best fuel for improving Tapis. If you have a redacted sample document (multilingual receipts, skewed scans, multi-page tables) that trips up extraction or validation, please open a **Hard Document Challenge** issue with redacted fixtures.

## Code of Conduct

Please note that this project follows the [Contributor Covenant Code of Conduct](CODE_OF_CONDUCT.md).

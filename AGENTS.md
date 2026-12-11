# Agent & Contributor Engineering Rules for Tapis

Read this file together with `CONTRIBUTING.md` and `docs/ux-copy-guidelines.md` before modifying code in this repository.

## 1. Core Architectural Boundaries
- **Vendor-agnostic & region-agnostic core**: Never hardcode country-specific tax agencies, bank names, or proprietary SaaS connectors inside `internal/engine`, `internal/api`, or `internal/store`. Keep region-specific logic in declarative YAML pipelines, templates (`templates/`), or plugins (`internal/plugin`).
- **Zero-CGO single binary**: `CGO_ENABLED=0 go build ./cmd/tapis` must always succeed without C toolchains.
- **Deterministic checks first**: Prefer deterministic math/format/CEL validators over trusting raw LLM confidence scores.

## 2. UI Copy & Global i18n Standard (`web/src/`)
- Follow [`docs/ux-copy-guidelines.md`](docs/ux-copy-guidelines.md) strictly on every frontend change.
- All user-facing copy must be added to `web/src/locales/en.json` (authoritative SSOT) and kept at 100% parity across all registered BCP-47 locale files (`zh-CN.json`, `ms.json`, etc.).
- Never introduce banned developer/AI jargon (`Idempotent`, `Few-Shot`, `Flywheel`, `Deterministic Guardrail`, `Dry-Run`, `BYOK`, `VLM`, `STP`, `Delivered to Sink`, `Purge Expired Blobs`, `X-Ray`, or raw `NEEDS_REVIEW` / `DELIVERY_FAILED` labels) into visible UI strings.
- Humanize `snake_case` schema fields in the UI and expose raw field keys on hover via `title={field}`.

## 3. Mandatory Pre-Commit Verification
Run all checks before committing:

```bash
cd web && pnpm check:copy && pnpm check:i18n && pnpm test
make build
make check
make test-fixtures
```

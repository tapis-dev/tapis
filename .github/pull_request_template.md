## Summary

<!-- Describe what this PR changes and why. -->

## Related Issue

Closes #

## General Verification Checklist

- [ ] `make check` passes (`check-copy`, TypeScript/Python SDK checks, `go vet ./...`, `go test -race -count=1 ./...`)
- [ ] `make build` and `make test-fixtures` pass cleanly
- [ ] Core Go packages (`internal/engine`, `internal/api`, `internal/store`) remain vendor-agnostic and region-agnostic
- [ ] Documentation / `schemas/pipeline.schema.json` / `CHANGELOG.md` updated if behavior changed

## Community Template PR Checklist (If Adding or Updating a Template)

- [ ] Placed under `templates/<region-or-industry>/<slug>.yaml` with `# yaml-language-server: $schema=../../schemas/pipeline.schema.json` on line 1
- [ ] Includes self-describing `meta:` block (`title`, `region`, `industry`, `tags`, `languages`, `author`)
- [ ] Accompanied by anonymized regression fixture at `templates/fixtures/<region-or-industry>/<slug>.json` covering both clean pass and deterministic failure cases (no real PII!)
- [ ] Passes `./bin/tapis validate <template.yaml>` and `go test -v ./templates/...` (JSON Schema parity + fixture suite)

## Summary

<!-- Describe what this PR changes and why. -->

## Related Issue

Closes #

## Verification Checklist

- [ ] `go vet ./...` passes cleanly
- [ ] `go test -race ./...` passes cleanly
- [ ] `web/` builds cleanly (if frontend files were modified)
- [ ] New plugins/validators remain vendor-agnostic and follow `internal/plugin/interfaces.go`
- [ ] Documentation / example YAML updated if behavior changed

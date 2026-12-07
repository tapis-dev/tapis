package migrations

import "embed"

// FS embeds SQL migrations into the single Tapis binary.
//
//go:embed *.sql
var FS embed.FS

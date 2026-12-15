package migrations

import "embed"

// FS embeds all numbered SQL migration files.
//
//go:embed *.sql
var FS embed.FS

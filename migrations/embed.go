// Package migrations embeds the SQL schema migrations so they ship inside the
// binary and are applied at startup with no external files to copy around.
package migrations

import "embed"

// FS holds every *.sql migration in this directory, in filename order.
//
//go:embed *.sql
var FS embed.FS

// Package migrations embeds the SQL schema migrations so the service binary
// can apply them at startup without extra files.
package migrations

import "embed"

//go:embed *.sql
var files embed.FS

// FS exposes the embedded migration files.
func FS() embed.FS { return files }

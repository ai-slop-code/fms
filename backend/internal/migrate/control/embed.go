// Package control embeds the control-plane DB migrations so they ship inside the
// binary and are applied at boot (Architecture §4.1).
package control

import "embed"

// FS holds the control-plane *.up.sql / *.down.sql migration files.
//
//go:embed *.sql
var FS embed.FS

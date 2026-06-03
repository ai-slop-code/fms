// Package tenant embeds the per-tenant DB migrations. This baseline set creates
// no domain tables yet — only a tenant_meta marker so the runner has a versioned
// starting point; financial tables are added by specs 03, 05 and 06
// (02-auth-and-tenancy §4).
package tenant

import "embed"

// FS holds the per-tenant *.up.sql / *.down.sql migration files.
//
//go:embed *.sql
var FS embed.FS

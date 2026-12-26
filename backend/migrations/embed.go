// Package migrations holds the forward-only SQL migrations, embedded in the
// binary. Files are NNNN_<area>_<name>.sql; numbers are reserved by the
// orchestrator (AGENTS.md §10) and a file never changes once rolled out.
package migrations

import "embed"

// FS contains every *.sql file of this directory, in the release packed as migrate.Packed with migrate.List.
//
//go:embed *.sql*
var FS embed.FS

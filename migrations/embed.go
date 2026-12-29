// Package migrations embeds the numbered SQL files the sqlite package applies
// at startup, in filename order.
package migrations

import "embed"

//go:embed *.sql
var FS embed.FS

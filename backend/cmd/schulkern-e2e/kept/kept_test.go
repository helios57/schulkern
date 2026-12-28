//go:build e2e

// Package kept runs the walk over every command of somebody from whom a child is kept, in two schools that differ in where the child is. It is written in
// package server; it takes longer than the other leak tests together (package leaks), so CI can give it a job of its own.
package kept

import (
	"testing"

	"github.com/helios57/schulkern/backend/cmd/schulkern-e2e/server"
)

// @UJ-10.E90
func TestKept_aCommandNeverDependsOnWhereTheChildIs(t *testing.T) {
	t.Parallel()
	server.KeptCommands(t)
}

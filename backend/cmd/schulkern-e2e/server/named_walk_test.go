//go:build e2e

package server

import "testing"

// @UJ-10.E50
func TestWalk(t *testing.T) { walkNamed(t) }

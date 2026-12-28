//go:build e2e

// Package leaks runs the leak tests of the test build: two schools that differ in one thing nobody may know, and everybody calls every RPC in both. They
// take as long as all the other tests of package server together, where they are written.
package leaks

import (
	"testing"

	"github.com/helios57/schulkern/backend/cmd/schulkern-e2e/server"
)

// @UJ-17.E223
func TestQuiet_theFamilyGetsTheSameAnswersToEveryCall(t *testing.T) {
	t.Parallel()
	server.QuietAnswers(t)
}

func TestQuiet_everyCalendarAddress(t *testing.T) {
	t.Parallel()
	server.QuietCalendars(t)
}

// @UJ-07.E21
func TestSchoolYear_aPreparationIsNoAnswerToAnybodyElse(t *testing.T) {
	t.Parallel()
	server.YearAnswers(t)
}

func TestSchoolYear_untilTheFirstDayWithoutARelease(t *testing.T) {
	t.Parallel()
	server.YearAnswersAsDaysGoBy(t)
}

// @UJ-10.E90
func TestKept_aCommandNeverDependsOnWhereTheChildIs(t *testing.T) {
	t.Parallel()
	server.KeptCommands(t)
}

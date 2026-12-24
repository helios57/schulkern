package plans_test

import (
	"log/slog"
	"testing"

	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/plans"
	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
	"github.com/helios57/schulkern/backend/internal/testfx"
)

// Whichever statement of a page fails, the page says so: it never shows a part of the offerings or of a list as the whole.
func TestReads_everyFailedStatement(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	offering := s.offer("Töpfern", 2, 4, 4, 8, true)
	student := s.as(s.students(1)[0])
	if _, err := s.enrol(student, offering, ""); err != nil {
		t.Fatal(err)
	}
	pool, cut := testfx.Faulty(t, s.pool)
	svc, admin := plans.NewService(pool, s.clock, slog.New(slog.DiscardHandler)), s.staff(authz.RoleSchoolAdmin)
	every := func(what string, do func() error) { t.Helper(); cut.EveryStatement(t, s.pool, what, `SELECT 'x'`, do) }
	every("GetOfferingEnrolments", func() error {
		_, err := plans.NewAdminService(svc).GetOfferingEnrolments(admin, &epochsv1.GetOfferingEnrolmentsRequest{OfferingId: offering})
		return err
	})
	every("GetTimetable", func() error {
		_, err := plans.NewTimetableService(svc).GetTimetable(admin, &epochsv1.GetTimetableRequest{})
		return err
	})
	every("GetEnrolmentOverview", func() error {
		_, err := plans.NewAdminService(svc).GetEnrolmentOverview(admin, &epochsv1.GetEnrolmentOverviewRequest{})
		return err
	})
}

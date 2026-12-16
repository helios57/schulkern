package series_test

import (
	"context"
	"io"
	"log/slog"
	"slices"
	"testing"
	"time"
	"uuid"

	"github.com/helios57/schulkern/backend/internal/clock"
	"github.com/helios57/schulkern/backend/internal/clock/clocktest"
	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/session"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/offerings"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/series"
	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
	"github.com/helios57/schulkern/backend/internal/testfx"
)

// UJ-14.S28 (Go side): what an offering shows of its series.

func TestSpan(t *testing.T) {
	for in, want := range map[string][]int32{"": nil, "2–2": {2}, "2–5": {5, 2, 3}, "1–5": {1, 5}} {
		if got := series.Span(want); got != in {
			t.Errorf("Span(%v) = %q, want %q", want, got, in)
		}
	}
}

func TestDescribe(t *testing.T) {
	if got := series.Describe([]int32{2, 5}, true); got != "2–5*" {
		t.Errorf("a whole-year series: %q", got)
	}
	if got := series.Describe([]int32{2, 5}, false); got != "2–5" {
		t.Errorf("an ordinary series: %q", got)
	}
	if got := series.Describe(nil, true); got != "" {
		t.Errorf("none: %q", got)
	}
}

func TestFill(t *testing.T) {
	pool := testfx.NewPool(t)
	ctx := context.Background()
	clk := clocktest.NewFakeClock(time.Date(2026, 10, 6, 10, 0, 0, 0, clock.Zurich))
	svc := offerings.NewService(pool, clk, slog.New(slog.NewTextHandler(io.Discard, nil)))
	var admin, teacher string
	var roles int32
	if err := pool.QueryRow(ctx, `SELECT user_id::text, roles FROM users WHERE roles & $1 <> 0 ORDER BY user_id LIMIT 1`, int32(authz.RoleSchoolAdmin)).Scan(&admin, &roles); err != nil {
		t.Fatal(err)
	}
	as := session.WithPrincipal(ctx, session.Principal{UserID: admin, SessionID: "s", Roles: authz.Role(roles)})
	var module string
	if err := pool.QueryRow(ctx, `SELECT module_id::text, owner_user_id::text FROM modules WHERE title = 'Holzwerkstatt I'`).Scan(&module, &teacher); err != nil {
		t.Fatal(err)
	}
	offer := func(epoch int, release bool) string {
		var epochID string
		if err := pool.QueryRow(ctx, `SELECT epoch_id::text FROM epochs WHERE number = $1`, epoch).Scan(&epochID); err != nil {
			t.Fatal(err)
		}
		made, err := svc.CreateOffering(as, &epochsv1.CreateOfferingRequest{IdempotencyKey: uuid.New().String(), ModuleId: module, TeacherId: teacher,
			Fields: &epochsv1.OfferingFields{EpochId: epochID, Weekday: 4, FirstWindow: 4, LastWindow: 4}})
		if err != nil {
			t.Fatal(err)
		}
		if release {
			if _, err := svc.ReleaseOffering(as, &epochsv1.ReleaseOfferingRequest{IdempotencyKey: uuid.New().String(), OfferingId: made.Offering.Id}); err != nil {
				t.Fatal(err)
			}
		}
		return made.Offering.Id
	}
	two, three, four, five := offer(2, true), offer(3, true), offer(4, false), offer(5, true)
	alone := offer(1, true)
	if _, err := svc.SaveOfferingSeries(as, &epochsv1.SaveOfferingSeriesRequest{IdempotencyKey: uuid.New().String(), OfferingId: two, LinkedOfferingIds: []string{three, four, five}}); err != nil {
		t.Fatal(err)
	}

	// A reader sees the released offerings of the series and the offering itself: a draft only on its own page.
	read := func(id string) *epochsv1.Offering {
		got, err := svc.GetOffering(as, &epochsv1.GetOfferingRequest{OfferingId: id})
		if err != nil {
			t.Fatal(err)
		}
		return got.Offering
	}
	on3 := read(three).Series
	if on3 == nil || on3.FirstEpoch != 2 || on3.LastEpoch != 5 || !slices.Equal(on3.Epochs, []int32{2, 3, 5}) || !slices.Equal(on3.OfferingIds, []string{two, three, five}) || on3.WholeYear {
		t.Errorf("a released member sees %v", on3)
	}
	if on4 := read(four).Series; !slices.Equal(on4.GetEpochs(), []int32{2, 3, 4, 5}) || on4.Id != on3.Id {
		t.Errorf("the draft sees %v", on4)
	}
	if read(alone).Series != nil {
		t.Error("an offering in no series has one")
	}

	// What a reader sees: a member that became personal is hidden from everyone but its own page; a student sees the members her
	// grid shows (the default grid shows all of them).
	if _, err := pool.Exec(ctx, `UPDATE module_offerings SET personal_for_student_id = (SELECT student_id FROM students LIMIT 1) WHERE offering_id = $1::uuid`, five); err != nil {
		t.Fatal(err)
	}
	if got := read(three).Series; !slices.Equal(got.OfferingIds, []string{two, three}) {
		t.Errorf("a personal member is listed: %v", got)
	}
	var student string
	if err := pool.QueryRow(ctx, `SELECT student_id::text FROM students WHERE user_id IS NOT NULL ORDER BY student_id LIMIT 1`).Scan(&student); err != nil {
		t.Fatal(err)
	}
	seen := &epochsv1.Offering{Id: three}
	if err := series.Fill(ctx, pool, series.Viewer{Student: student, Today: "2026-10-06"}, seen); err != nil || !slices.Equal(seen.Series.GetOfferingIds(), []string{two, three}) {
		t.Errorf("a student reads %v: %v", seen.Series, err)
	}

	// The number of enrolled students of a whole-year series is read only for the people who edit it (slice 2D.24).
	if _, err := pool.Exec(ctx, `UPDATE offering_series SET whole_year = true WHERE series_id = $1::uuid`, on3.Id); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `
		WITH p AS (INSERT INTO epoch_plans (student_id, epoch_id, target_min_ws, target_max_ws, created_at, updated_at)
		           SELECT $1::uuid, epoch_id, 16, 18, now(), now() FROM module_offerings WHERE offering_id = $2::uuid RETURNING plan_id)
		INSERT INTO enrolments (plan_id, offering_id, status, warnings, created_at, updated_at) SELECT plan_id, $2::uuid, 'CONFIRMED', '{}', now(), now() FROM p`, student, three); err != nil {
		t.Fatal(err)
	}
	counted := &epochsv1.Offering{Id: three, Editable: true}
	other := &epochsv1.Offering{Id: three}
	if err := series.Fill(ctx, pool, series.Viewer{Count: true}, counted, other); err != nil || counted.Series.EnrolledStudents != 1 || other.Series.EnrolledStudents != 0 {
		t.Errorf("the count for an editor: %v %v %v", counted.Series, other.Series, err)
	}
	// A student whose latest enrolment of the series ended (removed from an epoch on) is not counted: she does not join a later epoch.
	if _, err := pool.Exec(ctx, `UPDATE enrolments SET status = 'CANCELLED', cancelled_at = now(), cancel_reason = 'REMOVED' WHERE offering_id = $1::uuid`, three); err != nil {
		t.Fatal(err)
	}
	ended := &epochsv1.Offering{Id: three, Editable: true}
	if err := series.Fill(ctx, pool, series.Viewer{Count: true}, ended); err != nil || ended.Series.EnrolledStudents != 0 {
		t.Errorf("the count of a removed student: %v %v", ended.Series, err)
	}
	family := &epochsv1.Offering{Id: three, Editable: true}
	if err := series.Fill(ctx, pool, series.Viewer{Student: student, Today: "2026-10-06"}, family); err != nil || family.Series.EnrolledStudents != 0 {
		t.Errorf("the family reads a count: %v %v", family.Series, err)
	}

	// A self module and nil are skipped, nothing to read is no read, and a database that is gone is an error.
	if err := series.Fill(ctx, pool, series.Viewer{}, nil, &epochsv1.Offering{Id: "self:abc"}); err != nil {
		t.Errorf("nothing to fill: %v", err)
	}
	if err := series.Fill(ctx, pool, series.Viewer{}); err != nil {
		t.Errorf("no offering: %v", err)
	}
	pool.Close()
	if err := series.Fill(ctx, pool, series.Viewer{}, &epochsv1.Offering{Id: two}); err == nil {
		t.Error("Fill on a closed pool succeeded")
	}
}

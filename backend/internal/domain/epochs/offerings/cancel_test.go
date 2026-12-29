package offerings_test

import (
	"context"
	"io"
	"log/slog"
	"slices"
	"strings"
	"testing"
	"time"

	"google.golang.org/grpc/codes"

	"github.com/helios57/schulkern/backend/internal/clock"
	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/catalog"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/offerings"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/plans"
	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
)

// Cancelling an offering with enrolments and raising a maximum after the draw (slice 2D.3; UJ-17.S40, E18, E43)
// against a clone of the fixtures, with the feature's plans as the places (the wiring of package epochs).

// released makes a released offering of Töpfern for its teacher Ruth Ammann on Tuesday, window 4, in Epoch 2.
func (s *site) released(admin context.Context, group string, max int32) string {
	s.t.Helper()
	made, err := s.svc.CreateOffering(admin, &epochsv1.CreateOfferingRequest{IdempotencyKey: key(),
		ModuleId:  s.id(`SELECT module_id::text FROM modules WHERE title = 'Töpfern'`),
		TeacherId: s.id(`SELECT owner_user_id::text FROM modules WHERE title = 'Töpfern'`),
		Fields: &epochsv1.OfferingFields{EpochId: s.id(`SELECT epoch_id::text FROM epochs WHERE number = 2`), Weekday: 2, FirstWindow: 4, LastWindow: 4,
			GroupLabel: group, MaxParticipants: max}})
	if err != nil {
		s.t.Fatal(err)
	}
	if _, err := s.svc.ReleaseOffering(admin, &epochsv1.ReleaseOfferingRequest{IdempotencyKey: key(), OfferingId: made.Offering.Id, OverrideReason: "test"}); err != nil {
		s.t.Fatal(err)
	}
	return made.Offering.Id
}

// circles is everyone the cancel of the offering tells for its students: their circles and its teachers.
func (s *site) circles(offering string, students []string) []string {
	s.t.Helper()
	var out []string
	for _, st := range students {
		circle, err := catalog.CircleOf(context.Background(), s.pool, catalog.Day(s.clk.Now()), st)
		if err != nil {
			s.t.Fatal(err)
		}
		for _, u := range circle {
			if !slices.Contains(out, u) {
				out = append(out, u)
			}
		}
	}
	rows, err := s.pool.Query(context.Background(), `SELECT user_id::text FROM module_offering_teachers WHERE offering_id = $1::uuid`, offering)
	if err != nil {
		s.t.Fatal(err)
	}
	defer rows.Close()
	for rows.Next() {
		var u string
		if err := rows.Scan(&u); err != nil {
			s.t.Fatal(err)
		}
		if !slices.Contains(out, u) {
			out = append(out, u)
		}
	}
	slices.Sort(out)
	return out
}

// UJ-17.S40 UJ-17.E18
func TestOfferings_cancelWithEnrolments(t *testing.T) {
	s := newSite(t)
	s.svc.Places = plans.NewService(s.pool, s.clk, slog.New(slog.NewTextHandler(io.Discard, nil)))
	adminID := s.only(authz.RoleSchoolAdmin, 0)
	admin := s.as(adminID)
	ruthID := s.id(`SELECT owner_user_id::text FROM modules WHERE title = 'Töpfern'`)
	epoch2 := s.id(`SELECT epoch_id::text FROM epochs WHERE number = 2`)
	students := s.students(5)
	toepfern := s.released(admin, "G1", 0)
	later := s.released(admin, "", 0)
	empty := s.released(admin, "G2", 0)
	for _, st := range students[:3] {
		s.enrol(st, epoch2, toepfern, "CONFIRMED")
	}
	for _, st := range students[3:] {
		s.enrol(st, epoch2, later, "CONFIRMED")
	}
	// The plans are confirmed and binding for the families: the office's cancel leaves them confirmed.
	s.exec(`UPDATE epoch_plans SET state = 'CONFIRMED' WHERE epoch_id = $1::uuid`, epoch2)
	// Ruth Ammann, the teacher, also coaches the first student: she gets the family's notice only.
	s.exec(`UPDATE student_enrollments SET coach_user_id = $2::uuid WHERE student_id = $1::uuid`, students[0], ruthID)
	cancel := func(ctx context.Context, offering, reason, message string, preview bool) (*epochsv1.CancelOfferingResponse, error) {
		return s.svc.CancelOffering(ctx, &epochsv1.CancelOfferingRequest{IdempotencyKey: key(), OfferingId: offering,
			OverrideReason: reason, Message: message, Preview: preview})
	}

	// The teacher's cancel of an offering with enrolments is a request and needs her reason (UJ-14.E4); the lengths are checked;
	// a draft is no cancel.
	if _, err := cancel(s.as(ruthID), toepfern, "", "", false); code(err) != codes.InvalidArgument || message(err) != "override_reason" {
		t.Fatalf("the teacher: %v", err)
	}
	if _, err := cancel(admin, toepfern, strings.Repeat("x", offerings.MaxReason+1), "", false); code(err) != codes.InvalidArgument {
		t.Fatal("a long reason")
	}
	if _, err := cancel(admin, toepfern, "", strings.Repeat("x", offerings.MaxMessage+1), false); code(err) != codes.InvalidArgument {
		t.Fatal("a long message")
	}
	if _, err := s.svc.CancelOffering(context.Background(), &epochsv1.CancelOfferingRequest{}); code(err) != codes.Unauthenticated {
		t.Fatal("no session")
	}
	for _, preview := range []bool{true, false} {
		if _, err := cancel(admin, "eins", "", "", preview); code(err) != codes.InvalidArgument || message(err) != "offering_id" {
			t.Fatalf("no ID: %v", err)
		}
		if _, err := cancel(admin, key(), "", "", preview); code(err) != codes.NotFound {
			t.Fatalf("an unknown offering: %v", err)
		}
	}

	// The preview counts the enrolments and writes nothing.
	pre, err := cancel(admin, toepfern, "", "", true)
	if err != nil || pre.Enrolments != 3 || len(pre.Warnings) != 0 || pre.Offering.Status != epochsv1.OfferingStatus_OFFERING_STATUS_RELEASED {
		t.Fatalf("the preview: %v %v", pre, err)
	}

	// The plain confirmation of an offering that held none: held back with the count, for the teacher as well.
	for _, ctx := range []context.Context{admin, s.as(ruthID)} {
		held, err := s.svc.CancelOffering(ctx, &epochsv1.CancelOfferingRequest{IdempotencyKey: key(), OfferingId: toepfern, OnlyIfEmpty: true})
		if err != nil || held.Enrolments != 3 || held.Offering.Status != epochsv1.OfferingStatus_OFFERING_STATUS_RELEASED {
			t.Fatalf("only if empty: %v %v", held, err)
		}
	}
	if s.count(`SELECT count(*) FROM enrolments WHERE offering_id = $1::uuid AND status = 'CONFIRMED'`, toepfern) != 3 {
		t.Fatal("only if empty cancelled something")
	}

	// A failure in the middle rolls everything back.
	for _, plant := range []struct{ table, op string }{{"enrolments", "UPDATE"}, {"notifications", "INSERT"}, {"admin_audit_log", "INSERT"}} {
		unplant := s.plant(plant.table, plant.op, "")
		if _, err := cancel(admin, toepfern, "", "", false); code(err) != codes.Internal {
			t.Errorf("%s %s: %v", plant.table, plant.op, err)
		}
		unplant()
	}
	if s.count(`SELECT count(*) FROM enrolments WHERE offering_id = $1::uuid AND status = 'CONFIRMED'`, toepfern) != 3 ||
		s.count(`SELECT count(*) FROM notifications WHERE related_id = $1::uuid`, toepfern) != 0 {
		t.Fatal("a failed cancel left something behind")
	}
	// Without the plans of the feature an offering with enrolments is not cancelled.
	bare := offerings.NewService(s.pool, s.clk, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if _, err := bare.CancelOffering(admin, &epochsv1.CancelOfferingRequest{IdempotencyKey: key(), OfferingId: toepfern}); code(err) != codes.Internal {
		t.Fatalf("no places: %v", err)
	}

	// The cancel: the enrolments end; everyone concerned is told once, the school admin is not.
	want := slices.DeleteFunc(s.circles(toepfern, students[:3]), func(u string) bool { return u == adminID })
	done, err := cancel(admin, toepfern, "", "Zu wenige Anmeldungen.", false)
	if err != nil || done.Offering.Status != epochsv1.OfferingStatus_OFFERING_STATUS_CANCELLED || done.Enrolments != 3 {
		t.Fatalf("cancelled: %v %v", done, err)
	}
	if s.count(`SELECT count(*) FROM enrolments WHERE offering_id = $1::uuid AND cancel_reason = 'OFFERING_CANCELLED'`, toepfern) != 3 {
		t.Fatal("the enrolments")
	}
	if s.count(`SELECT count(*) FROM epoch_plans WHERE epoch_id = $1::uuid AND state <> 'CONFIRMED'`, epoch2) != 0 {
		t.Fatal("a confirmed plan changed its state")
	}
	var told []string
	rows, err := s.pool.Query(context.Background(), `SELECT user_id::text, count(*)::integer FROM notifications WHERE related_id = $1::uuid GROUP BY 1 ORDER BY 1`, toepfern)
	if err != nil {
		t.Fatal(err)
	}
	for rows.Next() {
		var u string
		var n int
		if err := rows.Scan(&u, &n); err != nil {
			t.Fatal(err)
		}
		if n != 1 {
			t.Errorf("%s told %d times", u, n)
		}
		told = append(told, u)
	}
	rows.Close()
	if !slices.Equal(told, want) {
		t.Fatalf("told %v, want %v", told, want)
	}
	if s.count(`SELECT count(*) FROM notifications WHERE related_id = $1::uuid AND user_id = $2::uuid AND kind = $3`, toepfern, ruthID, offerings.KindOfferingCancelledPlan) != 1 {
		t.Fatal("the teacher who coaches a student gets the family's notice")
	}
	if s.count(`SELECT count(*) FROM notifications WHERE related_id = $1::uuid AND kind = $2 AND position('Töpfern · G1'::bytea in payload) > 0
		AND position('Zu wenige Anmeldungen.'::bytea in payload) > 0`, toepfern, offerings.KindOfferingCancelledPlan) == 0 {
		t.Fatal("the title with the group and the message")
	}

	// After the start of the epoch: EPOCH_STARTED; without a reason nothing, with one the override audit row.
	s.clk.Set(time.Date(2026, 10, 27, 9, 0, 0, 0, clock.Zurich))
	held, err := cancel(admin, later, "", "", false)
	if err != nil || !slices.Equal(held.Warnings, []string{offerings.WarningEpochStarted}) || held.Offering.Status != epochsv1.OfferingStatus_OFFERING_STATUS_RELEASED {
		t.Fatalf("held back: %v %v", held, err)
	}
	if got, err := cancel(admin, later, "Lehrperson fällt aus", "", false); err != nil || got.Offering.Status != epochsv1.OfferingStatus_OFFERING_STATUS_CANCELLED || len(got.Warnings) != 0 {
		t.Fatalf("with a reason: %v %v", got, err)
	}
	if s.count(`SELECT count(*) FROM admin_audit_log WHERE action = 'OFFERING_CANCELLED' AND related_id = $1::uuid AND override AND reason = 'Lehrperson fällt aus'`, later) != 1 {
		t.Fatal("the override audit row")
	}
	// An offering nobody holds is cancelled by its teacher without a warning, also in a running epoch.
	if got, err := s.svc.CancelOffering(s.as(ruthID), &epochsv1.CancelOfferingRequest{IdempotencyKey: key(), OfferingId: empty, OnlyIfEmpty: true}); err != nil || got.Offering.Status != epochsv1.OfferingStatus_OFFERING_STATUS_CANCELLED || len(got.Warnings) != 0 {
		t.Fatalf("an empty offering: %v %v", got, err)
	}
}

// UJ-17.E43
func TestOfferings_raisedMaximumPromotes(t *testing.T) {
	s := newSite(t)
	s.svc.Places = plans.NewService(s.pool, s.clk, slog.New(slog.NewTextHandler(io.Discard, nil)))
	adminID := s.only(authz.RoleSchoolAdmin, 0)
	admin := s.as(adminID)
	epoch2 := s.id(`SELECT epoch_id::text FROM epochs WHERE number = 2`)
	students := s.students(3)
	offering := s.released(admin, "", 1)
	s.enrol(students[0], epoch2, offering, "CONFIRMED")
	s.enrol(students[1], epoch2, offering, "WAITLISTED")
	s.enrol(students[2], epoch2, offering, "WAITLISTED")
	s.exec(`UPDATE epoch_plans SET state = 'CONFIRMED' WHERE epoch_id = $1::uuid`, epoch2)
	s.exec(`UPDATE enrolments SET draw_position = CASE WHEN plan_id = (SELECT plan_id FROM epoch_plans WHERE student_id = $2::uuid) THEN 2 ELSE 3 END
		WHERE offering_id = $1::uuid AND status = 'WAITLISTED'`, offering, students[1])
	// The window has closed with no request left: the places are settled.
	s.clk.Set(time.Date(2026, 10, 12, 9, 0, 0, 0, clock.Zurich))
	update := func(max int32) {
		t.Helper()
		got, err := s.svc.GetOffering(admin, &epochsv1.GetOfferingRequest{OfferingId: offering})
		if err != nil {
			t.Fatal(err)
		}
		f := got.Offering.Fields
		f.MaxParticipants = max
		if _, err := s.svc.UpdateOffering(admin, &epochsv1.UpdateOfferingRequest{IdempotencyKey: key(), OfferingId: offering, Fields: f}); err != nil {
			t.Fatal(err)
		}
	}
	status := func(student string) string {
		return s.id(`SELECT en.status FROM enrolments en JOIN epoch_plans pl ON pl.plan_id = en.plan_id WHERE en.offering_id = $1::uuid AND pl.student_id = $2::uuid`, offering, student)
	}
	update(2)
	if status(students[1]) != "CONFIRMED" || status(students[2]) != "WAITLISTED" {
		t.Fatalf("lottery order: %s %s", status(students[1]), status(students[2]))
	}
	if s.count(`SELECT count(*) FROM notifications WHERE kind = 'epochs.promoted' AND subject_id = $1::uuid`, students[1]) == 0 ||
		s.count(`SELECT count(*) FROM notifications WHERE kind = 'epochs.promoted' AND user_id = $1::uuid`, adminID) != 0 {
		t.Fatal("the notices of the promotion")
	}
	update(0)
	if status(students[2]) != "CONFIRMED" {
		t.Fatal("without a maximum the waitlist has a place")
	}
	if s.count(`SELECT count(*) FROM epoch_plans WHERE epoch_id = $1::uuid AND state <> 'CONFIRMED'`, epoch2) != 0 {
		t.Fatal("a promotion changed the state of a confirmed plan")
	}
}

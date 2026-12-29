package offerings_test

import (
	"context"
	"io"
	"log/slog"
	"strings"
	"testing"
	"time"

	"google.golang.org/grpc/codes"

	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/offerings"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/plans"
	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
)

// UJ-14.E4: a teacher does not cancel an offering with enrolments: her preview counts them and names the school admins to talk to, her
// cancel is refused, and nobody is told. The school admin cancels it, and a teacher who coaches an enrolled student is told as that coach.
func TestCancelByATeacher(t *testing.T) {
	s := newSite(t)
	s.svc.Places = plans.NewService(s.pool, s.clk, slog.New(slog.NewTextHandler(io.Discard, nil)))
	adminID := s.only(authz.RoleSchoolAdmin, 0)
	teacherID := s.id(`SELECT owner_user_id::text FROM modules WHERE title = 'Töpfern'`)
	outsiderID := s.id(`SELECT user_id::text FROM users WHERE roles & $1 <> 0 AND user_id <> $2::uuid ORDER BY user_id LIMIT 1`, int32(authz.RoleTeacher), teacherID)
	offering, students := s.released(s.as(adminID), "G1", 0), s.students(3)
	s.exec(`UPDATE student_enrollments SET coach_user_id = $1::uuid WHERE student_id = $2::uuid`, teacherID, students[0])
	for _, st := range students {
		s.enrol(st, s.id(`SELECT epoch_id::text FROM epochs WHERE number = 2`), offering, "CONFIRMED")
	}
	cancel := func(who string, preview bool) (*epochsv1.CancelOfferingResponse, error) {
		return s.svc.CancelOffering(s.as(who), &epochsv1.CancelOfferingRequest{IdempotencyKey: key(), OfferingId: offering, Preview: preview, Message: "Schade"})
	}
	live := func() int {
		return s.count(`SELECT count(*) FROM enrolments WHERE offering_id = $1::uuid AND status <> 'CANCELLED'`, offering)
	}
	noticesOf := func(kind, user string) int {
		return s.count(`SELECT count(*) FROM notifications WHERE kind = $1 AND user_id = $2::uuid AND related_id = $3::uuid`, kind, user, offering)
	}
	if _, err := cancel(outsiderID, false); code(err) != codes.PermissionDenied || message(err) != "not_teacher" {
		t.Fatalf("a teacher of another offering: %v", err)
	}
	names := s.id(`SELECT string_agg(first_name || ' ' || last_name, ',' ORDER BY last_name, first_name, user_id) FROM users WHERE roles & $1 <> 0 AND status = 'ACTIVE'`, int32(authz.RoleSchoolAdmin))
	if pre, err := cancel(teacherID, true); err != nil || pre.Enrolments != 3 || !pre.Held || strings.Join(pre.DeciderNames, ",") != names {
		t.Fatalf("the teacher's preview: %v %v, want %s", pre, err, names)
	}
	if _, err := cancel(teacherID, false); code(err) != codes.PermissionDenied || message(err) != "enrolments" {
		t.Fatalf("the teacher's cancel: %v", err)
	}
	if live() != 3 || s.count(`SELECT count(*) FROM override_requests`) != 0 || s.count(`SELECT count(*) FROM notifications WHERE related_id = $1::uuid`, offering) != 0 {
		t.Fatal("a refused cancel changed something, or left a request or a notice")
	}
	if pre, err := cancel(adminID, true); err != nil || len(pre.DeciderNames) != 0 {
		t.Fatalf("the school admin's preview: %v %v", pre, err)
	}
	if _, err := cancel(adminID, false); err != nil || live() != 0 {
		t.Fatalf("the school admin cancels: %v, %d enrolments", err, live())
	}
	if noticesOf(offerings.KindOfferingCancelledPlan, teacherID) != 1 || noticesOf(offerings.KindOfferingCancelled, teacherID) != 0 {
		t.Fatal("the teacher who coaches an enrolled student is told once, as the coach")
	}
	// Without enrolments she cancels it herself.
	offering = s.released(s.as(adminID), "G2", 0)
	if got, err := cancel(teacherID, false); err != nil || got.Offering.Status != epochsv1.OfferingStatus_OFFERING_STATUS_CANCELLED {
		t.Fatalf("an offering nobody is in: %v %v", got, err)
	}
}

// The preview of the school admin's cancel holds no lock on the plans of the enrolled students: a plan command that holds one is
// not waited for, and the preview does not block it (UJ-17.S40, issue 12).
func TestCancelPreviewTakesNoPlanLock(t *testing.T) {
	s := newSite(t)
	s.svc.Places = plans.NewService(s.pool, s.clk, slog.New(slog.NewTextHandler(io.Discard, nil)))
	admin := s.as(s.only(authz.RoleSchoolAdmin, 0))
	offering := s.released(admin, "G1", 0)
	for _, st := range s.students(2) {
		s.enrol(st, s.id(`SELECT epoch_id::text FROM epochs WHERE number = 2`), offering, "CONFIRMED")
	}
	hold, err := s.pool.Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = hold.Rollback(t.Context()) }()
	if _, err := hold.Exec(t.Context(), `SELECT 1 FROM epoch_plans FOR UPDATE`); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(admin, 3*time.Second)
	defer cancel()
	got, err := s.svc.CancelOffering(ctx, &epochsv1.CancelOfferingRequest{IdempotencyKey: key(), OfferingId: offering, Preview: true})
	if err != nil || got.Enrolments != 2 {
		t.Fatalf("a preview waited for the plans: %v %v", got, err)
	}
}

// Whoever may not change an offering is refused at once, whatever command holds it: she waits for no lock and takes none (lockFor).
func TestChangeRefusedWithoutWaiting(t *testing.T) {
	s := newSite(t)
	admin := s.as(s.only(authz.RoleSchoolAdmin, 0))
	teacher := s.id(`SELECT owner_user_id::text FROM modules WHERE title = 'Töpfern'`)
	other := s.as(s.id(`SELECT user_id::text FROM users WHERE roles = $1 AND user_id <> $2::uuid ORDER BY user_id LIMIT 1`, int32(authz.RoleTeacher), teacher))
	offering := s.released(admin, "G1", 0)
	hold, err := s.pool.Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = hold.Rollback(t.Context()) }()
	if _, err := hold.Exec(t.Context(), `SELECT 1 FROM module_offerings WHERE offering_id = $1::uuid FOR UPDATE`, offering); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(other, 3*time.Second)
	defer cancel()
	if _, err := s.svc.CancelOffering(ctx, &epochsv1.CancelOfferingRequest{IdempotencyKey: key(), OfferingId: offering}); code(err) != codes.PermissionDenied || message(err) != "not_teacher" {
		t.Fatalf("somebody without the right waited for the offering: %v", err)
	}
}

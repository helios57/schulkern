package offerings_test

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"slices"
	"sync"
	"testing"
	"time"

	"google.golang.org/grpc/codes"

	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/notify"
	"github.com/helios57/schulkern/backend/internal/core/override"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/offerings"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/plans"
	corev1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/core/v1"
	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
	"github.com/helios57/schulkern/backend/internal/i18n"
)

// A teacher's cancel of an offering with enrolments is a request to the school admin (slice 2D.5; ADR-23; UJ-14.E4) against a
// clone of the fixtures, with the feature's plans as the places.
// UJ-14.E4
func TestCancelByATeacherIsARequest(t *testing.T) {
	s := newSite(t)
	s.svc.Places = plans.NewService(s.pool, s.clk, slog.New(slog.NewTextHandler(io.Discard, nil)))
	requests := override.NewService(s.pool, s.clk, slog.New(slog.NewTextHandler(io.Discard, nil)), s.svc.Overrides(), nil)
	adminID := s.only(authz.RoleSchoolAdmin, 0)
	admin := s.as(adminID)
	teacherID := s.id(`SELECT owner_user_id::text FROM modules WHERE title = 'Töpfern'`)
	outsiderID := s.id(`SELECT user_id::text FROM users WHERE roles & $1 <> 0 AND user_id <> $2::uuid ORDER BY user_id LIMIT 1`, int32(authz.RoleTeacher), teacherID)
	epoch2 := s.id(`SELECT epoch_id::text FROM epochs WHERE number = 2`)
	offering := s.released(admin, "G1", 0)
	students := s.students(3)
	for _, st := range students {
		s.enrol(st, epoch2, offering, "CONFIRMED")
	}
	cancel := func(who, reason string, preview bool) (*epochsv1.CancelOfferingResponse, error) {
		return s.svc.CancelOffering(s.as(who), &epochsv1.CancelOfferingRequest{IdempotencyKey: key(), OfferingId: offering, OverrideReason: reason, Preview: preview, Message: "Schade"})
	}
	decide := func(who, request string, approve bool, reason string) error {
		_, err := requests.DecideOverrideRequest(s.as(who), &corev1.DecideOverrideRequestRequest{IdempotencyKey: key(), RequestId: request, Approve: approve, Reason: reason})
		return err
	}
	live := func() int {
		return s.count(`SELECT count(*) FROM enrolments WHERE offering_id = $1::uuid AND status <> 'CANCELLED'`, offering)
	}
	noticesOf := func(kind, user string) int {
		return s.count(`SELECT count(*) FROM notifications WHERE kind = $1 AND user_id = $2::uuid`, kind, user)
	}

	if _, err := cancel(outsiderID, "ich möchte", false); code(err) != codes.PermissionDenied {
		t.Fatalf("a teacher of another offering: %v", err)
	}
	if _, err := cancel(teacherID, "", false); code(err) != codes.InvalidArgument {
		t.Fatalf("no reason: %v", err)
	}
	if pre, err := cancel(teacherID, "", true); err != nil || pre.Enrolments != 3 || pre.Requested {
		t.Fatalf("the preview: %v %v", pre, err)
	}
	if s.count(`SELECT count(*) FROM override_requests`) != 0 {
		t.Fatal("a request before anyone asked")
	}

	asked, err := cancel(teacherID, "Ich bin im Epochenzeitraum nicht da", false)
	if err != nil || !asked.Requested || asked.RequestId == "" || asked.Enrolments != 3 || asked.Offering.Status != epochsv1.OfferingStatus_OFFERING_STATUS_RELEASED {
		t.Fatalf("the request: %v %v", asked, err)
	}
	if again, err := cancel(teacherID, "nochmals", false); err != nil || again.RequestId != asked.RequestId || s.count(`SELECT count(*) FROM override_requests`) != 1 {
		t.Fatalf("the same request twice: %v %v", again, err)
	}
	if s.count(`SELECT count(*) FROM override_requests WHERE kind = $1 AND student_id IS NULL AND target_id = $2::uuid AND warnings = '{HAS_ENROLMENTS}'`,
		offerings.KindCancelRequest, offering) != 1 || live() != 3 {
		t.Fatal("the stored request, or something cancelled")
	}
	if noticesOf(offerings.KindCancelRequested, adminID) != 1 || noticesOf(offerings.KindCancelRequested, teacherID) != 0 {
		t.Fatal("the school admin is told of the request, the requester is not")
	}
	list, err := requests.ListOverrideRequests(admin, &corev1.ListOverrideRequestsRequest{})
	if err != nil || len(list.Requests) != 1 || list.Requests[0].Subject != "Töpfern · G1" || list.Requests[0].CountBefore != 3 || list.Requests[0].CountAfter != 0 ||
		list.Requests[0].RequesterName == "" || list.Requests[0].StudentId != "" || list.Requests[0].OwnerRole != corev1.OwnerRole_OWNER_ROLE_SCHOOL_ADMIN {
		t.Fatalf("the list: %v %v", list, err)
	}
	if got, err := requests.ListOverrideRequests(s.as(teacherID), &corev1.ListOverrideRequestsRequest{}); err != nil || len(got.Requests) != 0 {
		t.Fatalf("the requester does not own the rule: %v %v", got, err)
	}
	if err := decide(teacherID, asked.RequestId, true, "ich selbst"); code(err) != codes.PermissionDenied {
		t.Fatalf("a teacher decides her own cancel: %v", err)
	}

	// Declined: nothing changes, the teacher is told of the decision.
	if err := decide(adminID, asked.RequestId, false, "Eine Stellvertretung ist möglich"); err != nil {
		t.Fatal(err)
	}
	if noticesOf(offerings.KindCancelDecided, teacherID) != 1 || live() != 3 {
		t.Fatal("a declined request changed something, or the teacher was not told")
	}

	// Approved: cancelled, the families and coaches told once each, the requester has the decision only.
	again, err := cancel(teacherID, "Es bleibt dabei", false)
	if err != nil || !again.Requested || again.RequestId == asked.RequestId {
		t.Fatalf("asked again: %v %v", again, err)
	}
	if err := decide(adminID, again.RequestId, true, "Dann sagen wir ab"); err != nil {
		t.Fatal(err)
	}
	if st := s.id(`SELECT status FROM module_offerings WHERE offering_id = $1::uuid`, offering); st != "CANCELLED" || live() != 0 ||
		s.count(`SELECT count(*) FROM enrolments WHERE offering_id = $1::uuid AND cancel_reason = 'OFFERING_CANCELLED'`, offering) != 3 {
		t.Fatalf("the offering is %s", st)
	}
	want := slices.DeleteFunc(s.circles(offering, students), func(u string) bool { return u == adminID || u == teacherID })
	rows, err := s.pool.Query(t.Context(), `SELECT user_id::text, count(*)::integer FROM notifications WHERE related_id = $1::uuid AND kind = $2 GROUP BY 1 ORDER BY 1`, offering, offerings.KindOfferingCancelledPlan)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for rows.Next() {
		var u string
		var n int
		if err := rows.Scan(&u, &n); err != nil || n != 1 {
			t.Fatalf("%s got %d notices: %v", u, n, err)
		}
		got = append(got, u)
	}
	rows.Close()
	if !slices.Equal(got, want) {
		t.Fatalf("told %v, want %v", got, want)
	}
	if noticesOf(offerings.KindOfferingCancelled, teacherID) != 0 || noticesOf(offerings.KindCancelDecided, teacherID) != 2 || noticesOf(offerings.KindCancelDecided, adminID) != 0 {
		t.Fatal("the requester has the notice of the decision only")
	}
	if s.count(`SELECT count(*) FROM admin_audit_log WHERE action = 'OFFERING_CANCELLED'`) != 1 {
		t.Fatal("one audit row")
	}
	if _, err := cancel(teacherID, "und nochmals", false); code(err) != codes.FailedPrecondition {
		t.Fatalf("a cancelled offering: %v", err)
	}
}

// A request that cannot be stored, and one whose cancel cannot run, leave everything as it was.
// UJ-14.E4
func TestCancelRequest_failures(t *testing.T) {
	s := newSite(t)
	requests := override.NewService(s.pool, s.clk, slog.New(slog.NewTextHandler(io.Discard, nil)), s.svc.Overrides(), nil)
	adminID := s.only(authz.RoleSchoolAdmin, 0)
	teacherID := s.id(`SELECT owner_user_id::text FROM modules WHERE title = 'Töpfern'`)
	offering := s.released(s.as(adminID), "G1", 0)
	s.enrol(s.students(1)[0], s.id(`SELECT epoch_id::text FROM epochs WHERE number = 2`), offering, "CONFIRMED")
	ask := func() (*epochsv1.CancelOfferingResponse, error) {
		return s.svc.CancelOffering(s.as(teacherID), &epochsv1.CancelOfferingRequest{IdempotencyKey: key(), OfferingId: offering, OverrideReason: "Krank"})
	}
	unplant := s.plant("override_requests", "INSERT", "")
	if _, err := ask(); code(err) != codes.Internal {
		t.Fatalf("a request that cannot be stored: %v", err)
	}
	unplant()
	asked, err := ask()
	if err != nil || !asked.Requested {
		t.Fatalf("the request: %v %v", asked, err)
	}
	// Without the plans of the feature the cancel cannot run: the decision fails and the request stays open.
	if _, err := requests.DecideOverrideRequest(s.as(adminID), &corev1.DecideOverrideRequestRequest{IdempotencyKey: key(), RequestId: asked.RequestId, Approve: true, Reason: "ok"}); code(err) != codes.Internal {
		t.Fatalf("no places: %v", err)
	}
	if s.count(`SELECT count(*) FROM override_requests WHERE request_id = $1::uuid AND status = 'PENDING'`, asked.RequestId) != 1 {
		t.Fatal("the request closed although its cancel failed")
	}
}

// The texts of the cancel request in every locale.
func TestCancelRequestRenderers(t *testing.T) {
	r := offerings.RequestRenderers()
	for _, l := range []i18n.Locale{i18n.DeCH, i18n.FrCH, i18n.ItCH, i18n.En} {
		asked := r[offerings.KindCancelRequested].Render(l, notify.View{Params: notify.Params{Message: "Ruth Ammann", After: "Töpfern", Subject: "Grund"}})
		yes := r[offerings.KindCancelDecided].Render(l, notify.View{Params: notify.Params{Before: "approved", Message: "Karin Tobler", After: "Töpfern", Subject: "Grund"}})
		no := r[offerings.KindCancelDecided].Render(l, notify.View{Params: notify.Params{Before: "declined", Message: "Karin Tobler", After: "Töpfern", Subject: "Grund"}})
		if asked.What == "" || yes.What == "" || no.What == "" || yes.What == no.What {
			t.Fatalf("%s: %q %q %q", l, asked.What, yes.What, no.What)
		}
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

// An open request to cancel an offering closes itself when the school admin cancels it directly; and a teacher who asked and
// who is also the coach of an enrolled student is told as that coach (slice 2D.27; PROFILES §3).
// UJ-14.E4
func TestCancelRequest_closesAndTellsTheCoach(t *testing.T) {
	s := newSite(t)
	s.svc.Places = plans.NewService(s.pool, s.clk, slog.New(slog.NewTextHandler(io.Discard, nil)))
	adminID := s.only(authz.RoleSchoolAdmin, 0)
	admin := s.as(adminID)
	teacherID := s.id(`SELECT owner_user_id::text FROM modules WHERE title = 'Töpfern'`)
	epoch2 := s.id(`SELECT epoch_id::text FROM epochs WHERE number = 2`)
	students := s.students(3)
	s.exec(`UPDATE student_enrollments SET coach_user_id = $1::uuid WHERE student_id = $2::uuid`, teacherID, students[0])
	cancel := func(who, offering, reason string) *epochsv1.CancelOfferingResponse {
		t.Helper()
		got, err := s.svc.CancelOffering(s.as(who), &epochsv1.CancelOfferingRequest{IdempotencyKey: key(), OfferingId: offering, OverrideReason: reason})
		if err != nil {
			t.Fatal(err)
		}
		return got
	}
	// The school admin cancels directly while the request is open.
	direct := s.released(admin, "G1", 0)
	for _, st := range students {
		s.enrol(st, epoch2, direct, "CONFIRMED")
	}
	asked := cancel(teacherID, direct, "Ich bin nicht da")
	if !asked.Requested {
		t.Fatalf("the request: %v", asked)
	}
	cancel(adminID, direct, "Direkt abgesagt")
	if got := s.count(`SELECT count(*) FROM override_requests WHERE request_id = $1::uuid AND status = 'APPROVED' AND decision_reason = $2 AND decided_by = $3::uuid`,
		asked.RequestId, override.ReasonSuperseded, adminID); got != 1 {
		t.Fatalf("the request is not closed by the direct cancel: %d", got)
	}
	// The teacher asks, the school admin approves: the teacher has the decision, and the notice of the cancel as the coach.
	approved := s.released(admin, "G2", 0)
	for _, st := range students {
		s.enrol(st, epoch2, approved, "CONFIRMED")
	}
	ask := cancel(teacherID, approved, "Ich bin nicht da")
	requests := override.NewService(s.pool, s.clk, slog.New(slog.NewTextHandler(io.Discard, nil)), s.svc.Overrides(), nil)
	if _, err := requests.DecideOverrideRequest(admin, &corev1.DecideOverrideRequestRequest{IdempotencyKey: key(), RequestId: ask.RequestId, Approve: true, Reason: "ja"}); err != nil {
		t.Fatal(err)
	}
	if got := s.count(`SELECT count(*) FROM notifications WHERE kind = $1 AND user_id = $2::uuid AND related_id = $3::uuid`, offerings.KindOfferingCancelledPlan, teacherID, approved); got != 1 {
		t.Errorf("the coach who asked has %d notices of the cancel, want 1", got)
	}
	if got := s.count(`SELECT count(*) FROM notifications WHERE kind = $1 AND user_id = $2::uuid AND related_id = $3::uuid`, offerings.KindOfferingCancelled, teacherID, approved); got != 0 {
		t.Errorf("the teacher who asked has %d teacher notices of the cancel, want 0", got)
	}
}

// Two teachers of one offering ask to cancel it, each with her own message: two requests, and one approval answers both, because the
// offering is cancelled (ADR-23).
// UJ-14.E4
func TestCancelRequest_twoTeachersAsk(t *testing.T) {
	s := newSite(t)
	s.svc.Places = plans.NewService(s.pool, s.clk, slog.New(slog.NewTextHandler(io.Discard, nil)))
	adminID := s.only(authz.RoleSchoolAdmin, 0)
	admin := s.as(adminID)
	one := s.id(`SELECT owner_user_id::text FROM modules WHERE title = 'Töpfern'`)
	two := s.id(`SELECT user_id::text FROM users WHERE roles & $1 <> 0 AND user_id <> $2::uuid ORDER BY user_id LIMIT 1`, int32(authz.RoleTeacher), one)
	epoch2 := s.id(`SELECT epoch_id::text FROM epochs WHERE number = 2`)
	offering := s.released(admin, "G1", 0)
	s.exec(`INSERT INTO module_offering_teachers (offering_id, user_id) VALUES ($1::uuid, $2::uuid)`, offering, two)
	for _, st := range s.students(2) {
		s.enrol(st, epoch2, offering, "CONFIRMED")
	}
	var first string
	for _, who := range []string{one, two} {
		got, err := s.svc.CancelOffering(s.as(who), &epochsv1.CancelOfferingRequest{IdempotencyKey: key(), OfferingId: offering, OverrideReason: "krank", Message: "Nachricht von " + who})
		if err != nil || !got.Requested {
			t.Fatalf("%v %v", got, err)
		}
		if first == "" {
			first = got.RequestId
		}
	}
	open := func() int {
		return s.count(`SELECT count(*) FROM override_requests WHERE target_id = $1::uuid AND status = 'PENDING'`, offering)
	}
	if open() != 2 {
		t.Fatalf("%d open requests", open())
	}
	requests := override.NewService(s.pool, s.clk, slog.New(slog.NewTextHandler(io.Discard, nil)), s.svc.Overrides(), nil)
	if _, err := requests.DecideOverrideRequest(admin, &corev1.DecideOverrideRequestRequest{IdempotencyKey: key(), RequestId: first, Approve: true, Reason: "ja"}); err != nil {
		t.Fatal(err)
	}
	if open() != 0 {
		t.Errorf("%d requests stay open for an offering that is cancelled", open())
	}
	for _, who := range []string{one, two} {
		if n := s.count(`SELECT count(*) FROM notifications WHERE kind = $1 AND user_id = $2::uuid`, offerings.KindCancelDecided, who); n != 1 {
			t.Errorf("a teacher who asked has %d notices of the decision", n)
		}
		if n := s.count(`SELECT count(*) FROM notifications WHERE kind = $1 AND user_id = $2::uuid`, offerings.KindOfferingCancelled, who); n != 0 {
			t.Errorf("a teacher who asked reads the cancel %d times more", n)
		}
	}
}

// A direct cancel and the decision on a teacher's request to cancel the same offering take their locks in one order (plans,
// offering, request), so neither deadlocks: whichever wins, the other is refused with a reason of its own (slice 2D.27).
// UJ-14.E4
func TestCancelRequest_directCancelAndDecisionDoNotDeadlock(t *testing.T) {
	s := newSite(t)
	s.svc.Places = plans.NewService(s.pool, s.clk, slog.New(slog.NewTextHandler(io.Discard, nil)))
	requests := override.NewService(s.pool, s.clk, slog.New(slog.NewTextHandler(io.Discard, nil)), s.svc.Overrides(), nil)
	adminID := s.only(authz.RoleSchoolAdmin, 0)
	admin := s.as(adminID)
	teacherID := s.id(`SELECT owner_user_id::text FROM modules WHERE title = 'Töpfern'`)
	epoch2 := s.id(`SELECT epoch_id::text FROM epochs WHERE number = 2`)
	students := s.students(3)
	for round := range 8 {
		offering := s.released(admin, fmt.Sprintf("R%d", round), 0)
		for _, st := range students {
			s.enrol(st, epoch2, offering, "CONFIRMED")
		}
		asked, err := s.svc.CancelOffering(s.as(teacherID), &epochsv1.CancelOfferingRequest{IdempotencyKey: key(), OfferingId: offering, OverrideReason: "zu klein"})
		if err != nil || !asked.Requested {
			t.Fatalf("round %d: the request: %v %v", round, asked, err)
		}
		var wg sync.WaitGroup
		var direct, decided error
		wg.Add(2)
		go func() {
			defer wg.Done()
			_, direct = s.svc.CancelOffering(admin, &epochsv1.CancelOfferingRequest{IdempotencyKey: key(), OfferingId: offering, OverrideReason: "direkt"})
		}()
		go func() {
			defer wg.Done()
			_, decided = requests.DecideOverrideRequest(admin, &corev1.DecideOverrideRequestRequest{IdempotencyKey: key(), RequestId: asked.RequestId, Approve: true, Reason: "ja"})
		}()
		wg.Wait()
		for name, err := range map[string]error{"direct": direct, "decision": decided} {
			if c := code(err); err != nil && c != codes.FailedPrecondition {
				t.Errorf("round %d, %s: %v", round, name, err)
			}
		}
		if direct != nil && decided != nil {
			t.Errorf("round %d: both failed: %v %v", round, direct, decided)
		}
		if st := s.id(`SELECT status FROM module_offerings WHERE offering_id = $1::uuid`, offering); st != "CANCELLED" {
			t.Errorf("round %d: the offering is %s", round, st)
		}
	}
}

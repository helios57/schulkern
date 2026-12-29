package plans_test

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
	"github.com/helios57/schulkern/backend/internal/core/notify"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/catalog"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/offerings"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/plans"
	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
	"github.com/helios57/schulkern/backend/internal/i18n"
)

// Cancel and move of slice 2D.3 (UJ-17.S40, E18, S37) and the waitlist after a raised maximum (UJ-17.E43)
// against a clone of the fixtures.

// studentOf is the student record of a student's account.
func (s *site) studentOf(user string) string {
	s.t.Helper()
	return s.id(`SELECT student_id::text FROM students WHERE user_id = $1::uuid`, user)
}

// concerned is everyone a change about the students' enrolments in the offerings tells: their circles (the
// student, her guardians with custody or academic view, her coach) and the offerings' teachers, never the actor.
func (s *site) concerned(actor string, users, offeringIDs []string) []string {
	s.t.Helper()
	var out []string
	add := func(u string) {
		if u != actor && !slices.Contains(out, u) {
			out = append(out, u)
		}
	}
	for _, u := range users {
		circle, err := catalog.CircleOf(context.Background(), s.pool, catalog.Day(s.clock.Now()), s.studentOf(u))
		if err != nil {
			s.t.Fatal(err)
		}
		for _, c := range circle {
			add(c)
		}
	}
	for _, o := range offeringIDs {
		rows, err := s.pool.Query(context.Background(), `SELECT user_id::text FROM module_offering_teachers WHERE offering_id = $1::uuid`, o)
		if err != nil {
			s.t.Fatal(err)
		}
		for rows.Next() {
			var id string
			if err := rows.Scan(&id); err != nil {
				s.t.Fatal(err)
			}
			add(id)
		}
		rows.Close()
	}
	slices.Sort(out)
	return out
}

// toldOnce fails unless exactly the people got one notice each of the kinds about the offering (related_id),
// and nobody else.
func (s *site) toldOnce(related string, people []string, kinds ...string) {
	s.t.Helper()
	rows, err := s.pool.Query(context.Background(), `
		SELECT user_id::text, count(*)::integer FROM notifications WHERE related_id = $1::uuid AND kind = ANY($2) GROUP BY user_id ORDER BY 1`, related, kinds)
	if err != nil {
		s.t.Fatal(err)
	}
	defer rows.Close()
	var got []string
	for rows.Next() {
		var u string
		var n int
		if err := rows.Scan(&u, &n); err != nil {
			s.t.Fatal(err)
		}
		if n != 1 {
			s.t.Errorf("%s got %d notices of %v", u, n, kinds)
		}
		got = append(got, u)
	}
	if !slices.Equal(got, people) {
		s.t.Errorf("told %v, want %v", got, people)
	}
}

// confirmPlan submits the plan of a student's account and lets her coach confirm it: a confirmed plan is binding
// for the student and her guardians (owner, 2026-12-10), but staff still change it, and it stays confirmed.
func (s *site) confirmPlan(user string) {
	s.t.Helper()
	coach := s.id(`SELECT coalesce(se.coach_user_id, c.class_teacher_user_id)::text FROM students st JOIN student_enrollments se USING (student_id)
		JOIN classes c USING (class_id) WHERE st.user_id = $1::uuid`, user)
	if _, err := s.svc.SubmitPlan(s.as(user), &epochsv1.SubmitPlanRequest{IdempotencyKey: key()}); err != nil {
		s.t.Fatal(err)
	}
	if _, err := plans.NewCoachService(s.svc).ConfirmPlan(s.as(coach), &epochsv1.ConfirmPlanRequest{IdempotencyKey: key(), StudentId: s.studentOf(user), OverrideReason: "besprochen"}); err != nil {
		s.t.Fatal(err)
	}
	if got := s.id(`SELECT state FROM epoch_plans WHERE student_id = $1::uuid`, s.studentOf(user)); got != "CONFIRMED" {
		s.t.Fatalf("the plan is %s", got)
	}
}

// fieldsOf are the fields of an offering as the form sends them back.
func (s *site) fieldsOf(ctx context.Context, offering string) *epochsv1.OfferingFields {
	s.t.Helper()
	got, err := s.off.GetOffering(ctx, &epochsv1.GetOfferingRequest{OfferingId: offering})
	if err != nil {
		s.t.Fatal(err)
	}
	return got.Offering.Fields
}

// UJ-17.S40 UJ-17.E18
func TestCancelOfferingWithEnrolments(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	admin := s.staff(authz.RoleSchoolAdmin)
	adminID := s.id(`SELECT user_id::text FROM users WHERE roles & $1 <> 0 ORDER BY user_id LIMIT 1`, int32(authz.RoleSchoolAdmin))
	people := s.students(5)
	toepfern := s.offer("Töpfern", 2, 4, 4, 0, true)
	zeichnen := s.offer("Zeichnen", 2, 3, 3, 0, true)
	for _, u := range people[:3] {
		if _, err := s.enrol(s.as(u), toepfern, ""); err != nil {
			t.Fatal(err)
		}
	}
	for _, u := range people[3:] {
		if _, err := s.enrol(s.as(u), zeichnen, ""); err != nil {
			t.Fatal(err)
		}
	}
	// Every plan is confirmed and binding: the cancel is the office's, and the plans stay confirmed.
	for _, u := range people {
		s.confirmPlan(u)
	}
	cancel := func(ctx context.Context, offering, reason, message string, preview bool) (*epochsv1.CancelOfferingResponse, error) {
		return s.off.CancelOffering(ctx, &epochsv1.CancelOfferingRequest{IdempotencyKey: key(), OfferingId: offering,
			OverrideReason: reason, Message: message, Preview: preview})
	}
	teacher := s.as(s.id(`SELECT user_id::text FROM module_offering_teachers WHERE offering_id = $1::uuid AND lead`, toepfern))
	notices := `SELECT count(*) FROM notifications WHERE related_id = $1::uuid`

	// The teacher's cancel of an offering with enrolments is a request to the school admin (UJ-14.E4) and needs her reason; the
	// secretary never cancels.
	if _, err := cancel(teacher, toepfern, "", "", false); code(err) != codes.InvalidArgument {
		t.Fatalf("the teacher: %v", err)
	}
	if _, err := cancel(s.staff(authz.RoleSecretary), toepfern, "", "", false); code(err) != codes.PermissionDenied {
		t.Fatalf("the secretary: %v", err)
	}
	if _, err := cancel(admin, toepfern, strings.Repeat("x", 501), "", false); code(err) != codes.InvalidArgument {
		t.Fatal("a long reason")
	}
	if _, err := cancel(admin, toepfern, "", strings.Repeat("x", 201), false); code(err) != codes.InvalidArgument {
		t.Fatal("a long message")
	}
	// Without the feature's plans an offering with enrolments cannot be cancelled (nothing half done).
	bare := offerings.NewService(s.pool, s.clock, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if _, err := bare.CancelOffering(admin, &epochsv1.CancelOfferingRequest{IdempotencyKey: key(), OfferingId: toepfern}); code(err) != codes.Internal {
		t.Fatalf("no places: %v", err)
	}

	// The preview: 3 enrolments, before the epoch starts no warning; nothing changes, nobody is told.
	pre, err := cancel(admin, toepfern, "", "", true)
	if err != nil || pre.Enrolments != 3 || len(pre.Warnings) != 0 || pre.Offering.Status != epochsv1.OfferingStatus_OFFERING_STATUS_RELEASED {
		t.Fatalf("the preview: %v %v", pre, err)
	}
	if s.count(notices, toepfern) != 0 || s.count(`SELECT count(*) FROM enrolments WHERE offering_id = $1::uuid AND status = 'CONFIRMED'`, toepfern) != 3 {
		t.Fatal("the preview changed something")
	}

	// The cancel: the offering and its enrolments are CANCELLED; the plans keep their state; everyone is told once.
	states := func() []string {
		var out []string
		for _, u := range people[:3] {
			out = append(out, s.id(`SELECT state FROM epoch_plans WHERE student_id = $1::uuid`, s.studentOf(u)))
		}
		return out
	}
	before := states()
	want := s.concerned(adminID, people[:3], []string{toepfern})
	done, err := cancel(admin, toepfern, "", "Zu wenige Anmeldungen.", false)
	if err != nil || done.Offering.Status != epochsv1.OfferingStatus_OFFERING_STATUS_CANCELLED || len(done.Warnings) != 0 || done.Enrolments != 3 {
		t.Fatalf("cancelled: %v %v", done, err)
	}
	if s.count(`SELECT count(*) FROM enrolments WHERE offering_id = $1::uuid AND status = 'CANCELLED' AND cancel_reason = 'OFFERING_CANCELLED'`, toepfern) != 3 {
		t.Fatal("the enrolments are not cancelled")
	}
	if !slices.Equal(states(), before) || before[0] != "CONFIRMED" {
		t.Fatalf("the plans changed their state: %v → %v", before, states())
	}
	s.toldOnce(toepfern, want, offerings.KindOfferingCancelledPlan, offerings.KindOfferingCancelled)
	if s.count(`SELECT count(*) FROM notifications WHERE related_id = $1::uuid AND kind = $2 AND position('Zu wenige Anmeldungen.'::bytea in payload) = 0`,
		toepfern, offerings.KindOfferingCancelled) != 0 || s.count(`SELECT count(*) FROM notifications WHERE related_id = $1::uuid AND kind = $2`,
		toepfern, offerings.KindOfferingCancelled) == 0 {
		t.Fatal("the teachers get the message too")
	}
	if s.count(notices+` AND user_id = $2::uuid`, toepfern, adminID) != 0 {
		t.Fatal("the school admin told herself")
	}
	if s.count(`SELECT count(*) FROM admin_audit_log WHERE action = 'OFFERING_CANCELLED' AND related_id = $1::uuid AND NOT override`, toepfern) != 1 {
		t.Fatal("the audit row")
	}
	for _, u := range people[:3] {
		if s.count(`SELECT count(*) FROM domain_events WHERE type = $1 AND entity_id = $2`, plans.PlanEventType, s.studentOf(u)) == 0 {
			t.Fatal("no live event of the plan")
		}
	}
	// The window is free: the office picks there for her again (her confirmed plan is binding for herself).
	theater := s.offer("Theater", 2, 4, 4, 0, true)
	if _, err := s.enrol(s.as(people[0]), theater, ""); code(err) != codes.FailedPrecondition {
		t.Fatalf("a confirmed plan is binding: %v", err)
	}
	if got, err := s.svc.Enrol(admin, &epochsv1.EnrolRequest{IdempotencyKey: key(), StudentId: s.studentOf(people[0]), OfferingId: theater}); err != nil || got.Enrolment.Status != epochsv1.EnrolmentStatus_ENROLMENT_STATUS_CONFIRMED || len(got.Enrolment.Warnings) != 0 {
		t.Fatalf("picking again: %v %v", got, err)
	}
	if _, err := cancel(admin, toepfern, "", "", false); code(err) != codes.FailedPrecondition {
		t.Fatalf("twice: %v", err)
	}

	// UJ-17.E18: after the start of the epoch the warning EPOCH_STARTED; without a reason nothing is cancelled.
	start := s.id(`SELECT lower(active_period)::text FROM epochs WHERE number = 2`)
	day, err := time.ParseInLocation(time.DateOnly, start, clock.Zurich)
	if err != nil {
		t.Fatal(err)
	}
	s.clock.Set(day.Add(24*time.Hour + 9*time.Hour))
	held, err := cancel(admin, zeichnen, "", "", false)
	if err != nil || !slices.Equal(held.Warnings, []string{offerings.WarningEpochStarted}) || held.Offering.Status != epochsv1.OfferingStatus_OFFERING_STATUS_RELEASED {
		t.Fatalf("held back: %v %v", held, err)
	}
	if s.count(notices, zeichnen) != 0 || s.count(`SELECT count(*) FROM enrolments WHERE offering_id = $1::uuid AND status = 'CONFIRMED'`, zeichnen) != 2 {
		t.Fatal("held back, but something changed")
	}
	if pre, err := cancel(admin, zeichnen, "", "", true); err != nil || !slices.Equal(pre.Warnings, []string{offerings.WarningEpochStarted}) {
		t.Fatalf("the preview after the start: %v %v", pre, err)
	}
	want = s.concerned(adminID, people[3:], []string{zeichnen})
	if got, err := cancel(admin, zeichnen, "Lehrperson fällt aus", "", false); err != nil || got.Offering.Status != epochsv1.OfferingStatus_OFFERING_STATUS_CANCELLED {
		t.Fatalf("with a reason: %v %v", got, err)
	}
	s.toldOnce(zeichnen, want, offerings.KindOfferingCancelledPlan, offerings.KindOfferingCancelled)
	if s.count(`SELECT count(*) FROM admin_audit_log WHERE action = 'OFFERING_CANCELLED' AND related_id = $1::uuid AND override AND reason = 'Lehrperson fällt aus'`, zeichnen) != 1 {
		t.Fatal("the override audit row")
	}
}

// UJ-17.E43
func TestRaisedMaximumPromotes(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	offering, people, _ := s.drawn(1, 3)
	adminCtx := s.staff(authz.RoleSchoolAdmin)
	adminID := s.id(`SELECT user_id::text FROM users WHERE roles & $1 <> 0 ORDER BY user_id LIMIT 1`, int32(authz.RoleSchoolAdmin))
	waiting := func() []string {
		var out []string
		for _, u := range people[:3] {
			if st, _ := s.status(u, offering); st == "WAITLISTED" {
				out = append(out, u)
			}
		}
		return out
	}
	first := waiting()
	if len(first) != 2 {
		t.Fatalf("the draw: %v", first)
	}
	// The first on the waitlist is the lower lottery position.
	lottery := first[0]
	if _, a := s.status(first[0], offering); func() bool { _, b := s.status(first[1], offering); return b < a }() {
		lottery = first[1]
	}
	update := func(max int32) {
		t.Helper()
		f := s.fieldsOf(adminCtx, offering)
		f.MaxParticipants = max
		if _, err := s.off.UpdateOffering(adminCtx, &epochsv1.UpdateOfferingRequest{IdempotencyKey: key(), OfferingId: offering, Fields: f}); err != nil {
			t.Fatal(err)
		}
	}
	// 1 → 2: the first on the waitlist in lottery order is confirmed; she, her family, her coach and the teacher are
	// told once, the school admin who raised it is not.
	want := s.concerned(adminID, []string{lottery}, []string{offering})
	update(2)
	if st, _ := s.status(lottery, offering); st != "CONFIRMED" || len(waiting()) != 1 {
		t.Fatalf("the first did not move up: %s %v", st, waiting())
	}
	s.toldOnce(offering, want, plans.KindPromoted)
	// No maximum any more: the rest has a place.
	update(0)
	if len(waiting()) != 0 {
		t.Fatalf("still waiting: %v", waiting())
	}
	// Lowering it again promotes nobody and drops nobody.
	before := s.count(`SELECT count(*) FROM notifications WHERE kind = 'epochs.promoted'`)
	update(5)
	if s.count(`SELECT count(*) FROM notifications WHERE kind = 'epochs.promoted'`) != before ||
		s.count(`SELECT count(*) FROM enrolments WHERE offering_id = $1::uuid AND status = 'CONFIRMED'`, offering) != 3 {
		t.Fatal("a raise from none promoted or dropped someone")
	}
}

// UJ-17.E43 UJ-17.S41: a student the draw moved into her alternative leaves it when a raised maximum gives her the
// place she was waitlisted for; the teachers of both offerings are told, nobody twice, the actor never.
func TestRaisedMaximumPromotesFromTheAlternative(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	people := s.students(3)
	z := s.offer("Töpfern", 2, 4, 4, 1, true)
	// Another module, another teacher (Ryser, not Ammann): she is told as well.
	y := s.offer("Theater", 2, 4, 4, 0, true)
	for _, u := range people {
		if _, err := s.svc.Enrol(s.as(u), &epochsv1.EnrolRequest{IdempotencyKey: key(), OfferingId: z, AlternativeOfferingId: y}); err != nil {
			t.Fatal(err)
		}
	}
	_, closes := s.closes()
	if err := s.draw(closes); err != nil {
		t.Fatal(err)
	}
	var waiting []string
	for _, u := range people {
		if st, _ := s.status(u, z); st == "WAITLISTED" {
			waiting = append(waiting, u)
			if st, _ := s.status(u, y); st != "CONFIRMED" {
				t.Fatalf("the draw did not move her into the alternative: %s", st)
			}
		}
	}
	if len(waiting) != 2 {
		t.Fatalf("waitlisted: %v", waiting)
	}
	first := waiting[0]
	if _, a := s.status(waiting[0], z); func() bool { _, b := s.status(waiting[1], z); return b < a }() {
		first = waiting[1]
	}
	adminCtx := s.staff(authz.RoleSchoolAdmin)
	adminID := s.id(`SELECT user_id::text FROM users WHERE roles & $1 <> 0 ORDER BY user_id LIMIT 1`, int32(authz.RoleSchoolAdmin))
	want := s.concerned(adminID, []string{first}, []string{z, y})
	f := s.fieldsOf(adminCtx, z)
	f.MaxParticipants = 2
	if _, err := s.off.UpdateOffering(adminCtx, &epochsv1.UpdateOfferingRequest{IdempotencyKey: key(), OfferingId: z, Fields: f}); err != nil {
		t.Fatal(err)
	}
	if st, _ := s.status(first, z); st != "CONFIRMED" {
		t.Fatalf("not promoted: %s", st)
	}
	if s.count(`SELECT count(*) FROM enrolments en JOIN epoch_plans pl ON pl.plan_id = en.plan_id
		WHERE pl.student_id = $1::uuid AND en.offering_id = $2::uuid AND en.status = 'CANCELLED' AND en.cancel_reason = 'PROMOTED'`, s.studentOf(first), y) != 1 {
		t.Fatal("she did not leave the alternative")
	}
	for _, u := range waiting {
		if u == first {
			continue
		}
		if st, _ := s.status(u, z); st != "WAITLISTED" {
			t.Fatalf("the second is %s", st)
		}
		if st, _ := s.status(u, y); st != "CONFIRMED" {
			t.Fatalf("the second left the alternative: %s", st)
		}
	}
	s.toldOnce(z, want, plans.KindPromoted)
}

func TestCancelRenderer(t *testing.T) {
	t.Parallel()
	cancelled := offerings.Renderers()[offerings.KindOfferingCancelledPlan]
	got := cancelled.Render(i18n.DeCH, notify.View{Params: notify.Params{Before: "Töpfern", After: "2 13:30 14:30", Message: "Leider."}})
	if got.What != "«Töpfern» (Di 13:30–14:30) ist abgesagt. Das Zeitfenster ist im Plan wieder frei. «Leider.»" || got.Topic != "Plan geändert" {
		t.Errorf("cancelled: %+v", got)
	}
	if got := cancelled.Render(i18n.DeCH, notify.View{Params: notify.Params{Before: "Töpfern"}}); got.What != "«Töpfern» (ohne feste Zeit) ist abgesagt. Das Zeitfenster ist im Plan wieder frei." {
		t.Errorf("without a time: %+v", got)
	}
}

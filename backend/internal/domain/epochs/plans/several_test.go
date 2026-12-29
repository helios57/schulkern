package plans_test

import (
	"context"
	"io"
	"log/slog"
	"maps"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"google.golang.org/grpc/codes"

	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/override"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/plans"
	corev1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/core/v1"
	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
)

// Several students at once (slice 2D.5; UJ-17.S57, S66, E37, E29; REQ-CUST-ACAD-027) against a clone of the fixtures.

func (s *site) run(ctx context.Context, offering string, students []string, reason string, preview bool) (*epochsv1.EnrolStudentsResponse, error) {
	return plans.NewAdminService(s.svc).EnrolStudents(ctx, &epochsv1.EnrolStudentsRequest{IdempotencyKey: key(), OfferingId: offering, StudentIds: students, OverrideReason: reason, Preview: preview})
}

// UJ-17.S57 UJ-17.E37 UJ-17.E29
func TestEnrolStudents(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	people := s.students(6)
	ids := make([]string, len(people))
	for i, u := range people {
		ids[i] = s.studentOf(u)
	}
	admin := s.staff(authz.RoleSchoolAdmin)
	adminID := s.id(`SELECT user_id::text FROM users WHERE roles & $1 <> 0 ORDER BY user_id LIMIT 1`, int32(authz.RoleSchoolAdmin))
	// The offering has a maximum of 2 and a student in it; one student holds the same window elsewhere; one is in already.
	rat := s.offer("Töpfern", 2, 4, 4, 2, true)
	busy := s.offer("Zeichnen", 2, 4, 4, 0, true)
	if _, err := s.enrol(s.as(people[1]), busy, ""); err != nil {
		t.Fatal(err)
	}
	if _, err := s.enrol(s.as(people[0]), rat, ""); err != nil {
		t.Fatal(err)
	}
	s.exec(`UPDATE enrolments SET status = 'CONFIRMED' WHERE offering_id = $1::uuid`, rat)
	// Plans the coach confirmed stay confirmed.
	if _, err := s.enrol(s.as(people[2]), s.offer("Theater", 3, 1, 1, 0, true), ""); err != nil {
		t.Fatal(err)
	}
	s.confirmPlan(people[2])
	before := s.count(`SELECT count(*) FROM enrolments WHERE offering_id = $1::uuid`, rat)
	// The pool lists everyone enrolled today with her state here.
	page, err := plans.NewAdminService(s.svc).GetOfferingEnrolments(admin, &epochsv1.GetOfferingEnrolmentsRequest{OfferingId: rat})
	if err != nil || len(page.Pool) != s.count(`SELECT count(DISTINCT student_id) FROM student_enrollments WHERE active_period @> $1::date`, s.clock.Now().Format("2006-01-02")) {
		t.Fatalf("the pool: %d, %v", len(page.GetPool()), err)
	}
	for _, c := range page.Pool {
		if (c.StudentId == ids[0]) != (c.Status == epochsv1.EnrolmentStatus_ENROLMENT_STATUS_CONFIRMED) {
			t.Fatalf("the state of %s in the pool: %v", c.Name, c.Status)
		}
	}

	// The rights: the school admin alone; the teacher and the secretary are refused, nothing is written.
	for name, who := range map[string]context.Context{"secretary": s.staff(authz.RoleSecretary), "teacher": s.as(s.idleTeacher())} {
		if _, err := s.run(who, rat, ids[:2], "r", false); code(err) != codes.PermissionDenied {
			t.Fatalf("%v: %v", name, err)
		}
	}
	// The arguments.
	if _, err := s.run(admin, "x", ids[:1], "r", false); code(err) != codes.InvalidArgument {
		t.Fatal("a bad offering")
	}
	if _, err := s.run(admin, rat, nil, "r", false); code(err) != codes.InvalidArgument {
		t.Fatal("no students")
	}
	if _, err := s.run(admin, rat, []string{"x"}, "r", false); code(err) != codes.InvalidArgument {
		t.Fatal("a bad student")
	}
	if _, err := s.run(admin, rat, ids[:1], strings.Repeat("x", plans.MaxReason+1), false); code(err) != codes.InvalidArgument {
		t.Fatal("a long reason")
	}
	if _, err := s.run(admin, key(), ids[:1], "r", false); code(err) != codes.NotFound {
		t.Fatal("an unknown offering")
	}
	if _, err := s.run(context.Background(), rat, ids[:1], "r", false); code(err) != codes.Unauthenticated {
		t.Fatal("no session")
	}

	// Closed window, the clash, the full offering: the preview names every warning and writes nothing.
	_, closes := s.closes()
	s.clock.Set(closes.Add(1))
	ask := []string{ids[0], ids[1], ids[2], ids[3], ids[3], key()}
	pre, err := s.run(admin, rat, ask, "", true)
	if err != nil || len(pre.Results) != 5 || pre.Enrolled != 3 || pre.Offering != nil {
		t.Fatalf("the preview: %v %v", pre, err)
	}
	by := func(r *epochsv1.EnrolStudentsResponse, id string) *epochsv1.StudentEnrolResult {
		for _, x := range r.Results {
			if x.StudentId == id {
				return x
			}
		}
		t.Fatalf("no row for %s", id)
		return nil
	}
	if r := by(pre, ids[0]); r.Skipped != plans.SkipEnrolled || len(r.Warnings) != 0 {
		t.Fatalf("enrolled already: %v", r)
	}
	if r := by(pre, ids[1]); len(r.Warnings) != 2 || r.Warnings[0] != plans.WarnClash || r.Warnings[1] != plans.WarnWindowClosed ||
		r.Overlap == nil || r.Overlap.Title != "Zeichnen" || r.Overlap.Weekday != 2 || r.Overlap.StartsAt == "" {
		t.Fatalf("the clash: %v", r)
	}
	if r := by(pre, ids[3]); len(r.Warnings) != 2 || r.Warnings[0] != plans.WarnWindowClosed || r.Warnings[1] != plans.WarnCapacity {
		t.Fatalf("the window and the capacity: %v", r)
	}
	if r := by(pre, ids[2]); r.Warnings[len(r.Warnings)-1] != plans.WarnCapacity {
		t.Fatalf("the plan row: %v", r)
	}
	if by(pre, ids[3]).Name == "" || pre.Results[4].Skipped != plans.SkipNotEnrolled {
		t.Fatalf("names and the unknown student: %v", pre)
	}
	if s.count(`SELECT count(*) FROM enrolments WHERE offering_id = $1::uuid`, rat) != before {
		t.Fatal("a preview wrote")
	}

	// Without a reason nothing is saved; with one, three students are confirmed with the exception and one audit row each.
	if _, err := s.run(admin, rat, ask[:4], "", false); code(err) != codes.InvalidArgument {
		t.Fatalf("no reason: %v", err)
	}
	if s.count(`SELECT count(*) FROM enrolments WHERE offering_id = $1::uuid`, rat) != before {
		t.Fatal("saved without a reason")
	}
	k := key()
	call := func() *epochsv1.EnrolStudentsResponse {
		got, err := plans.NewAdminService(s.svc).EnrolStudents(admin, &epochsv1.EnrolStudentsRequest{IdempotencyKey: k, OfferingId: rat, StudentIds: ask[:4], OverrideReason: "Klassenrat für die ganze Gruppe"})
		if err != nil {
			t.Fatal(err)
		}
		return got
	}
	got := call()
	if got.Enrolled != 3 || got.Offering == nil || got.Offering.Offering.Enrolled != 4 || !by(got, ids[1]).Saved || by(got, ids[0]).Saved {
		t.Fatalf("saved: %v", got)
	}
	if again := call(); again.Enrolled != 3 || s.count(`SELECT count(*) FROM enrolments WHERE offering_id = $1::uuid AND status = 'CONFIRMED'`, rat) != 4 {
		t.Fatal("the same key is the same answer")
	}
	if n := s.count(`SELECT count(*) FROM enrolments WHERE offering_id = $1::uuid AND status = 'CONFIRMED' AND override_reason = 'Klassenrat für die ganze Gruppe'
		AND override_by = $2::uuid AND entered_by = $2::uuid AND override_at IS NOT NULL`, rat, adminID); n != 3 {
		t.Fatalf("%d enrolments with the exception", n)
	}
	// The first of the three fits the maximum of 2, the other two are over it.
	if s.count(`SELECT count(*) FROM admin_audit_log WHERE action = 'ENROLLED_ON_BEHALF' AND override AND reason = 'Klassenrat für die ganze Gruppe'`) != 1 ||
		s.count(`SELECT count(*) FROM admin_audit_log WHERE action = 'ENROLLED_OVER_MAXIMUM' AND override AND reason = 'Klassenrat für die ganze Gruppe'`) != 2 {
		t.Fatal("one audit row each")
	}
	if s.id(`SELECT state FROM epoch_plans WHERE student_id = $1::uuid`, ids[2]) != "CONFIRMED" {
		t.Fatal("the confirmed plan changed")
	}
	// Everyone concerned once: the circles, and the teachers one notice for the run that names the three.
	// A person in several circles (a coach of two of them) has a notice about each student; a teacher of the offering only the run's.
	want := map[string]int{}
	var teachers []string
	for _, u := range s.concerned(adminID, nil, []string{rat}) {
		teachers = append(teachers, u)
	}
	for _, u := range []string{people[1], people[2], people[3]} {
		for _, c := range s.concerned(adminID, []string{u}, nil) {
			if !slices.Contains(teachers, c) {
				want[c]++
			}
		}
	}
	for _, u := range teachers {
		want[u] = 1
	}
	rows, err := s.pool.Query(context.Background(), `SELECT user_id::text, count(*)::integer FROM notifications WHERE related_id = $1::uuid
		AND kind IN ($2, $3) GROUP BY user_id`, rat, plans.KindStaffEnrolment, plans.KindStaffEnrolments)
	if err != nil {
		t.Fatal(err)
	}
	have := map[string]int{}
	for rows.Next() {
		var u string
		var n int
		if err := rows.Scan(&u, &n); err != nil {
			t.Fatal(err)
		}
		have[u] = n
	}
	rows.Close()
	if !maps.Equal(have, want) {
		t.Fatalf("told %v, want %v", have, want)
	}
	teacher := s.id(`SELECT user_id::text FROM module_offering_teachers WHERE offering_id = $1::uuid LIMIT 1`, rat)
	if s.notices(teacher, plans.KindStaffEnrolments) != 1 || s.notices(teacher, plans.KindStaffEnrolment) != 0 {
		t.Fatal("the teacher has one notice for the run")
	}
	if s.count(`SELECT count(*) FROM notifications WHERE user_id = $1::uuid AND kind LIKE 'epochs.staff_enrol%'`, adminID) != 0 {
		t.Fatal("the actor was told")
	}
	if s.count(`SELECT count(*) FROM notifications WHERE kind = $1 AND convert_from(payload, 'UTF8') LIKE '%Zeichnen%'`, plans.KindStaffEnrolment) == 0 {
		t.Fatal("the clash is told to the student")
	}

	// A student with a rejected or a waitlisted place here is enrolled (no dead end); a student whose grid does not show the
	// offering is left out; a trial one becomes regular.
	s.exec(`UPDATE enrolments SET status = 'REJECTED', decision_comment = 'nein' WHERE offering_id = $1::uuid AND plan_id = (SELECT plan_id FROM epoch_plans WHERE student_id = $2::uuid)`, rat, ids[1])
	s.exec(`DELETE FROM enrolments WHERE offering_id = $1::uuid AND plan_id = (SELECT plan_id FROM epoch_plans WHERE student_id = $2::uuid)`, rat, ids[3])
	s.exec(`INSERT INTO enrolments (plan_id, offering_id, status, warnings, draw_position, created_at, updated_at)
		SELECT plan_id, $1::uuid, 'WAITLISTED', '{}', 1, now(), now() FROM epoch_plans WHERE student_id = $2::uuid`, rat, ids[3])
	if st, _ := s.status(people[1], rat); st != "REJECTED" {
		t.Fatal(st)
	}
	again, err := s.run(admin, rat, []string{ids[1], ids[3], ids[4]}, "noch einmal", false)
	if err != nil || again.Enrolled != 3 {
		t.Fatalf("a second run: %v %v", again, err)
	}
	if st, _ := s.status(people[1], rat); st != "CONFIRMED" {
		t.Fatal("a rejection is no dead end for the school admin")
	}
	if s.count(`SELECT count(*) FROM admin_audit_log WHERE action IN ('ENROLLED_ON_BEHALF', 'ENROLLED_OVER_MAXIMUM') AND subject_id = $1::uuid`, ids[1]) != 2 {
		t.Fatal("the revived rejection is audited")
	}
	// A student not enrolled in the school today, and one whose grid does not show the offering.
	s.exec(`UPDATE student_enrollments SET active_period = daterange('2020-01-01', '2020-02-01') WHERE student_id = $1::uuid`, ids[5])
	left, err := s.run(admin, rat, ids[5:], "r", false)
	if err != nil || left.Enrolled != 0 || left.Results[0].Skipped != plans.SkipNotEnrolled || left.Results[0].Name == "" {
		t.Fatalf("a student who left: %v %v", left, err)
	}
	s.id(`INSERT INTO sites (name) VALUES ('Lernwil') RETURNING site_id::text`)
	site := s.id(`INSERT INTO sites (name) VALUES ('Spielhausen') RETURNING site_id::text`)
	other := s.id(`INSERT INTO time_grids (name, site_id) VALUES ('Aussen', $1::uuid) RETURNING time_grid_id::text`, site)
	s.exec(`INSERT INTO time_windows (grid_id, weekday, position, starts_at, ends_at, kind) VALUES ($1::uuid, 2, 4, '13:30', '15:45', 'MODULE')`, other)
	s.exec(`UPDATE module_offerings SET grid_id = $2::uuid WHERE offering_id = $1::uuid`, busy, other)
	hidden, err := s.run(admin, busy, ids[:1], "r", true)
	if err != nil || hidden.Results[0].Skipped != plans.SkipLockedGrid {
		t.Fatalf("a grid of another site cannot be unlocked: %v %v", hidden, err)
	}
	// A grid of all sites with another level can be unlocked for her, the default grid never.
	s.exec(`UPDATE time_grids SET site_id = NULL, level_id = (SELECT level_id FROM school_levels WHERE grade_from = 0) WHERE time_grid_id = $1::uuid`, other)
	if hidden, err = s.run(admin, busy, ids[:1], "r", true); err != nil || hidden.Results[0].Skipped != plans.SkipOtherGrid {
		t.Fatalf("a grid of another level: %v %v", hidden, err)
	}
	// Staff enrol in the current school year only: the preview names each student, the run itself is refused.
	s.exec(`INSERT INTO academic_years (name, period, released_at) VALUES ('2027/28', daterange('2027-08-16', '2028-07-14'), '2026-08-17')`)
	here := s.id(`SELECT epoch_id::text FROM module_offerings WHERE offering_id = $1::uuid`, busy)
	year := s.id(`SELECT academic_year_id::text FROM epochs WHERE epoch_id = $1::uuid`, here)
	s.exec(`UPDATE epochs SET academic_year_id = (SELECT academic_year_id FROM academic_years WHERE name = '2027/28') WHERE epoch_id = $1::uuid`, here)
	if hidden, err = s.run(admin, busy, ids[:1], "r", true); err != nil || hidden.Results[0].Skipped != plans.SkipOtherYear {
		t.Fatalf("an epoch of another school year: %v %v", hidden, err)
	}
	if _, err = s.run(admin, busy, ids[:1], "r", false); code(err) != codes.NotFound {
		t.Fatalf("a run in an epoch of another school year: %v", err)
	}
	s.exec(`UPDATE epochs SET academic_year_id = $2::uuid WHERE epoch_id = $1::uuid`, here, year)
	s.exec(`UPDATE time_grids SET level_id = (SELECT l.level_id FROM school_levels l JOIN student_enrollments se ON se.grade BETWEEN l.grade_from AND l.grade_to
		WHERE se.student_id = $2::uuid) WHERE time_grid_id = $1::uuid`, other, ids[0])
	s.exec(`UPDATE module_offerings SET grid_id = default_time_grid_id() WHERE offering_id = $1::uuid`, busy)
	if hidden, err = s.run(admin, busy, ids[:1], "r", true); err != nil || hidden.Results[0].Skipped != plans.SkipLockedGrid {
		t.Fatalf("the default grid cannot be unlocked: %v %v", hidden, err)
	}
}

// Several runs on one offering at once end with every student enrolled once and the places counted right (the lock order of lock.go).
// UJ-17.S57
func TestEnrolStudents_concurrent(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	people := s.students(6)
	ids := make([]string, len(people))
	for i, u := range people {
		ids[i] = s.studentOf(u)
	}
	admin := s.staff(authz.RoleSchoolAdmin)
	rat := s.offer("Zeichnen", 2, 3, 3, 0, true)
	var wg sync.WaitGroup
	errs := make([]error, 3)
	for i := range errs {
		wg.Add(1)
		go func() {
			defer wg.Done()
			// The runs overlap and ask in opposite orders.
			ask := append([]string{}, ids...)
			if i == 1 {
				for a, b := 0, len(ask)-1; a < b; a, b = a+1, b-1 {
					ask[a], ask[b] = ask[b], ask[a]
				}
			}
			_, errs[i] = s.run(admin, rat, ask, "r", false)
		}()
	}
	wg.Wait()
	for _, err := range errs {
		if err != nil {
			t.Fatal(err)
		}
	}
	if s.count(`SELECT count(*) FROM enrolments WHERE offering_id = $1::uuid AND status = 'CONFIRMED'`, rat) != 6 {
		t.Fatal("every student once")
	}
}

// A run that fails in the middle (the plan, the enrolment, the audit row, a notice, a live event) answers INTERNAL and leaves
// nothing behind; with a healthy database the same run goes through.
// UJ-17.S57
func TestEnrolStudents_writesThatFail(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	people := s.students(2)
	ids := []string{s.studentOf(people[0]), s.studentOf(people[1])}
	admin := s.staff(authz.RoleSchoolAdmin)
	offering := s.offer("Zeichnen", 2, 3, 3, 0, true)
	// A rejected enrolment is revived by an UPDATE, a new one is an INSERT; both are written in the failing runs.
	if _, err := s.enrol(s.as(people[1]), offering, ""); err != nil {
		t.Fatal(err)
	}
	s.exec(`UPDATE enrolments SET status = 'REJECTED', decision_comment = 'nein' WHERE offering_id = $1::uuid`, offering)
	for _, c := range []struct{ table, op string }{
		{"epoch_plans", "INSERT"}, {"epoch_plans", "UPDATE"}, {"enrolments", "INSERT"}, {"enrolments", "UPDATE"}, {"admin_audit_log", "INSERT"},
		{"notifications", "INSERT"}, {"domain_events", "INSERT"},
	} {
		undo := s.plant(c.table, c.op)
		if _, err := s.run(admin, offering, ids, "r", false); code(err) != codes.Internal {
			t.Errorf("a run with %s %s failing: %v", c.table, c.op, err)
		}
		undo()
	}
	if s.count(`SELECT count(*) FROM enrolments WHERE offering_id = $1::uuid AND status = 'CONFIRMED'`, offering) != 0 || s.auditRows("ENROLLED_ON_BEHALF") != 0 {
		t.Fatal("a failed run left a trace")
	}
	if got, err := s.run(admin, offering, ids, "r", false); err != nil || got.Enrolled != 2 {
		t.Fatalf("the run once the database works: %v %v", got, err)
	}
}

// A table that cannot be read answers INTERNAL, whichever read of a run meets it first.
// UJ-17.S57
func TestEnrolStudents_unreadableTables(t *testing.T) {
	t.Parallel()
	for _, table := range []string{"module_offerings", "students", "student_enrollments", "epoch_plans", "epochs", "enrolments", "module_offering_teachers",
		"classes", "module_rules", "self_modules", "student_guardians", "users"} {
		t.Run(table, func(t *testing.T) {
			s := newSite(t)
			people := s.students(2)
			ids := []string{s.studentOf(people[0]), s.studentOf(people[1])}
			admin := s.staff(authz.RoleSchoolAdmin)
			offering := s.offer("Zeichnen", 2, 3, 3, 0, true)
			other := s.offer("Töpfern", 2, 3, 3, 0, true)
			if _, err := s.enrol(s.as(people[1]), other, ""); err != nil {
				t.Fatal(err)
			}
			if _, err := s.pool.Exec(context.Background(), `ALTER TABLE `+table+` RENAME TO gone_`+table); err != nil {
				t.Fatal(err)
			}
			// A preview reads neither the teachers nor the circles, and reads the self modules only of a plan that exists (it
			// makes none): the student with a plan holds a choice that overlaps, which settles the overlap before them.
			for _, preview := range []bool{true, false} {
				if preview && slices.Contains([]string{"module_offering_teachers", "student_guardians", "users", "self_modules"}, table) {
					continue
				}
				if _, err := s.run(admin, offering, ids, "r", preview); code(err) != codes.Internal {
					t.Errorf("preview %v without %s: %v", preview, table, err)
				}
			}
		})
	}
}

// A place freed by a removal the coach approved after the draw goes to the first on the waitlist in the same transaction; the
// student's circle and the offering's teachers are told once, never the coach whose decision freed it (slice 2D.5; UJ-17.S41).
// UJ-17.S41
func TestPromotionAfterAnApprovedRemoval(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	offering, people, _ := s.drawn(1, 2)
	winner, loser := people[0], people[1]
	if st, _ := s.status(winner, offering); st != "CONFIRMED" {
		winner, loser = loser, winner
	}
	if st, _ := s.status(loser, offering); st != "WAITLISTED" {
		t.Fatalf("the loser is %s", st)
	}
	coach := s.id(`SELECT coalesce(se.coach_user_id, c.class_teacher_user_id)::text FROM student_enrollments se JOIN classes c USING (class_id) WHERE se.student_id = $1::uuid`, s.studentOf(winner))
	enrolment := s.id(`SELECT en.enrolment_id::text FROM enrolments en JOIN epoch_plans pl USING (plan_id) WHERE pl.student_id = $1::uuid AND en.offering_id = $2::uuid`, s.studentOf(winner), offering)
	asked, err := s.svc.Withdraw(s.as(winner), &epochsv1.WithdrawRequest{IdempotencyKey: key(), EnrolmentId: enrolment, SendRequest: true, RequestReason: "Passt nicht"})
	if err != nil || !asked.Requested {
		t.Fatalf("the request: %v %v", asked, err)
	}
	requests := override.NewService(s.pool, s.clock, slog.New(slog.NewTextHandler(io.Discard, nil)), s.svc.Overrides(), nil)
	if _, err := requests.DecideOverrideRequest(s.as(coach), &corev1.DecideOverrideRequestRequest{IdempotencyKey: key(), RequestId: asked.RequestId, Approve: true, Reason: "Im Coaching besprochen"}); err != nil {
		t.Fatal(err)
	}
	if st, _ := s.status(loser, offering); st != "CONFIRMED" {
		t.Fatalf("the first on the waitlist is %s", st)
	}
	want := s.concerned(coach, []string{loser}, []string{offering})
	s.toldOnce(offering, want, plans.KindPromoted)
	if s.notices(coach, plans.KindPromoted) != 0 || s.notices(winner, plans.KindPromoted) != 0 {
		t.Fatal("the coach whose decision freed the place, or the one who left, was told of the promotion")
	}
}

// A confirmed trial enrolment holds no place: the run turns it into a real one instead of skipping it as enrolled.
// UJ-17.S57
func TestEnrolStudents_aTrialBecomesARealPlace(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	people := s.students(1)
	offering := s.offer("Zeichnen", 2, 3, 3, 0, true)
	if _, err := s.enrol(s.as(people[0]), offering, ""); err != nil {
		t.Fatal(err)
	}
	s.exec(`UPDATE enrolments SET status = 'CONFIRMED', trial = true WHERE offering_id = $1::uuid`, offering)
	got, err := s.run(s.staff(authz.RoleSchoolAdmin), offering, []string{s.studentOf(people[0])}, "r", false)
	if err != nil || got.Enrolled != 1 || got.Results[0].Skipped != "" {
		t.Fatalf("the trial: %v %v", got, err)
	}
	if s.count(`SELECT count(*) FROM enrolments WHERE offering_id = $1::uuid AND status = 'CONFIRMED' AND NOT trial`, offering) != 1 {
		t.Fatal("the trial is still a trial")
	}
}

// The preview of a run reads only: it makes no plan and holds no lock, so it never waits for a plan command (slice 2D.27).
// UJ-17.S57
func TestEnrolStudents_previewTakesNoPlanLock(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	people := s.students(2)
	ids := []string{s.studentOf(people[0]), s.studentOf(people[1])}
	admin := s.staff(authz.RoleSchoolAdmin)
	offering := s.offer("Zeichnen", 2, 3, 3, 0, true)
	if _, err := s.enrol(s.as(people[1]), offering, ""); err != nil {
		t.Fatal(err)
	}
	plansBefore := s.count(`SELECT count(*) FROM epoch_plans`)
	hold, err := s.pool.Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = hold.Rollback(t.Context()) }()
	for _, table := range []string{"epoch_plans", "enrolments", "module_offerings"} {
		if _, err := hold.Exec(t.Context(), `SELECT 1 FROM `+table+` FOR UPDATE`); err != nil {
			t.Fatal(err)
		}
	}
	ctx, cancel := context.WithTimeout(admin, 3*time.Second)
	defer cancel()
	got, err := s.run(ctx, offering, ids, "", true)
	if err != nil || len(got.Results) != 2 {
		t.Fatalf("a preview waited for a lock: %v %v", got, err)
	}
	if s.count(`SELECT count(*) FROM epoch_plans`) != plansBefore {
		t.Fatal("a preview made a plan")
	}
}

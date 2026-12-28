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
	"google.golang.org/protobuf/proto"

	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/jobs"
	"github.com/helios57/schulkern/backend/internal/core/notify"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/catalog"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/plans"
	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
	"github.com/helios57/schulkern/backend/internal/i18n"
)

// The places and the draw of slice 2B.5 (UJ-15.S10, E4, UJ-02.S16, E11) against a clone of the fixtures.

func (s *site) students(n int) []string {
	s.t.Helper()
	rows, err := s.pool.Query(context.Background(), `SELECT user_id::text FROM students WHERE user_id IS NOT NULL ORDER BY user_id LIMIT $1`, n)
	if err != nil {
		s.t.Fatal(err)
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			s.t.Fatal(err)
		}
		out = append(out, id)
	}
	if len(out) != n {
		s.t.Fatalf("%d students with an account, want %d", len(out), n)
	}
	return out
}

func (s *site) closes() (epoch string, closes time.Time) {
	s.t.Helper()
	epoch = s.id(`SELECT epoch_id::text FROM epochs WHERE number = 2`)
	e, err := catalog.Get(context.Background(), s.pool, epoch)
	if err != nil {
		s.t.Fatal(err)
	}
	_, closes = e.Window()
	return epoch, closes
}

func (s *site) draw(at time.Time) error {
	epoch, closes := s.closes()
	s.clock.Set(at)
	return s.svc.DrawJob(context.Background(), jobs.Job{Payload: jobPayload(s.t, s, epoch, closes)})
}

func (s *site) status(userID, offering string) (string, int) {
	s.t.Helper()
	var st string
	var pos int
	if err := s.pool.QueryRow(context.Background(), `
		SELECT en.status, coalesce(en.draw_position, 0) FROM enrolments en JOIN epoch_plans pl ON pl.plan_id = en.plan_id
		JOIN students s ON s.student_id = pl.student_id WHERE s.user_id = $1::uuid AND en.offering_id = $2::uuid`, userID, offering).Scan(&st, &pos); err != nil {
		s.t.Fatal(err)
	}
	return st, pos
}

func (s *site) count(sql string, args ...any) int {
	s.t.Helper()
	var n int
	if err := s.pool.QueryRow(context.Background(), sql, args...).Scan(&n); err != nil {
		s.t.Fatal(err)
	}
	return n
}

// UJ-15.E4 UJ-15.S10
func TestAlternatives(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	nora := s.as(s.students(1)[0])
	robotik := s.offer("Töpfern", 2, 4, 4, 2, true)
	alt := s.offer("Zeichnen", 2, 4, 4, 0, true)
	other := s.offer("Englisch A2", 3, 2, 2, 0, true)
	sameDayLater := s.offer("Theater", 2, 1, 1, 0, true)
	draft := s.offer("Naturlehre: Wasser", 2, 4, 4, 0, false)

	info, err := s.svc.GetOfferingInfo(nora, &epochsv1.GetOfferingInfoRequest{OfferingId: robotik})
	if err != nil || len(info.Alternatives) != 1 || info.Alternatives[0].OfferingId != alt {
		t.Fatalf("the alternatives: %v %v", info.GetAlternatives(), err)
	}
	if info, _ := s.svc.GetOfferingInfo(nora, &epochsv1.GetOfferingInfoRequest{OfferingId: alt}); len(info.Alternatives) != 1 || info.Alternatives[0].OfferingId != robotik {
		t.Fatalf("what an unlimited offering can be given up for: %v", info.Alternatives)
	}

	// Another window, the offering itself, a draft and no ID are INVALID_ARGUMENT; the offering is not saved.
	for _, bad := range []string{other, sameDayLater, robotik, draft, "x"} {
		_, err := s.svc.Enrol(nora, &epochsv1.EnrolRequest{IdempotencyKey: key(), OfferingId: robotik, AlternativeOfferingId: bad})
		if code(err) != codes.InvalidArgument {
			t.Errorf("alternative %s: %v", bad, err)
		}
	}
	asked, err := s.svc.Enrol(nora, &epochsv1.EnrolRequest{IdempotencyKey: key(), OfferingId: robotik, AlternativeOfferingId: alt})
	if err != nil || asked.Enrolment.Status != epochsv1.EnrolmentStatus_ENROLMENT_STATUS_REQUESTED || asked.Enrolment.AlternativeOfferingId != alt {
		t.Fatalf("asked: %v %v", asked, err)
	}
	set := func(enrolment, alternative string) error {
		_, err := s.svc.SetAlternative(nora, &epochsv1.SetAlternativeRequest{IdempotencyKey: key(), EnrolmentId: enrolment, AlternativeOfferingId: alternative})
		return err
	}
	if err := set(asked.Enrolment.Id, ""); err != nil {
		t.Fatal(err)
	}
	if got, _ := s.svc.GetPlan(nora, &epochsv1.GetPlanRequest{}); got.Plan.Enrolments[0].AlternativeOfferingId != "" {
		t.Fatalf("cleared: %v", got.Plan)
	}
	if err := set(asked.Enrolment.Id, alt); err != nil {
		t.Fatal(err)
	}
	// A submitted plan is a draft again after the change, and the coach is told.
	coach := s.id(`SELECT coalesce(se.coach_user_id, c.class_teacher_user_id)::text FROM students st JOIN student_enrollments se USING (student_id) JOIN classes c USING (class_id) WHERE st.user_id = $1::uuid`, s.students(1)[0])
	if _, err := s.svc.SubmitPlan(nora, &epochsv1.SubmitPlanRequest{IdempotencyKey: key()}); err != nil {
		t.Fatal(err)
	}
	before := s.notices(coach, plans.KindPlanReopened)
	if err := set(asked.Enrolment.Id, ""); err != nil {
		t.Fatal(err)
	}
	if got, _ := s.svc.GetPlan(nora, &epochsv1.GetPlanRequest{}); got.Plan.State != epochsv1.PlanState_PLAN_STATE_DRAFT || s.notices(coach, plans.KindPlanReopened) != before+1 {
		t.Fatalf("a draft again after the alternative changed: %v", got.Plan)
	}
	if err := set(asked.Enrolment.Id, alt); err != nil {
		t.Fatal(err)
	}
	if code(set(asked.Enrolment.Id, other)) != codes.InvalidArgument || code(set(asked.Enrolment.Id, "x")) != codes.InvalidArgument ||
		code(set("x", alt)) != codes.InvalidArgument || code(set(key(), alt)) != codes.NotFound {
		t.Fatal("a wrong alternative or enrolment is refused")
	}
	// Once the student holds the alternative herself it is no alternative any more.
	if _, err := s.enrol(nora, alt, ""); err != nil {
		t.Fatal(err)
	}
	if info, _ := s.svc.GetOfferingInfo(nora, &epochsv1.GetOfferingInfoRequest{OfferingId: robotik}); len(info.Alternatives) != 0 {
		t.Fatalf("held: %v", info.Alternatives)
	}
	// Only a REQUESTED enrolment has one; after the window closes nothing changes.
	confirmed, _ := s.enrol(nora, other, "")
	if code(set(confirmed.Enrolment.Id, alt)) != codes.FailedPrecondition {
		t.Fatal("a confirmed enrolment has no alternative")
	}
	_, closes := s.closes()
	s.clock.Set(closes.Add(time.Minute))
	if code(set(asked.Enrolment.Id, "")) != codes.FailedPrecondition {
		t.Fatal("after the window")
	}
	s.clock.Set(time.Date(2026, 9, 1, 8, 0, 0, 0, closes.Location()))
	if code(set(asked.Enrolment.Id, "")) != codes.FailedPrecondition {
		t.Fatal("before the window")
	}
	if _, err := s.svc.SetAlternative(context.Background(), &epochsv1.SetAlternativeRequest{}); code(err) != codes.Unauthenticated {
		t.Fatal("no session")
	}
	// Someone who is no student has no plan; a bad alternative ID or key is refused before anything is read.
	teacher := s.as(s.id(`SELECT user_id::text FROM users WHERE roles & $1 <> 0 ORDER BY user_id LIMIT 1`, int32(authz.RoleTeacher)))
	if _, err := s.svc.SetAlternative(teacher, &epochsv1.SetAlternativeRequest{IdempotencyKey: key(), EnrolmentId: asked.Enrolment.Id}); code(err) != codes.PermissionDenied {
		t.Fatalf("a teacher: %v", err)
	}
	if _, err := s.svc.SetAlternative(nora, &epochsv1.SetAlternativeRequest{IdempotencyKey: "x", EnrolmentId: asked.Enrolment.Id}); code(err) != codes.InvalidArgument {
		t.Fatalf("a bad key: %v", err)
	}
	if _, err := s.svc.SetAlternative(nora, &epochsv1.SetAlternativeRequest{IdempotencyKey: key(), EnrolmentId: asked.Enrolment.Id, AlternativeOfferingId: "x"}); code(err) != codes.InvalidArgument {
		t.Fatalf("a bad alternative: %v", err)
	}
}

// UJ-02.S16 UJ-15.S10
func TestDraw(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	people := s.students(4)
	limited := s.offer("Töpfern", 2, 4, 4, 1, true)
	alt := s.offer("Zeichnen", 2, 4, 4, 0, true)
	fullAlt := s.offer("Theater", 2, 4, 4, 1, true)
	for i, p := range people {
		req := &epochsv1.EnrolRequest{IdempotencyKey: key(), OfferingId: limited}
		switch i {
		case 0, 1:
			req.AlternativeOfferingId = alt
		case 2:
			req.AlternativeOfferingId = fullAlt
		}
		if _, err := s.svc.Enrol(s.as(p), req); err != nil {
			t.Fatal(err)
		}
	}
	// A student of fullAlt takes its only place first, so it is full at the draw.
	if _, err := s.svc.Enrol(s.as(s.students(5)[4]), &epochsv1.EnrolRequest{IdempotencyKey: key(), OfferingId: fullAlt}); err != nil {
		t.Fatal(err)
	}
	epoch, closes := s.closes()
	if err := catalog.ScheduleDraw(context.Background(), s.pool, s.clock.Now(), epoch, mustDates(t, s, epoch)); err != nil {
		t.Fatal(err)
	}
	// An earlier instant, a window that moved since and a payload that cannot be read do nothing.
	if err := s.draw(closes.Add(-time.Minute)); err != nil {
		t.Fatal(err)
	}
	if err := s.svc.DrawJob(context.Background(), jobs.Job{Payload: jobPayload(t, s, epoch, closes.Add(time.Hour))}); err != nil {
		t.Fatal(err)
	}
	if err := s.svc.DrawJob(context.Background(), jobs.Job{Payload: []byte{0xff}}); err != nil {
		t.Fatal(err)
	}
	if err := s.svc.DrawJob(context.Background(), jobs.Job{Payload: jobPayload(t, s, "00000000-0000-0000-0000-000000000000", closes)}); err != nil {
		t.Fatal(err)
	}
	if s.count(`SELECT count(*) FROM draw_runs`) != 0 {
		t.Fatal("drawn too early")
	}
	if err := s.draw(closes); err != nil {
		t.Fatal(err)
	}

	// 1 place for 4 requests; the other three are waitlisted in lottery order.
	var confirmed, waitlisted []string
	order := map[string]int{}
	for _, p := range people {
		st, pos := s.status(p, limited)
		order[p] = pos
		if st == "CONFIRMED" {
			confirmed = append(confirmed, p)
		} else if st == "WAITLISTED" {
			waitlisted = append(waitlisted, p)
		}
	}
	if len(confirmed) != 1 || len(waitlisted) != 3 {
		t.Fatalf("confirmed %d, waitlisted %d", len(confirmed), len(waitlisted))
	}
	for _, p := range waitlisted {
		if order[p] < 2 {
			t.Errorf("a waitlisted student at position %d", order[p])
		}
	}
	if s.count(`SELECT requests * 10 + places FROM draw_runs WHERE offering_id = $1::uuid`, limited) != 41 || s.count(`SELECT count(*) FROM draw_runs`) != 1 {
		t.Fatal("the run rows: only the oversubscribed offering is drawn")
	}
	// The waitlisted who named a free alternative are in it, marked by the draw; they stay waitlisted.
	for _, p := range waitlisted {
		i := slices.Index(people, p)
		got, err := s.svc.GetPlan(s.as(p), &epochsv1.GetPlanRequest{EpochId: epoch})
		if err != nil {
			t.Fatal(err)
		}
		held := map[string]*epochsv1.Enrolment{}
		for _, en := range got.Plan.Enrolments {
			held[en.OfferingId] = en
		}
		w := held[limited]
		if w.Status != epochsv1.EnrolmentStatus_ENROLMENT_STATUS_WAITLISTED || !w.Drawn || w.WaitlistPosition < 1 || w.WaitlistPosition > 3 {
			t.Errorf("the waitlisted: %v", w)
		}
		if i < 2 {
			m := held[alt]
			if m == nil || m.Status != epochsv1.EnrolmentStatus_ENROLMENT_STATUS_CONFIRMED || !m.MovedByDraw || m.Drawn {
				t.Errorf("the move of %d: %v", i, m)
			}
		}
		if i == 2 && held[fullAlt] != nil {
			t.Error("moved into a full offering")
		}
	}
	for _, p := range confirmed {
		got, _ := s.svc.GetPlan(s.as(p), &epochsv1.GetPlanRequest{EpochId: epoch})
		if !got.Plan.Enrolments[0].Drawn || got.Plan.Enrolments[0].MovedByDraw {
			t.Errorf("a confirmed one: %v", got.Plan.Enrolments)
		}
	}
	// Everyone concerned was told once; the coach only of a student left without a place or an alternative.
	if n := s.count(`SELECT count(*) FROM notifications WHERE kind = $1 AND user_id = ANY($2::uuid[])`, plans.KindDrawResult, people); n != 4 {
		t.Fatalf("%d notices to the students", n)
	}
	if n := s.count(`SELECT count(*) FROM notifications WHERE kind = $1`, plans.KindDrawResult); n < 4 {
		t.Fatalf("%d result notices", n)
	}
	unplaced := 0
	for _, p := range waitlisted {
		if slices.Index(people, p) >= 2 {
			unplaced++
		}
	}
	if n := s.count(`SELECT count(*) FROM notifications WHERE kind = $1`, plans.KindDrawUnplaced); n != unplaced {
		t.Fatalf("%d coach notices, want %d", n, unplaced)
	}
	// The same job again changes nothing.
	before := s.count(`SELECT count(*) FROM notifications`)
	if err := s.draw(closes.Add(time.Hour)); err != nil || s.count(`SELECT count(*) FROM notifications`) != before {
		t.Fatalf("a second run: %v", err)
	}

	// Once drawn, a window that is extended takes a free place directly and waitlists a full offering at the end.
	if _, err := s.pool.Exec(context.Background(), `UPDATE epochs SET enrolment_window = tstzrange(lower(enrolment_window), upper(enrolment_window) + interval '3 days') WHERE number = 2`); err != nil {
		t.Fatal(err)
	}
	s.clock.Set(closes.Add(time.Hour))
	late := s.students(9)[8]
	req := &epochsv1.EnrolRequest{IdempotencyKey: key(), OfferingId: limited, AlternativeOfferingId: alt}
	got, err := s.svc.Enrol(s.as(late), req)
	if err != nil || got.Enrolment.Status != epochsv1.EnrolmentStatus_ENROLMENT_STATUS_WAITLISTED || got.Enrolment.WaitlistPosition != 4 {
		t.Fatalf("a late request in a full offering: %v %v", got, err)
	}
	// The office's page states the result of the run, which a later removal and promotion do not change.
	adminCtx := s.staff(authz.RoleSchoolAdmin)
	result := func() *epochsv1.DrawResult {
		t.Helper()
		page, err := plans.NewAdminService(s.svc).GetOfferingEnrolments(adminCtx, &epochsv1.GetOfferingEnrolmentsRequest{OfferingId: limited})
		if err != nil {
			t.Fatal(err)
		}
		return page.DrawResult
	}
	// Of the two who named the free alternative the winner (if she is one) stays where she is: the others moved.
	var moved []string
	for _, p := range waitlisted {
		if slices.Index(people, p) < 2 {
			moved = append(moved, p)
		}
	}
	if len(moved) == 0 {
		t.Fatal("nobody moved")
	}
	want := &epochsv1.DrawResult{Confirmed: 1, Waitlisted: 3, Moved: int32(len(moved)), MovedTo: []string{"Zeichnen"}}
	if got := result(); !proto.Equal(got, want) {
		t.Fatalf("the draw result: %v", got)
	}
	// A moved student takes her place in the alternative again (the enrolment is a new pick and no longer
	// carries the run), then the office removes it. The snapshot is still the run's.
	student := moved[0]
	movedIn := func() string {
		got, err := s.svc.GetPlan(s.as(student), &epochsv1.GetPlanRequest{EpochId: epoch})
		if err != nil {
			t.Fatal(err)
		}
		for _, en := range got.Plan.Enrolments {
			if en.OfferingId == alt {
				return en.Id
			}
		}
		t.Fatalf("no enrolment in the alternative: %v", got.Plan.Enrolments)
		return ""
	}
	if _, err := s.svc.Withdraw(s.as(student), &epochsv1.WithdrawRequest{IdempotencyKey: key(), EnrolmentId: movedIn()}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.svc.Enrol(s.as(student), &epochsv1.EnrolRequest{IdempotencyKey: key(), OfferingId: alt}); err != nil {
		t.Fatal(err)
	}
	if n := s.count(`SELECT count(*) FROM enrolments WHERE draw_run_id IS NOT NULL AND offering_id = $1::uuid`, alt); n != len(moved)-1 {
		t.Fatalf("%d enrolments in the alternative still carry the run, want %d", n, len(moved)-1)
	}
	if got := result(); !proto.Equal(got, want) {
		t.Fatalf("the draw result after a new pick of a moved student: %v", got)
	}
	id := s.id(`SELECT student_id::text FROM students WHERE user_id = $1::uuid`, student)
	if _, err := s.svc.Withdraw(adminCtx, &epochsv1.WithdrawRequest{IdempotencyKey: key(), StudentId: id, EnrolmentId: movedIn()}); err != nil {
		t.Fatal(err)
	}
	if got := result(); !proto.Equal(got, want) {
		t.Fatalf("the draw result after the office removed a moved student: %v", got)
	}
	winner := s.id(`SELECT student_id::text FROM students WHERE user_id = $1::uuid`, confirmed[0])
	held, _ := s.svc.GetPlan(s.as(confirmed[0]), &epochsv1.GetPlanRequest{EpochId: epoch})
	if _, err := s.svc.Withdraw(adminCtx, &epochsv1.WithdrawRequest{IdempotencyKey: key(), StudentId: winner, EnrolmentId: held.Plan.Enrolments[0].Id}); err != nil {
		t.Fatal(err)
	}
	if got := result(); !proto.Equal(got, want) {
		t.Fatalf("the draw result after a removal: %v", got)
	}
	// An offering released later that is not oversubscribed is confirmed by the next job (the new closing
	// instant) without a draw: a request in the extended window waits as REQUESTED until then.
	free := s.offer("Französisch B1", 3, 2, 2, 2, true)
	s.clock.Set(closes.Add(time.Hour))
	if got, err := s.svc.Enrol(s.as(late), &epochsv1.EnrolRequest{IdempotencyKey: key(), OfferingId: free}); err != nil ||
		got.Enrolment.Status != epochsv1.EnrolmentStatus_ENROLMENT_STATUS_REQUESTED {
		t.Fatalf("a request in the extended window: %v %v", got, err)
	}
	if err := s.draw(closes.Add(72 * time.Hour)); err != nil {
		t.Fatal(err)
	}
	if st, pos := s.status(late, free); st != "CONFIRMED" || pos != 0 {
		t.Fatalf("a request that fits: %s at %d", st, pos)
	}
	if s.count(`SELECT count(*) FROM draw_runs WHERE offering_id = $1::uuid`, free) != 0 {
		t.Fatal("a draw run for an offering that is not oversubscribed")
	}
}

// A limited offering whose requests fit its places is confirmed at window close without a lottery: no draw
// run, no position, no audit row; the family is told as for any confirmation. A later acceptance after the
// close still takes the free place directly, and a full one waitlists (ADR-27).
func TestDraw_fitsWithoutLottery(t *testing.T) {
	t.Parallel()
	w := decideSite(t, 3)
	s, offering := w.site, w.offering
	people := s.students(4)
	for _, p := range people[:2] {
		if _, err := s.enrol(s.as(p), offering, ""); err != nil {
			t.Fatal(err)
		}
	}
	_, closes := s.closes()
	if err := s.draw(closes); err != nil {
		t.Fatal(err)
	}
	for _, p := range people[:2] {
		if st, pos := s.status(p, offering); st != "CONFIRMED" || pos != 0 {
			t.Fatalf("%s at %d", st, pos)
		}
	}
	if s.count(`SELECT count(*) FROM draw_runs`) != 0 || s.count(`SELECT count(*) FROM enrolments WHERE draw_position IS NOT NULL OR draw_run_id IS NOT NULL`) != 0 {
		t.Fatal("a lottery left traces")
	}
	if s.auditRows("DRAW_RUN") != 0 {
		t.Fatal("an audit row for no draw")
	}
	if n := s.count(`SELECT count(*) FROM notifications WHERE kind = $1 AND user_id = ANY($2::uuid[])`, plans.KindEnrolmentAccepted, people[:2]); n != 2 || s.count(`SELECT count(*) FROM notifications WHERE kind = $1`, plans.KindDrawResult) != 0 {
		t.Fatalf("%d confirmation notices", n)
	}
	// The places count as settled: the offering and the confirmed enrolments read as drawn, with no time of a draw.
	page, err := plans.NewAdminService(s.svc).GetOfferingEnrolments(s.staff(authz.RoleSchoolAdmin), &epochsv1.GetOfferingEnrolmentsRequest{OfferingId: offering})
	if err != nil || !page.Offering.Drawn || page.DrawnOn != nil || page.DrawnAt != "" {
		t.Fatalf("the offering after the close: %v %v", page, err)
	}
	if got, err := s.svc.GetPlan(s.as(people[0]), &epochsv1.GetPlanRequest{}); err != nil || !got.Plan.Enrolments[0].Drawn || got.Plan.Enrolments[0].MovedByDraw {
		t.Fatalf("the enrolment after the close: %v %v", got, err)
	}
	// Free places go to the next accepted enrolment: the office cannot waitlist a student next to them.
	studentID := s.id(`SELECT student_id::text FROM students WHERE user_id = $1::uuid`, people[3])
	if _, err := plans.NewAdminService(s.svc).AddToWaitlist(s.staff(authz.RoleSchoolAdmin), &epochsv1.AddToWaitlistRequest{IdempotencyKey: key(), OfferingId: offering, StudentId: studentID}); code(err) != codes.FailedPrecondition || !strings.Contains(err.Error(), "not_full") {
		t.Fatalf("a waitlist entry next to free places: %v", err)
	}
	// After the close a pending enrolment that is accepted takes the free place at once; with none left
	// the next one waitlists at the end.
	for i, want := range []string{"CONFIRMED", "WAITLISTED"} {
		id := w.pending(people[2+i])
		if _, err := w.decide(w.coach2(people[2+i]), id, true, ""); err != nil {
			t.Fatal(err)
		}
		if st, _ := s.status(people[2+i], offering); st != want {
			t.Fatalf("accepted after the close: %s, want %s", st, want)
		}
	}
}

// A cancelled trial row that the draw revives as a move is a real place, never a trial.
func TestDrawMoveClearsTrial(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	people := s.students(2)
	limited := s.offer("Töpfern", 2, 4, 4, 1, true)
	alt := s.offer("Zeichnen", 2, 4, 4, 4, true)
	for _, p := range people {
		ctx := s.as(p)
		tr, err := s.trial(ctx, alt, "")
		if err != nil {
			t.Fatal(err)
		}
		if _, err := s.svc.Withdraw(ctx, &epochsv1.WithdrawRequest{IdempotencyKey: key(), EnrolmentId: tr.Enrolment.Id}); err != nil {
			t.Fatal(err)
		}
		if _, err := s.svc.Enrol(ctx, &epochsv1.EnrolRequest{IdempotencyKey: key(), OfferingId: limited, AlternativeOfferingId: alt}); err != nil {
			t.Fatal(err)
		}
	}
	_, closes := s.closes()
	if err := s.draw(closes); err != nil {
		t.Fatal(err)
	}
	var loser string
	for _, p := range people {
		if st, _ := s.status(p, limited); st == "WAITLISTED" {
			loser = p
		}
	}
	if loser == "" {
		t.Fatal("nobody was waitlisted")
	}
	var st string
	var trial bool
	if err := s.pool.QueryRow(context.Background(), `
		SELECT en.status, en.trial FROM enrolments en JOIN epoch_plans pl ON pl.plan_id = en.plan_id
		JOIN students s ON s.student_id = pl.student_id WHERE s.user_id = $1::uuid AND en.offering_id = $2::uuid`, loser, alt).Scan(&st, &trial); err != nil {
		t.Fatal(err)
	}
	if st != "CONFIRMED" || trial {
		t.Fatalf("the moved enrolment: status %s, trial %v", st, trial)
	}
	if n := s.count(`SELECT count(*) FROM enrolments WHERE offering_id = $1::uuid AND status = 'CONFIRMED' AND NOT trial`, alt); n != 1 {
		t.Fatalf("%d places taken in the alternative, want 1", n)
	}
}

// A window that an admin closes early, to an instant that has passed, is still drawn by the next job tick.
func TestDrawAfterEarlyClose(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	people := s.students(3)
	limited := s.offer("Töpfern", 2, 4, 4, 1, true)
	for _, p := range people {
		if _, err := s.svc.Enrol(s.as(p), &epochsv1.EnrolRequest{IdempotencyKey: key(), OfferingId: limited}); err != nil {
			t.Fatal(err)
		}
	}
	epoch, closes := s.closes()
	d := mustDates(t, s, epoch)
	if err := catalog.ScheduleDraw(context.Background(), s.pool, s.clock.Now(), epoch, d); err != nil {
		t.Fatal(err)
	}
	// The window now ends yesterday: the old job no longer matches, a new one is due at once.
	d.EnrolLast = s.clock.Now().AddDate(0, 0, -1)
	if _, err := catalog.Update(context.Background(), s.pool, epoch, d, catalog.Override{}); err != nil {
		t.Fatal(err)
	}
	if err := catalog.ScheduleDraw(context.Background(), s.pool, s.clock.Now(), epoch, d); err != nil {
		t.Fatal(err)
	}
	if _, early := d.Window(); !early.Before(s.clock.Now()) || !early.Before(closes) {
		t.Fatal("the window did not move into the past")
	}
	r := jobs.NewRunner(s.pool, s.clock, slog.New(slog.NewTextHandler(io.Discard, nil)))
	r.Register(catalog.JobDraw, s.svc.DrawJob)
	if _, err := r.RunDue(context.Background()); err != nil {
		t.Fatal(err)
	}
	if s.count(`SELECT count(*) FROM draw_runs`) == 0 {
		t.Fatal("no draw ran")
	}
	if n := s.count(`SELECT count(*) FROM enrolments e JOIN module_offerings o USING (offering_id) WHERE e.status = 'REQUESTED' AND o.max_participants IS NOT NULL`); n != 0 {
		t.Fatalf("%d requests left undrawn", n)
	}
}

func mustDates(t *testing.T, s *site, epoch string) catalog.Dates {
	t.Helper()
	e, err := catalog.Get(context.Background(), s.pool, epoch)
	if err != nil {
		t.Fatal(err)
	}
	return e.Dates
}

// REQ-CUST-ACAD-009: the lottery alone orders the requests and the waitlist; the grade of a student gives her no better place.
func TestDraw_noGradeComesFirst(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	users := s.students(5)
	offering := s.offer("Töpfern", 2, 4, 4, 2, true)
	userOf := map[string]string{}
	var students []string
	for _, u := range users {
		if _, err := s.svc.Enrol(s.as(u), &epochsv1.EnrolRequest{IdempotencyKey: key(), OfferingId: offering}); err != nil {
			t.Fatal(err)
		}
		id := s.id(`SELECT student_id::text FROM students WHERE user_id = $1::uuid`, u)
		userOf[id], students = u, append(students, id)
	}
	epoch, closes := s.closes()
	order := plans.Lottery(int64(s.count(`SELECT draw_seed FROM epochs WHERE epoch_id = $1::uuid`, epoch)), offering, students)
	// Whoever the lot puts last is of the highest grade, the others of lower ones.
	for i, id := range order {
		if _, err := s.pool.Exec(context.Background(), `UPDATE student_enrollments SET grade = $2 WHERE student_id = $1::uuid`, id, 7+i); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.draw(closes); err != nil {
		t.Fatal(err)
	}
	for i, id := range order {
		want := "CONFIRMED"
		if i >= 2 {
			want = "WAITLISTED"
		}
		if state, place := s.status(userOf[id], offering); state != want || place != i+1 {
			t.Errorf("student %d of the lottery: %s at %d, want %s", i+1, state, place, want)
		}
	}
}

// UJ-02.E11: the order depends on the seed and on the offering, never on the order the IDs come in.
func TestLottery(t *testing.T) {
	t.Parallel()
	students := []string{
		"0197c4f0-0000-7000-8000-000000000001", "0197c4f0-0000-7000-8000-000000000002", "0197c4f0-0000-7000-8000-000000000003",
		"0197c4f0-0000-7000-8000-000000000004", "0197c4f0-0000-7000-8000-000000000005", "0197c4f0-0000-7000-8000-000000000006",
	}
	offering := "0197c4f0-0000-7000-8000-0000000000a1"
	first := plans.Lottery(42, offering, students)
	reversed := plans.Lottery(42, offering, []string{students[5], students[4], students[3], students[2], students[1], students[0]})
	if !slices.Equal(first, reversed) {
		t.Fatalf("the input order matters: %v %v", first, reversed)
	}
	if slices.Equal(first, plans.Lottery(43, offering, students)) {
		t.Fatal("another seed gives the same order")
	}
	if slices.Equal(first, plans.Lottery(42, "0197c4f0-0000-7000-8000-0000000000a2", students)) {
		t.Fatal("another offering gives the same order")
	}
	if len(students) != 6 || students[0] != "0197c4f0-0000-7000-8000-000000000001" {
		t.Fatal("the input was changed")
	}
}

// The texts of the draw notices: the student herself, a guardian by first name, the coach by full name.
func TestDrawRenderers(t *testing.T) {
	t.Parallel()
	r := plans.DrawRenderers()
	student := func(own, guardian bool) *notify.Student {
		return &notify.Student{FirstName: "Olivia", LastName: "Nyffeler", Sight: authz.StudentSight{Own: own, Guardian: guardian}}
	}
	view := func(kind, outcome string, st *notify.Student) notify.View {
		return notify.View{Kind: kind, Student: st, Params: notify.Params{Before: outcome, After: "Robotik-Labor", Message: "Töpfern"}}
	}
	for _, c := range []struct {
		outcome string
		st      *notify.Student
		want    string
	}{
		{"confirmed", student(true, false), "Du hast bei der Ziehung einen Platz in «Robotik-Labor» bekommen."},
		{"confirmed", student(false, true), "Olivia hat bei der Ziehung"},
		{"waitlisted", student(true, false), "Du bist bei der Ziehung auf der Warteliste von «Robotik-Labor»."},
		{"waitlisted", student(false, false), "Olivia Nyffeler ist bei der Ziehung"},
		{"moved", student(true, false), "stattdessen in «Töpfern» eingeschrieben"},
		{"moved", student(false, true), "Olivia ist bei der Ziehung"},
	} {
		got := r[plans.KindDrawResult].Render(i18n.DeCH, view(plans.KindDrawResult, c.outcome, c.st))
		if !strings.Contains(got.What, c.want) || got.Topic != "Ergebnis der Ziehung" || got.Link != "/plan" {
			t.Errorf("%s: %+v", c.outcome, got)
		}
	}
	if got := r[plans.KindDrawResult].Render(i18n.DeCH, view(plans.KindDrawResult, "other", student(true, false))); got.What != "" {
		t.Errorf("an unknown outcome: %+v", got)
	}
	if got := r[plans.KindDrawResult].Render(i18n.DeCH, view(plans.KindDrawResult, "confirmed", nil)); got.What != "" {
		t.Errorf("no student: %+v", got)
	}
	if got := r[plans.KindDrawUnplaced].Render(i18n.DeCH, view(plans.KindDrawUnplaced, "", student(false, false))); !strings.Contains(got.What, "Olivia Nyffeler hat bei der Ziehung keinen Platz in «Robotik-Labor»") {
		t.Errorf("the coach: %+v", got)
	}
	if got := r[plans.KindDrawUnplaced].Render(i18n.DeCH, view(plans.KindDrawUnplaced, "", nil)); got.What != "" {
		t.Errorf("the coach without a student: %+v", got)
	}
}

// An alternative named before its series was marked whole-year is never confirmed by the draw, so it is never cancelled later as
// PROMOTED and the year is not split (REQ-CUST-ACAD-047).
func TestDraw_wholeYearAlternativeIsNotAMoveTarget(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	people := s.students(2)
	limited := s.offer("Töpfern", 2, 4, 4, 1, true)
	alt := s.offer("Zeichnen", 2, 4, 4, 0, true)
	for _, p := range people {
		if _, err := s.svc.Enrol(s.as(p), &epochsv1.EnrolRequest{IdempotencyKey: key(), OfferingId: limited, AlternativeOfferingId: alt}); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := s.pool.Exec(context.Background(), `
		WITH s AS (INSERT INTO offering_series (module_id, academic_year_id, whole_year, created_at, updated_at)
		           SELECT o.module_id, e.academic_year_id, true, $2, $2 FROM module_offerings o JOIN epochs e USING (epoch_id)
		           WHERE o.offering_id = $1::uuid RETURNING series_id)
		UPDATE module_offerings SET series_id = (SELECT series_id FROM s) WHERE offering_id = $1::uuid`, alt, s.clock.Now()); err != nil {
		t.Fatal(err)
	}
	epoch, closes := s.closes()
	if err := catalog.ScheduleDraw(context.Background(), s.pool, s.clock.Now(), epoch, mustDates(t, s, epoch)); err != nil {
		t.Fatal(err)
	}
	if err := s.draw(closes); err != nil {
		t.Fatal(err)
	}
	if n := s.count(`SELECT count(*) FROM enrolments WHERE offering_id = $1::uuid AND status <> 'CANCELLED'`, alt); n != 0 {
		t.Fatalf("%d enrolments in the whole-year alternative", n)
	}
	if n := s.count(`SELECT count(*) FROM enrolments WHERE offering_id = $1::uuid AND status = 'WAITLISTED'`, limited); n != 1 {
		t.Fatalf("%d waitlisted", n)
	}
}

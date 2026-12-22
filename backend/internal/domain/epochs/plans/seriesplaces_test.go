package plans_test

import (
	"context"
	"slices"
	"testing"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/helios57/schulkern/backend/internal/clock"
	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/jobs"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/catalog"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/offerings"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/plans"
	commonv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/common/v1"
	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
	"github.com/helios57/schulkern/backend/internal/testfx"
)

// placesWorld is the whole-year series *Zeichnen* over Epochs 2-5 with the maximum 2 (set on one offering, written on all), and five
// students with a login of their own who can enrol in it (year planning open on 2026-08-20).
type placesWorld struct {
	*site
	admin    context.Context
	offs     []string // Epochs 2-5
	users    []string
	students []string
}

func newPlacesWorld(t *testing.T) *placesWorld {
	s := newSite(t)
	s.clock.Set(time.Date(2026, 8, 20, 9, 0, 0, 0, clock.Zurich))
	s.yearPlanning(&commonv1.LocalDate{Year: 2026, Month: 8, Day: 17})
	w := &placesWorld{site: s, admin: s.schoolAdmin()}
	for n := 2; n <= 5; n++ {
		w.offs = append(w.offs, s.offerInEpoch(n, "Zeichnen", 2, 3, 3, 0))
	}
	if err := s.wholeSeries(w.offs[0], w.offs[1:]...); err != nil {
		t.Fatal(err)
	}
	w.users = s.students(5)
	for _, u := range w.users {
		w.students = append(w.students, s.id(`SELECT student_id::text FROM students WHERE user_id = $1::uuid`, u))
	}
	return w
}

// setMax enters the maximum in the form of one offering (0 for none).
func (w *placesWorld) setMax(offering string, max int32) error {
	got, err := w.off.GetOffering(w.admin, &epochsv1.GetOfferingRequest{OfferingId: offering})
	if err != nil {
		return err
	}
	f := got.Offering.Fields
	f.MaxParticipants = max
	_, err = w.off.UpdateOffering(w.admin, &epochsv1.UpdateOfferingRequest{IdempotencyKey: key(), OfferingId: offering, Fields: f})
	return err
}

// drawAt runs the draw job of the epoch with the number at the close of its window.
func (w *placesWorld) drawAt(number int) {
	w.t.Helper()
	epoch := w.id(`SELECT epoch_id::text FROM epochs WHERE number = $1`, number)
	e, err := catalog.Get(context.Background(), w.pool, epoch)
	if err != nil {
		w.t.Fatal(err)
	}
	_, closes := e.Window()
	w.clock.Set(closes)
	if err := w.svc.DrawJob(context.Background(), jobs.Job{Payload: jobPayload(w.t, w.site, epoch, closes)}); err != nil {
		w.t.Fatal(err)
	}
}

// states reads the status of the student (a user) in every offering of the series.
func (w *placesWorld) states(user string) []string {
	w.t.Helper()
	var out []string
	for _, o := range w.offs {
		st, _ := w.statusOr(user, o)
		out = append(out, st)
	}
	return out
}

func (w *placesWorld) statusOr(user, offering string) (string, int) {
	var st string
	var pos int
	err := w.pool.QueryRow(context.Background(), `
		SELECT en.status, coalesce(en.draw_position, 0) FROM enrolments en JOIN epoch_plans pl ON pl.plan_id = en.plan_id
		JOIN students s ON s.student_id = pl.student_id WHERE s.user_id = $1::uuid AND en.offering_id = $2::uuid`, user, offering).Scan(&st, &pos)
	if err != nil {
		return "NONE", 0
	}
	return st, pos
}

func all(state string, n int) []string {
	out := make([]string, n)
	for i := range out {
		out[i] = state
	}
	return out
}

// UJ-15.S43 (Go side): the maximum of a whole-year series is written on all its offerings; its enrolments are REQUESTED in every one of them
// until the one draw of the series, which runs at the close of the earliest window still to close, orders them by
// sha256(seed ‖ first offering ‖ student) and confirms or waitlists each student in every offering at once; the draws of the other
// epochs leave the series out.
func TestSeriesDraw(t *testing.T) {
	t.Parallel()
	w := newPlacesWorld(t)
	if err := w.setMax(w.offs[1], 2); err != nil {
		t.Fatal(err)
	}
	if n := w.count(`SELECT count(*) FROM module_offerings WHERE offering_id = ANY($1::uuid[]) AND max_participants = 2`, w.offs); n != 4 {
		t.Fatalf("the maximum on %d offerings", n)
	}
	if w.count(`SELECT count(*) FROM offering_series WHERE max_set_at IS NOT NULL AND settled_at IS NULL`) != 1 {
		t.Fatal("the draw of the series is not due")
	}
	for _, u := range w.users[:3] {
		if _, err := w.enrol(w.as(u), w.offs[0], ""); err != nil {
			t.Fatal(err)
		}
		if got := w.states(u); !slices.Equal(got, all("REQUESTED", 4)) {
			t.Fatalf("before the draw: %v", got)
		}
	}
	// Nobody is promoted and the epoch's own draw leaves the series out when the window closes before the series' one.
	seed := w.id(`SELECT draw_seed::text FROM epochs WHERE number = 2`)
	w.drawAt(2)
	_ = seed
	order := plans.Lottery(w.epochSeed(2), w.offs[0], w.students[:3])
	byStudent := map[string]string{}
	for i, id := range w.students[:3] {
		byStudent[id] = w.users[i]
	}
	if n := w.count(`SELECT count(*) FROM draw_runs WHERE series_id IS NOT NULL AND offering_id = $1::uuid`, w.offs[0]); n != 1 {
		t.Fatalf("draw runs of the series: %d", n)
	}
	if n := w.count(`SELECT count(*) FROM draw_runs`); n != 1 {
		t.Fatalf("draw runs: %d", n)
	}
	for i, st := range order {
		want := "CONFIRMED"
		if i >= 2 {
			want = "WAITLISTED"
		}
		got := w.states(byStudent[st])
		if !slices.Equal(got, all(want, 4)) {
			t.Fatalf("student %d of the order: %v, want %s in every offering", i, got, want)
		}
		_, pos := w.statusOr(byStudent[st], w.offs[3])
		_, first := w.statusOr(byStudent[st], w.offs[0])
		if pos != i+1 || first != i+1 {
			t.Errorf("student %d has the positions %d and %d", i, first, pos)
		}
	}
	// One result notice per family, one for the coach of the waitlisted student.
	for _, st := range order {
		if n := w.count(`SELECT count(*) FROM notifications WHERE kind = $1 AND subject_id = $2::uuid`, plans.KindDrawResult, st); n < 1 {
			t.Errorf("no result for %s", st)
		}
		if n := w.count(`SELECT count(*) FROM notifications WHERE kind = $1 AND subject_id = $2::uuid AND user_id IN (SELECT user_id FROM students WHERE student_id = $2::uuid)`,
			plans.KindDrawResult, st); n != 1 {
			t.Errorf("the student %s was told %d times", st, n)
		}
	}
	if n := w.count(`SELECT count(*) FROM notifications WHERE kind = $1 AND subject_id = $2::uuid`, plans.KindDrawUnplaced, order[2]); n != 1 {
		t.Errorf("the coach was told %d times", n)
	}
	if w.count(`SELECT count(*) FROM offering_series WHERE settled_at IS NOT NULL`) != 1 {
		t.Fatal("the series is not settled")
	}
	notices := w.count(`SELECT count(*) FROM notifications WHERE kind = $1`, plans.KindDrawResult)
	// The draw of Epoch 3 leaves the series out: no second run, no change, no notice.
	w.drawAt(3)
	if w.count(`SELECT count(*) FROM draw_runs`) != 1 || w.count(`SELECT count(*) FROM notifications WHERE kind = $1`, plans.KindDrawResult) != notices {
		t.Fatal("the epoch draw touched the series")
	}
	// The roster reads the draw of the series in every offering, and the plan marks the enrolment as drawn.
	roster, err := plans.NewAdminService(w.svc).GetOfferingEnrolments(w.admin, &epochsv1.GetOfferingEnrolmentsRequest{OfferingId: w.offs[2]})
	if err != nil || roster.DrawResult == nil || roster.DrawResult.Confirmed != 2 || roster.DrawResult.Waitlisted != 1 || len(roster.Participants) != 2 || len(roster.Waitlist) != 1 {
		t.Fatalf("the roster: %v %v", roster, err)
	}
	if roster.DrawSeed != w.epochSeed(2) {
		t.Errorf("the seed of the roster: %d", roster.DrawSeed)
	}
	if roster.Participants[0].MovedTo != "" || !roster.Participants[0].Drawn {
		t.Errorf("a participant of the series: %v", roster.Participants[0])
	}
	plan, err := w.svc.GetPlan(w.as(byStudent[order[0]]), &epochsv1.GetPlanRequest{EpochId: w.id(`SELECT epoch_id::text FROM epochs WHERE number = 3`)})
	if err != nil || len(plan.Plan.Enrolments) != 1 || !plan.Plan.Enrolments[0].Drawn || plan.Plan.Enrolments[0].MovedByDraw {
		t.Fatalf("the plan: %v %v", plan.GetPlan(), err)
	}
	counts, err := w.off.GetOffering(w.admin, &epochsv1.GetOfferingRequest{OfferingId: w.offs[3]})
	if err != nil {
		t.Fatal(err)
	}
	if err := offerings.FillCounts(context.Background(), w.pool, w.clock.Now(), []*epochsv1.Offering{counts.Offering}); err != nil {
		t.Fatal(err)
	}
	if !counts.Offering.Drawn || !counts.Offering.Lottery || counts.Offering.Enrolled != 2 || counts.Offering.Waitlisted != 1 {
		t.Fatalf("the counts: %v", counts.GetOffering())
	}
}

func (s *site) epochSeed(number int) int64 {
	s.t.Helper()
	var seed int64
	if err := s.pool.QueryRow(context.Background(), `SELECT draw_seed FROM epochs WHERE number = $1`, number).Scan(&seed); err != nil {
		s.t.Fatal(err)
	}
	return seed
}

// UJ-14.E28 (Go side): after the draw the series' places are settled: an enrolment takes a free place in all offerings or waits at the end of
// the series' waitlist; the waitlist moves up only when every offering has a free place for the first student whose enrolment is not
// pending; a place freed in one epoch only stays free for that epoch.
func TestSeriesPlaces(t *testing.T) {
	t.Parallel()
	w := newPlacesWorld(t)
	if err := w.setMax(w.offs[1], 2); err != nil {
		t.Fatal(err)
	}
	for _, u := range w.users[:3] {
		if _, err := w.enrol(w.as(u), w.offs[0], ""); err != nil {
			t.Fatal(err)
		}
	}
	w.drawAt(2)
	order := plans.Lottery(w.epochSeed(2), w.offs[0], w.students[:3])
	user := func(student string) string { return w.users[slices.Index(w.students, student)] }
	last := user(order[2])
	// The fourth student enrols after the window of Epoch 2 closed: Epoch 2 waits as PENDING, the others behind the waitlisted one.
	w.clock.Set(time.Date(2026, 10, 20, 9, 0, 0, 0, clock.Zurich))
	late := w.users[3]
	if _, err := w.enrol(w.as(late), w.offs[1], ""); err != nil {
		t.Fatal(err)
	}
	if got := w.states(late); !slices.Equal(got, []string{"PENDING", "WAITLISTED", "WAITLISTED", "WAITLISTED"}) {
		t.Fatalf("the late enrolment: %v", got)
	}
	if _, pos := w.statusOr(late, w.offs[2]); pos != 4 {
		t.Errorf("the place on the waitlist: %d", pos)
	}
	// The maximum 3: the first waitlisted student moves up in every offering (told once), the pending one stays.
	if err := w.setMax(w.offs[2], 3); err != nil {
		t.Fatal(err)
	}
	if n := w.count(`SELECT count(*) FROM module_offerings WHERE offering_id = ANY($1::uuid[]) AND max_participants = 3`, w.offs); n != 4 {
		t.Fatalf("the maximum on %d offerings", n)
	}
	if got := w.states(last); !slices.Equal(got, all("CONFIRMED", 4)) {
		t.Fatalf("promoted: %v", got)
	}
	if got := w.states(late); !slices.Equal(got, []string{"PENDING", "WAITLISTED", "WAITLISTED", "WAITLISTED"}) {
		t.Fatalf("the late student after the first raise: %v", got)
	}
	if n := w.count(`SELECT count(*) FROM notifications WHERE kind = $1 AND subject_id = (SELECT student_id FROM students WHERE user_id = $2::uuid)`, plans.KindPromoted, last); n < 1 {
		t.Error("nobody was told about the promotion")
	}
	// The maximum 4: the skipped student with the pending Epoch 2 stays on the waitlist until it is decided.
	if err := w.setMax(w.offs[0], 4); err != nil {
		t.Fatal(err)
	}
	if got := w.states(late); !slices.Equal(got, []string{"PENDING", "WAITLISTED", "WAITLISTED", "WAITLISTED"}) {
		t.Fatalf("a pending student is skipped: %v", got)
	}
	// The coach accepts Epoch 2: she takes the free place in all four.
	pending := w.id(`SELECT en.enrolment_id::text FROM enrolments en JOIN epoch_plans p USING (plan_id) JOIN students s ON s.student_id = p.student_id
		WHERE s.user_id = $1::uuid AND en.offering_id = $2::uuid`, late, w.offs[0])
	teacher := w.id(`SELECT owner_user_id::text FROM modules WHERE title = 'Zeichnen'`)
	if _, err := w.svc.DecideEnrolment(w.as(teacher), &epochsv1.DecideEnrolmentRequest{IdempotencyKey: key(), EnrolmentId: pending, Accept: true}); err != nil {
		t.Fatal(err)
	}
	if got := w.states(late); !slices.Equal(got, all("CONFIRMED", 4)) {
		t.Fatalf("accepted: %v", got)
	}
	// The coach enters the fifth student and accepts in the same step: all four places are taken, so she waits in all four.
	coach := w.as(w.id(`SELECT coalesce(se.coach_user_id, c.class_teacher_user_id)::text FROM student_enrollments se JOIN classes c USING (class_id) WHERE se.student_id = $1::uuid`, w.students[4]))
	for _, o := range w.offs[:1] {
		if _, err := w.svc.Enrol(coach, &epochsv1.EnrolRequest{IdempotencyKey: key(), OfferingId: o, StudentId: w.students[4]}); err != nil {
			t.Fatal(err)
		}
	}
	if got := w.states(w.users[4]); !slices.Equal(got, all("WAITLISTED", 4)) {
		t.Fatalf("on behalf: %v", got)
	}
	_, p0 := w.statusOr(w.users[4], w.offs[0])
	_, p3 := w.statusOr(w.users[4], w.offs[3])
	if p0 == 0 || p0 != p3 {
		t.Errorf("one place on the waitlist for every offering: %d %d", p0, p3)
	}
	// One epoch only: the coach removes a confirmed student from Epoch 4. Its place stays free for that epoch, so nobody moves up.
	gone := w.users[slices.Index(w.students, order[0])]
	coachID := w.id(`SELECT coalesce(se.coach_user_id, c.class_teacher_user_id)::text FROM student_enrollments se JOIN classes c USING (class_id) WHERE se.student_id = $1::uuid`, order[0])
	foreign := w.as(w.id(`SELECT user_id::text FROM users WHERE roles & $1 <> 0 AND roles & $2 = 0 AND user_id NOT IN ($3::uuid, $4::uuid) ORDER BY user_id LIMIT 1`,
		int32(authz.RoleTeacher), int32(authz.RoleSchoolAdmin), teacher, coachID))
	if _, err := w.svc.RemoveFromSeries(foreign, &epochsv1.RemoveFromSeriesRequest{IdempotencyKey: key(), StudentId: order[0], OfferingId: w.offs[0],
		FromEpochNumber: 4, OnlyThisEpoch: true, Reason: "Klassenlager"}); code(err) != codes.PermissionDenied {
		t.Fatalf("a foreign teacher: %v", err)
	}
	ownCoach := w.as(w.id(`SELECT coalesce(se.coach_user_id, c.class_teacher_user_id)::text FROM student_enrollments se JOIN classes c USING (class_id) WHERE se.student_id = $1::uuid`, order[0]))
	done, err := w.svc.RemoveFromSeries(ownCoach, &epochsv1.RemoveFromSeriesRequest{IdempotencyKey: key(), StudentId: order[0], OfferingId: w.offs[0],
		FromEpochNumber: 4, OnlyThisEpoch: true, Reason: "Klassenlager"})
	if err != nil || !slices.Equal(done.EpochNumbers, []int32{4}) {
		t.Fatalf("one epoch: %v %v", done, err)
	}
	if got := w.states(gone); !slices.Equal(got, []string{"CONFIRMED", "CONFIRMED", "CANCELLED", "CONFIRMED"}) {
		t.Fatalf("after the removal of one epoch: %v", got)
	}
	if got := w.states(w.users[4]); !slices.Equal(got, all("WAITLISTED", 4)) {
		t.Fatalf("the waitlist after a place freed in one epoch: %v", got)
	}
	if n := w.count(`SELECT count(*) FROM notifications WHERE kind = $1 AND subject_id = $2::uuid`, plans.KindSeriesEpochRemoved, order[0]); n < 2 {
		t.Errorf("the removal told %d people", n)
	}
	if n := w.count(`SELECT count(*) FROM notifications WHERE kind = $1`, plans.KindSeriesRemoved); n != 0 {
		t.Errorf("the notice of a removal from an epoch on was sent %d times", n)
	}
	// Her place in the other epochs is still hers; removing her from the rest frees every place of hers, and the waitlist moves up.
	if _, err := w.svc.RemoveFromSeries(ownCoach, &epochsv1.RemoveFromSeriesRequest{IdempotencyKey: key(), StudentId: order[0], OfferingId: w.offs[0],
		FromEpochNumber: 2, Reason: "Umzug"}); err != nil {
		t.Fatal(err)
	}
	if got := w.states(w.users[4]); !slices.Equal(got, all("CONFIRMED", 4)) {
		t.Fatalf("after every place of one student is free: %v", got)
	}
	// The school admin removes from one epoch too; the secretary, a student and a guardian may not.
	kept := order[1] // the lottery order differs from run to run: her enrolments are still in place
	secretary := w.as(w.id(`SELECT user_id::text FROM users WHERE roles & $1 <> 0 AND roles & $2 = 0 ORDER BY user_id LIMIT 1`, int32(authz.RoleSecretary), int32(authz.RoleSchoolAdmin)))
	removeOne := func(ctx context.Context, student string) error {
		_, err := w.svc.RemoveFromSeries(ctx, &epochsv1.RemoveFromSeriesRequest{IdempotencyKey: key(), StudentId: student, OfferingId: w.offs[0],
			FromEpochNumber: 5, OnlyThisEpoch: true, Reason: "Lager"})
		return err
	}
	for who, ctx := range map[string]context.Context{"secretary": secretary, "student": w.as(user(kept)), "guardian": w.as(w.guardianOf(kept))} {
		if err := removeOne(ctx, kept); code(err) != codes.PermissionDenied {
			t.Errorf("%s: %v", who, err)
		}
	}
	if err := removeOne(w.admin, kept); err != nil {
		t.Fatalf("the school admin: %v", err)
	}
	// No path puts a student into one epoch only: the office's over-the-maximum and waitlist calls are refused.
	office := plans.NewAdminService(w.svc)
	if _, err := office.EnrolOverMaximum(w.admin, &epochsv1.EnrolOverMaximumRequest{IdempotencyKey: key(), OfferingId: w.offs[2], StudentId: w.students[2], Reason: "x"}); msg(err) != plans.ReasonSeriesWholeYear {
		t.Errorf("over the maximum: %v", err)
	}
	if _, err := office.AddToWaitlist(w.admin, &epochsv1.AddToWaitlistRequest{IdempotencyKey: key(), OfferingId: w.offs[2], StudentId: w.students[2]}); msg(err) != plans.ReasonSeriesWholeYear {
		t.Errorf("waitlist: %v", err)
	}
	_ = authz.RoleTeacher
}

// holdSeries locks every offering of the series, as the first step of a series command does, and gives the locks back with release:
// the commands started meanwhile wait for them, and the test sees them wait (waitingCommands), so the order is decided by the locks
// and never by the scheduler or the time.
func (w *placesWorld) holdSeries() (release func()) {
	w.t.Helper()
	tx, err := w.pool.Begin(context.Background())
	if err != nil {
		w.t.Fatal(err)
	}
	if _, err := tx.Exec(context.Background(), `SELECT 1 FROM module_offerings WHERE offering_id = ANY($1::uuid[]) ORDER BY offering_id FOR UPDATE`, w.offs); err != nil {
		w.t.Fatal(err)
	}
	return func() {
		if err := tx.Commit(context.Background()); err != nil {
			w.t.Fatal(err)
		}
	}
}

// waitingCommands waits until n transactions wait for a lock.
func (w *placesWorld) waitingCommands(n int) {
	w.t.Helper()
	testfx.Eventually(w.t, "the commands wait for the series", func() bool {
		return w.count(`SELECT count(*) FROM pg_stat_activity WHERE datname = current_database() AND wait_event_type = 'Lock'`) == n
	})
}

// seriesInvariant fails when a student holds different states in the offerings of the series, or an offering holds more confirmed
// students than its maximum.
func (w *placesWorld) seriesInvariant(max int) {
	w.t.Helper()
	for _, u := range w.users {
		got := w.states(u)
		for _, st := range got[1:] {
			if st != got[0] && got[0] != "PENDING" && got[0] != "NONE" {
				w.t.Errorf("one student, different states in the series: %v", got)
				break
			}
		}
	}
	for _, o := range w.offs {
		if n := w.count(`SELECT count(*) FROM enrolments WHERE offering_id = $1::uuid AND status = 'CONFIRMED' AND NOT trial`, o); n > max {
			w.t.Errorf("%d confirmed students over the maximum %d", n, max)
		}
	}
}

// UJ-14.E28 (Go side, concurrency): two accepts of pending enrolments that compete for the one free place of a whole-year series, and
// a maximum change racing the draw job of the series, never deadlock, never put a student over the maximum and leave every student
// in the same state in every offering. The two accepts meet at the offerings' locks, so they prove the outcome, not the lock of the
// series that DecideEnrolment takes before. Not parallel: catalog.RetryCount counts for the whole process.
func TestSeriesPlaces_concurrent(t *testing.T) {
	t.Run("two accepts for one place", func(t *testing.T) {
		w := newPlacesWorld(t)
		if err := w.setMax(w.offs[1], 2); err != nil {
			t.Fatal(err)
		}
		for _, u := range w.users[:2] {
			if _, err := w.enrol(w.as(u), w.offs[0], ""); err != nil {
				t.Fatal(err)
			}
		}
		w.drawAt(2)
		// Both late students are pending in Epoch 2 and wait behind the maximum in the others; one place becomes free.
		w.clock.Set(time.Date(2026, 10, 20, 9, 0, 0, 0, clock.Zurich))
		for _, u := range w.users[2:4] {
			if _, err := w.enrol(w.as(u), w.offs[1], ""); err != nil {
				t.Fatal(err)
			}
		}
		if err := w.setMax(w.offs[0], 3); err != nil {
			t.Fatal(err)
		}
		teacher := w.as(w.id(`SELECT owner_user_id::text FROM modules WHERE title = 'Zeichnen'`))
		var ids []string
		for _, u := range w.users[2:4] {
			ids = append(ids, w.id(`SELECT en.enrolment_id::text FROM enrolments en JOIN epoch_plans p USING (plan_id) JOIN students s ON s.student_id = p.student_id
				WHERE s.user_id = $1::uuid AND en.offering_id = $2::uuid AND en.status = 'PENDING'`, u, w.offs[0]))
		}
		errs := make(chan error, len(ids))
		retries := catalog.RetryCount()
		release := w.holdSeries()
		for _, id := range ids {
			go func() {
				_, err := w.svc.DecideEnrolment(teacher, &epochsv1.DecideEnrolmentRequest{IdempotencyKey: key(), EnrolmentId: id, Accept: true})
				errs <- err
			}()
		}
		// Both accepts wait for the series, then run against each other: the one place goes to one of them.
		w.waitingCommands(len(ids))
		release()
		for range ids {
			if err := <-errs; err != nil {
				t.Fatal(err)
			}
		}
		if n := catalog.RetryCount() - retries; n != 0 {
			t.Errorf("%d transactions were run again: a deadlock was hidden by a retry", n)
		}
		w.seriesInvariant(3)
		confirmed := 0
		for _, u := range w.users[2:4] {
			switch got := w.states(u); {
			case slices.Equal(got, all("CONFIRMED", 4)):
				confirmed++
			case slices.Equal(got, all("WAITLISTED", 4)):
			default:
				t.Errorf("a student after the race: %v", got)
			}
		}
		if confirmed != 1 {
			t.Errorf("%d of two students got the one place", confirmed)
		}
	})
	t.Run("a maximum change and the draw job", func(t *testing.T) {
		w := newPlacesWorld(t)
		if err := w.setMax(w.offs[1], 2); err != nil {
			t.Fatal(err)
		}
		for _, u := range w.users[:4] {
			if _, err := w.enrol(w.as(u), w.offs[0], ""); err != nil {
				t.Fatal(err)
			}
		}
		epoch := w.id(`SELECT epoch_id::text FROM epochs WHERE number = 2`)
		e, err := catalog.Get(context.Background(), w.pool, epoch)
		if err != nil {
			t.Fatal(err)
		}
		_, closes := e.Window()
		w.clock.Set(closes)
		errs := make(chan error, 2)
		retries := catalog.RetryCount()
		release := w.holdSeries()
		go func() {
			errs <- w.svc.DrawJob(context.Background(), jobs.Job{Payload: jobPayload(w.t, w.site, epoch, closes)})
		}()
		go func() { errs <- w.setMax(w.offs[2], 3) }()
		w.waitingCommands(2)
		release()
		for range 2 {
			if err := <-errs; err != nil {
				t.Fatal(err)
			}
		}
		if n := catalog.RetryCount() - retries; n != 0 {
			t.Errorf("%d transactions were run again: a deadlock was hidden by a retry", n)
		}
		w.seriesInvariant(3)
		if w.count(`SELECT count(*) FROM offering_series WHERE settled_at IS NOT NULL`) != 1 {
			t.Error("the series is not settled")
		}
	})
}

// UJ-14.S30, UJ-14.E28 (Go side): a student whose series enrolments all wait as PENDING is left out of the waitlist promotion at every
// maximum, also without one, and does not join an offering that joins the series before her enrolment is accepted.
func TestSeriesPlaces_pendingStudent(t *testing.T) {
	t.Parallel()
	w := newPlacesWorld(t)
	if err := w.setMax(w.offs[1], 2); err != nil {
		t.Fatal(err)
	}
	for _, u := range w.users[:3] {
		if _, err := w.enrol(w.as(u), w.offs[0], ""); err != nil {
			t.Fatal(err)
		}
	}
	w.drawAt(2)
	w.clock.Set(time.Date(2026, 10, 20, 9, 0, 0, 0, clock.Zurich))
	late := w.users[3]
	if _, err := w.enrol(w.as(late), w.offs[1], ""); err != nil {
		t.Fatal(err)
	}
	if got := w.states(late); got[0] != "PENDING" || got[1] != "WAITLISTED" {
		t.Fatalf("the late enrolment: %v", got)
	}
	// Taking the maximum away confirms everyone on the waitlist, but not the student with a pending enrolment.
	if err := w.setMax(w.offs[0], 0); err != nil {
		t.Fatal(err)
	}
	if got := w.states(late); !slices.Equal(got, []string{"PENDING", "WAITLISTED", "WAITLISTED", "WAITLISTED"}) {
		t.Fatalf("a pending student without a maximum: %v", got)
	}
	for _, u := range w.users[:3] {
		if got := w.states(u); !slices.Equal(got, all("CONFIRMED", 4)) {
			t.Fatalf("the others without a maximum: %v", got)
		}
	}
}

// UJ-14.S30 (Go side): a student whose series enrolments all wait as PENDING does not join an offering that joins the series; she joins
// it when her enrolment is accepted.
func TestSeriesJoin_pendingStudentStaysOut(t *testing.T) {
	t.Parallel()
	w := newPlacesWorld(t)
	if err := w.save(true, w.offs[0], w.offs[1]); err != nil {
		t.Fatal(err)
	}
	epoch := w.id(`SELECT epoch_id::text FROM epochs WHERE number = 3`)
	e, err := catalog.Get(context.Background(), w.pool, epoch)
	if err != nil {
		t.Fatal(err)
	}
	_, closes := e.Window()
	w.clock.Set(closes.Add(time.Hour))
	u := w.users[0]
	if _, err := w.enrol(w.as(u), w.offs[0], ""); err != nil {
		t.Fatal(err)
	}
	if got := w.states(u); !slices.Equal(got, []string{"PENDING", "PENDING", "NONE", "NONE"}) {
		t.Fatalf("her enrolments: %v", got)
	}
	if err := w.save(true, w.offs[0], w.offs[1], w.offs[2]); err != nil {
		t.Fatal(err)
	}
	if got := w.states(u); !slices.Equal(got, []string{"PENDING", "PENDING", "NONE", "NONE"}) {
		t.Fatalf("she joined the new offering while pending: %v", got)
	}
}

// UJ-14.E27, UJ-14.E28 (Go side): when an offering leaves a whole-year series that stays whole-year, the waitlist of the shorter series
// moves up if the epoch that left was the only one without a free place.
func TestSeriesPlaces_promotionAfterAnOfferingLeft(t *testing.T) {
	t.Parallel()
	w := newPlacesWorld(t)
	if err := w.setMax(w.offs[1], 2); err != nil {
		t.Fatal(err)
	}
	for _, u := range w.users[:3] {
		if _, err := w.enrol(w.as(u), w.offs[0], ""); err != nil {
			t.Fatal(err)
		}
	}
	w.drawAt(2)
	order := plans.Lottery(w.epochSeed(2), w.offs[0], w.students[:3])
	user := func(student string) string { return w.users[slices.Index(w.students, student)] }
	waiting, holder := user(order[2]), order[0]
	if got := w.states(waiting); !slices.Equal(got, all("WAITLISTED", 4)) {
		t.Fatalf("the waitlist after the draw: %v", got)
	}
	// One confirmed student leaves from Epoch 3 on: Epochs 3-5 have a free place, Epoch 2 does not, so nobody moves up yet.
	if _, err := w.svc.RemoveFromSeries(w.as(w.coachOf(holder)), &epochsv1.RemoveFromSeriesRequest{IdempotencyKey: key(), StudentId: holder,
		OfferingId: w.offs[0], FromEpochNumber: 3, Reason: "Umzug"}); err != nil {
		t.Fatal(err)
	}
	if got := w.states(waiting); !slices.Equal(got, all("WAITLISTED", 4)) {
		t.Fatalf("a place free in three of four epochs: %v", got)
	}
	// Epoch 2 leaves the series: the shorter series has a free place in every epoch, and the first waitlisted student moves up in it.
	if err := w.save(true, w.offs[1], w.offs[2], w.offs[3]); err != nil {
		t.Fatal(err)
	}
	if got := w.states(waiting); !slices.Equal(got, []string{"WAITLISTED", "CONFIRMED", "CONFIRMED", "CONFIRMED"}) {
		t.Fatalf("after Epoch 2 left: %v", got)
	}
}

// UJ-14.E28 (Go side, concurrency): a student enrols in a whole-year series while a teacher takes the mark *Nur für alle Epochen*
// away. She read the mark before and waits for the offerings, so she is told to read again (ABORTED "series_changed") and nothing is
// written; asked again she enrols.
func TestEnrolSeries_theMarkChangesMeanwhile(t *testing.T) {
	t.Parallel()
	w := newPlacesWorld(t)
	student := w.as(w.users[0])
	ctx := context.Background()
	tx, err := w.pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx)
	for _, sql := range []string{
		`SELECT 1 FROM module_offerings WHERE offering_id = ANY($1::uuid[]) ORDER BY offering_id FOR UPDATE`,
		`UPDATE offering_series SET whole_year = false WHERE series_id IN (SELECT series_id FROM module_offerings WHERE offering_id = ANY($1::uuid[]))`,
	} {
		if _, err := tx.Exec(ctx, sql, w.offs); err != nil {
			t.Fatal(err)
		}
	}
	done := make(chan error, 1)
	go func() {
		_, err := w.enrolSeries(student, w.offs[0], 1, "")
		done <- err
	}()
	w.waitingCommands(1)
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	if err := <-done; code(err) != codes.Aborted || status.Convert(err).Message() != "series_changed" {
		t.Fatalf("the mark changed meanwhile: %v", err)
	}
	if n := w.count(`SELECT count(*) FROM enrolments`); n != 0 {
		t.Fatalf("the refused command left %d enrolments", n)
	}
	if _, err := w.enrolSeries(student, w.offs[0], 1, ""); err != nil {
		t.Fatalf("asked again: %v", err)
	}
}

package people_test

import (
	"context"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
	"uuid"

	"google.golang.org/grpc/codes"

	"github.com/helios57/schulkern/backend/internal/core/jobs"
	"github.com/helios57/schulkern/backend/internal/core/notify"
	"github.com/helios57/schulkern/backend/internal/core/people"
	corev1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/core/v1"
)

// A coach changed in the row of the coach list (REQ-CUST-GOV-065; UJ-17.S128, E129): undone within a minute, told after it.

type rowSite struct {
	*site
	runner                       *jobs.Runner
	leo, lukas, petra, miriam    string
	office, admin                context.Context
	lukasName, petraName, miName string
}

func newKey() string { return uuid.New().String() }

func newRowSite(t *testing.T) *rowSite {
	t.Helper()
	s := &rowSite{site: newSite(t), lukasName: "Lukas Meier", petraName: "Petra Lang", miName: "Miriam Hofer"}
	s.runner = jobs.NewRunner(s.pool, s.clock, quietLog())
	s.svc.Attach(nil, s.runner, nil)
	s.leo = s.student("Leo", "Keller")
	s.lukas, s.petra, s.miriam = s.user("Lukas", "Meier"), s.user("Petra", "Lang"), s.user("Miriam", "Hofer")
	s.office, s.admin = s.as("UP-12"), s.as("UP-09")
	return s
}

// move changes Leo's coach in his row.
func (s *rowSite) move(ctx context.Context, coach, message string) *corev1.MoveCoacheesResponse {
	s.t.Helper()
	got, err := s.svc.MoveCoachees(ctx, &corev1.MoveCoacheesRequest{IdempotencyKey: newKey(), StudentIds: []string{s.leo}, CoachUserId: coach, Message: message, Undoable: true})
	if err != nil || got.MoveId == "" || !got.UndoUntil.AsTime().Equal(s.clock.Now().Add(people.CoachUndo)) {
		s.t.Fatalf("the change in the row: %v %v", got, err)
	}
	return got
}

func (s *rowSite) undo(ctx context.Context, move, coach string) error {
	_, err := s.svc.UndoCoachMove(ctx, &corev1.UndoCoachMoveRequest{IdempotencyKey: newKey(), StudentId: s.leo, MoveId: move, CoachUserId: coach})
	return err
}

// later lets the time pass and runs the jobs that are due.
func (s *rowSite) later(d time.Duration) {
	s.t.Helper()
	s.clock.Advance(d)
	if _, err := s.runner.RunDue(context.Background()); err != nil {
		s.t.Fatal(err)
	}
}

// told is what the notices of a changed coach say, each once per person: "before → after: message (n)".
func (s *rowSite) told() []string {
	s.t.Helper()
	rows, err := s.pool.Query(context.Background(), `SELECT payload, count(*), count(DISTINCT user_id) FROM notifications WHERE kind = $1 GROUP BY payload ORDER BY min(created_at)`, notify.KindCoachChanged)
	if err != nil {
		s.t.Fatal(err)
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var payload []byte
		var n, persons int
		if err := rows.Scan(&payload, &n, &persons); err != nil {
			s.t.Fatal(err)
		}
		p, err := notify.ParseParams(payload)
		if err != nil || n != persons {
			s.t.Fatalf("%d notices for %d persons, %v", n, persons, err)
		}
		out = append(out, p.Before+" → "+p.After+": "+p.Message)
	}
	return out
}

func (s *rowSite) coach() string { return s.person(s.leo).GetCoachName() }

func (s *rowSite) jobsLeft() int {
	return s.count(`SELECT count(*) FROM background_jobs WHERE kind = $1 AND status NOT IN ('DONE', 'DEAD')`, people.JobCoachNotices)
}

func TestMoveCoach_undone(t *testing.T) {
	s := newRowSite(t)
	first := s.move(s.office, s.miriam, "ein Versehen")
	if s.coach() != s.miName || len(s.told()) != 0 {
		t.Fatalf("after the change: %s, %v", s.coach(), s.told())
	}
	if err := s.undo(s.office, first.MoveId, s.miriam); err != nil {
		t.Fatal(err)
	}
	// As she was: her class teacher again, not an assignment of her own to the same person.
	if p := s.person(s.leo); p.GetCoachName() != s.lukasName || !p.GetCoachIsClassTeacher() ||
		s.count(`SELECT count(*) FROM student_enrollments WHERE student_id = $1::uuid AND coach_user_id IS NOT NULL`, s.leo) != 0 {
		t.Fatalf("undone: %v", p)
	}
	s.later(2 * people.CoachUndo)
	if got := s.told(); len(got) != 0 {
		t.Errorf("told of a change that was undone: %v", got)
	}
	// Both are in the trail; the child's page has no history, because nobody else was her coach at the end of the day.
	if n := s.count(`SELECT count(*) FROM admin_audit_log WHERE action = 'COACH_CHANGED' AND subject_id = $1::uuid`, s.leo); n != 2 {
		t.Errorf("%d audit rows", n)
	}
	if h := s.person(s.leo).GetCoachHistory(); len(h) != 0 {
		t.Errorf("the history: %v", h)
	}
	if err := s.undo(s.office, first.MoveId, s.miriam); code(err) != codes.FailedPrecondition || !strings.Contains(err.Error(), "moved_again") {
		t.Errorf("undone twice: %v", err)
	}
}

func TestMoveCoach_toldOnceAfterTheMinute(t *testing.T) {
	s := newRowSite(t)
	s.move(s.office, s.miriam, "")
	s.later(30 * time.Second)
	second := s.move(s.office, s.petra, "Ab heute bei Petra.")
	s.later(59 * time.Second)
	if got := s.told(); len(got) != 0 {
		t.Fatalf("told within the minute: %v", got)
	}
	s.later(time.Second)
	if got := s.told(); !slices.Equal(got, []string{"Lukas Meier → Petra Lang: Ab heute bei Petra."}) {
		t.Fatalf("told: %v", got)
	}
	// The same people as from the person page: the family, both coaches; nobody who was a coach for half a minute.
	got := s.notices(notify.KindCoachChanged)
	for i, x := range got {
		got[i] = strings.TrimSuffix(x, ": "+notify.KindCoachChanged)
	}
	if slices.Contains(got, s.miName) || !slices.Contains(got, s.lukasName) || !slices.Contains(got, s.petraName) || !slices.Contains(got, "Mirjam Keller") {
		t.Errorf("who is told: %v", got)
	}
	if n := s.jobsLeft(); n != 0 || s.count(`SELECT count(*) FROM coach_moves`) != 0 {
		t.Errorf("%d jobs are left", n)
	}
	if err := s.undo(s.office, second.MoveId, s.petra); code(err) != codes.FailedPrecondition || !strings.Contains(err.Error(), "undo_over") {
		t.Errorf("undone too late: %v", err)
	}
	// The child's page: Lukas first, then Petra from today on, and who changed it.
	h := s.person(s.leo).GetCoachHistory()
	if len(h) != 2 || h[0].Name != s.petraName || h[0].ActorName != "Andrea Brunner" || h[0].From.GetDay() != 11 || h[1].Name != s.lukasName || h[1].From != nil {
		t.Errorf("the history: %v", h)
	}
}

func TestMoveCoach_backToTheFirst(t *testing.T) {
	s := newRowSite(t)
	s.move(s.office, s.miriam, "")
	s.move(s.office, s.lukas, "")
	s.later(2 * people.CoachUndo)
	if got := s.told(); len(got) != 0 {
		t.Errorf("the first coach again is no change: %v", got)
	}
	// An undo of the second change leaves the first one, which is told a minute later.
	s.move(s.office, s.miriam, "")
	last := s.move(s.office, s.petra, "")
	if err := s.undo(s.office, last.MoveId, s.petra); err != nil || s.coach() != s.miName {
		t.Fatalf("%v, %s", err, s.coach())
	}
	s.later(2 * people.CoachUndo)
	if got := s.told(); !slices.Equal(got, []string{"Lukas Meier → Miriam Hofer: "}) {
		t.Errorf("told: %v", got)
	}
}

func TestMoveCoach_bySomebodyElse(t *testing.T) {
	s := newRowSite(t)
	first := s.move(s.office, s.miriam, "")
	// On the person page the notices go at once, from the coach the family knows of.
	if _, err := s.svc.MoveCoachees(s.admin, &corev1.MoveCoacheesRequest{IdempotencyKey: newKey(), StudentIds: []string{s.leo}, CoachUserId: s.petra}); err != nil {
		t.Fatal(err)
	}
	if err := s.undo(s.office, first.MoveId, s.miriam); code(err) != codes.FailedPrecondition || !strings.Contains(err.Error(), "moved_again") || s.coach() != s.petraName {
		t.Errorf("undone after another change: %v, %s", err, s.coach())
	}
	s.later(2 * people.CoachUndo)
	if got := s.told(); !slices.Equal(got, []string{"Lukas Meier → Petra Lang: "}) {
		t.Errorf("told: %v", got)
	}
}

// Leo leaves within the minute: nobody is told of a coach he does not have any more.
func TestMoveCoach_leftWithinTheMinute(t *testing.T) {
	s := newRowSite(t)
	m := s.move(s.office, s.miriam, "")
	s.exec(`UPDATE student_enrollments SET active_period = daterange(lower(active_period), '2027-01-11') WHERE student_id = $1::uuid`, s.leo)
	if err := s.undo(s.office, m.MoveId, s.miriam); code(err) != codes.NotFound {
		t.Errorf("undone for somebody who left: %v", err)
	}
	s.later(2 * people.CoachUndo)
	if got := s.told(); len(got) != 0 || s.jobsLeft() != 0 {
		t.Errorf("told: %v, %d jobs", got, s.jobsLeft())
	}
}

func TestMoveCoach_refusals(t *testing.T) {
	s := newRowSite(t)
	_, err := s.svc.MoveCoachees(s.office, &corev1.MoveCoacheesRequest{IdempotencyKey: newKey(), StudentIds: []string{s.leo, s.student("Tim", "Aebi")}, CoachUserId: s.petra, Undoable: true})
	if code(err) != codes.InvalidArgument || !strings.Contains(err.Error(), "students") {
		t.Errorf("two students: %v", err)
	}
	for _, id := range []string{"", "x"} {
		if err := s.undo(s.office, id, s.petra); code(err) != codes.InvalidArgument {
			t.Errorf("move %q: %v", id, err)
		}
	}
	if err := s.undo(s.office, newKey(), s.lukas); code(err) != codes.FailedPrecondition || !strings.Contains(err.Error(), "undo_over") {
		t.Errorf("no such change: %v", err)
	}
	if err := s.undo(context.Background(), newKey(), s.lukas); code(err) != codes.Unauthenticated {
		t.Errorf("without a session: %v", err)
	}
}

// UJ-17.E129 (Go): two changes and an undo at the same moment leave one coach, and everybody is told at most once.
func TestMoveCoach_atTheSameMoment(t *testing.T) {
	s := newRowSite(t)
	for range 5 {
		s.exec(`DELETE FROM notifications`)
		s.exec(`DELETE FROM coach_moves`)
		s.exec(`UPDATE student_enrollments SET coach_user_id = NULL WHERE student_id = $1::uuid`, s.leo)
		first := s.move(s.office, s.miriam, "")
		var wg sync.WaitGroup
		for _, f := range []func(){
			func() { _ = s.undo(s.office, first.MoveId, s.miriam) },
			func() {
				_, _ = s.svc.MoveCoachees(s.admin, &corev1.MoveCoacheesRequest{IdempotencyKey: newKey(), StudentIds: []string{s.leo}, CoachUserId: s.petra, Undoable: true})
			},
			func() {
				_, _ = s.svc.MoveCoachees(s.office, &corev1.MoveCoacheesRequest{IdempotencyKey: newKey(), StudentIds: []string{s.leo}, CoachUserId: s.user("Simon", "Hunziker"), Undoable: true})
			},
		} {
			wg.Go(f)
		}
		wg.Wait()
		s.later(2 * people.CoachUndo)
		got := s.told()
		if is := s.coach(); len(got) != 1 || got[0] != "Lukas Meier → "+is+": " {
			t.Fatalf("%s is the coach, told: %v", is, got)
		}
	}
}

// A job that comes twice, late or with nonsense changes nothing.
func TestCoachNotices_nothingToTell(t *testing.T) {
	s := newRowSite(t)
	for i, payload := range [][]byte{nil, {0xff}, []byte("\x0a\x02xx"), []byte("\x0a\x24" + s.leo)} {
		s.exec(`INSERT INTO background_jobs (feature, kind, payload, status, run_at, idempotency_key, created_at)
			VALUES ('core', $1, coalesce($2, ''::bytea), 'QUEUED', $3, $4, $3)`, people.JobCoachNotices, payload, s.clock.Now(), "x"+string(rune('a'+i)))
	}
	s.later(0)
	if s.jobsLeft() != 0 || len(s.told()) != 0 {
		t.Errorf("%d jobs left, told %v", s.jobsLeft(), s.told())
	}
}

// A failed statement stops every change of a coach as a whole: nothing is half stored, and no read answers with what it could not read.
func TestCoach_everyFailedStatementStopsIt(t *testing.T) {
	s := newRowSite(t)
	ctx := context.Background()
	actor := people.Actor{UserID: s.user("Karin", "Tobler")}
	now := s.clock.Now()
	first := s.move(s.office, s.miriam, "")
	everyContactStatementFails(t, "MoveCoach", s.pool, func(f *contactFailing) error {
		_, _, err := people.MoveCoach(ctx, f, now, today, actor, s.leo, s.petra, "")
		return err
	})
	everyContactStatementFails(t, "MoveCoachees", s.pool, func(f *contactFailing) error {
		_, err := people.MoveCoachees(ctx, f, now, today, actor, []string{s.leo}, s.petra, "", notify.NewBatch(actor.UserID, now))
		return err
	})
	everyContactStatementFails(t, "UndoMoveCoach", s.pool, func(f *contactFailing) error {
		_, err := people.UndoMoveCoach(ctx, f, now, today, actor, s.leo, first.MoveId, s.miriam)
		return err
	})
	everyContactStatementFails(t, "SaveCoachSettings", s.pool, func(f *contactFailing) error {
		return people.SaveCoachSettings(ctx, f, now, today, actor, true, 1)
	})
	everyContactStatementFails(t, "SetCoachRole", s.pool, func(f *contactFailing) error {
		return people.SetCoachRole(ctx, f, now, actor, s.petra, true)
	})
	everyContactStatementFails(t, "the reads", s.pool, func(f *contactFailing) error {
		if _, err := people.CoachHistory(ctx, f, today, s.leo); err != nil {
			return err
		}
		if list, err := people.CoachesOn(ctx, f, today, today, true); err != nil || len(list) != 6 {
			return err
		}
		_, err := people.ReadCoaching(ctx, f, today, "")
		return err
	})
	if s.coach() != s.miName || s.roles() != 0 {
		t.Errorf("a failed change left something: %s, %d roles", s.coach(), s.roles())
	}
}

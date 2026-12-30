package people_test

import (
	"context"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
	"uuid"

	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/notify"
	"github.com/helios57/schulkern/backend/internal/core/people"
	corev1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/core/v1"
)

// A coach changed in the row of the coach list (REQ-CUST-GOV-065; UJ-17.S128): it holds and is told at once.

type rowSite struct {
	*site
	leo, lukas, petra, miriam    string
	office, admin                context.Context
	lukasName, petraName, miName string
}

func newKey() string { return uuid.New().String() }

func newRowSite(t *testing.T) *rowSite {
	t.Helper()
	s := &rowSite{site: newSite(t), lukasName: "Lukas Meier", petraName: "Petra Lang", miName: "Miriam Hofer"}
	s.leo = s.student("Leo", "Keller")
	s.lukas, s.petra, s.miriam = s.user("Lukas", "Meier"), s.user("Petra", "Lang"), s.user("Miriam", "Hofer")
	s.office, s.admin = s.as("UP-12"), s.as("UP-09")
	return s
}

// move changes Leo's coach in his row.
func (s *rowSite) move(ctx context.Context, coach, message string) {
	s.t.Helper()
	got, err := s.svc.MoveCoachees(ctx, &corev1.MoveCoacheesRequest{IdempotencyKey: newKey(), StudentIds: []string{s.leo}, CoachUserId: coach, Message: message})
	if err != nil || got.Moved != 1 {
		s.t.Fatalf("the change in the row: %v %v", got, err)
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

func TestMoveCoach_toldAtOnce(t *testing.T) {
	s := newRowSite(t)
	s.move(s.office, s.miriam, "Ab heute bei Miriam.")
	if got := s.told(); s.coach() != s.miName || !slices.Equal(got, []string{"Lukas Meier → Miriam Hofer: Ab heute bei Miriam."}) {
		t.Fatalf("%s is the coach, told: %v", s.coach(), got)
	}
	// The family and both coaches.
	who := s.notices(notify.KindCoachChanged)
	for i, x := range who {
		who[i] = strings.TrimSuffix(x, ": "+notify.KindCoachChanged)
	}
	if !slices.Contains(who, s.miName) || !slices.Contains(who, s.lukasName) || !slices.Contains(who, "Mirjam Keller") {
		t.Errorf("who is told: %v", who)
	}
	// Back to the first one is a change like any other. The child's page has both, and who changed it.
	s.clock.Advance(24 * time.Hour)
	s.move(s.admin, s.lukas, "")
	if got := s.told(); len(got) != 2 || got[1] != "Miriam Hofer → Lukas Meier: " {
		t.Errorf("told: %v", got)
	}
	h := s.person(s.leo).GetCoachHistory()
	if len(h) != 3 || h[0].Name != s.lukasName || h[1].Name != s.miName || h[1].ActorName != "Andrea Brunner" || h[1].From.GetDay() != 11 || h[2].From != nil {
		t.Errorf("the history: %v", h)
	}
}

// Changes at the same moment leave one coach, and the notices tell the way to her without a gap.
func TestMoveCoach_atTheSameMoment(t *testing.T) {
	s := newRowSite(t)
	var wg sync.WaitGroup
	for i, coach := range []string{s.miriam, s.petra, s.user("Simon", "Hunziker")} {
		ctx := []context.Context{s.office, s.admin, s.office}[i]
		wg.Go(func() {
			_, _ = s.svc.MoveCoachees(ctx, &corev1.MoveCoacheesRequest{IdempotencyKey: newKey(), StudentIds: []string{s.leo}, CoachUserId: coach})
		})
	}
	wg.Wait()
	next := map[string]string{}
	for _, line := range s.told() {
		from, to, _ := strings.Cut(strings.TrimSuffix(line, ": "), " → ")
		next[from] = to
	}
	at := s.lukasName
	for range 3 {
		at = next[at]
	}
	if len(next) != 3 || at != s.coach() {
		t.Errorf("%s is the coach, told: %v", s.coach(), next)
	}
}

// A failed statement stops every change of a coach as a whole: nothing is half stored, and no read answers with what it could not read.
func TestCoach_everyFailedStatementStopsIt(t *testing.T) {
	s := newRowSite(t)
	ctx := context.Background()
	actor := people.Actor{UserID: s.user("Karin", "Tobler")}
	now := s.clock.Now()
	s.move(s.office, s.miriam, "")
	everyContactStatementFails(t, "MoveCoachees", s.pool, func(f *contactFailing) error {
		_, err := people.MoveCoachees(ctx, f, now, today, actor, []string{s.leo}, s.petra, "", notify.NewBatch(actor.UserID, now))
		return err
	})
	everyContactStatementFails(t, "SaveCoachSettings", s.pool, func(f *contactFailing) error {
		return people.SaveCoachSettings(ctx, f, now, today, actor, true, 1)
	})
	everyContactStatementFails(t, "SetCoachRole", s.pool, func(f *contactFailing) error {
		return people.SetCoachRole(ctx, f, now, actor, s.petra, true)
	})
	in := people.DeputyInput{CoachUserID: s.miriam, DeputyUserID: s.petra, First: today, Last: today.AddDate(0, 0, 4), Tell: true}
	everyContactStatementFails(t, "SetCoachDeputy", s.pool, func(f *contactFailing) error {
		batch := notify.NewBatch(actor.UserID, now)
		set, err := people.SetCoachDeputy(ctx, f, now, today, actor, in, batch)
		if err != nil {
			return err
		}
		change := in
		change.ID, change.Last, change.Selected, change.Students = set.Deputy.ID, today.AddDate(0, 0, 7), true, []string{s.leo}
		if _, err = people.SetCoachDeputy(ctx, f, now, today, actor, change, batch); err != nil {
			return err
		}
		_, err = people.RemoveCoachDeputy(ctx, f, now, today, actor, set.Deputy.ID, batch)
		return err
	})
	class := s.id(`SELECT class_id::text FROM student_enrollments WHERE student_id = $1::uuid AND active_period @> $2::date`, s.leo, today)
	everyContactStatementFails(t, "SaveClass", s.pool, func(f *contactFailing) error {
		saved, err := people.SaveClass(ctx, f, now, today, actor, people.ClassSave{ClassFields: people.ClassFields{Name: "Neue Klasse", TeacherID: s.petra}}, notify.NewBatch(actor.UserID, now))
		if err != nil {
			return err
		}
		if err := people.ArchiveClass(ctx, f, now, today, actor, saved.ID); err != nil {
			return err
		}
		if err := people.RestoreClass(ctx, f, now, actor, saved.ID); err != nil {
			return err
		}
		_, err = people.SaveClass(ctx, f, now, today, actor, people.ClassSave{ID: class, ClassFields: people.ClassFields{Name: "Umbenannt", TeacherID: s.petra}}, notify.NewBatch(actor.UserID, now))
		return err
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

// A coach changed by the import stands on the child's page like every other change, and a new school year brings its coach without anybody changing one.
func TestCoachHistory_importAndNewYear(t *testing.T) {
	s := newRowSite(t)
	ctx := context.Background()
	before, err := people.CoachesOf(ctx, s.pool, today)
	if err != nil {
		t.Fatal(err)
	}
	s.exec(`UPDATE student_enrollments SET coach_user_id = $2::uuid WHERE student_id = $1::uuid`, s.leo, s.miriam)
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if err := people.AuditCoaches(ctx, tx, s.clock.Now(), today, people.Actor{UserID: s.user("Karin", "Tobler"), Roles: authz.RoleSchoolAdmin}, before); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	if n := s.count(`SELECT count(*) FROM admin_audit_log WHERE action = 'COACH_CHANGED'`); n != 1 {
		t.Errorf("%d rows for one changed coach", n)
	}
	s.exec(`UPDATE student_enrollments SET active_period = daterange(lower(active_period), '2027-08-01') WHERE student_id = $1::uuid`, s.leo)
	s.exec(`WITH y AS (INSERT INTO academic_years (name, period, released_at) VALUES ('2027/28', daterange('2027-08-01', '2028-08-01'), '2026-08-17') RETURNING academic_year_id),
		c AS (INSERT INTO classes (academic_year_id, name, class_teacher_user_id) SELECT academic_year_id, 'Neu', $2::uuid FROM y RETURNING class_id)
		INSERT INTO student_enrollments (student_id, active_period, grade, class_id) SELECT $1::uuid, daterange('2027-08-01', NULL), 5, class_id FROM c`, s.leo, s.petra)
	history := func() []string {
		var out []string
		for _, h := range s.person(s.leo).GetCoachHistory() {
			from := "zuerst"
			if h.From != nil {
				from = time.Date(int(h.From.Year), time.Month(h.From.Month), int(h.From.Day), 0, 0, 0, 0, time.UTC).Format(time.DateOnly)
			}
			out = append(out, from+" "+h.Name+" ("+h.ActorName+")")
		}
		return out
	}
	want := []string{"2027-01-11 Miriam Hofer (Karin Tobler)", "zuerst Lukas Meier ()"}
	if got := history(); !slices.Equal(got, want) {
		t.Errorf("before the new year: %v", got)
	}
	s.clock.Set(time.Date(2027, 8, 20, 8, 0, 0, 0, time.UTC))
	if got := history(); !slices.Equal(got, append([]string{"2027-08-01 Petra Lang ()"}, want...)) {
		t.Errorf("in the new year: %v", got)
	}
}

// The choice of a coach for a new child asks the same setting as the coach list.
func TestListClasses_whoCanBeACoach(t *testing.T) {
	s := newRowSite(t)
	s.exec(`UPDATE coach_settings SET role_required = true`)
	s.exec(`INSERT INTO coach_roles (user_id, given_at) VALUES ($1::uuid, $2)`, s.petra, s.clock.Now())
	out, err := s.svc.ListClasses(s.office, &corev1.ListClassesRequest{})
	if err != nil || len(out.Teachers) < 2 {
		t.Fatalf("%v %v", out, err)
	}
	for _, x := range out.Teachers {
		if x.MayCoach != (x.Id == s.petra) {
			t.Errorf("%s may be a coach: %v", x.Name, x.MayCoach)
		}
	}
}

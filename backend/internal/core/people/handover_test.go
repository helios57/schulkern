package people_test

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/helios57/schulkern/backend/internal/clock/clocktest"
	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/jobs"
	"github.com/helios57/schulkern/backend/internal/core/notify"
	"github.com/helios57/schulkern/backend/internal/core/people"
	commonv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/common/v1"
	corev1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/core/v1"
	"github.com/helios57/schulkern/backend/internal/i18n"
	"github.com/helios57/schulkern/backend/internal/testfx"
)

func (s *site) exec(sql string, args ...any) {
	s.t.Helper()
	if _, err := s.pool.Exec(context.Background(), sql, args...); err != nil {
		s.t.Fatal(err)
	}
}

// refuse lets every row of the table that the condition names fail, until the returned function is called.
func (s *site) refuse(table, op, when string) func() {
	s.t.Helper()
	s.exec(`CREATE OR REPLACE FUNCTION refuse() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN RAISE EXCEPTION 'refused'; END $$`)
	s.exec(`CREATE TRIGGER refuse BEFORE ` + op + ` ON ` + table + ` FOR EACH ROW WHEN (` + when + `) EXECUTE FUNCTION refuse()`)
	return func() { s.exec(`DROP TRIGGER refuse ON ` + table) }
}

// Begin makes the savepoints of a handover fail like the transaction itself.
func (f *contactFailing) Begin(ctx context.Context) (pgx.Tx, error) {
	tx, err := f.Tx.Begin(ctx)
	if err != nil {
		return nil, err
	}
	return &savepoint{Tx: tx, of: f}, nil
}

type savepoint struct {
	pgx.Tx
	of *contactFailing
}

// here is the failing transaction of the savepoint; the statements count on over all of them.
func (s *savepoint) here(ctx context.Context) pgx.Tx {
	x := &contactFailing{Tx: s.Tx, n: s.of.n, calls: s.of.calls}
	x.trip(ctx)
	s.of.calls = x.calls
	return s.Tx
}

func (s *savepoint) Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error) {
	return s.here(ctx).Exec(ctx, sql, args...)
}

func (s *savepoint) Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error) {
	return s.here(ctx).Query(ctx, sql, args...)
}

func (s *savepoint) QueryRow(ctx context.Context, sql string, args ...any) pgx.Row {
	return s.here(ctx).QueryRow(ctx, sql, args...)
}

// items is what a handover gave to somebody: "classes=1 coachees=10".
func itemList(items []people.HandoverItem) string {
	var out []string
	for _, i := range items {
		out = append(out, i.Kind+"="+strconv.Itoa(i.Count))
	}
	return strings.Join(out, " ")
}

type exit struct {
	*site
	lukas, petra, miriam, karin string
	last                        time.Time
	plan                        people.HandoverPlan
}

// newExit is Lukas Meier's exit on Friday, 15 January 2027: Petra Lang is the successor, Karin Tobler planned it.
func newExit(t *testing.T) *exit {
	s := newSite(t)
	x := &exit{site: s, lukas: s.user("Lukas", "Meier"), petra: s.user("Petra", "Lang"), miriam: s.user("Miriam", "Hofer"), karin: s.user("Karin", "Tobler"),
		last: time.Date(2027, 1, 15, 0, 0, 0, 0, time.UTC)}
	x.plan = people.HandoverPlan{From: x.lukas, FromName: "Lukas Meier", Successor: people.Taker{ID: x.petra, Name: "Petra Lang", Teaches: true},
		Fallback: people.Taker{ID: x.karin, Name: "Karin Tobler", Teaches: true}, LastDay: x.last, Actor: people.Actor{UserID: x.karin, Roles: authz.RoleSchoolAdmin}}
	return x
}

func (x *exit) deputy(coach, deputy, period string) {
	x.t.Helper()
	x.exec(`INSERT INTO coach_deputies (coach_user_id, deputy_user_id, period, set_at) VALUES ($1::uuid, $2::uuid, $3::daterange, $4)`, coach, deputy, period, x.clock.Now())
}

func (x *exit) run(tx pgx.Tx) (people.HandedOver, error) {
	bg, now := context.Background(), x.clock.Now()
	if err := x.svc.LockHandover(bg, tx, x.lukas, x.last); err != nil {
		return people.HandedOver{}, err
	}
	batch := notify.NewBatch(x.karin, now).TellActor()
	out, err := x.svc.HandOver(bg, tx, now, x.plan, batch)
	if err != nil {
		return people.HandedOver{}, err
	}
	return out, batch.Close(bg, tx)
}

func (x *exit) mustRun() people.HandedOver {
	x.t.Helper()
	var out people.HandedOver
	if err := pgx.BeginFunc(context.Background(), x.pool, func(tx pgx.Tx) (err error) { out, err = x.run(tx); return err }); err != nil {
		x.t.Fatal(err)
	}
	return out
}

func (x *exit) holds() string {
	x.t.Helper()
	items, err := x.svc.Holds(context.Background(), x.pool, x.lukas, x.last)
	if err != nil {
		x.t.Fatal(err)
	}
	return itemList(items)
}

// UJ-11.S4 (Go): the led class with its students and the coachees go to the successor; she stands in where he did, and the
// periods nobody can take over, and the one of his own deputy, end with a notice for the other one and a row in the trail.
func TestHandOver(t *testing.T) {
	x := newExit(t)
	simon, andrea := x.user("Simon", "Hunziker"), x.user("Andrea", "Brunner")
	x.deputy(x.miriam, x.lukas, "[2027-01-13,2027-01-30)") // Petra takes it over
	x.deputy(x.petra, x.lukas, "[2027-02-01,2027-02-10)")  // she cannot stand in for herself
	x.deputy(x.lukas, simon, "[2027-01-12,2027-02-10)")    // his own
	x.deputy(andrea, x.lukas, "[2027-01-12,2027-02-10)")   // stale: Andrea is no teacher
	x.familiesKnow()
	hers := x.ids(`SELECT DISTINCT student_id::text FROM coach_deputy_told t JOIN coach_deputies d USING (deputy_id) WHERE d.coach_user_id = $1::uuid`, x.miriam)
	his := x.ids(`SELECT DISTINCT student_id::text FROM coach_deputy_told t JOIN coach_deputies d USING (deputy_id) WHERE d.coach_user_id = $1::uuid`, x.lukas)
	want := x.holds()
	if !strings.HasPrefix(want, "classes=1 coachees=10 deputies=3") {
		t.Fatalf("he holds %s", want)
	}
	x.exec(`DELETE FROM notifications`)
	out := x.mustRun()
	if got := itemList(out.Successor); got != "classes=1 coachees=10 deputies=1" || len(out.Fallback) != 0 || len(out.Open) != 0 {
		t.Fatalf("Petra got %s, Karin %s, open %v", got, itemList(out.Fallback), out.Open)
	}
	if got := x.holds(); got != "" {
		t.Fatalf("he still holds %s", got)
	}
	for _, id := range []string{x.lukas, x.petra, x.miriam, simon, andrea} {
		if !slices.Contains(out.Facts, id) {
			t.Errorf("the facts of %s did not change", id)
		}
	}
	if n := x.count(`SELECT count(*) FROM student_enrollments e JOIN classes c USING (class_id) WHERE c.class_teacher_user_id = $1::uuid AND e.coach_user_id = $1::uuid`, x.petra); n != 0 {
		t.Errorf("%d coachees of her own class have an assignment of their own", n)
	}
	if n := x.count(`SELECT count(*) FROM coach_deputies WHERE upper(period) > '2027-01-16'`); n != 1 {
		t.Errorf("%d periods go on, want Petra's for Miriam", n)
	}
	if n := x.count(`SELECT count(*) FROM coach_deputies WHERE coach_user_id = $1::uuid AND deputy_user_id = $2::uuid AND period = '[2027-01-16,2027-01-30)'`, x.miriam, x.petra); n != 1 {
		t.Error("Petra does not stand in for Miriam")
	}
	// Simon, Andrea and Miriam each read of their period once, and Petra that her own deputy is gone, but not of the one she
	// takes over; the leaver reads of none.
	for who, n := range map[string]int{simon: 1, andrea: 1, x.miriam: 1, x.lukas: 0, x.petra: 1} {
		if got := x.count(`SELECT count(*) FROM notifications WHERE user_id = $1::uuid AND kind = $2`, who, notify.KindCoachDeputy); got != n {
			t.Errorf("%s read of %d deputies, want %d", who, got, n)
		}
	}
	// Miriam's families read once that Petra stands in now, and never that nobody does any more. His own read who the coach is now, and nothing of his deputy or
	// of the one of Petra that he was to be.
	heard := x.familyReads()
	for _, id := range hers {
		if got := heard(id); got != "Petra Lang from" {
			t.Errorf("a family of Miriam's reads %q", got)
		}
	}
	for _, id := range his {
		if got := heard(id); got != "" {
			t.Errorf("a family of his reads %q", got)
		}
	}
	if len(hers) == 0 || len(his) != 10 {
		t.Errorf("%d and %d families knew of a deputy", len(hers), len(his))
	}
	if n := x.count(`SELECT count(*) FROM admin_audit_log WHERE action = 'COACH_DEPUTY_SET'`); n != 4 {
		t.Errorf("%d deputies in the trail", n)
	}
}

// familiesKnow writes down that the families of every coachee were told of the deputies as they stand.
func (x *exit) familiesKnow() {
	x.t.Helper()
	x.exec(`INSERT INTO coach_deputy_told (deputy_id, student_id, told_user_id, first_day, last_day)
		SELECT DISTINCT d.deputy_id, e.student_id, d.deputy_user_id, lower(d.period), upper(d.period) - 1 FROM coach_deputies d JOIN student_enrollments e ON e.active_period && d.period
		JOIN classes c USING (class_id) WHERE coalesce(e.coach_user_id, c.class_teacher_user_id) = d.coach_user_id`)
}

// Nobody takes over: the families of the coach he stood in for read that it is over, or that nothing comes of a period after his last day; his own read until when
// his deputy was there, and never that he is the coach again.
func TestHandOver_withoutASuccessor(t *testing.T) {
	for _, c := range []struct{ his, hers, ofHis, ofHers string }{
		{"[2027-01-12,2027-02-10)", "[2027-01-13,2027-01-30)", "Simon Hunziker until 2027-01-15", "Lukas Meier ends"},
		{"[2027-01-16,2027-02-10)", "[2027-01-16,2027-01-30)", "Simon Hunziker does not come", "Lukas Meier does not come"},
	} {
		x := newExit(t)
		x.plan.Successor, x.plan.Fallback = people.Taker{}, people.Taker{}
		x.deputy(x.lukas, x.user("Simon", "Hunziker"), c.his)
		x.deputy(x.miriam, x.lukas, c.hers)
		x.familiesKnow()
		coachees := func(coach string) []string {
			return x.ids(`SELECT DISTINCT student_id::text FROM coach_deputy_told t JOIN coach_deputies d USING (deputy_id) WHERE d.coach_user_id = $1::uuid`, coach)
		}
		his, hers := coachees(x.lukas), coachees(x.miriam)
		if len(his) == 0 || len(hers) == 0 {
			t.Fatal("nobody knows of a deputy")
		}
		x.exec(`DELETE FROM notifications`)
		x.mustRun()
		heard := x.familyReads()
		for _, id := range his {
			if got := heard(id); got != c.ofHis {
				t.Errorf("%s: a family of his reads %q, want %q", c.his, got, c.ofHis)
			}
		}
		for _, id := range hers {
			if got := heard(id); got != c.ofHers {
				t.Errorf("%s: a family of Miriam's reads %q, want %q", c.hers, got, c.ofHers)
			}
		}
	}
}

// What the successor cannot take goes to the one who planned the exit, what neither can take stays open, and everything
// else goes on: one unit never stops another, and its notices go with it.
func TestHandOver_oneUnitNeverStopsAnother(t *testing.T) {
	x := newExit(t)
	class := x.id(`SELECT class_id::text FROM classes WHERE class_teacher_user_id = $1::uuid`, x.lukas)
	own := x.id(`SELECT student_id::text FROM student_enrollments e JOIN classes c USING (class_id) WHERE c.class_id = $1::uuid AND e.coach_user_id IS NULL ORDER BY 1 LIMIT 1`, class)
	x.exec(`UPDATE student_enrollments SET coach_user_id = $2::uuid WHERE student_id = $1::uuid`, own, x.lukas)
	x.exec(`DELETE FROM notifications`)
	again := x.refuse("classes", "UPDATE", "NEW.class_teacher_user_id = '"+x.petra+"'")
	x.deputy(x.lukas, x.miriam, "[2027-01-12,2027-02-10)")
	out := x.mustRun()
	again()
	if itemList(out.Successor) != "coachees=9" || itemList(out.Fallback) != "classes=1 coachees=1" || len(out.Open) != 0 {
		t.Fatalf("Petra got %s, Karin %s, open %v", itemList(out.Successor), itemList(out.Fallback), out.Open)
	}
	if n := x.count(`SELECT count(*) FROM notifications WHERE kind = 'core.coach_changed'`); n == 0 {
		t.Error("no family was told")
	}
	if n := x.count(`SELECT count(*) FROM (SELECT user_id, subject_id FROM notifications WHERE kind = 'core.coach_changed' GROUP BY 1, 2 HAVING count(*) > 1) d`); n != 0 {
		t.Errorf("%d people read of one child twice", n)
	}

	// Nobody can take the class (with two of its students) or one of the eight others, and his deputy's period cannot be ended:
	// all of it stays open.
	y := newExit(t)
	y.deputy(y.lukas, y.miriam, "[2027-01-12,2027-02-10)")
	done := y.refuse("classes", "UPDATE", "true")
	defer done()
	y.exec(`CREATE TRIGGER refuse2 BEFORE UPDATE ON coach_deputies FOR EACH ROW EXECUTE FUNCTION refuse()`)
	y.exec(`CREATE TRIGGER refuse3 BEFORE UPDATE ON student_enrollments FOR EACH ROW EXECUTE FUNCTION refuse()`)
	out = y.mustRun()
	if len(out.Open) != 10 || len(out.Successor)+len(out.Fallback) != 0 {
		t.Fatalf("open %v, Petra got %s", out.Open, itemList(out.Successor))
	}
	open, err := y.svc.Open(context.Background(), y.pool, y.lukas, y.last)
	if err != nil || itemList(open) != "classes=1 coachees=10 deputies=1" {
		t.Fatalf("open: %s, %v", itemList(open), err)
	}
	if n := y.count(`SELECT count(*) FROM background_jobs WHERE kind = $1`, notify.JobNoticeEmail); n != 0 {
		t.Errorf("%d emails about what did not happen", n)
	}
}

// Every failed statement either reaches the caller or leaves its unit with somebody else or open; none is lost.
func TestHandOver_noFailureIsLost(t *testing.T) {
	x := newExit(t)
	x.deputy(x.miriam, x.lukas, "[2027-01-13,2027-01-30)")
	x.deputy(x.lukas, x.miriam, "[2027-01-13,2027-01-30)")
	all := x.holds()
	bg := context.Background()
	for n := 1; ; n++ {
		tx, err := x.pool.Begin(bg)
		if err != nil {
			t.Fatal(err)
		}
		f := &contactFailing{Tx: tx, n: n}
		out, err := x.run(f)
		if f.calls < n {
			_ = tx.Rollback(bg)
			if err != nil || itemList(out.Successor) != all {
				t.Fatalf("without a failure: %s, %v", itemList(out.Successor), err)
			}
			return
		}
		if err == nil && itemList(out.Successor) == all && len(out.Open) == 0 {
			// Only the period of his own deputy is not among the items: it has ended, or it would be open.
			var left int
			if err := tx.QueryRow(bg, `SELECT count(*) FROM coach_deputies WHERE coach_user_id = $1::uuid AND upper(period) > '2027-01-16'`, x.lukas).Scan(&left); err != nil || left != 0 {
				t.Fatalf("statement %d failed and nobody hears of it: %d, %v", n, left, err)
			}
		}
		_ = tx.Rollback(bg)
	}
}

// The last day counts as held: an enrolment and a class that end on it still go over, so that somebody is the coach until
// they are over. A class of the next school year goes over too, but tells a family whose coach of today stays nothing.
func TestHandOver_theLastDayAndTheNextYear(t *testing.T) {
	x := newExit(t)
	end := x.id(`SELECT (upper(period) - 1)::text FROM academic_years WHERE period @> '2027-01-11'::date`)
	x.last, _ = time.Parse(time.DateOnly, end)
	x.plan.LastDay = x.last
	if got := x.holds(); got != "classes=1 coachees=10" {
		t.Fatalf("on the last day of the school year he holds %s", got)
	}
	x.last = x.last.AddDate(0, 0, 1)
	if got := x.holds(); got != "" {
		t.Fatalf("the day after it he holds %s", got)
	}

	// Lara's coach is Petra; the class of her next year is his.
	y := newExit(t)
	lara := y.student("Lara", "Wenger")
	y.exec(`UPDATE student_enrollments SET coach_user_id = $2::uuid WHERE student_id = $1::uuid`, lara, y.miriam)
	y.exec(`INSERT INTO academic_years (name, period, released_at) VALUES ('2027/28', '[2027-08-16,2028-07-08)', '2026-08-17')`)
	y.exec(`INSERT INTO classes (academic_year_id, name, class_teacher_user_id) SELECT academic_year_id, 'Neu', $1::uuid FROM academic_years WHERE name = '2027/28'`, y.lukas)
	y.exec(`INSERT INTO student_enrollments (student_id, class_id, grade, active_period) SELECT $1::uuid, class_id, 5, '[2027-08-16,2028-07-08)' FROM classes WHERE name = 'Neu'`, lara)
	y.mustRun()
	if n := y.count(`SELECT count(*) FROM classes WHERE name = 'Neu' AND class_teacher_user_id = $1::uuid`, y.petra); n != 1 {
		t.Error("the class of the next year did not go over")
	}
	if n := y.count(`SELECT count(*) FROM notifications WHERE subject_id = $1::uuid AND kind = 'core.coach_changed'`, lara); n != 0 {
		t.Errorf("%d people read of a coach who stays", n)
	}
	if n := y.count(`SELECT count(*) FROM admin_audit_log WHERE subject_id = $1::uuid AND action = 'COACH_CHANGED'`, lara); n != 0 {
		t.Error("the trail names a change of today's coach")
	}
}

// "Neu seit" stands for the coach of today alone: not when a later change is about somebody who is not her coach.
func TestMyChildren_coachSince(t *testing.T) {
	s := newSite(t)
	mirjam, nora := s.guardianUser(), s.nora()
	coach := s.person(nora).GetCoachName()
	since := func() *commonv1.LocalDate {
		got, err := s.svc.Family().ListMyChildren(s.asUser(mirjam), &corev1.ListMyChildrenRequest{})
		if err != nil {
			t.Fatal(err)
		}
		for _, c := range got.GetChildren() {
			if c.GetStudentId() == nora {
				return c.GetCoachSince()
			}
		}
		t.Fatal("no Nora")
		return nil
	}
	change := func(day, after string) {
		s.exec(`INSERT INTO admin_audit_log (at, actor_roles, action, subject_kind, subject_id, field, before_value, after_value) VALUES ($1::timestamptz, 0, 'COACH_CHANGED', 'STUDENT', $2::uuid, 'coach', 'Alt', $3)`,
			day+"T10:00:00+01:00", nora, after)
	}
	if got := since(); got != nil {
		t.Fatalf("without a change: %v", got)
	}
	change("2026-11-01", coach)
	if got := since(); got != nil {
		t.Fatalf("more than 30 days ago: %v", got)
	}
	change("2027-01-04", coach)
	if got := since(); got.GetDay() != 4 {
		t.Fatalf("her new coach: %v", got)
	}
	change("2027-01-08", "Jemand Anderes")
	if got := since(); got != nil {
		t.Fatalf("a change about somebody who is not her coach: %v", got)
	}
}

// Whoever loses the role as a teacher stands in for nobody any more, and nobody for her; the other one of each two is told.
func TestSetRoles_endsTheDeputies(t *testing.T) {
	x := newExit(t)
	x.deputy(x.miriam, x.petra, "[2027-01-05,2027-02-10)")
	x.deputy(x.petra, x.lukas, "[2027-02-01,2027-02-10)")
	ctx := x.as("UP-09")
	set := func(n int, roles ...corev1.Role) error {
		_, err := x.setRoles(ctx, &corev1.SetRolesRequest{IdempotencyKey: key(n), Id: x.petra, Roles: roles})
		return err
	}
	if err := set(1, corev1.Role_ROLE_TEACHER, corev1.Role_ROLE_SECRETARY); err != nil || x.count(`SELECT count(*) FROM coach_deputies WHERE upper(period) > '2027-01-11'`) != 2 {
		t.Fatalf("she stays a teacher, and the deputies end: %v", err)
	}
	if err := set(2, corev1.Role_ROLE_SECRETARY); err != nil {
		t.Fatal(err)
	}
	if n := x.count(`SELECT count(*) FROM coach_deputies WHERE upper(period) > '2027-01-11'`); n != 0 {
		t.Errorf("%d periods go on", n)
	}
	if n := x.count(`SELECT count(*) FROM coach_deputies WHERE period = '[2027-01-05,2027-01-11)'`); n != 1 {
		t.Error("the days before today did not stay hers")
	}
	for who, n := range map[string]int{x.miriam: 1, x.lukas: 1, x.petra: 0} {
		if got := x.count(`SELECT count(*) FROM notifications WHERE user_id = $1::uuid AND kind = $2`, who, notify.KindCoachDeputy); got != n {
			t.Errorf("%s read of %d deputies, want %d", who, got, n)
		}
	}
	x.deputy(x.miriam, x.lukas, "[2027-01-12,2027-02-10)")
	everyContactStatementFails(t, "a role that ends deputies", x.pool, func(tx *contactFailing) error {
		_, err := people.SetRoles(context.Background(), tx, x.clock.Now(), x.plan.Actor, x.lukas, authz.Held(authz.RoleSecretary), "TEACHER")
		return err
	})
}

// leave carries an exit out for the account, as the job does.
func (x *exit) leave(id, state string) {
	x.t.Helper()
	bg, now := context.Background(), x.clock.Now()
	if err := pgx.BeginFunc(bg, x.pool, func(tx pgx.Tx) error {
		_, err := people.EndStaffAccess(bg, tx, now, x.karin, id)
		return err
	}); err != nil {
		x.t.Fatal(err)
	}
	x.exec(`INSERT INTO staff_exits (user_id, last_day, state, planned_at, ended_at, row_version) VALUES ($1::uuid, '2027-01-10', $2, $3, $3, 1)`, id, state, now)
}

// UJ-11.S49 (Go): whoever left is in the list of the former staff alone, her address leads to her page when she is entered
// again, and a role opens the account again as it was, with the email of the change of roles.
func TestHireAgain(t *testing.T) {
	x := newExit(t)
	clk := clocktest.NewFakeClock(testfx.FixtureStart())
	box := testfx.NewMailbox(t, clk)
	runner := jobs.NewRunner(x.pool, clk, quietLog())
	x.svc.Attach(box, runner, nil)
	ctx := x.as("UP-09")
	list := func(st corev1.PersonStatus) []string {
		t.Helper()
		got, err := x.svc.ListPeople(ctx, &corev1.ListPeopleRequest{Kind: corev1.PersonKind_PERSON_KIND_STAFF, Status: st})
		if err != nil {
			t.Fatal(err)
		}
		var out []string
		for _, r := range got.GetRows() {
			if st == corev1.PersonStatus_PERSON_STATUS_LEFT && r.GetStatus() != st {
				t.Errorf("%s has the status %v", r.GetLastName(), r.GetStatus())
			}
			out = append(out, r.GetId())
		}
		return out
	}
	x.leave(x.lukas, "ENDED")
	if slices.Contains(list(corev1.PersonStatus_PERSON_STATUS_UNSPECIFIED), x.lukas) || !slices.Equal(list(corev1.PersonStatus_PERSON_STATUS_LEFT), []string{x.lukas}) {
		t.Fatal("the lists of the staff and of the former staff")
	}
	if _, err := x.svc.CreateStaff(ctx, &corev1.CreateStaffRequest{IdempotencyKey: key(1), FirstName: "Lukas", LastName: "Meier", Email: " Lukas.Meier@example.ch", Locale: "de-CH",
		Roles: []corev1.Role{corev1.Role_ROLE_TEACHER}}); code(err) != codes.AlreadyExists || status.Convert(err).Message() != "email_left:"+x.lukas {
		t.Fatalf("entered again: %v", err)
	}
	if _, err := x.svc.CreateStaff(ctx, &corev1.CreateStaffRequest{IdempotencyKey: key(2), FirstName: "P", LastName: "L", Email: "petra.lang@example.ch", Locale: "de-CH",
		Roles: []corev1.Role{corev1.Role_ROLE_TEACHER}}); status.Convert(err).Message() != "email" {
		t.Fatalf("somebody of the staff: %v", err)
	}
	if _, err := x.svc.UnlockAccount(ctx, &corev1.UnlockAccountRequest{IdempotencyKey: key(3), Id: x.lukas}); status.Convert(err).Message() != "left" {
		t.Fatalf("unlocked without a role: %v", err)
	}
	if _, err := x.setRoles(ctx, &corev1.SetRolesRequest{IdempotencyKey: key(4), Id: x.lukas, Roles: []corev1.Role{corev1.Role_ROLE_TEACHER}}); err != nil {
		t.Fatal(err)
	}
	if got := x.id(`SELECT status || ':' || roles || ':' || coalesce(status_before_lock, '-') FROM users WHERE user_id = $1::uuid`, x.lukas); got != "ACTIVE:4:-" {
		t.Errorf("his account: %s", got)
	}
	if n := x.count(`SELECT count(*) FROM staff_exits WHERE state = 'ENDED'`); n != 0 {
		t.Error("the open handover did not end")
	}
	if len(list(corev1.PersonStatus_PERSON_STATUS_LEFT)) != 0 || !slices.Contains(list(corev1.PersonStatus_PERSON_STATUS_UNSPECIFIED), x.lukas) {
		t.Error("the lists after he was hired again")
	}
	if _, err := runner.RunDue(context.Background()); err != nil {
		t.Fatal(err)
	}
	if mails := box.To(t, "lukas.meier@example.ch"); len(mails) != 1 || mails[0].Subject != "Rollen geändert" || !strings.Contains(mails[0].Text, "Rollen: keine → Lehrperson") {
		t.Fatalf("mails %v", mails)
	}

	// An account the office had locked by hand while she is a guardian too stays locked: only the exit's own lock goes.
	x.exec(`UPDATE users SET roles = roles | $2 WHERE user_id = $1::uuid`, x.petra, int32(authz.RoleGuardian))
	x.leave(x.petra, "DONE")
	x.exec(`UPDATE users SET status = 'LOCKED', status_before_lock = 'ACTIVE' WHERE user_id = $1::uuid`, x.petra)
	if _, err := x.setRoles(ctx, &corev1.SetRolesRequest{IdempotencyKey: key(5), Id: x.petra, Roles: []corev1.Role{corev1.Role_ROLE_TEACHER}}); err != nil {
		t.Fatal(err)
	}
	if n := x.count(`SELECT count(*) FROM users WHERE user_id = $1::uuid AND status = 'LOCKED'`, x.petra); n != 1 {
		t.Error("a lock of the office was lifted")
	}

	// Somebody who left and becomes a guardian signs in again, as a guardian.
	x.leave(x.miriam, "DONE")
	email := x.id(`SELECT email::text FROM users WHERE user_id = $1::uuid`, x.miriam)
	if _, err := x.svc.LinkGuardian(ctx, &corev1.LinkGuardianRequest{IdempotencyKey: key(6), StudentId: x.nora(), FirstName: "Miriam", LastName: "Hofer", Email: email,
		Flags: &corev1.GuardianFlags{Custody: true}}); err != nil {
		t.Fatal(err)
	}
	if got := x.id(`SELECT status || ':' || roles FROM users WHERE user_id = $1::uuid`, x.miriam); got != "ACTIVE:1" {
		t.Errorf("Miriam's account: %s", got)
	}
}

// Whoever gives somebody a class, a coachee or a deputy while her exit is carried out waits for it and is then refused; the
// one who was first is waited for, so the handover sees what she got.
func TestAssignments_waitForAnExit(t *testing.T) {
	bg := context.Background()
	day := time.Date(2027, 1, 11, 0, 0, 0, 0, time.UTC)
	for name, c := range map[string]struct {
		field string
		give  func(x *exit, tx pgx.Tx) error
	}{
		"a coachee": {"coach", func(x *exit, tx pgx.Tx) error {
			_, err := people.MoveCoachees(bg, tx, x.clock.Now(), day, x.plan.Actor, []string{x.student("Lara", "Wenger")}, x.petra, "", notify.NewBatch("", x.clock.Now()))
			return err
		}},
		"a class": {"class_teacher", func(x *exit, tx pgx.Tx) error {
			_, err := people.SaveClass(bg, tx, x.clock.Now(), day, x.plan.Actor, people.ClassSave{Name: "Neu", TeacherID: x.petra}, notify.NewBatch("", x.clock.Now()))
			return err
		}},
		"another class teacher": {"class_teacher", func(x *exit, tx pgx.Tx) error {
			var id, name string
			if err := tx.QueryRow(bg, `SELECT class_id::text, name FROM classes WHERE class_teacher_user_id = $1::uuid`, x.lukas).Scan(&id, &name); err != nil {
				return err
			}
			_, err := people.SaveClass(bg, tx, x.clock.Now(), day, x.plan.Actor, people.ClassSave{ID: id, Name: name, TeacherID: x.petra}, notify.NewBatch("", x.clock.Now()))
			return err
		}},
		"a deputy": {"deputy_invalid", func(x *exit, tx pgx.Tx) error {
			_, err := people.SetCoachDeputy(bg, tx, x.clock.Now(), day, x.plan.Actor, people.DeputyInput{CoachUserID: x.miriam, DeputyUserID: x.petra, First: day, Last: day},
				notify.NewBatch("", x.clock.Now()))
			return err
		}},
		"a coach with a deputy": {"coach", func(x *exit, tx pgx.Tx) error {
			_, err := people.SetCoachDeputy(bg, tx, x.clock.Now(), day, x.plan.Actor, people.DeputyInput{CoachUserID: x.petra, DeputyUserID: x.miriam, First: day, Last: day},
				notify.NewBatch("", x.clock.Now()))
			return err
		}},
		"a new student": {"coach_user_id", func(x *exit, _ pgx.Tx) error {
			_, err := x.svc.CreateStudent(x.as("UP-09"), &corev1.CreateStudentRequest{IdempotencyKey: key(1), FirstName: "Mia", LastName: "Neu", Locale: string(i18n.DeCH), Grade: 1,
				ClassId: x.id(`SELECT class_id::text FROM classes WHERE name = 'Basisstufe'`), CoachUserId: x.petra})
			if code(err) == codes.InvalidArgument {
				return fmt.Errorf("%w: %s", people.ErrInvalid, status.Convert(err).Message())
			}
			return err
		}},
	} {
		t.Run(name, func(t *testing.T) {
			x := newExit(t)
			exit, err := x.pool.Begin(bg)
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = exit.Rollback(bg) }()
			if _, err := people.EndStaffAccess(bg, exit, x.clock.Now(), x.karin, x.petra); err != nil {
				t.Fatal(err)
			}
			done := make(chan error, 1)
			go func() { done <- pgx.BeginFunc(bg, x.pool, func(tx pgx.Tx) error { return c.give(x, tx) }) }()
			testfx.Eventually(t, "the assignment waits for the exit", func() bool {
				return x.count(`SELECT count(*) FROM pg_stat_activity WHERE datname = current_database() AND wait_event_type = 'Lock'`) == 1
			})
			if err := exit.Commit(bg); err != nil {
				t.Fatal(err)
			}
			if err := <-done; !errors.Is(err, people.ErrInvalid) || !strings.HasSuffix(err.Error(), c.field) {
				t.Errorf("given to somebody who left: %v", err)
			}
		})
	}
}

// The other way round: whoever is given a coachee first is waited for, so the exit finds the coachee and hands her over.
func TestExit_waitsForAnAssignment(t *testing.T) {
	bg := context.Background()
	x := newExit(t)
	lara := x.student("Lara", "Wenger")
	x.exec(`UPDATE student_enrollments SET coach_user_id = $2::uuid WHERE student_id = $1::uuid`, lara, x.miriam)
	first, err := x.pool.Begin(bg)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = first.Rollback(bg) }()
	day := time.Date(2027, 1, 11, 0, 0, 0, 0, time.UTC)
	if _, err := people.MoveCoachees(bg, first, x.clock.Now(), day, x.plan.Actor, []string{lara}, x.lukas, "", notify.NewBatch("", x.clock.Now())); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() {
		done <- pgx.BeginFunc(bg, x.pool, func(tx pgx.Tx) error {
			_, err := people.EndStaffAccess(bg, tx, x.clock.Now(), x.karin, x.lukas)
			return err
		})
	}()
	testfx.Eventually(t, "the exit waits for the assignment", func() bool {
		return x.count(`SELECT count(*) FROM pg_stat_activity WHERE datname = current_database() AND wait_event_type = 'Lock'`) == 1
	})
	if err := first.Commit(bg); err != nil {
		t.Fatal(err)
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	x.mustRun()
	if got := x.id(`SELECT coalesce(e.coach_user_id, c.class_teacher_user_id)::text FROM student_enrollments e JOIN classes c USING (class_id) WHERE e.student_id = $1::uuid`, lara); got != x.petra {
		t.Errorf("Lara's coach: %s", got)
	}
}

// A class comes back from the archive without a class teacher who has left meanwhile, and with one who has not.
func TestRestoreClass_checksItsTeacher(t *testing.T) {
	x := newExit(t)
	ctx := x.as("UP-09")
	for i, gone := range []bool{false, true} {
		name := []string{"Werkgruppe", "Chor"}[i]
		class := x.mustSaveClass(ctx, 10*i+1, &corev1.SaveClassRequest{Name: name, ClassTeacherId: x.petra})
		if _, err := x.svc.ArchiveClass(ctx, &corev1.ArchiveClassRequest{IdempotencyKey: key(10*i + 2), ClassId: class.GetId()}); err != nil {
			t.Fatal(err)
		}
		if gone {
			x.leave(x.petra, "DONE")
		}
		if _, err := x.svc.RestoreClass(ctx, &corev1.RestoreClassRequest{IdempotencyKey: key(10*i + 3), ClassId: class.GetId()}); err != nil {
			t.Fatal(err)
		}
		if got := x.count(`SELECT count(*) FROM classes WHERE class_id = $1::uuid AND archived_at IS NULL AND class_teacher_user_id IS NULL`, class.GetId()); (got == 1) != gone {
			t.Errorf("%s: without a class teacher %v, want %v", name, got == 1, gone)
		}
		if got := x.count(`SELECT count(*) FROM admin_audit_log WHERE field = 'class_teacher' AND before_value LIKE $1`, "%"+name+"%"); (got == 1) != gone {
			t.Errorf("%s: %d rows in the trail", name, got)
		}
	}
}

// One lock order (AUTH-AND-SECURITY, *Lock order*): a change of roles that ends a period as a deputy takes the accounts of both sides at
// once, in the order of their keys, as a handover does. A transaction that holds the first one gets the second.
func TestSetRoles_locksTheOtherSideOfAPeriodInOrder(t *testing.T) {
	bg := context.Background()
	x := newExit(t)
	first, second := x.miriam, x.petra
	if first > second {
		first, second = second, first
	}
	x.deputy(first, second, "[2027-01-01,2027-02-01)")
	ctx := x.as("UP-09")
	holder, err := x.pool.Begin(bg)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = holder.Rollback(bg) }()
	hold := func(id string) error {
		_, err := holder.Exec(bg, `SELECT 1 FROM users WHERE user_id = $1::uuid FOR NO KEY UPDATE NOWAIT`, id)
		return err
	}
	if err := hold(first); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() {
		_, err := x.setRoles(ctx, &corev1.SetRolesRequest{IdempotencyKey: key(1), Id: second, Roles: []corev1.Role{corev1.Role_ROLE_SECRETARY}})
		done <- err
	}()
	testfx.Eventually(t, "the change of roles waits for the first account", func() bool {
		return x.count(`SELECT count(*) FROM pg_stat_activity WHERE datname = current_database() AND wait_event_type = 'Lock'`) == 1
	})
	if err := hold(second); err != nil {
		t.Errorf("the change of roles holds the second account while it waits for the first: %v", err)
	}
	if err := holder.Rollback(bg); err != nil {
		t.Fatal(err)
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if n := x.count(`SELECT count(*) FROM coach_deputies WHERE upper(period) > '2027-01-11'`); n != 0 {
		t.Errorf("%d periods still run", n)
	}
}

// Whoever leaves is in no staff plan from that day on: what was planned, entered and reported for later goes, the past stays, and a form that is still
// open is refused (REQ-CUST-GOV-055).
func TestEndStaffAccess_theStaffPlanEnds(t *testing.T) {
	x := newExit(t) // Monday, 11 January 2027
	member := func(user string) string {
		return x.id(`INSERT INTO staff_members (user_id, row_version, updated_at) VALUES ($1::uuid, 3, '2027-01-04') RETURNING member_id::text`, user)
	}
	lukas, petra := member(x.lukas), member(x.petra)
	for _, m := range []string{lukas, petra} {
		x.exec(`INSERT INTO staff_plans (member_id, valid_from) VALUES ($1::uuid, '2027-01-04'), ($1::uuid, '2027-02-01')`, m)
		x.exec(`INSERT INTO staff_plan_parts (member_id, valid_from, weekday, part) VALUES ($1::uuid, '2027-01-04', 1, 1), ($1::uuid, '2027-02-01', 2, 1)`, m)
		x.exec(`INSERT INTO staff_days (member_id, day, part, there) VALUES ($1::uuid, '2027-01-08', 1, false), ($1::uuid, '2027-01-12', 1, false)`, m)
		x.exec(`INSERT INTO staff_absences (member_id, first_day, last_day, parts, updated_at) VALUES ($1::uuid, '2027-01-05', '2027-01-06', B'111', '2027-01-04'),
			($1::uuid, '2027-01-08', '2027-01-13', B'111', '2027-01-04'), ($1::uuid, '2027-01-11', '2027-01-20', B'111', '2027-01-04')`, m)
	}
	const holds = `SELECT concat_ws(' | ',
		(SELECT string_agg(p.valid_from || ':' || (SELECT count(*) FROM staff_plan_parts x WHERE (x.member_id, x.valid_from) = (p.member_id, p.valid_from)), ' ' ORDER BY p.valid_from) FROM staff_plans p WHERE p.member_id = $1::uuid),
		(SELECT string_agg(day::text, ' ' ORDER BY day) FROM staff_days WHERE member_id = $1::uuid),
		(SELECT string_agg(first_day || '-' || last_day, ' ' ORDER BY first_day) FROM staff_absences WHERE member_id = $1::uuid),
		(SELECT row_version FROM staff_members WHERE member_id = $1::uuid))`
	before := x.id(holds, petra)
	x.leave(x.lukas, "ENDED")
	if got, want := x.id(holds, lukas), "2027-01-04:1 2027-01-11:0 | 2027-01-08 | 2027-01-05-2027-01-06 2027-01-08-2027-01-10 | 4"; got != want {
		t.Errorf("Lukas: %s, want %s", got, want)
	}
	if got := x.id(holds, petra); got != before {
		t.Errorf("Petra, who stays: %s, before %s", got, before)
	}
	// Whoever was never planned gets no plan that ends.
	x.leave(x.miriam, "ENDED")
	if n := x.count(`SELECT count(*) FROM staff_plans p JOIN staff_members m USING (member_id) WHERE m.user_id = $1::uuid`, x.miriam); n != 0 {
		t.Errorf("%d plans of somebody who had none", n)
	}
}

// He leaves with the end of the school year, or in the middle of it with a child that would come to him after the holidays: what the families were told of the
// deputies of August is said where it is not true any more and nothing else tells them.
func TestHandOver_theDeputiesOfTheNextYear(t *testing.T) {
	for _, c := range []struct {
		name                string
		last                string // his last day
		successor           bool
		leo, lara, ofMiriam string
	}{
		{"at the end of the year, nobody follows", "2027-07-31", false, "Simon Hunziker does not come", "Simon Hunziker does not come", "Lukas Meier does not come"},
		{"at the end of the year, Petra follows", "2027-07-31", true, "", "", "Petra Lang from"},
		{"in January, nobody follows", "2027-01-15", false, "Simon Hunziker does not come", "Simon Hunziker does not come", "Lukas Meier does not come"},
		// Both read nothing of the coach of the next year: Leo's family that Petra is his coach now, Lara's not even that.
		{"in January, Petra follows", "2027-01-15", true, "Simon Hunziker does not come", "Simon Hunziker does not come", "Petra Lang from"},
	} {
		x := newExit(t)
		simon, leo, lara := x.user("Simon", "Hunziker"), x.student("Leo", "Keller"), x.student("Lara", "Wenger")
		x.exec(`UPDATE student_enrollments SET coach_user_id = $2::uuid WHERE student_id = $1::uuid`, lara, x.miriam)
		hers := x.ids(`SELECT e.student_id::text FROM student_enrollments e JOIN classes c USING (class_id) WHERE coalesce(e.coach_user_id, c.class_teacher_user_id) = $1::uuid AND e.student_id <> $2::uuid ORDER BY 1 LIMIT 1`, x.miriam, lara)
		x.nextYear(map[string][]string{x.lukas: {leo, lara}, x.miriam: hers})
		x.last, _ = time.Parse(time.DateOnly, c.last)
		x.plan.LastDay = x.last
		if !c.successor {
			x.plan.Successor, x.plan.Fallback = people.Taker{}, people.Taker{}
		}
		x.deputy(x.lukas, simon, "[2027-08-20,2027-09-01)")
		x.deputy(x.miriam, x.lukas, "[2027-08-20,2027-09-01)")
		x.familiesKnow()
		x.exec(`DELETE FROM notifications`)
		x.mustRun()
		heard := x.familyReads()
		if a, b, of := heard(leo), heard(lara), heard(hers[0]); a != c.leo || b != c.lara || of != c.ofMiriam {
			t.Errorf("%s: Leo %q, Lara %q, the child of Miriam %q; want %q, %q, %q", c.name, a, b, of, c.leo, c.lara, c.ofMiriam)
		}
	}
}

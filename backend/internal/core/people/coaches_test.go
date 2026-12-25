package people_test

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/helios57/schulkern/backend/internal/clock/clocktest"
	"github.com/helios57/schulkern/backend/internal/core/jobs"
	"github.com/helios57/schulkern/backend/internal/core/notify"
	"github.com/helios57/schulkern/backend/internal/core/people"
	corev1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/core/v1"
	"github.com/helios57/schulkern/backend/internal/testfx"
)

// The class list and coach changes of slice 1A.8 (UJ-17.S17, S18, E8) and the notices of the
// changes before it (UJ-17.S8, S49, UJ-01.S11).

// user returns an account's ID by its first and last name.
func (s *site) user(first, last string) string {
	return s.id(`SELECT user_id::text FROM users WHERE first_name = $1 AND last_name = $2`, first, last)
}

// notices returns "first last: kind" of every notification row of a kind ("" for all), sorted.
func (s *site) notices(kind string) []string {
	s.t.Helper()
	rows, err := s.pool.Query(context.Background(), `
		SELECT u.first_name || ' ' || u.last_name || ': ' || n.kind FROM notifications n JOIN users u USING (user_id)
		WHERE $1 = '' OR n.kind = $1 ORDER BY 1`, kind)
	if err != nil {
		s.t.Fatal(err)
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var x string
		if err := rows.Scan(&x); err != nil {
			s.t.Fatal(err)
		}
		out = append(out, x)
	}
	return out
}

// UJ-17.S17 (Go): the class list of today: 5 classes with grades, class teacher and size, the 6
// teachers with their coachees (summing to 55), the class teacher as coach without an own
// assignment, and a site narrows classes, coachees and counts.
func TestGetCoaching(t *testing.T) {
	s := newSite(t)
	ctx := s.as("UP-09")
	got, err := s.svc.GetCoaching(ctx, &corev1.GetCoachingRequest{})
	if err != nil {
		t.Fatal(err)
	}
	if len(got.GetClasses()) != 5 || len(got.GetCoaches()) != 6 || got.GetStudents() != 55 || len(got.GetCoachees()) != 55 {
		t.Fatalf("%d classes, %d coaches, %d students", len(got.GetClasses()), len(got.GetCoaches()), got.GetStudents())
	}
	sum, size := 0, 0
	for _, c := range got.GetCoaches() {
		sum += int(c.GetCoachees())
	}
	for _, c := range got.GetClasses() {
		size += int(c.GetStudents())
		if c.GetName() == "Basisstufe" && !slices.Equal(c.GetLevels(), []string{"Kindergarten", "Primarschule"}) {
			t.Fatalf("Basisstufe levels (UJ-17.S71): %v", c.GetLevels())
		}
		if c.GetName() == "OS 7/8" && !slices.Equal(c.GetLevels(), []string{"Orientierungsschule"}) {
			t.Fatalf("OS 7/8 levels: %v", c.GetLevels())
		}
		if c.GetName() == "OS 7/8" && (c.GetClassTeacherName() != "Petra Lang" || !slices.Equal(c.GetGrades(), []int32{9, 10})) {
			t.Fatalf("OS 7/8: %v", c)
		}
	}
	if sum != 55 || size != 55 {
		t.Fatalf("coachees %d, class sizes %d", sum, size)
	}
	lukas := s.user("Lukas", "Meier")
	var meier *corev1.CoachSummary
	for _, c := range got.GetCoaches() {
		if c.GetUserId() == lukas {
			meier = c
		}
	}
	mine := 0
	for _, c := range got.GetCoachees() {
		if c.GetCoachUserId() == lukas {
			mine++
		}
	}
	if meier == nil || meier.GetName() != "Lukas Meier" || !slices.Equal(meier.GetClassTeacherOf(), []string{"3./4. Klasse"}) ||
		int(meier.GetCoachees()) != mine || mine == 0 {
		t.Fatalf("Lukas Meier: %v, %d coachees listed", meier, mine)
	}
	// Leo Keller of 3./4. Klasse has no own assignment: the class teacher is his coach.
	leo := s.student("Leo", "Keller")
	if i := slices.IndexFunc(got.GetCoachees(), func(c *corev1.Coachee) bool { return c.GetStudentId() == leo }); i < 0 ||
		got.GetCoachees()[i].GetCoachUserId() != lukas || got.GetCoachees()[i].GetClassName() != "3./4. Klasse" {
		t.Fatal("Leo Keller's coach is not his class teacher")
	}

	// Two sites: Basisstufe at Spielhausen.
	bg := context.Background()
	var main, spielhausen string
	if err := s.pool.QueryRow(bg, `INSERT INTO sites (name) VALUES ('Lernwil') RETURNING site_id::text`).Scan(&main); err != nil {
		t.Fatal(err)
	}
	if err := s.pool.QueryRow(bg, `INSERT INTO sites (name) VALUES ('Spielhausen') RETURNING site_id::text`).Scan(&spielhausen); err != nil {
		t.Fatal(err)
	}
	if _, err := s.pool.Exec(bg, `UPDATE classes SET site_id = $1::uuid WHERE name = 'Basisstufe'`, spielhausen); err != nil {
		t.Fatal(err)
	}
	at, err := s.svc.GetCoaching(ctx, &corev1.GetCoachingRequest{SiteId: spielhausen})
	if err != nil {
		t.Fatal(err)
	}
	basis := s.count(`SELECT count(*) FROM student_enrollments e JOIN classes c USING (class_id) WHERE c.name = 'Basisstufe'`)
	if len(at.GetClasses()) != 1 || at.GetClasses()[0].GetName() != "Basisstufe" || int(at.GetStudents()) != basis ||
		len(at.GetSites()) != 2 || len(at.GetCoaches()) != 6 {
		t.Fatalf("at Spielhausen: %v", at)
	}
	rest, err := s.svc.GetCoaching(ctx, &corev1.GetCoachingRequest{SiteId: main})
	if err != nil || len(rest.GetClasses()) != 4 || int(rest.GetStudents()) != 55-basis {
		t.Fatalf("at the main building: %v, %v", rest, err)
	}
	if _, err := s.svc.GetCoaching(ctx, &corev1.GetCoachingRequest{SiteId: "x"}); code(err) != 3 {
		t.Fatalf("a bad site: %v", err)
	}
}

// UJ-17.S18 (Go): Lara Wenger and Tim Aebi move from Lukas Meier to Petra Lang with a message. Both
// get the new coach, two audit rows hold before → after, and in the same transaction Lara, Tim,
// their guardians, Lukas and Petra each get a notice (the coaches one per student) with the
// message, and each person one neutral email job; the school admin who moved them gets none.
func TestMoveCoachees(t *testing.T) {
	s := newSite(t)
	ctx, bg := s.as("UP-09"), context.Background()
	lara, tim := s.student("Lara", "Wenger"), s.student("Tim", "Aebi")
	lukas, petra := s.user("Lukas", "Meier"), s.user("Petra", "Lang")
	before := s.count(`SELECT count(*) FROM admin_audit_log`)
	got, err := s.svc.MoveCoachees(ctx, &corev1.MoveCoacheesRequest{IdempotencyKey: key(1), StudentIds: []string{lara, tim, lara},
		CoachUserId: petra, Message: "  Lukas Meier übernimmt die Basisstufe. "})
	if err != nil || got.GetMoved() != 2 {
		t.Fatalf("moved %v, %v", got, err)
	}
	for _, id := range []string{lara, tim} {
		if p := s.person(id); p.GetCoachName() != "Petra Lang" || !p.GetCoachIsClassTeacher() || p.GetCoachUserId() != petra {
			t.Fatalf("after the move: %v", p)
		}
	}
	if n := s.count(`SELECT count(*) FROM admin_audit_log WHERE action = 'COACH_CHANGED' AND field = 'coach'
		AND before_value = 'Lukas Meier' AND after_value = 'Petra Lang' AND subject_id = ANY($1::uuid[])`, []string{lara, tim}); n != 2 ||
		s.count(`SELECT count(*) FROM admin_audit_log`) != before+2 {
		t.Fatalf("%d audit rows of the move", n)
	}
	want := []string{
		"Bernhard Aebi: core.coach_changed", "Isabelle Wenger: core.coach_changed", "Lara Wenger: core.coach_changed",
		"Lukas Meier: core.coach_changed", "Lukas Meier: core.coach_changed", "Petra Lang: core.coach_changed", "Petra Lang: core.coach_changed",
		"Philipp Wenger: core.coach_changed", "Tim Aebi: core.coach_changed", "Ursula Aebi: core.coach_changed",
	}
	if got := s.notices(""); !slices.Equal(got, want) {
		t.Fatalf("notices %v", got)
	}
	var subject, actor string
	var payload []byte
	if err := s.pool.QueryRow(bg, `SELECT subject_kind || ':' || subject_id::text, actor_user_id::text, payload FROM notifications
		WHERE user_id = $1::uuid`, s.user("Lara", "Wenger")).Scan(&subject, &actor, &payload); err != nil {
		t.Fatal(err)
	}
	params, err := notify.ParseParams(payload)
	if err != nil || subject != "STUDENT:"+lara || actor != s.id(`SELECT user_id::text FROM users WHERE email = 'karin.tobler@example.ch'`) ||
		params != (notify.Params{Before: "Lukas Meier", After: "Petra Lang", Message: "Lukas Meier übernimmt die Basisstufe."}) {
		t.Fatalf("Lara's notice: %s %s %v %v", subject, actor, params, err)
	}
	if n := s.count(`SELECT count(*) FROM background_jobs WHERE kind = $1`, notify.JobNoticeEmail); n != 8 {
		t.Fatalf("%d email jobs, want one per person", n)
	}
	// The office's pages and the guardians' start pages follow live.
	if n := s.count(`SELECT count(*) FROM domain_events WHERE type = $1 AND entity_id = ANY($2::uuid[])`, people.EventType, []string{lara, tim}); n != 2 {
		t.Fatalf("%d office events", n)
	}
	_, isabelle := s.guardian(s.id(`SELECT email::text FROM users WHERE first_name = 'Isabelle' AND last_name = 'Wenger'`))
	if n := s.count(`SELECT count(*) FROM domain_events WHERE type = $1 AND $2 = ANY(scopes)`, people.ChildrenEventType, "user:"+isabelle); n != 1 {
		t.Fatalf("%d events to Isabelle's start page", n)
	}
	// The list shows the change.
	list, err := s.svc.GetCoaching(ctx, &corev1.GetCoachingRequest{})
	if err != nil || len(list.GetRecent()) != 2 || list.GetRecent()[0].GetBefore() != "Lukas Meier" || list.GetRecent()[0].GetAfter() != "Petra Lang" ||
		list.GetRecent()[0].GetActorName() != "Karin Tobler" {
		t.Fatalf("recent %v, %v", list.GetRecent(), err)
	}
	// The same key answers the same, and moves nobody again.
	again, err := s.svc.MoveCoachees(ctx, &corev1.MoveCoacheesRequest{IdempotencyKey: key(1), StudentIds: []string{lara}, CoachUserId: lukas})
	if err != nil || again.GetMoved() != 2 || s.person(lara).GetCoachUserId() != petra {
		t.Fatalf("repeated: %v, %v", again, err)
	}
	// Back to Lukas: an own assignment, since he is not their class teacher.
	if _, err := s.svc.MoveCoachees(ctx, &corev1.MoveCoacheesRequest{IdempotencyKey: key(2), StudentIds: []string{lara}, CoachUserId: lukas}); err != nil {
		t.Fatal(err)
	}
	if p := s.person(lara); p.GetCoachUserId() != lukas || p.GetCoachIsClassTeacher() {
		t.Fatalf("back: %v", p)
	}

	// The job mails each person once, neutral: a topic and a link, no child and no coach.
	clk := clocktest.NewFakeClock(testfx.FixtureStart())
	box := testfx.NewMailbox(t, clk)
	runner := jobs.NewRunner(s.pool, clk, quietLog())
	notify.NewSender(s.pool, box, "https://schule.example.ch", quietLog()).Register(runner)
	if _, err := runner.RunDue(bg); err != nil {
		t.Fatal(err)
	}
	mails := box.To(t, "petra.lang@example.ch")
	if len(mails) != 2 || !strings.Contains(mails[0].Text, "Coach-Wechsel") || !strings.Contains(mails[0].Text, "https://schule.example.ch/notifications") {
		t.Fatalf("Petra's mail %v", mails)
	}
	for _, m := range mails {
		for _, name := range []string{"Lara", "Tim", "Lukas", "Basisstufe"} {
			if strings.Contains(m.Text, name) || strings.Contains(m.Subject, name) {
				t.Fatalf("the email names %s: %v", name, m)
			}
		}
	}
	// Philipp Wenger is invited, not active: a notice, no email.
	philipp := s.id(`SELECT email::text FROM users WHERE first_name = 'Philipp' AND last_name = 'Wenger'`)
	if got := box.To(t, philipp); len(got) != 0 {
		t.Fatalf("Philipp's mail %v", got)
	}
	if got := box.To(t, "karin.tobler@example.ch"); len(got) != 0 {
		t.Fatalf("the admin's mail %v", got)
	}
}

// UJ-17.S18 (Go): an info-only guardian gets no notice about the child; a guardian without custody
// or academic view neither. A student without an own login gets none (notify's tests: the actor
// never gets one, also when she is among the people concerned).
func TestMoveCoachees_whoIsNotTold(t *testing.T) {
	s := newSite(t)
	ctx := s.as("UP-09")
	tim := s.student("Tim", "Aebi")
	ursula, _ := s.guardian(s.id(`SELECT email::text FROM users WHERE first_name = 'Ursula' AND last_name = 'Aebi'`))
	bernhard, _ := s.guardian(s.id(`SELECT email::text FROM users WHERE first_name = 'Bernhard' AND last_name = 'Aebi'`))
	if _, err := s.svc.SetGuardianFlags(ctx, &corev1.SetGuardianFlagsRequest{Reason: "Entscheid", IdempotencyKey: key(1), StudentId: tim, GuardianId: ursula,
		Flags: &corev1.GuardianFlags{Custody: true, InfoOnly: true}}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.svc.SetGuardianFlags(ctx, &corev1.SetGuardianFlagsRequest{Reason: "Entscheid", IdempotencyKey: key(2), StudentId: tim, GuardianId: bernhard,
		Flags: &corev1.GuardianFlags{Pickup: true}}); err != nil {
		t.Fatal(err)
	}
	// Ben Aeschlimann (Basisstufe) has no own login.
	ben := s.student("Ben", "Aeschlimann")
	if _, err := s.svc.MoveCoachees(ctx, &corev1.MoveCoacheesRequest{IdempotencyKey: key(3), StudentIds: []string{tim, ben},
		CoachUserId: s.user("Simon", "Hunziker")}); err != nil {
		t.Fatal(err)
	}
	got := s.notices(notify.KindCoachChanged)
	want := []string{
		"Daniela Aeschlimann: core.coach_changed", "Lukas Meier: core.coach_changed", "Marco Aeschlimann: core.coach_changed",
		"Miriam Hofer: core.coach_changed", "Simon Hunziker: core.coach_changed", "Simon Hunziker: core.coach_changed", "Tim Aebi: core.coach_changed",
	}
	if !slices.Equal(got, want) {
		t.Fatalf("notices %v", got)
	}

}

// UJ-17.E8 (Go): no students, no coach, or the coach they have already: nothing changes, no audit
// row, no notice. The secretary may move coachees (coach assignment); a teacher may not.
func TestMoveCoachees_refusals(t *testing.T) {
	s := newSite(t)
	ctx := s.as("UP-09")
	lara, petra, lukas := s.student("Lara", "Wenger"), s.user("Petra", "Lang"), s.user("Lukas", "Meier")
	audit := s.count(`SELECT count(*) FROM admin_audit_log`)
	long := strings.Repeat("x", people.MaxMessage+1)
	many := make([]string, people.MaxMove+1)
	for i := range many {
		many[i] = key(100 + i)
	}
	for i, c := range []struct {
		req  *corev1.MoveCoacheesRequest
		code uint32
		msg  string
	}{
		{&corev1.MoveCoacheesRequest{CoachUserId: petra}, 3, "students"},
		{&corev1.MoveCoacheesRequest{StudentIds: []string{"x"}, CoachUserId: petra}, 3, "students"},
		{&corev1.MoveCoacheesRequest{StudentIds: many, CoachUserId: petra}, 3, "students"},
		{&corev1.MoveCoacheesRequest{StudentIds: []string{lara}}, 3, "coach"},
		{&corev1.MoveCoacheesRequest{StudentIds: []string{lara}, CoachUserId: s.user("Karin", "Tobler")}, 3, "coach"},
		{&corev1.MoveCoacheesRequest{StudentIds: []string{lara}, CoachUserId: petra, Message: long}, 3, "message"},
		{&corev1.MoveCoacheesRequest{StudentIds: []string{lara}, CoachUserId: petra, Message: "a\nb"}, 3, "message"},
		{&corev1.MoveCoacheesRequest{StudentIds: []string{lara}, CoachUserId: lukas}, 9, "same_coach"},
		{&corev1.MoveCoacheesRequest{StudentIds: []string{key(99)}, CoachUserId: petra}, 5, "not found"},
	} {
		c.req.IdempotencyKey = key(i + 1)
		_, err := s.svc.MoveCoachees(ctx, c.req)
		if uint32(code(err)) != c.code || !strings.Contains(err.Error(), c.msg) {
			t.Fatalf("case %d: %v", i, err)
		}
	}
	if s.count(`SELECT count(*) FROM admin_audit_log`) != audit || s.count(`SELECT count(*) FROM notifications`) != 0 ||
		s.person(lara).GetCoachUserId() != lukas {
		t.Fatal("a refused move changed something")
	}
	if _, err := s.svc.MoveCoachees(s.as("UP-12"), &corev1.MoveCoacheesRequest{IdempotencyKey: key(50), StudentIds: []string{lara},
		CoachUserId: petra}); err != nil {
		t.Fatalf("the secretary: %v", err)
	}
	if _, err := s.svc.MoveCoachees(context.Background(), &corev1.MoveCoacheesRequest{IdempotencyKey: key(51)}); code(err) != 16 {
		t.Fatalf("without a session: %v", err)
	}
}

// UJ-17.S8, S49 (Go): a guardian whose rights or link change is told alone, also when she becomes
// info-only, with her rights before and after; a link to a known guardian tells her too. The
// child's other guardians get nothing. UJ-01.S11 (Go): a role change writes a notice besides its
// own email, so it queues no neutral email.
func TestGuardianAndRoleNotices(t *testing.T) {
	s := newSite(t)
	ctx := s.as("UP-09")
	elin := s.student("Elin", "Bucher")
	stefanEmail := s.id(`SELECT email::text FROM users WHERE first_name = 'Stefan' AND last_name = 'Bucher'`)
	stefan, stefanUser := s.guardian(stefanEmail)
	if _, err := s.svc.SetGuardianFlags(ctx, &corev1.SetGuardianFlagsRequest{Reason: "Entscheid", IdempotencyKey: key(1), StudentId: elin, GuardianId: stefan,
		Flags: &corev1.GuardianFlags{InfoOnly: true}}); err != nil {
		t.Fatal(err)
	}
	// Saving the same rights again tells nobody.
	if _, err := s.svc.SetGuardianFlags(ctx, &corev1.SetGuardianFlagsRequest{Reason: "Entscheid", IdempotencyKey: key(2), StudentId: elin, GuardianId: stefan,
		Flags: &corev1.GuardianFlags{InfoOnly: true}}); err != nil {
		t.Fatal(err)
	}
	if got := s.notices(""); !slices.Equal(got, []string{"Stefan Bucher: core.guardian_flags"}) {
		t.Fatalf("after the rights: %v", got)
	}
	var subject, related string
	var payload []byte
	if err := s.pool.QueryRow(context.Background(), `SELECT subject_kind || ':' || subject_id::text, related_id::text, payload FROM notifications`).
		Scan(&subject, &related, &payload); err != nil {
		t.Fatal(err)
	}
	params, _ := notify.ParseParams(payload)
	if subject != "ACCOUNT:"+stefanUser || related != elin || params != (notify.Params{Before: "custody,academic_view", After: "info_only"}) {
		t.Fatalf("Stefan's notice %s %s %v", subject, related, params)
	}

	// Mirjam is linked to Elin by mistake, then unlinked: two notices for her alone.
	if _, err := s.svc.LinkGuardian(ctx, &corev1.LinkGuardianRequest{IdempotencyKey: key(3), StudentId: elin, FirstName: "Mirjam",
		LastName: "Keller", Email: "mirjam@example.ch", Flags: &corev1.GuardianFlags{Custody: true, AcademicView: true}}); err != nil {
		t.Fatal(err)
	}
	mirjam, _ := s.guardian("mirjam@example.ch")
	if _, err := s.svc.UnlinkGuardian(ctx, &corev1.UnlinkGuardianRequest{IdempotencyKey: key(4), StudentId: elin, GuardianId: mirjam}); err != nil {
		t.Fatal(err)
	}
	// A new guardian, not yet invited, gets none.
	if _, err := s.svc.LinkGuardian(ctx, &corev1.LinkGuardianRequest{IdempotencyKey: key(5), StudentId: elin, FirstName: "Neu",
		LastName: "Bucher", Email: "neu.bucher@example.ch", Flags: &corev1.GuardianFlags{Custody: true}}); err != nil {
		t.Fatal(err)
	}
	want := []string{"Mirjam Keller: core.guardian_linked", "Mirjam Keller: core.guardian_unlinked", "Stefan Bucher: core.guardian_flags"}
	if got := s.notices(""); !slices.Equal(got, want) {
		t.Fatalf("after the links: %v", got)
	}
	if n := s.count(`SELECT count(*) FROM background_jobs WHERE kind = $1`, notify.JobNoticeEmail); n != 3 {
		t.Fatalf("%d email jobs", n)
	}

	// Petra Lang gets Sekretariat: a notice, and only the role change's own email.
	petra := s.user("Petra", "Lang")
	if _, err := s.setRoles(ctx, &corev1.SetRolesRequest{IdempotencyKey: key(6), Id: petra,
		Roles: []corev1.Role{corev1.Role_ROLE_TEACHER, corev1.Role_ROLE_SECRETARY}}); err != nil {
		t.Fatal(err)
	}
	if got := s.notices(notify.KindRolesChanged); !slices.Equal(got, []string{"Petra Lang: core.roles_changed"}) {
		t.Fatalf("after the roles: %v", got)
	}
	if err := s.pool.QueryRow(context.Background(), `SELECT payload FROM notifications WHERE kind = $1`, notify.KindRolesChanged).Scan(&payload); err != nil {
		t.Fatal(err)
	}
	if params, _ := notify.ParseParams(payload); params != (notify.Params{Before: "TEACHER", After: "TEACHER,SECRETARY"}) {
		t.Fatalf("the roles' notice %v", params)
	}
	if n := s.count(`SELECT count(*) FROM background_jobs WHERE kind = $1`, notify.JobNoticeEmail); n != 3 {
		t.Fatalf("%d email jobs after the roles", n)
	}
}

// A move or a read whose database fails reports the error and changes nothing.
func TestCoaching_brokenDatabase(t *testing.T) {
	s := newSite(t)
	bg := context.Background()
	lara, petra := s.student("Lara", "Wenger"), s.user("Petra", "Lang")
	karin := s.id(`SELECT user_id::text FROM users WHERE email = 'karin.tobler@example.ch'`)
	now, day := s.clock.Now(), time.Date(2027, 1, 11, 0, 0, 0, 0, time.UTC)
	broken := func() pgx.Tx {
		tx, err := s.pool.Begin(bg)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := tx.Exec(bg, `SELECT 1/0`); err == nil {
			t.Fatal("the division did not fail")
		}
		return tx
	}
	calls := map[string]func(tx pgx.Tx) error{
		"MoveCoachees": func(tx pgx.Tx) error {
			_, err := people.MoveCoachees(bg, tx, now, day, people.Actor{UserID: karin}, []string{lara}, petra, "", notify.NewBatch(karin, now))
			return err
		},
		"ReadCoaching": func(tx pgx.Tx) error { _, err := people.ReadCoaching(bg, tx, day, ""); return err },
		"RecentCoachChanges": func(tx pgx.Tx) error {
			_, err := people.RecentCoachChanges(bg, tx, 5)
			return err
		},
	}
	for name, call := range calls {
		tx := broken()
		if err := call(tx); err == nil || errors.Is(err, people.ErrNotFound) {
			t.Errorf("%s in a broken transaction: %v", name, err)
		}
		_ = tx.Rollback(bg)
	}
	ctx := s.as("UP-09")
	s.pool.Close()
	rpcs := map[string]func() error{
		"GetCoaching": func() error { _, err := s.svc.GetCoaching(ctx, &corev1.GetCoachingRequest{}); return err },
		"MoveCoachees": func() error {
			_, err := s.svc.MoveCoachees(ctx, &corev1.MoveCoacheesRequest{IdempotencyKey: key(1), StudentIds: []string{lara}, CoachUserId: petra})
			return err
		},
	}
	for name, call := range rpcs {
		if err := call(); code(err) != codes.Internal || status.Convert(err).Message() != "internal" {
			t.Errorf("%s: %v", name, err)
		}
	}
}

// A notice that cannot be written fails its change: nothing changes, and the RPC answers INTERNAL
// (the notice belongs to the change's transaction, ADR-23).
func TestNotices_failTheChange(t *testing.T) {
	s := newSite(t)
	ctx, bg := s.as("UP-09"), context.Background()
	lara, petra := s.student("Lara", "Wenger"), s.user("Petra", "Lang")
	elin := s.student("Elin", "Bucher")
	stefan, _ := s.guardian(s.id(`SELECT email::text FROM users WHERE first_name = 'Stefan' AND last_name = 'Bucher'`))
	audit := s.count(`SELECT count(*) FROM admin_audit_log`)
	for _, table := range []string{"notifications", "background_jobs"} {
		if _, err := s.pool.Exec(bg, `
			CREATE OR REPLACE FUNCTION refuse() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN RAISE EXCEPTION 'refused'; END $$;
			DROP TRIGGER IF EXISTS refuse ON notifications; DROP TRIGGER IF EXISTS refuse ON background_jobs;
			CREATE TRIGGER refuse BEFORE INSERT ON `+table+` FOR EACH ROW EXECUTE FUNCTION refuse()`); err != nil {
			t.Fatal(err)
		}
		calls := map[string]func(n int) error{
			"MoveCoachees": func(n int) error {
				_, err := s.svc.MoveCoachees(ctx, &corev1.MoveCoacheesRequest{IdempotencyKey: key(n), StudentIds: []string{lara}, CoachUserId: petra})
				return err
			},
			"SetGuardianFlags": func(n int) error {
				_, err := s.svc.SetGuardianFlags(ctx, &corev1.SetGuardianFlagsRequest{Reason: "Entscheid", IdempotencyKey: key(n), StudentId: elin, GuardianId: stefan,
					Flags: &corev1.GuardianFlags{InfoOnly: true}})
				return err
			},
			"UnlinkGuardian": func(n int) error {
				_, err := s.svc.UnlinkGuardian(ctx, &corev1.UnlinkGuardianRequest{IdempotencyKey: key(n), StudentId: elin, GuardianId: stefan})
				return err
			},
			"LinkGuardian": func(n int) error {
				_, err := s.svc.LinkGuardian(ctx, &corev1.LinkGuardianRequest{IdempotencyKey: key(n), StudentId: elin, FirstName: "Mirjam",
					LastName: "Keller", Email: "mirjam@example.ch", Flags: &corev1.GuardianFlags{Custody: true}})
				return err
			},
			"SetRoles": func(n int) error {
				_, err := s.setRoles(ctx, &corev1.SetRolesRequest{IdempotencyKey: key(n), Id: petra,
					Roles: []corev1.Role{corev1.Role_ROLE_TEACHER, corev1.Role_ROLE_SECRETARY}})
				return err
			},
		}
		n := 0
		for name, call := range calls {
			n++
			if table == "background_jobs" && name == "SetRoles" {
				continue // the role change's own email is a job too; covered by the notifications pass
			}
			if err := call(n + len(table)*10); code(err) != codes.Internal {
				t.Errorf("%s with %s refused: %v", name, table, err)
			}
		}
	}
	if s.count(`SELECT count(*) FROM admin_audit_log`) != audit || s.person(lara).GetCoachName() != "Lukas Meier" {
		t.Fatal("a change without its notices was kept")
	}
}

// Two moves of the same student at once: the second waits for the first's lock and then reads the
// coach the first one set, so its audit row names that coach as before and that coach is told; a
// second move to the same coach is refused as same_coach.
func TestMoveCoachees_concurrent(t *testing.T) {
	s := newSite(t)
	bg := context.Background()
	lara := s.student("Lara", "Wenger")
	petra, simon := s.user("Petra", "Lang"), s.user("Simon", "Hunziker")
	karin := s.id(`SELECT user_id::text FROM users WHERE email = 'karin.tobler@example.ch'`)
	actor := people.Actor{UserID: karin}
	now, day := s.clock.Now(), time.Date(2027, 1, 11, 0, 0, 0, 0, time.UTC)
	move := func(target string) error {
		t.Helper()
		first, err := s.pool.Begin(bg)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = first.Rollback(bg) }()
		if _, err := people.MoveCoachees(bg, first, now, day, actor, []string{lara}, petra, "", notify.NewBatch(karin, now)); err != nil {
			t.Fatal(err)
		}
		done := make(chan error, 1)
		go func() {
			tx, err := s.pool.Begin(bg)
			if err != nil {
				done <- err
				return
			}
			defer func() { _ = tx.Rollback(bg) }()
			if _, err := people.MoveCoachees(bg, tx, now, day, actor, []string{lara}, target, "", notify.NewBatch(karin, now)); err != nil {
				done <- err
				return
			}
			done <- tx.Commit(bg)
		}()
		testfx.Eventually(t, "the second move waits for the lock", func() bool {
			return s.count(`SELECT count(*) FROM pg_stat_activity WHERE datname = current_database() AND wait_event_type = 'Lock'`) == 1
		})
		if err := first.Commit(bg); err != nil {
			t.Fatal(err)
		}
		return <-done
	}
	if err := move(simon); err != nil {
		t.Fatal(err)
	}
	if n := s.count(`SELECT count(*) FROM admin_audit_log WHERE action = 'COACH_CHANGED' AND before_value = 'Petra Lang' AND after_value = 'Simon Hunziker'`); n != 1 {
		t.Fatalf("%d audit rows Petra Lang → Simon Hunziker", n)
	}
	if n := s.count(`SELECT count(*) FROM notifications WHERE user_id = $1::uuid AND kind = $2`, petra, notify.KindCoachChanged); n != 2 {
		t.Fatalf("Petra Lang has %d notices, want one per move", n)
	}
	if p := s.person(lara); p.GetCoachUserId() != simon {
		t.Fatalf("after both: %v", p)
	}
	// Back with Simon; two moves to Petra at once: the second is refused.
	if err := move(petra); !errors.Is(err, people.ErrSameCoach) {
		t.Fatalf("the second move to the same coach: %v", err)
	}
	if n := s.count(`SELECT count(*) FROM admin_audit_log WHERE action = 'COACH_CHANGED'`); n != 3 {
		t.Fatalf("%d coach changes, want 3", n)
	}
}

// UJ-17.S84: a next school year next to the running one does not change the class list of today.
func TestReadCoaching_aYearAheadIsNotShown(t *testing.T) {
	s := newSite(t)
	ctx := s.as("UP-09")
	if _, err := s.pool.Exec(context.Background(), `INSERT INTO academic_years (name, period, released_at) VALUES ('2027/28', '[2027-08-16,2028-08-01)', '2026-08-17')`); err != nil {
		t.Fatal(err)
	}
	got, err := s.svc.GetCoaching(ctx, &corev1.GetCoachingRequest{})
	if err != nil || len(got.GetClasses()) != 5 || got.GetStudents() != 55 {
		t.Fatalf("%d classes, %d students, %v", len(got.GetClasses()), got.GetStudents(), err)
	}
}

// laraInAClass takes Lara without an own coach, so her coach is the class teacher, and returns her class, its name, the
// class teacher and another teacher to change it to.
func (s *site) laraInAClass() (lara, class, name, teacher, other string) {
	s.t.Helper()
	lara = s.student("Lara", "Wenger")
	if _, err := s.pool.Exec(context.Background(), `UPDATE student_enrollments SET coach_user_id = NULL WHERE student_id = $1::uuid`, lara); err != nil {
		s.t.Fatal(err)
	}
	class = s.id(`SELECT class_id::text FROM student_enrollments WHERE student_id = $1::uuid AND active_period @> DATE '2027-01-11'`, lara)
	name = s.id(`SELECT name FROM classes WHERE class_id = $1::uuid`, class)
	teacher = s.id(`SELECT coalesce(class_teacher_user_id::text, '') FROM classes WHERE class_id = $1::uuid`, class)
	other = s.user("Petra", "Lang")
	if teacher == "" || teacher == other {
		other = s.user("Simon", "Hunziker")
	}
	return lara, class, name, teacher, other
}

// SaveClass changing the class teacher waits for a move of a student of the class that is still running and then
// lists the students without an own coach as they are: the one the move gave a coach is not left to the new teacher
// (no wrong notice, no wrong list for the confirmation *no_coach*).
func TestSaveClass_waitsForAMoveOfItsStudents(t *testing.T) {
	s := newSite(t)
	bg := context.Background()
	lara, class, name, teacher, other := s.laraInAClass()
	petra := ""
	for _, c := range [][2]string{{"Petra", "Lang"}, {"Simon", "Hunziker"}, {"Lukas", "Meier"}} {
		if id := s.user(c[0], c[1]); id != teacher && id != other {
			petra = id
			break
		}
	}
	karin := s.id(`SELECT user_id::text FROM users WHERE email = 'karin.tobler@example.ch'`)
	actor := people.Actor{UserID: karin}
	now, day := s.clock.Now(), time.Date(2027, 1, 11, 0, 0, 0, 0, time.UTC)
	first, err := s.pool.Begin(bg)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = first.Rollback(bg) }()
	if _, err := people.MoveCoachees(bg, first, now, day, actor, []string{lara}, petra, "", notify.NewBatch(karin, now)); err != nil {
		t.Fatal(err)
	}
	type result struct {
		saved people.ClassSaved
		err   error
	}
	done := make(chan result, 1)
	go func() {
		tx, err := s.pool.Begin(bg)
		if err != nil {
			done <- result{err: err}
			return
		}
		defer func() { _ = tx.Rollback(bg) }()
		saved, err := people.SaveClass(bg, tx, now, day, actor, people.ClassSave{ID: class, ClassFields: people.ClassFields{Name: name, TeacherID: other}}, notify.NewBatch(karin, now))
		if err == nil {
			err = tx.Commit(bg)
		}
		done <- result{saved, err}
	}()
	testfx.Eventually(t, "SaveClass waits for the move", func() bool {
		return s.count(`SELECT count(*) FROM pg_stat_activity WHERE datname = current_database() AND wait_event_type = 'Lock'`) == 1
	})
	if err := first.Commit(bg); err != nil {
		t.Fatal(err)
	}
	r := <-done
	if r.err != nil {
		t.Fatal(r.err)
	}
	if slices.Contains(r.saved.Moved, lara) {
		t.Fatalf("Lara has her own coach since the move, yet the class change lists her as moved: %v", r.saved.Moved)
	}
	if got := s.person(lara).GetCoachUserId(); got != petra {
		t.Fatalf("Lara's coach after both: %s, want the one of the move", got)
	}
}

// A coach's change of a student's level (LockCoachOf) waits for a change of the class teacher that is still running and
// then reads the new class teacher: the old one is not her coach any more, the new one is.
func TestLockCoachOf_waitsForAChangeOfTheClassTeacher(t *testing.T) {
	s := newSite(t)
	bg := context.Background()
	lara, class, name, teacher, other := s.laraInAClass()
	karin := s.id(`SELECT user_id::text FROM users WHERE email = 'karin.tobler@example.ch'`)
	actor := people.Actor{UserID: karin}
	now, day := s.clock.Now(), time.Date(2027, 1, 11, 0, 0, 0, 0, time.UTC)
	first, err := s.pool.Begin(bg)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = first.Rollback(bg) }()
	if _, err := people.SaveClass(bg, first, now, day, actor, people.ClassSave{ID: class, ClassFields: people.ClassFields{Name: name, TeacherID: other}}, notify.NewBatch(karin, now)); err != nil {
		t.Fatal(err)
	}
	type result struct {
		old, now bool
		err      error
	}
	done := make(chan result, 1)
	go func() {
		tx, err := s.pool.Begin(bg)
		if err != nil {
			done <- result{err: err}
			return
		}
		defer func() { _ = tx.Rollback(bg) }()
		old, err := people.LockCoachOf(bg, tx, day, lara, teacher)
		if err != nil {
			done <- result{err: err}
			return
		}
		cur, err := people.LockCoachOf(bg, tx, day, lara, other)
		done <- result{old, cur, err}
	}()
	testfx.Eventually(t, "LockCoachOf waits for the class change", func() bool {
		return s.count(`SELECT count(*) FROM pg_stat_activity WHERE datname = current_database() AND wait_event_type = 'Lock'`) == 1
	})
	if err := first.Commit(bg); err != nil {
		t.Fatal(err)
	}
	r := <-done
	if r.err != nil || r.old || !r.now {
		t.Fatalf("after the change: the old class teacher is her coach %v, the new one %v, %v", r.old, r.now, r.err)
	}
}

package staff_test

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"google.golang.org/grpc/codes"

	"github.com/helios57/schulkern/backend/internal/clock"
	"github.com/helios57/schulkern/backend/internal/core/auth"
	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/jobs"
	"github.com/helios57/schulkern/backend/internal/core/people"
	"github.com/helios57/schulkern/backend/internal/core/schoolyear"
	"github.com/helios57/schulkern/backend/internal/core/settings"
	"github.com/helios57/schulkern/backend/internal/core/staff"
	commonv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/common/v1"
	corev1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/core/v1"
	"github.com/helios57/schulkern/backend/internal/seed"
)

const petraEmail = "petra.lang@example.ch"

func day(y, m, d int32) *commonv1.LocalDate { return &commonv1.LocalDate{Year: y, Month: m, Day: d} }

// friday is the last day of the exits below: the fixtures start on Monday, 11 January 2027.
var friday = day(2027, 1, 15)

func (f *fixture) plan(ctx context.Context, n int, req *corev1.PlanStaffExitRequest) (*corev1.StaffExit, []string, error) {
	req.IdempotencyKey = key(n)
	if req.LastDay == nil {
		req.LastDay = friday
	}
	res, err := f.svc.PlanStaffExit(ctx, req)
	return res.GetExit(), res.GetWarnings(), err
}

func (f *fixture) standing(t *testing.T, ctx context.Context, userID string) *corev1.StaffExit {
	t.Helper()
	res, err := f.svc.GetStaffStanding(ctx, &corev1.GetStaffStandingRequest{UserId: userID})
	if err != nil {
		t.Fatal(err)
	}
	return res.GetExit()
}

func (f *fixture) text(t *testing.T, sql string, args ...any) string {
	t.Helper()
	var s string
	if err := f.pool.QueryRow(context.Background(), sql, args...).Scan(&s); err != nil {
		t.Fatalf("%s: %v", sql, err)
	}
	return s
}

// Simon Hunziker leads *OS 9* of 2027/28 and is the coach of Mael there by hand; his exit on 25.06.2027 is carried out before that year is released. Ruth
// Ammann gets what he holds in the running year and nothing of the next one: the page of the exit says where that is decided, and there it stays open.
//
// @UJ-07.E36
func TestExit_nothingOfTheYearInPreparation(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	date := func(y int, m time.Month, d int) time.Time { return time.Date(y, m, d, 0, 0, 0, 0, time.UTC) }
	if err := settings.SaveCalendar(ctx, f.pool, date(2027, 5, 10), settings.Calendar{First: date(2027, 8, 16), Last: date(2028, 7, 7)}); err != nil {
		t.Fatal(err)
	}
	f.clock.Set(time.Date(2027, 6, 14, 9, 0, 0, 0, clock.Zurich))
	karin, karinID, _ := f.signIn(t, seed.Karin.Email)
	simon, ruth := f.text(t, `SELECT user_id::text FROM users WHERE last_name = 'Hunziker'`), f.text(t, `SELECT user_id::text FROM users WHERE last_name = 'Ammann'`)
	y, ok, err := schoolyear.InPreparation(ctx, f.pool)
	if err != nil || !ok {
		t.Fatal(ok, err)
	}
	f.exec(t, `UPDATE classes SET name = 'OS 9' WHERE academic_year_id = $1::uuid AND class_teacher_user_id = $2::uuid`, y.ID, simon)
	mael := f.text(t, `SELECT student_id::text FROM students WHERE first_name = 'Mael'`)
	if err := pgx.BeginFunc(ctx, f.pool, func(tx pgx.Tx) error {
		_, err := schoolyear.SaveStudents(ctx, tx, f.clock.Now(), schoolyear.Actor{UserID: karinID.UserID, Roles: karinID.Roles}, y.ID, []schoolyear.Save{{StudentID: mael, Choice: schoolyear.Choice{CoachID: &simon}}})
		return err
	}); err != nil {
		t.Fatal(err)
	}
	const led = `SELECT coalesce(string_agg(a.name || ' ' || c.name, ', ' ORDER BY a.name, c.name), '') FROM classes c JOIN academic_years a USING (academic_year_id) WHERE class_teacher_user_id = $1::uuid`
	if got := f.text(t, led, simon); got != "2026/27 OS 8/9, 2027/28 OS 9" {
		t.Fatalf("he leads %s", got)
	}
	andrea := f.text(t, `SELECT user_id::text FROM users WHERE last_name = 'Brunner'`) // she leads no class and coaches nobody
	last := day(2027, 6, 25)
	for id, year := range map[string]string{simon: "2027/28", andrea: ""} {
		preview, err := f.svc.PreviewStaffExit(karin, &corev1.PreviewStaffExitRequest{UserId: id, LastDay: last})
		if err != nil || preview.GetPreparedYear() != year {
			t.Errorf("the page of the exit names %q, want %q (%v)", preview.GetPreparedYear(), year, err)
		}
	}
	if _, _, err := f.plan(karin, 1, &corev1.PlanStaffExitRequest{UserId: simon, SuccessorUserId: ruth, LastDay: last}); err != nil {
		t.Fatal(err)
	}
	open := func() (out []string) {
		t.Helper()
		students, err := schoolyear.Students(ctx, f.pool, y.ID, "")
		if err != nil {
			t.Fatal(err)
		}
		classes, err := schoolyear.Classes(ctx, f.pool, y.ID)
		if err != nil {
			t.Fatal(err)
		}
		points, err := schoolyear.Open(ctx, f.pool, y, students, nil, classes)
		if err != nil {
			t.Fatal(err)
		}
		for _, p := range points {
			if p.Kind == schoolyear.OpenLeaves {
				out = append(out, p.Person+" "+strings.Join(p.Classes, ",")+" "+strings.Join(p.Names, ","))
			}
		}
		return out
	}
	want := []string{"Simon Hunziker OS 9 Mael Wyss"}
	if got := open(); !slices.Equal(got, want) {
		t.Errorf("before the last day: %q", got)
	}
	f.clock.Set(time.Date(2027, 6, 25, 23, 59, 0, 0, clock.Zurich))
	f.run(t)
	if got := f.account(t, simon); got != "LOCKED:0" {
		t.Fatalf("his account: %s", got)
	}
	if got := f.text(t, led, ruth) + " | " + f.text(t, led, simon); got != "2026/27 OS 8/9 | 2027/28 OS 9" {
		t.Errorf("who leads what after the handover: %s", got)
	}
	if got := f.text(t, `SELECT coach_user_id::text FROM year_student_choices WHERE student_id = $1::uuid`, mael); got != simon {
		t.Errorf("the coach by hand is %s", got)
	}
	if got := open(); !slices.Equal(got, want) {
		t.Errorf("after the last day: %q", got)
	}
}

// svcExit plans and lifts the exit of a staff member.
func (f *fixture) svcExit(ctx context.Context, userID, successor string) error {
	_, _, err := f.plan(ctx, 90, &corev1.PlanStaffExitRequest{UserId: userID, SuccessorUserId: successor, OverrideReason: "geht so"})
	return err
}

const coachees = `SELECT count(*) FROM student_enrollments e JOIN classes c USING (class_id)
	WHERE coalesce(e.coach_user_id, c.class_teacher_user_id) = $1::uuid AND upper(e.active_period) > '2027-01-16'`

// UJ-11.S4, S41, E4 (Go): planned, an exit changes nothing until 23:59 of the last day; then the led class and the
// coachees go to the successor, the sessions and keys end, everyone concerned is told once, and the past stays. The role
// as a guardian stays, and with it the account.
func TestExit_handsOverAtTheEndOfTheDay(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	karin, karinID, _ := f.signIn(t, seed.Karin.Email)
	_, lukasID, tokens := f.signIn(t, seed.Lukas.Email)
	lukas, petra := lukasID.UserID, f.id(t, petraEmail)
	f.exec(t, `UPDATE users SET roles = roles | $2 WHERE user_id = $1::uuid`, lukas, int32(authz.RoleGuardian))
	f.exec(t, `INSERT INTO api_keys (user_id, name, key_hash, mode, roles, created_at, expires_at)
		VALUES ($1::uuid, 'Werkzeug', decode(repeat('02', 32), 'hex'), 'READ', 4, $2::timestamptz, $2::timestamptz + interval '30 days')`, lukas, f.clock.Now())
	// Lukas has a deputy, and stands in for Miriam Hofer from the day after his exit on.
	andrea := f.id(t, seed.Andrea.Email)
	miriam := f.id(t, "miriam.hofer@example.ch")
	f.exec(t, `INSERT INTO coach_deputies (coach_user_id, deputy_user_id, period, set_at) VALUES
		($1::uuid, $2::uuid, '[2027-01-12,2027-02-01)', $4), ($3::uuid, $1::uuid, '[2027-01-13,2027-01-30)', $4)`, lukas, miriam, miriam, f.clock.Now())
	before, hers := f.count(t, coachees, lukas), f.count(t, coachees, petra)

	preview, err := f.svc.PreviewStaffExit(karin, &corev1.PreviewStaffExitRequest{UserId: lukas, LastDay: friday})
	if err != nil {
		t.Fatal(err)
	}
	var items []string
	for _, i := range preview.GetItems() {
		items = append(items, i.GetKind()+strings.Join(i.GetNames(), ","))
	}
	if !slices.Equal(items, []string{"classes3./4. Klasse", "coachees", "deputies"}) || int(preview.GetItems()[1].GetCount()) != before ||
		!slices.Equal(preview.GetEndingRoles(), []corev1.Role{corev1.Role_ROLE_TEACHER}) {
		t.Fatalf("the preview: %v", preview)
	}

	x, warnings, err := f.plan(karin, 1, &corev1.PlanStaffExitRequest{UserId: lukas, SuccessorUserId: petra, Message: " Danke, dass du übernimmst. "})
	if err != nil || len(warnings) != 0 || x.GetSuccessorName() != "Petra Lang" || x.GetMessage() != "Danke, dass du übernimmst." || x.GetVersion() != 1 ||
		x.GetState() != corev1.StaffExitState_STAFF_EXIT_STATE_PLANNED {
		t.Fatalf("planned: %v, %v, %v", x, warnings, err)
	}
	if n := f.newest(t, lukas, lukasID.Roles); n.Topic != "Dein Austritt" || n.What != "Geplant auf 15.01.2027, 23:59. Petra Lang übernimmt deine Aufgaben" ||
		n.Message != x.GetMessage() || n.By != "Karin Tobler (Schulleitung)" {
		t.Fatalf("Lukas' notice: %+v", n)
	}
	if n := f.newest(t, petra, authz.RoleTeacher); n.Topic != "Austritt von Lukas Meier" || n.What != "Geplant auf 15.01.2027. Du bist die Nachfolge" || n.Message != x.GetMessage() {
		t.Fatalf("Petra's notice: %+v", n)
	}
	f.clock.Set(time.Date(2027, 1, 15, 23, 58, 59, 0, clock.Zurich))
	f.run(t)
	if _, _, err := f.auth.Refresh(ctx, tokens.Refresh); err != nil || f.count(t, coachees, lukas) != before {
		t.Fatalf("something changed before the end of the day: %v", err)
	}
	told := f.count(t, `SELECT count(*) FROM notifications`)
	f.clock.Set(time.Date(2027, 1, 15, 23, 59, 0, 0, clock.Zurich))
	f.run(t)
	f.run(t) // nothing is done twice

	if !slices.Contains(f.ended, lukasID.SessionID) || !slices.Contains(f.facts, petra) || !slices.Contains(f.facts, lukas) || !slices.Contains(f.facts, miriam) {
		t.Errorf("ended %v, facts %v", f.ended, f.facts)
	}
	if _, _, err := f.auth.Refresh(ctx, tokens.Refresh); err == nil {
		t.Error("his refresh token still works")
	}
	if got := f.text(t, `SELECT status || ':' || roles FROM users WHERE user_id = $1::uuid`, lukas); got != "ACTIVE:1" {
		t.Errorf("his account: %s", got)
	}
	if n := f.count(t, `SELECT count(*) FROM api_keys WHERE user_id = $1::uuid AND revoked_at IS NULL`, lukas); n != 0 {
		t.Errorf("%d keys work", n)
	}
	if left, now := f.count(t, coachees, lukas), f.count(t, coachees, petra); left != 0 || now != before+hers {
		t.Errorf("%d coachees left, %d with the successor, want %d", left, now, before+hers)
	}
	if got := f.text(t, `SELECT c.class_teacher_user_id::text || ':' || (SELECT source_value FROM field_overrides WHERE entity = 'CLASS' AND entity_id = c.class_id AND field = 'class_teacher')
		FROM classes c WHERE c.name = '3./4. Klasse'`); got != petra+":"+lukas {
		t.Errorf("the class: %s", got)
	}
	if got := f.text(t, `SELECT string_agg(coach_user_id || '>' || deputy_user_id || ' ' || period, ';' ORDER BY lower(period), upper(period)) FROM coach_deputies`); got !=
		lukas+">"+miriam+" [2027-01-12,2027-01-16);"+miriam+">"+lukas+" [2027-01-13,2027-01-16);"+miriam+">"+petra+" [2027-01-16,2027-01-30)" {
		t.Errorf("the deputies: %s", got)
	}
	n := f.newest(t, petra, authz.RoleTeacher)
	if n.Topic != "Übergabe von Lukas Meier" || !strings.HasPrefix(n.What, "Du übernimmst 1 Klassenleitung, ") || !strings.HasSuffix(n.What, "Coachees und 1 Stellvertretung") ||
		n.Message != "Danke, dass du übernimmst." || n.By != "Karin Tobler (Schulleitung)" {
		t.Errorf("Petra's notice: %+v", n)
	}
	// One entry per child for each of her family; Lukas and Petra get none of the single changes, and nobody two about one child.
	if n := f.count(t, `SELECT count(*) FROM notifications WHERE kind = 'core.coach_changed' AND user_id IN ($1::uuid, $2::uuid)`, lukas, petra); n != 0 {
		t.Errorf("%d notices of single coachees for the two", n)
	}
	if n := f.count(t, `SELECT count(*) FROM (SELECT user_id, subject_id FROM notifications WHERE kind = 'core.coach_changed' GROUP BY 1, 2 HAVING count(*) > 1) x`); n != 0 {
		t.Errorf("%d people told twice of one child", n)
	}
	mirjam := f.id(t, seed.Mirjam.Email)
	if n := f.newest(t, mirjam, authz.RoleGuardian); !strings.Contains(n.What, "Lukas Meier → Petra Lang. Lukas Meier verlässt die Schule. Petra Lang übernimmt.") {
		t.Errorf("Mirjam's notice: %+v", n)
	}
	if got := f.count(t, `SELECT count(*) FROM notifications`); got <= told {
		t.Error("nobody was told")
	}
	// The page stays, as a staff member who left; a role can be given back.
	if x := f.standing(t, karin, lukas); x.GetState() != corev1.StaffExitState_STAFF_EXIT_STATE_DONE || x.GetSuccessorName() != "Petra Lang" {
		t.Errorf("the standing: %v", x)
	}
	if n := f.count(t, `SELECT count(*) FROM admin_audit_log WHERE subject_id = $1::uuid AND action IN ('EXIT_PLANNED', 'EXIT_DONE') AND actor_user_id = $2::uuid`, lukas, karinID.UserID); n != 3 {
		t.Errorf("%d rows of the exit in the trail", n)
	}
	// He signs in as Mia's father, without a second factor.
	if _, id, _ := f.signIn(t, seed.Lukas.Email); id.State != auth.StateFull || id.Roles != authz.RoleGuardian {
		t.Errorf("signed in again: %+v", id)
	}
	_ = andrea
}

// UJ-11.S41, E40 (Go): a change moves the day and tells both, another successor and the former one; the job of the old day
// finds nothing to do; a lifted exit never runs. Two admins do not overwrite each other.
func TestExit_changedAndLifted(t *testing.T) {
	f := setup(t)
	karin, _, _ := f.signIn(t, seed.Karin.Email)
	lukas, petra, andrea := f.id(t, seed.Lukas.Email), f.id(t, petraEmail), f.id(t, seed.Andrea.Email)
	if _, _, err := f.plan(karin, 1, &corev1.PlanStaffExitRequest{UserId: lukas, SuccessorUserId: petra}); err != nil {
		t.Fatal(err)
	}
	_, _, err := f.plan(karin, 2, &corev1.PlanStaffExitRequest{UserId: lukas, SuccessorUserId: petra, LastDay: day(2027, 1, 29)})
	want(t, "a page that shows no exit", err, codes.Aborted, "stale")
	x, _, err := f.plan(karin, 3, &corev1.PlanStaffExitRequest{UserId: lukas, SuccessorUserId: petra, LastDay: day(2027, 1, 29), Version: 1})
	if err != nil || x.GetVersion() != 2 {
		t.Fatalf("changed: %v, %v", x, err)
	}
	if n := f.newest(t, petra, authz.RoleTeacher); n.What != "Geplant auf 15.01.2027 → 29.01.2027. Du bist die Nachfolge" {
		t.Errorf("Petra's notice: %s", n.What)
	}
	// The same again changes nothing and tells nobody.
	told := f.count(t, `SELECT count(*) FROM notifications`)
	if same, _, err := f.plan(karin, 4, &corev1.PlanStaffExitRequest{UserId: lukas, SuccessorUserId: petra, LastDay: day(2027, 1, 29), Version: 2}); err != nil || same.GetVersion() != 2 ||
		f.count(t, `SELECT count(*) FROM notifications`) != told {
		t.Errorf("unchanged: %v, %v", same, err)
	}
	// Andrea is no teacher: a warning, then a reason.
	req := &corev1.PlanStaffExitRequest{UserId: lukas, SuccessorUserId: andrea, LastDay: day(2027, 1, 29), Version: 2}
	if x, warnings, err := f.plan(karin, 5, req); err != nil || x != nil || !slices.Equal(warnings, []string{staff.WarningSuccessorNoTeacher}) || f.standing(t, karin, lukas).GetVersion() != 2 {
		t.Fatalf("the warning: %v, %v, %v", x, warnings, err)
	}
	req.OverrideReason = "Übernimmt ab Februar als Lehrperson"
	if x, warnings, err := f.plan(karin, 5, req); err != nil || len(warnings) != 0 || x.GetOverrideReason() != req.OverrideReason {
		t.Fatalf("with a reason: %v, %v, %v", x, warnings, err)
	}
	if n := f.newest(t, petra, authz.RoleTeacher); n.What != "Die Nachfolge übernimmt jetzt Andrea Brunner, nicht mehr du" {
		t.Errorf("the former successor's notice: %s", n.What)
	}
	if n := f.newest(t, andrea, authz.RoleSecretary); n.What != "Geplant auf 29.01.2027. Du bist die Nachfolge" {
		t.Errorf("Andrea's notice: %s", n.What)
	}
	if n := f.count(t, `SELECT count(*) FROM admin_audit_log WHERE action = 'EXIT_PLANNED' AND override AND reason = $1`, req.OverrideReason); n != 1 {
		t.Errorf("%d overrides in the trail", n)
	}
	// The old day passes.
	f.clock.Set(time.Date(2027, 1, 16, 8, 0, 0, 0, clock.Zurich))
	f.run(t)
	if x := f.standing(t, karin, lukas); x.GetState() != corev1.StaffExitState_STAFF_EXIT_STATE_PLANNED {
		t.Fatalf("after the old day: %v", x)
	}
	lift := func(n int, version int64) error {
		_, err := f.svc.LiftStaffExit(karin, &corev1.LiftStaffExitRequest{IdempotencyKey: key(n), UserId: lukas, Version: version})
		return err
	}
	want(t, "an older page lifts", lift(6, 1), codes.Aborted, "stale")
	if err := lift(7, 3); err != nil {
		t.Fatal(err)
	}
	want(t, "lifted twice", lift(8, 3), codes.FailedPrecondition, "no_exit")
	if n := f.newest(t, lukas, authz.RoleTeacher); n.What != "Geplant auf 29.01.2027 → aufgehoben" {
		t.Errorf("Lukas' notice: %s", n.What)
	}
	if n := f.newest(t, andrea, authz.RoleSecretary); n.What != "Geplant auf 29.01.2027 → aufgehoben. Du übernimmst nichts" {
		t.Errorf("Andrea's notice: %s", n.What)
	}
	f.clock.Set(time.Date(2027, 1, 30, 8, 0, 0, 0, clock.Zurich))
	f.run(t)
	if f.standing(t, karin, lukas) != nil || f.count(t, `SELECT count(*) FROM users WHERE user_id = $1::uuid AND roles & $2 <> 0`, lukas, int32(authz.RoleTeacher)) != 1 {
		t.Error("a lifted exit was carried out")
	}
}

// UJ-11.E40 (Go) and the refusals: who, when and by whom.
func TestExit_refusals(t *testing.T) {
	f := setup(t)
	karin, karinID, _ := f.signIn(t, seed.Karin.Email)
	lukas, petra := f.id(t, seed.Lukas.Email), f.id(t, petraEmail)
	for name, c := range map[string]struct {
		req     *corev1.PlanStaffExitRequest
		code    codes.Code
		message string
	}{
		"her own":                   {&corev1.PlanStaffExitRequest{UserId: karinID.UserID, SuccessorUserId: petra}, codes.FailedPrecondition, "self"},
		"no staff member":           {&corev1.PlanStaffExitRequest{UserId: f.id(t, seed.Mirjam.Email), SuccessorUserId: petra}, codes.NotFound, "not found"},
		"no ID":                     {&corev1.PlanStaffExitRequest{UserId: "Lukas", SuccessorUserId: petra}, codes.NotFound, "not found"},
		"a day that is over":        {&corev1.PlanStaffExitRequest{UserId: lukas, SuccessorUserId: petra, LastDay: day(2027, 1, 10)}, codes.InvalidArgument, "last_day"},
		"no day of the calendar":    {&corev1.PlanStaffExitRequest{UserId: lukas, SuccessorUserId: petra, LastDay: day(2027, 2, 30)}, codes.InvalidArgument, "last_day"},
		"too far ahead":             {&corev1.PlanStaffExitRequest{UserId: lukas, SuccessorUserId: petra, LastDay: day(2030, 1, 15)}, codes.InvalidArgument, "last_day"},
		"nobody":                    {&corev1.PlanStaffExitRequest{UserId: lukas}, codes.InvalidArgument, "successor"},
		"himself":                   {&corev1.PlanStaffExitRequest{UserId: lukas, SuccessorUserId: lukas}, codes.InvalidArgument, "successor"},
		"a guardian":                {&corev1.PlanStaffExitRequest{UserId: lukas, SuccessorUserId: f.id(t, seed.Mirjam.Email)}, codes.InvalidArgument, "successor"},
		"a long message":            {&corev1.PlanStaffExitRequest{UserId: lukas, SuccessorUserId: petra, Message: strings.Repeat("x", 201)}, codes.InvalidArgument, "message"},
		"a message of two lines":    {&corev1.PlanStaffExitRequest{UserId: lukas, SuccessorUserId: petra, Message: "a\nb"}, codes.InvalidArgument, "message"},
		"a reason that is too long": {&corev1.PlanStaffExitRequest{UserId: lukas, SuccessorUserId: petra, OverrideReason: strings.Repeat("x", 501)}, codes.InvalidArgument, "reason"},
	} {
		_, _, err := f.plan(karin, 1, c.req)
		want(t, name, err, c.code, c.message)
	}
	// Today is the earliest last day.
	if _, _, err := f.plan(karin, 2, &corev1.PlanStaffExitRequest{UserId: petra, SuccessorUserId: lukas, LastDay: day(2027, 1, 11)}); err != nil {
		t.Errorf("today: %v", err)
	}
	_, _, err := f.plan(karin, 3, &corev1.PlanStaffExitRequest{UserId: lukas, SuccessorUserId: petra})
	want(t, "a successor who leaves before", err, codes.InvalidArgument, "successor")
	f.exec(t, `UPDATE users SET status = 'LOCKED' WHERE user_id = $1::uuid`, f.id(t, "miriam.hofer@example.ch"))
	_, _, err = f.plan(karin, 3, &corev1.PlanStaffExitRequest{UserId: lukas, SuccessorUserId: f.id(t, "miriam.hofer@example.ch")})
	want(t, "a locked successor", err, codes.InvalidArgument, "successor")
	_, _, err = f.plan(context.Background(), 3, &corev1.PlanStaffExitRequest{UserId: lukas, SuccessorUserId: petra})
	want(t, "without a session", err, codes.Unauthenticated, "no session")

	// Her second factor is older than 10 minutes.
	f.exec(t, `INSERT INTO auth_totp (user_id, secret, created_at, confirmed_at) VALUES ($1::uuid, '\x00', $2, $2)`, karinID.UserID, f.clock.Now())
	andrea := f.id(t, seed.Andrea.Email)
	_, _, err = f.plan(karin, 3, &corev1.PlanStaffExitRequest{UserId: andrea, SuccessorUserId: lukas})
	want(t, "a stale factor", err, codes.FailedPrecondition, auth.StepUpRequired)
	_, err = f.svc.LiftStaffExit(karin, &corev1.LiftStaffExitRequest{IdempotencyKey: key(4), UserId: petra, Version: 1})
	want(t, "a stale factor lifts", err, codes.FailedPrecondition, auth.StepUpRequired)
	f.exec(t, `UPDATE auth_sessions SET second_factor_at = $2 WHERE session_id = $1::uuid`, karinID.SessionID, f.clock.Now())
	for name, c := range map[string]struct {
		id, message string
		code        codes.Code
	}{"her own": {karinID.UserID, "self", codes.FailedPrecondition}, "no ID": {"x", "not found", codes.NotFound}, "none": {lukas, "no_exit", codes.FailedPrecondition}} {
		_, err := f.svc.LiftStaffExit(karin, &corev1.LiftStaffExitRequest{IdempotencyKey: key(5), UserId: c.id})
		want(t, "lifting "+name, err, c.code, c.message)
	}
	_, err = f.svc.LiftStaffExit(context.Background(), &corev1.LiftStaffExitRequest{IdempotencyKey: key(5), UserId: lukas})
	want(t, "lifting without a session", err, codes.Unauthenticated, "no session")
	for name, req := range map[string]*corev1.PreviewStaffExitRequest{"no staff member": {UserId: f.id(t, seed.Mirjam.Email), LastDay: friday}, "no ID": {UserId: "x", LastDay: friday}} {
		_, err := f.svc.PreviewStaffExit(karin, req)
		want(t, "a preview of "+name, err, codes.NotFound, "not found")
	}
	_, err = f.svc.PreviewStaffExit(karin, &corev1.PreviewStaffExitRequest{UserId: lukas})
	want(t, "a preview without a day", err, codes.InvalidArgument, "last_day")
	_, err = f.svc.PreviewStaffExit(context.Background(), &corev1.PreviewStaffExitRequest{UserId: lukas, LastDay: friday})
	want(t, "a preview without a session", err, codes.Unauthenticated, "no session")
	// Her role is gone meanwhile.
	f.exec(t, `UPDATE users SET roles = $2 WHERE user_id = $1::uuid`, karinID.UserID, int32(authz.RoleTeacher))
	_, _, err = f.plan(karin, 6, &corev1.PlanStaffExitRequest{UserId: andrea, SuccessorUserId: lukas})
	want(t, "no longer a school admin", err, codes.PermissionDenied, "not_admin")
	_, err = f.svc.LiftStaffExit(karin, &corev1.LiftStaffExitRequest{IdempotencyKey: key(7), UserId: petra, Version: 1})
	want(t, "no longer a school admin lifts", err, codes.PermissionDenied, "not_admin")
}

// The school keeps an active school admin: when the others are gone on the day, her exit moves on by a day and she is told
// why; the next day it runs.
func TestExit_neverTheLastAdmin(t *testing.T) {
	f := setup(t)
	petra := f.id(t, f.secondAdmin(t))
	petraCtx, _, _ := f.signIn(t, petraEmail)
	karin, lukas := f.id(t, seed.Karin.Email), f.id(t, seed.Lukas.Email)
	if _, _, err := f.plan(petraCtx, 1, &corev1.PlanStaffExitRequest{UserId: karin, SuccessorUserId: lukas}); err != nil {
		t.Fatal(err)
	}
	f.exec(t, `UPDATE users SET status = 'LOCKED' WHERE user_id = $1::uuid`, petra)
	f.clock.Set(time.Date(2027, 1, 15, 23, 59, 0, 0, clock.Zurich))
	f.run(t)
	if n := f.newest(t, karin, authz.RoleSchoolAdmin); !strings.HasPrefix(n.What, "Verschoben auf 16.01.2027: Du bist die einzige Person mit der Rolle Schuladministration.") {
		t.Fatalf("Karin's notice: %+v", n)
	}
	if got := f.text(t, `SELECT status || ':' || roles FROM users WHERE user_id = $1::uuid`, karin); !strings.HasPrefix(got, "ACTIVE:") || got == "ACTIVE:0" {
		t.Fatalf("Karin: %s", got)
	}
	// The next day Petra is back: Karin leaves, and without another role her account is locked.
	f.exec(t, `UPDATE users SET status = 'ACTIVE' WHERE user_id = $1::uuid`, petra)
	f.clock.Set(time.Date(2027, 1, 16, 23, 59, 0, 0, clock.Zurich))
	f.run(t)
	if got := f.text(t, `SELECT status || ':' || roles || ':' || status_before_lock FROM users WHERE user_id = $1::uuid`, karin); got != "LOCKED:0:ACTIVE" {
		t.Fatalf("Karin: %s", got)
	}
	if n := f.newest(t, lukas, authz.RoleTeacher); n.What != "Du bist die Nachfolge. Es war nichts zu übergeben" {
		t.Errorf("Lukas' notice: %s", n.What)
	}
}

// A successor who is locked or gone on the day: whoever planned the exit takes over when she is a teacher.
func TestExit_theSuccessorIsGone(t *testing.T) {
	f := setup(t)
	f.exec(t, `UPDATE users SET roles = roles | $2 WHERE email = $1`, seed.Karin.Email, int32(authz.RoleTeacher))
	karin, karinID, _ := f.signIn(t, seed.Karin.Email)
	lukas, petra := f.id(t, seed.Lukas.Email), f.id(t, petraEmail)
	if _, _, err := f.plan(karin, 1, &corev1.PlanStaffExitRequest{UserId: lukas, SuccessorUserId: petra}); err != nil {
		t.Fatal(err)
	}
	f.exec(t, `UPDATE users SET status = 'LOCKED' WHERE user_id = $1::uuid`, petra)
	before := f.count(t, coachees, lukas)
	f.clock.Set(time.Date(2027, 1, 18, 8, 0, 0, 0, clock.Zurich)) // the server was down over the weekend
	f.run(t)
	if n := f.count(t, coachees, karinID.UserID); n != before || f.count(t, coachees, lukas) != 0 {
		t.Errorf("%d coachees with Karin, want %d", n, before)
	}
	if n := f.newest(t, karinID.UserID, karinID.Roles); n.Topic != "Übergabe von Lukas Meier" {
		t.Errorf("Karin's notice: %+v", n)
	}
	if got := f.text(t, `SELECT status || ':' || roles FROM users WHERE user_id = $1::uuid`, lukas); got != "LOCKED:0" {
		t.Errorf("his account: %s", got)
	}
}

// The end of the school year: on 31 July no enrolment runs, but the classes and enrolments of the next year are written.
// They go over; those of the year that is over stay his.
func TestExit_inTheSummer(t *testing.T) {
	f := setup(t)
	karin, _, _ := f.signIn(t, seed.Karin.Email)
	lukas, petra := f.id(t, seed.Lukas.Email), f.id(t, petraEmail)
	nora := f.text(t, `SELECT student_id::text FROM students WHERE external_id = 'S-1042'`)
	f.exec(t, `INSERT INTO academic_years (name, period, released_at) VALUES ('2027/28', '[2027-08-16,2028-07-08)', '2026-08-17')`)
	f.exec(t, `INSERT INTO classes (academic_year_id, name, class_teacher_user_id) SELECT academic_year_id, '4./5. Klasse', $1::uuid FROM academic_years WHERE name = '2027/28'`, lukas)
	f.exec(t, `INSERT INTO student_enrollments (student_id, class_id, grade, active_period, coach_user_id)
		SELECT $1::uuid, class_id, 11, '[2027-08-16,2028-07-08)', NULL FROM classes WHERE name = '4./5. Klasse'`, nora)
	if _, _, err := f.plan(karin, 1, &corev1.PlanStaffExitRequest{UserId: lukas, SuccessorUserId: petra, LastDay: day(2027, 7, 31)}); err != nil {
		t.Fatal(err)
	}
	f.clock.Set(time.Date(2027, 7, 31, 23, 59, 0, 0, clock.Zurich))
	f.run(t)
	if got := f.text(t, `SELECT string_agg(name || '=' || (class_teacher_user_id = $1::uuid), ';' ORDER BY name) FROM classes WHERE name IN ('3./4. Klasse', '4./5. Klasse')`, petra); got !=
		"3./4. Klasse=false;4./5. Klasse=true" {
		t.Errorf("the classes: %s", got)
	}
	if n := f.newest(t, petra, authz.RoleTeacher); n.What != "Du übernimmst 1 Klassenleitung und 1 Coachee" {
		t.Errorf("Petra's notice: %s", n.What)
	}
	mirjam := f.id(t, seed.Mirjam.Email)
	if n := f.newest(t, mirjam, authz.RoleGuardian); !strings.Contains(n.What, "Lukas Meier → Petra Lang. Lukas Meier verlässt die Schule.") {
		t.Errorf("Mirjam's notice: %+v", n)
	}
}

// Every failed statement of a plan, a change, a lift and the day itself reaches the caller: nothing is half done.
func TestExit_everyFailedStatementStopsIt(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	karinCtx, karin, _ := f.signIn(t, seed.Karin.Email)
	now := f.clock.Now()
	admin := people.Actor{UserID: karin.UserID, Roles: karin.Roles}
	lukas, petra := f.id(t, seed.Lukas.Email), f.id(t, petraEmail)
	f.exec(t, `INSERT INTO coach_deputies (coach_user_id, deputy_user_id, period, set_at) VALUES ($1::uuid, $2::uuid, '[2027-01-13,2027-01-30)', $3)`,
		f.id(t, "miriam.hofer@example.ch"), lukas, now)
	in := staff.ExitPlan{UserID: lukas, SuccessorID: petra, LastDay: time.Date(2027, 1, 15, 0, 0, 0, 0, time.UTC)}
	f.everyStatementFails(t, "plan", func(tx *failing) error {
		_, _, err := f.svc.PlanExit(ctx, tx, now, admin, karin.SessionID, in, notifyBatch(now))
		return err
	})
	if _, _, err := f.plan(karinCtx, 1, &corev1.PlanStaffExitRequest{UserId: lukas, SuccessorUserId: petra}); err != nil {
		t.Fatal(err)
	}
	f.everyStatementFails(t, "change", func(tx *failing) error {
		in := in
		in.LastDay, in.Version = time.Date(2027, 1, 29, 0, 0, 0, 0, time.UTC), 1
		_, _, err := f.svc.PlanExit(ctx, tx, now, admin, karin.SessionID, in, notifyBatch(now))
		return err
	})
	f.everyStatementFails(t, "lift", func(tx *failing) error {
		_, err := staff.LiftExit(ctx, tx, now, admin, karin.SessionID, lukas, 1, notifyBatch(now))
		return err
	})
	end := time.Date(2027, 1, 15, 23, 59, 0, 0, clock.Zurich)
	if x := f.standing(t, karinCtx, lukas); x.GetState() != corev1.StaffExitState_STAFF_EXIT_STATE_PLANNED || x.GetVersion() != 1 {
		t.Fatalf("after failed runs: %v", x)
	}
	// A job that cannot be read ends; one whose database fails is tried again.
	if err := jobs.Enqueue(ctx, f.pool, now, jobs.New{Feature: jobs.FeatureCore, Kind: staff.JobExit, Payload: []byte{0xff}}); err != nil {
		t.Fatal(err)
	}
	f.run(t)
	f.exec(t, `ALTER TABLE staff_exits RENAME TO gone`)
	_, err := f.svc.GetStaffStanding(karinCtx, &corev1.GetStaffStandingRequest{UserId: lukas})
	want(t, "the standing without its table", err, codes.Internal, "internal")
	f.clock.Set(end)
	f.run(t)
	if n := f.count(t, `SELECT count(*) FROM background_jobs WHERE kind = $1 AND status = 'QUEUED'`, staff.JobExit); n != 1 {
		t.Errorf("%d exit jobs wait for the next attempt", n)
	}
	f.pool.Close()
	_, err = f.svc.PreviewStaffExit(karinCtx, &corev1.PreviewStaffExitRequest{UserId: lukas, LastDay: friday})
	want(t, "a preview on a closed pool", err, codes.Internal, "internal")
}

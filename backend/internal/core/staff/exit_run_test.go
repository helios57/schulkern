package staff_test

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"

	"google.golang.org/grpc/codes"

	"github.com/helios57/schulkern/backend/internal/clock"
	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/people"
	"github.com/helios57/schulkern/backend/internal/core/staff"
	corev1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/core/v1"
	"github.com/helios57/schulkern/backend/internal/seed"
)

// The end of the last day (slice 5C.3; UJ-11.S4, E40, E49): the access ends whatever happens to the handover, what the
// successor cannot take goes to somebody, and what nobody takes stays a to-do of the school admins.

var endOfFriday = time.Date(2027, 1, 15, 23, 59, 0, 0, clock.Zurich)

// refuse lets every row of the table that the condition names fail, until the returned function is called.
func (f *fixture) refuse(t *testing.T, table, op, when string) func() {
	t.Helper()
	f.exec(t, `CREATE OR REPLACE FUNCTION refuse() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN RAISE EXCEPTION 'refused'; END $$`)
	f.exec(t, `CREATE TRIGGER refuse BEFORE `+op+` ON `+table+` FOR EACH ROW WHEN (`+when+`) EXECUTE FUNCTION refuse()`)
	return func() { f.exec(t, `DROP TRIGGER refuse ON `+table) }
}

func (f *fixture) account(t *testing.T, id string) string {
	t.Helper()
	return f.text(t, `SELECT status || ':' || roles FROM users WHERE user_id = $1::uuid`, id)
}

func (f *fixture) complete(ctx context.Context, n int, userID, successor string, version int64) (*corev1.StaffExit, error) {
	res, err := f.svc.CompleteStaffHandover(ctx, &corev1.CompleteStaffHandoverRequest{IdempotencyKey: key(n), UserId: userID, SuccessorUserId: successor, Version: version})
	return res.GetExit(), err
}

func kinds(items []*corev1.HandoverItem) string {
	var out []string
	for _, i := range items {
		out = append(out, i.GetKind())
	}
	return strings.Join(out, " ")
}

// UJ-11.E49 (Go): the handover fails as a whole and the access has ended all the same; every school admin reads once that it
// is open, on her dashboard and on the page, and one of them completes it. When the fault is gone the job does it itself.
func TestExit_theAccessEndsThoughTheHandoverFails(t *testing.T) {
	f := setup(t)
	petra := f.id(t, f.secondAdmin(t))
	karin, karinID, _ := f.signIn(t, seed.Karin.Email)
	_, lukasID, tokens := f.signIn(t, seed.Lukas.Email)
	lukas, miriam := lukasID.UserID, f.id(t, "miriam.hofer@example.ch")
	held := f.count(t, coachees, lukas)
	if _, _, err := f.plan(karin, 1, &corev1.PlanStaffExitRequest{UserId: lukas, SuccessorUserId: petra}); err != nil {
		t.Fatal(err)
	}
	again := f.refuse(t, "staff_exits", "UPDATE", "NEW.state = 'DONE'")
	f.clock.Set(endOfFriday)
	f.run(t)
	if got := f.account(t, lukas); got != "LOCKED:0" {
		t.Fatalf("his account: %s", got)
	}
	if _, _, err := f.auth.Refresh(context.Background(), tokens.Refresh); err == nil || !slices.Contains(f.ended, lukasID.SessionID) {
		t.Fatal("his session goes on")
	}
	if n := f.count(t, coachees, lukas); n != held {
		t.Fatalf("%d coachees of %d are still his: the failed handover was half done", n, held)
	}
	x := f.standing(t, karin, lukas)
	if x.GetState() != corev1.StaffExitState_STAFF_EXIT_STATE_ENDED || kinds(x.GetOpen()) != "classes coachees" {
		t.Fatalf("the standing: %v", x)
	}
	open, err := f.svc.OpenHandovers(context.Background(), f.pool)
	if err != nil || len(open) != 1 || open[0].GetUserId() != lukas || open[0].GetName() != "Lukas Meier" || kinds(open[0].GetOpen()) != "classes coachees" {
		t.Fatalf("the to-do: %v, %v", open, err)
	}
	for _, id := range []string{karinID.UserID, petra} {
		if n := f.newest(t, id, authz.RoleSchoolAdmin); n.Topic != "Übergabe von Lukas Meier" || !strings.HasPrefix(n.What, "Noch offen: 1 Klassenleitung und ") ||
			!strings.HasSuffix(n.What, "Bestimme auf der Personenseite, wer übernimmt") || n.Link != "/people/"+lukas {
			t.Errorf("the notice: %+v", n)
		}
	}
	// The job tries again and fails again: nobody is told twice.
	told := f.count(t, `SELECT count(*) FROM notifications`)
	f.clock.Set(endOfFriday.Add(2 * time.Minute))
	f.run(t)
	if n := f.count(t, `SELECT count(*) FROM notifications`); n != told {
		t.Errorf("%d more notices", n-told)
	}
	again()

	// Refusals, then Karin names Miriam.
	for name, c := range map[string]struct {
		who, id, successor string
		version            int64
		code               codes.Code
		message            string
	}{
		"nobody":              {"karin", lukas, "", x.GetVersion(), codes.InvalidArgument, "successor"},
		"himself":             {"karin", lukas, lukas, x.GetVersion(), codes.InvalidArgument, "successor"},
		"an older page":       {"karin", lukas, miriam, x.GetVersion() - 1, codes.Aborted, "stale"},
		"no ID":               {"karin", "x", miriam, x.GetVersion(), codes.NotFound, "not found"},
		"somebody who stays":  {"karin", petra, miriam, 1, codes.FailedPrecondition, "no_handover"},
		"no school admin now": {"petra", lukas, miriam, x.GetVersion(), codes.PermissionDenied, "not_admin"},
		"without a session":   {"", lukas, miriam, x.GetVersion(), codes.Unauthenticated, "no session"},
	} {
		ctx := context.Background()
		switch c.who {
		case "karin":
			ctx = karin
		case "petra":
			ctx, _, _ = f.signIn(t, petraEmail)
			f.exec(t, `UPDATE users SET roles = roles & ~$2::integer WHERE user_id = $1::uuid`, petra, int32(authz.RoleSchoolAdmin))
		}
		_, err := f.complete(ctx, 20, c.id, c.successor, c.version)
		want(t, name, err, c.code, c.message)
	}
	done, err := f.complete(karin, 21, lukas, miriam, x.GetVersion())
	if err != nil || done.GetState() != corev1.StaffExitState_STAFF_EXIT_STATE_DONE || done.GetSuccessorName() != "Miriam Hofer" || len(done.GetOpen()) != 0 {
		t.Fatalf("completed: %v, %v", done, err)
	}
	if n := f.count(t, coachees, lukas); n != 0 {
		t.Errorf("%d coachees are still his", n)
	}
	if n := f.newest(t, miriam, authz.RoleTeacher); n.Topic != "Übergabe von Lukas Meier" || !strings.HasPrefix(n.What, "Du übernimmst 1 Klassenleitung und ") {
		t.Errorf("Miriam's notice: %+v", n)
	}
	if !slices.Contains(f.facts, miriam) {
		t.Error("Miriam's facts did not change")
	}
	if open, err := f.svc.OpenHandovers(context.Background(), f.pool); err != nil || len(open) != 0 {
		t.Errorf("the to-do stays: %v, %v", open, err)
	}
	f.clock.Set(endOfFriday.Add(2 * time.Hour))
	f.run(t)
	if n := f.count(t, `SELECT count(*) FROM classes WHERE class_teacher_user_id = $1::uuid AND name = '3./4. Klasse'`, miriam); n != 1 {
		t.Error("the job of the day took the class from Miriam")
	}
}

// A fault that passes: the next attempt of the job hands everything over, and the to-do is gone.
func TestExit_theJobTriesAgain(t *testing.T) {
	f := setup(t)
	karin, _, _ := f.signIn(t, seed.Karin.Email)
	lukas, petra := f.id(t, seed.Lukas.Email), f.id(t, petraEmail)
	if _, _, err := f.plan(karin, 1, &corev1.PlanStaffExitRequest{UserId: lukas, SuccessorUserId: petra}); err != nil {
		t.Fatal(err)
	}
	again := f.refuse(t, "staff_exits", "UPDATE", "NEW.state = 'DONE'")
	f.clock.Set(endOfFriday)
	f.run(t)
	again()
	f.clock.Set(endOfFriday.Add(2 * time.Minute))
	f.run(t)
	if x := f.standing(t, karin, lukas); x.GetState() != corev1.StaffExitState_STAFF_EXIT_STATE_DONE || f.count(t, coachees, lukas) != 0 {
		t.Fatalf("after the second attempt: %v", x)
	}
}

// What the successor cannot take goes to whoever planned the exit, who reads why; what nobody can take stays open while the
// rest is with the successor. The planner is told of a change that concerns her like everybody else.
func TestExit_whatTheSuccessorCannotTake(t *testing.T) {
	f := setup(t)
	karin, karinID, _ := f.signIn(t, seed.Karin.Email)
	lukas, petra := f.id(t, seed.Lukas.Email), f.id(t, petraEmail)
	// Karin has a child among his coachees.
	child := f.text(t, `SELECT e.student_id::text FROM student_enrollments e JOIN classes c USING (class_id) WHERE coalesce(e.coach_user_id, c.class_teacher_user_id) = $1::uuid ORDER BY 1 LIMIT 1`, lukas)
	f.exec(t, `INSERT INTO guardians (user_id, created_at, updated_at) VALUES ($1::uuid, $2, $2)`, karinID.UserID, f.clock.Now())
	f.exec(t, `INSERT INTO student_guardians (student_id, guardian_id, custody, academic_view, billing, pickup, consent_authority, info_only, valid_period)
		SELECT $1::uuid, guardian_id, true, true, false, false, false, false, '[2026-08-01,)' FROM guardians WHERE user_id = $2::uuid`, child, karinID.UserID)
	if _, _, err := f.plan(karin, 1, &corev1.PlanStaffExitRequest{UserId: lukas, SuccessorUserId: petra}); err != nil {
		t.Fatal(err)
	}
	again := f.refuse(t, "classes", "UPDATE", "NEW.class_teacher_user_id = '"+petra+"'")
	f.clock.Set(endOfFriday)
	f.run(t)
	again()
	if got := f.text(t, `SELECT class_teacher_user_id::text FROM classes WHERE name = '3./4. Klasse'`); got != karinID.UserID {
		t.Fatalf("the class is with %s", got)
	}
	if n := f.newest(t, karinID.UserID, karinID.Roles); !strings.HasPrefix(n.What, "Du übernimmst 1 Klassenleitung und ") || !strings.HasSuffix(n.What, ", weil es nicht an Petra Lang übergeben werden konnte") {
		t.Errorf("Karin's notice: %+v", n)
	}
	// Petra has the coachees with an assignment of their own, and reads of nothing else.
	if n := f.newest(t, petra, authz.RoleTeacher); !strings.HasPrefix(n.What, "Du übernimmst ") || strings.Contains(n.What, "Klassenleitung") || !strings.Contains(n.What, "Coachee") {
		t.Errorf("Petra's notice: %+v", n)
	}
	if n := f.count(t, `SELECT count(*) FROM admin_audit_log WHERE subject_id = $1::uuid AND action = 'EXIT_DONE' AND field = 'handover' AND before_value = 'Karin Tobler'`, lukas); n != 1 {
		t.Errorf("%d rows name Karin", n)
	}

	g := setup(t)
	karin, karinID, _ = g.signIn(t, seed.Karin.Email)
	lukas, petra = g.id(t, seed.Lukas.Email), g.id(t, petraEmail)
	g.exec(t, `INSERT INTO guardians (user_id, created_at, updated_at) VALUES ($1::uuid, $2, $2)`, karinID.UserID, g.clock.Now())
	g.exec(t, `INSERT INTO student_guardians (student_id, guardian_id, custody, academic_view, billing, pickup, consent_authority, info_only, valid_period)
		SELECT e.student_id, x.guardian_id, true, true, false, false, false, false, '[2026-08-01,)' FROM guardians x, student_enrollments e JOIN classes c USING (class_id)
		WHERE x.user_id = $2::uuid AND coalesce(e.coach_user_id, c.class_teacher_user_id) = $1::uuid ORDER BY e.student_id::text DESC LIMIT 1`, lukas, karinID.UserID)
	own := g.text(t, `UPDATE student_enrollments SET coach_user_id = $1::uuid WHERE student_id = (SELECT min(student_id::text)::uuid FROM student_enrollments e JOIN classes c USING (class_id)
		WHERE c.class_teacher_user_id = $1::uuid) RETURNING student_id::text`, lukas)
	if _, _, err := g.plan(karin, 1, &corev1.PlanStaffExitRequest{UserId: lukas, SuccessorUserId: petra}); err != nil {
		t.Fatal(err)
	}
	again = g.refuse(t, "student_enrollments", "UPDATE", "NEW.student_id = '"+own+"'")
	g.clock.Set(endOfFriday)
	g.run(t)
	x := g.standing(t, karin, lukas)
	if x.GetState() != corev1.StaffExitState_STAFF_EXIT_STATE_ENDED || kinds(x.GetOpen()) != "coachees" || x.GetOpen()[0].GetCount() != 1 {
		t.Fatalf("one coachee stays open: %v", x)
	}
	if n := g.count(t, `SELECT count(*) FROM classes WHERE class_teacher_user_id = $1::uuid AND name = '3./4. Klasse'`, petra); n != 1 {
		t.Error("the class waits for the coachee")
	}
	if n := g.count(t, `SELECT count(*) FROM notifications WHERE user_id = $1::uuid AND kind = 'core.coach_changed'`, karinID.UserID); n != 1 {
		t.Errorf("Karin read %d times that her child has a new coach", n)
	}
	// Still refused: the answer shows what is open, and nobody is told again.
	told := g.count(t, `SELECT count(*) FROM notifications`)
	left, err := g.complete(karin, 5, lukas, petra, x.GetVersion())
	if err != nil || left.GetState() != corev1.StaffExitState_STAFF_EXIT_STATE_ENDED || kinds(left.GetOpen()) != "coachees" || g.count(t, `SELECT count(*) FROM notifications`) != told {
		t.Fatalf("completed though refused: %v, %v", left, err)
	}
	again()
	if done, err := g.complete(karin, 6, lukas, petra, left.GetVersion()); err != nil || done.GetState() != corev1.StaffExitState_STAFF_EXIT_STATE_DONE || g.count(t, coachees, lukas) != 0 {
		t.Fatalf("completed: %v, %v", done, err)
	}
}

// Nobody is left who could take over: the access ends, and the handover is a to-do for whoever is a school admin then.
func TestExit_nobodyToTakeOver(t *testing.T) {
	f := setup(t)
	karin, karinID, _ := f.signIn(t, seed.Karin.Email)
	lukas, petra := f.id(t, seed.Lukas.Email), f.id(t, petraEmail)
	if _, _, err := f.plan(karin, 1, &corev1.PlanStaffExitRequest{UserId: lukas, SuccessorUserId: petra}); err != nil {
		t.Fatal(err)
	}
	f.exec(t, `UPDATE users SET roles = $2 WHERE user_id = $1::uuid`, petra, int32(authz.RoleGuardian))
	f.exec(t, `UPDATE users SET recovering_since = $2 WHERE user_id = $1::uuid`, karinID.UserID, f.clock.Now())
	f.clock.Set(endOfFriday)
	f.run(t)
	if got := f.account(t, lukas); got != "LOCKED:0" {
		t.Fatalf("his account: %s", got)
	}
	if x := f.standing(t, karin, lukas); x.GetState() != corev1.StaffExitState_STAFF_EXIT_STATE_ENDED || kinds(x.GetOpen()) != "classes coachees" {
		t.Fatalf("the standing: %v", x)
	}
	if n := f.newest(t, karinID.UserID, karinID.Roles); !strings.HasPrefix(n.What, "Noch offen: ") {
		t.Errorf("Karin's notice: %+v", n)
	}
}

// The successor is gone from the staff: the reason stands in the notice. A planner who leaves on the same day gets nothing;
// another school admin who stays does.
func TestExit_thePlannerLeavesToo(t *testing.T) {
	f := setup(t)
	petra := f.id(t, f.secondAdmin(t))
	karin, karinID, _ := f.signIn(t, seed.Karin.Email)
	petraCtx, _, _ := f.signIn(t, petraEmail)
	lukas, miriam, simon := f.id(t, seed.Lukas.Email), f.id(t, "miriam.hofer@example.ch"), f.id(t, "simon.hunziker@example.ch")
	if _, _, err := f.plan(karin, 1, &corev1.PlanStaffExitRequest{UserId: lukas, SuccessorUserId: miriam}); err != nil {
		t.Fatal(err)
	}
	if _, _, err := f.plan(petraCtx, 2, &corev1.PlanStaffExitRequest{UserId: karinID.UserID, SuccessorUserId: simon, OverrideReason: "Übernimmt die Leitung"}); err != nil {
		t.Fatal(err)
	}
	f.exec(t, `UPDATE users SET roles = $2 WHERE user_id = $1::uuid`, miriam, int32(authz.RoleGuardian))
	f.clock.Set(endOfFriday)
	f.run(t)
	if got := f.text(t, `SELECT class_teacher_user_id::text FROM classes WHERE name = '3./4. Klasse'`); got != petra {
		t.Fatalf("the class is with %s", got)
	}
	if n := f.count(t, `SELECT count(*) FROM (SELECT user_id, subject_id FROM notifications WHERE kind = 'core.coach_changed' GROUP BY 1, 2 HAVING count(*) > 1) x`); n != 0 {
		t.Errorf("%d people read of two changes of one coach", n)
	}
	if n := f.newest(t, petra, authz.RoleSchoolAdmin); !strings.HasSuffix(n.What, ", weil Miriam Hofer nicht mehr zum Team gehört") {
		t.Errorf("Petra's notice: %+v", n)
	}
}

// UJ-11.E40 (Go), a chain: whoever is the successor of somebody else is not planned out without a new one there; on one day
// the families read of one change.
func TestExit_aSuccessorWhoLeaves(t *testing.T) {
	f := setup(t)
	karin, _, _ := f.signIn(t, seed.Karin.Email)
	lukas, petra, miriam := f.id(t, seed.Lukas.Email), f.id(t, petraEmail), f.id(t, "miriam.hofer@example.ch")
	andrea := f.id(t, seed.Andrea.Email)
	if _, _, err := f.plan(karin, 1, &corev1.PlanStaffExitRequest{UserId: lukas, SuccessorUserId: petra}); err != nil {
		t.Fatal(err)
	}
	req := &corev1.PlanStaffExitRequest{UserId: petra, SuccessorUserId: miriam, OverrideReason: "geht so"}
	res := func(n int) (*corev1.PlanStaffExitResponse, error) {
		req.IdempotencyKey, req.LastDay = key(n), friday
		return f.svc.PlanStaffExit(karin, req)
	}
	got, err := res(2)
	if err != nil || got.GetExit() != nil || !slices.Equal(got.GetWarnings(), []string{staff.WarningIsSuccessor}) || !slices.Equal(got.GetSuccessorFor(), []string{"Lukas Meier"}) {
		t.Fatalf("no reason lifts this warning: %v, %v", got, err)
	}
	for name, id := range map[string]string{"she herself": petra, "the one who leaves": lukas, "a guardian": f.id(t, seed.Mirjam.Email)} {
		req.ReplacementUserId = id
		_, err := res(2)
		want(t, name, err, codes.InvalidArgument, "successor")
	}
	// Andrea is no teacher, Lukas is: that needs a reason.
	req.ReplacementUserId, req.OverrideReason = andrea, ""
	if got, err := res(2); err != nil || !slices.Equal(got.GetWarnings(), []string{staff.WarningSuccessorNoTeacher}) {
		t.Fatalf("a replacement without the role: %v, %v", got, err)
	}
	req.ReplacementUserId = miriam
	if got, err := res(2); err != nil || len(got.GetWarnings()) != 0 || got.GetExit().GetSuccessorName() != "Miriam Hofer" {
		t.Fatalf("with a replacement: %v, %v", got, err)
	}
	if x := f.standing(t, karin, lukas); x.GetSuccessorUserId() != miriam || x.GetVersion() != 2 {
		t.Fatalf("Lukas' exit: %v", x)
	}
	if n := f.newest(t, lukas, authz.RoleTeacher); !strings.HasSuffix(n.What, "Miriam Hofer übernimmt deine Aufgaben") {
		t.Errorf("Lukas' notice: %+v", n)
	}
	f.clock.Set(endOfFriday)
	f.run(t)
	if f.count(t, coachees, lukas)+f.count(t, coachees, petra) != 0 {
		t.Error("somebody who left has coachees")
	}
	if n := f.count(t, `SELECT count(*) FROM (SELECT user_id, subject_id FROM notifications WHERE kind = 'core.coach_changed' GROUP BY 1, 2 HAVING count(*) > 1) x`); n != 0 {
		t.Errorf("%d people read of two changes of one coach", n)
	}
	if n := f.count(t, `SELECT count(*) FROM notifications WHERE kind = 'core.coach_changed'`); n == 0 {
		t.Error("no family was told")
	}
}

// A visitor of the public demo plans, lifts and completes nothing for the account of a tester.
func TestExit_demo(t *testing.T) {
	f := setup(t)
	karin, karinID, _ := f.signIn(t, seed.Karin.Email)
	lukas, petra := f.id(t, seed.Lukas.Email), f.id(t, petraEmail)
	if _, _, err := f.plan(karin, 1, &corev1.PlanStaffExitRequest{UserId: petra, SuccessorUserId: lukas}); err != nil {
		t.Fatal(err)
	}
	f.exec(t, `UPDATE auth_sessions SET method = 'DEMO' WHERE session_id = $1::uuid`, karinID.SessionID)
	f.exec(t, `UPDATE users SET email = 'tester@tester.invalid.ch' WHERE user_id = $1::uuid`, petra)
	_, _, err := f.plan(karin, 2, &corev1.PlanStaffExitRequest{UserId: petra, SuccessorUserId: lukas, Version: 1, LastDay: day(2027, 1, 29)})
	want(t, "a tester's exit", err, codes.FailedPrecondition, "demo")
	_, _, err = f.plan(karin, 3, &corev1.PlanStaffExitRequest{UserId: lukas, SuccessorUserId: petra})
	want(t, "a tester as the successor", err, codes.FailedPrecondition, "demo")
	_, err = f.svc.LiftStaffExit(karin, &corev1.LiftStaffExitRequest{IdempotencyKey: key(4), UserId: petra, Version: 1})
	want(t, "lifting a tester's", err, codes.FailedPrecondition, "demo")
	_, err = f.complete(karin, 5, petra, lukas, 1)
	want(t, "completing a tester's", err, codes.FailedPrecondition, "demo")
	if _, _, err := f.plan(karin, 6, &corev1.PlanStaffExitRequest{UserId: lukas, SuccessorUserId: f.id(t, "miriam.hofer@example.ch")}); err != nil {
		t.Errorf("a persona's exit: %v", err)
	}
}

// The only school admin who can act stays: she cannot plan her own exit, and one that was planned while there was another
// moves on by a day. She reads why, and so does the other one, who cannot act before her recovery is done.
func TestExit_theOnlyAdminStays(t *testing.T) {
	f := setup(t)
	petra := f.id(t, f.secondAdmin(t))
	petraCtx, _, _ := f.signIn(t, petraEmail)
	karinCtx, karin, _ := f.signIn(t, seed.Karin.Email)
	lukas := f.id(t, seed.Lukas.Email)
	if _, _, err := f.plan(petraCtx, 1, &corev1.PlanStaffExitRequest{UserId: karin.UserID, SuccessorUserId: lukas}); err != nil {
		t.Fatal(err)
	}
	f.exec(t, `UPDATE users SET recovering_since = $2 WHERE user_id = $1::uuid`, petra, f.clock.Now())
	_, _, err := f.plan(karinCtx, 2, &corev1.PlanStaffExitRequest{UserId: karin.UserID, SuccessorUserId: lukas, Version: 1})
	want(t, "the only school admin plans her own", err, codes.FailedPrecondition, "self")
	_, _, err = f.plan(petraCtx, 3, &corev1.PlanStaffExitRequest{UserId: karin.UserID, SuccessorUserId: lukas, Version: 1, LastDay: day(2027, 1, 14)})
	want(t, "somebody who cannot act plans hers", err, codes.PermissionDenied, "not_admin")
	f.clock.Set(endOfFriday)
	f.run(t)
	if got := f.account(t, karin.UserID); !strings.HasPrefix(got, "ACTIVE:") || got == "ACTIVE:0" {
		t.Fatalf("Karin left: %s", got)
	}
	if n := f.newest(t, karin.UserID, karin.Roles); !strings.HasPrefix(n.What, "Verschoben auf 16.01.2027: Du bist die einzige Person") {
		t.Errorf("Karin's notice: %+v", n)
	}
	if n := f.newest(t, petra, authz.RoleSchoolAdmin); n.Topic != "Austritt von Karin Tobler" ||
		!strings.HasPrefix(n.What, "Verschoben auf 16.01.2027: Karin Tobler ist die einzige Person mit der Rolle Schuladministration, die im Moment handeln kann") {
		t.Errorf("Petra's notice: %+v", n)
	}
	if x := f.standing(t, karinCtx, karin.UserID); x.GetLastDay().GetDay() != 16 {
		t.Errorf("the plan: %v", x)
	}
}

// Every failed statement of the end, of the handover and of its completion reaches the caller, or its unit is with somebody
// else or open.
func TestExit_noFailureIsLost(t *testing.T) {
	f := setup(t)
	bg := context.Background()
	karinCtx, karin, _ := f.signIn(t, seed.Karin.Email)
	lukas, petra := f.id(t, seed.Lukas.Email), f.id(t, petraEmail)
	if _, _, err := f.plan(karinCtx, 1, &corev1.PlanStaffExitRequest{UserId: lukas, SuccessorUserId: petra}); err != nil {
		t.Fatal(err)
	}
	id := f.text(t, `SELECT exit_id::text FROM staff_exits`)
	f.everyStatementFails(t, "the end", func(tx *failing) error {
		_, err := staff.EndExit(bg, tx, endOfFriday, id)
		return err
	})
	tx, err := f.pool.Begin(bg)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := staff.EndExit(bg, tx, endOfFriday, id); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(bg); err != nil {
		t.Fatal(err)
	}
	f.everyStatementFails(t, "the handover", func(tx *failing) error {
		_, err := f.svc.HandOverExit(bg, tx, endOfFriday, id)
		return err
	})
	f.everyStatementFails(t, "its completion", func(tx *failing) error {
		_, _, err := f.svc.CompleteHandover(bg, tx, endOfFriday, people.Actor{UserID: karin.UserID, Roles: karin.Roles}, lukas, petra, 2, notifyBatch(endOfFriday))
		return err
	})
	f.exec(t, `ALTER TABLE coach_deputies RENAME TO gone`)
	if _, err := f.svc.OpenHandovers(bg, f.pool); err == nil {
		t.Error("the open handovers without a table")
	}
	_, err = f.svc.GetStaffStanding(karinCtx, &corev1.GetStaffStandingRequest{UserId: lukas})
	want(t, "the standing without a table", err, codes.Internal, "internal")
	f.pool.Close()
	if _, err := f.svc.OpenHandovers(bg, f.pool); err == nil {
		t.Error("the open handovers on a closed pool")
	}
}

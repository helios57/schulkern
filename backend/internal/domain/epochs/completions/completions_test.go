package completions_test

import (
	"context"
	"io"
	"log/slog"
	"testing"
	"time"
	"uuid"

	"github.com/jackc/pgx/v5/pgxpool"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/helios57/schulkern/backend/internal/clock"
	"github.com/helios57/schulkern/backend/internal/clock/clocktest"
	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/notify"
	"github.com/helios57/schulkern/backend/internal/core/session"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/completions"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/offerings"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/plans"
	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
	"github.com/helios57/schulkern/backend/internal/i18n"
	"github.com/helios57/schulkern/backend/internal/testfx"
)

// The completions of slice 2F.1 against a clone of the fixtures (REQ-CUST-ACAD-018, REQ-CUST-GOV-021; UJ-16.E6, E7, UJ-02.E9).
// Epoch 2 runs 2026-10-26 to 2026-12-18 with the closing week 2026-12-14 to 2026-12-18.

type site struct {
	t     *testing.T
	pool  *pgxpool.Pool
	clock *clocktest.FakeClock
	svc   *completions.Service
	plans *plans.Service
	off   *offerings.Service
}

func newSite(t *testing.T) *site {
	t.Helper()
	pool := testfx.NewPool(t)
	clk := clocktest.NewFakeClock(time.Date(2026, 10, 6, 10, 0, 0, 0, clock.Zurich))
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	p, off := plans.NewService(pool, clk, log), offerings.NewService(pool, clk, log)
	off.Places = p
	off.UseOverrides(p.Overrides())
	return &site{t: t, pool: pool, clock: clk, svc: completions.NewService(pool, clk, log), plans: p, off: off}
}

func (s *site) id(sql string, args ...any) string {
	s.t.Helper()
	var id string
	if err := s.pool.QueryRow(context.Background(), sql, args...).Scan(&id); err != nil {
		s.t.Fatalf("%s: %v", sql, err)
	}
	return id
}

func (s *site) as(userID string) context.Context {
	s.t.Helper()
	var roles int32
	if err := s.pool.QueryRow(context.Background(), `SELECT roles FROM users WHERE user_id = $1::uuid`, userID).Scan(&roles); err != nil {
		s.t.Fatal(err)
	}
	return session.WithPrincipal(context.Background(), session.Principal{UserID: userID, SessionID: "s", Roles: authz.Role(roles)})
}

func (s *site) staff(role authz.Role) context.Context {
	s.t.Helper()
	return s.as(s.id(`SELECT user_id::text FROM users WHERE roles & $1 <> 0 ORDER BY user_id LIMIT 1`, int32(role)))
}

func (s *site) user(first, last string) context.Context {
	s.t.Helper()
	return s.as(s.id(`SELECT user_id::text FROM users WHERE first_name = $1 AND last_name = $2`, first, last))
}

func (s *site) userID(first, last string) string {
	return s.id(`SELECT user_id::text FROM users WHERE first_name = $1 AND last_name = $2`, first, last)
}

func (s *site) student(first, last string) string {
	s.t.Helper()
	return s.id(`SELECT student_id::text FROM students WHERE first_name = $1 AND last_name = $2`, first, last)
}

func (s *site) count(sql string, args ...any) string { return s.id(sql, args...) }

func key() string { return uuid.New().String() }

func code(err error) codes.Code { return status.Code(err) }

func (s *site) at(y, m, d int) { s.clock.Set(time.Date(y, time.Month(m), d, 8, 0, 0, 0, clock.Zurich)) }

// offering creates and releases an offering of a module in epoch 2 and enrols the students as the school admin does.
func (s *site) offering(module string, weekday, first, last int, students ...string) string {
	s.t.Helper()
	admin := s.staff(authz.RoleSchoolAdmin)
	f := &epochsv1.OfferingFields{EpochId: s.id(`SELECT epoch_id::text FROM epochs WHERE number = 2`), Weekday: int32(weekday), FirstWindow: int32(first), LastWindow: int32(last)}
	made, err := s.off.CreateOffering(admin, &epochsv1.CreateOfferingRequest{IdempotencyKey: key(),
		TeacherId: s.id(`SELECT owner_user_id::text FROM modules WHERE title = $1`, module),
		ModuleId:  s.id(`SELECT module_id::text FROM modules WHERE title = $1`, module), Fields: f})
	if err != nil {
		s.t.Fatalf("offering %s: %v", module, err)
	}
	if _, err := s.off.ReleaseOffering(admin, &epochsv1.ReleaseOfferingRequest{IdempotencyKey: key(), OfferingId: made.Offering.Id, OverrideReason: "test"}); err != nil {
		s.t.Fatalf("release %s: %v", module, err)
	}
	for _, st := range students {
		if _, err := s.plans.Enrol(admin, &epochsv1.EnrolRequest{IdempotencyKey: key(), StudentId: st, OfferingId: made.Offering.Id}); err != nil {
			s.t.Fatalf("enrol %s: %v", st, err)
		}
	}
	return made.Offering.Id
}

func pct(v int32) *int32 { return &v }

func entry(student string, st epochsv1.CompletionStatus, comment string, tests, tasks *int32) *epochsv1.CompletionEntry {
	return &epochsv1.CompletionEntry{StudentId: student, Status: st, Comment: comment, TestsPercent: tests, AssignmentsPercent: tasks}
}

const (
	done = epochsv1.CompletionStatus_COMPLETION_STATUS_COMPLETED
	not  = epochsv1.CompletionStatus_COMPLETION_STATUS_NOT_COMPLETED
)

func (s *site) record(ctx context.Context, offering, reason string, entries ...*epochsv1.CompletionEntry) (*epochsv1.RecordCompletionsResponse, error) {
	return s.svc.RecordCompletions(ctx, &epochsv1.RecordCompletionsRequest{IdempotencyKey: key(), OfferingId: offering, Entries: entries, Reason: reason})
}

func (s *site) notices(kind string) string {
	return s.count(`SELECT count(*) FROM notifications WHERE kind = $1`, kind)
}

// UJ-16.E6: recording, the notices, the live event, the open rows; UJ-16.E7: a percent outside 0-100 is not saved, the others are.
func TestRecordCompletions(t *testing.T) {
	s := newSite(t)
	lara, ben, tim := s.student("Lara", "Wenger"), s.student("Ben", "Kaufmann"), s.student("Tim", "Aebi")
	off := s.offering("Holzwerkstatt III", 4, 1, 2, lara, ben, tim)
	s.at(2026, 12, 15)
	lukas := s.user("Lukas", "Meier")

	got, err := s.svc.GetCompletions(lukas, &epochsv1.GetCompletionsRequest{OfferingId: off})
	if err != nil || len(got.Rows) != 3 || !got.CanRecord || got.ReadOnly || got.ClosingPassed {
		t.Fatalf("before: %v %v", got, err)
	}
	for _, r := range got.Rows {
		if r.Status != epochsv1.CompletionStatus_COMPLETION_STATUS_UNSPECIFIED || r.RecordedOn != nil {
			t.Fatalf("a row is not open: %v", r)
		}
	}

	// A first recording: two of three, one with a comment and percents, one with 120 % that is not saved.
	first := key()
	req := &epochsv1.RecordCompletionsRequest{IdempotencyKey: first, OfferingId: off, Entries: []*epochsv1.CompletionEntry{
		entry(lara, done, "  Sauber gearbeitet. ", pct(80), pct(95)),
		entry(ben, not, "Fehlte oft.", pct(120), nil),
	}}
	out, err := s.svc.RecordCompletions(lukas, req)
	if err != nil || out.Saved != 1 || len(out.Errors) != 1 || out.Errors[0].StudentId != ben || out.Errors[0].Field != "tests_percent" || out.Errors[0].Code != "range" {
		t.Fatalf("record: %v %v", out, err)
	}
	rows := map[string]*epochsv1.CompletionRow{}
	for _, r := range out.Completions.Rows {
		rows[r.StudentId] = r
	}
	if r := rows[lara]; r.Status != done || r.Comment != "Sauber gearbeitet." || r.TestsPercent == nil || *r.TestsPercent != 80 || *r.AssignmentsPercent != 95 || r.RecordedByName != "Lukas Meier" || r.LateReason != "" {
		t.Fatalf("lara: %v", r)
	}
	if rows[ben].Status != epochsv1.CompletionStatus_COMPLETION_STATUS_UNSPECIFIED || rows[tim].RecordedOn != nil {
		t.Fatalf("the rest stays open: %v %v", rows[ben], rows[tim])
	}
	// The notices go to the circle of the student, never to the teacher who recorded it (he is her coach).
	if n := s.notices(completions.KindRecorded); n == "0" {
		t.Fatal("nobody was told")
	}
	if n := s.count(`SELECT count(*) FROM notifications WHERE kind = $1 AND user_id = $2::uuid`, completions.KindRecorded, s.userID("Lukas", "Meier")); n != "0" {
		t.Fatalf("the actor was told: %s", n)
	}
	if n := s.count(`SELECT count(*) FROM domain_events WHERE type = $1 AND scopes @> ARRAY['office', 'teachers']`, completions.EventType); n != "1" {
		t.Fatalf("live events: %s", n)
	}
	// The same key again returns the same answer and records nothing twice.
	told := s.notices(completions.KindRecorded)
	if again, err := s.svc.RecordCompletions(lukas, req); err != nil || again.Saved != 1 || s.notices(completions.KindRecorded) != told {
		t.Fatalf("repeat: %v %v", again, err)
	}
	// An entry equal to the saved one changes nothing and tells nobody.
	if same, err := s.record(lukas, off, "", entry(lara, done, "Sauber gearbeitet.", pct(80), pct(95))); err != nil || same.Saved != 0 || s.notices(completions.KindRecorded) != told {
		t.Fatalf("same: %v %v", same, err)
	}
	// A change tells again, with the status before.
	if ch, err := s.record(lukas, off, "", entry(lara, not, "Doch nicht.", pct(80), pct(95)), entry(tim, done, "", nil, nil)); err != nil || ch.Saved != 2 {
		t.Fatalf("change: %v %v", ch, err)
	}
	if s.notices(completions.KindChanged) == "0" || s.notices(completions.KindRecorded) == told {
		t.Fatal("the change and the first recording of Tim were not told")
	}
	if n := s.count(`SELECT count(*) FROM admin_audit_log WHERE action = 'COMPLETION_RECORDED_LATE'`); n != "0" {
		t.Fatalf("an audit row inside the closing week: %s", n)
	}
	// A student who is no participant, a comment that is too long and a student twice or none.
	other := s.student("Noah", "Stucki")
	long := make([]byte, 501)
	for i := range long {
		long[i] = 'x'
	}
	bad, err := s.record(lukas, off, "", entry(other, done, "", nil, nil), entry(lara, done, string(long), nil, nil), entry(ben, done, "", nil, pct(-1)))
	if err != nil || bad.Saved != 0 || len(bad.Errors) != 3 {
		t.Fatalf("errors: %v %v", bad, err)
	}
	for _, c := range []struct {
		name    string
		entries []*epochsv1.CompletionEntry
		off     string
	}{{"entries", nil, off}, {"entries", []*epochsv1.CompletionEntry{entry(lara, done, "", nil, nil), entry(lara, not, "", nil, nil)}, off},
		{"status", []*epochsv1.CompletionEntry{entry(lara, 0, "", nil, nil)}, off}, {"offering_id", []*epochsv1.CompletionEntry{entry(lara, done, "", nil, nil)}, "x"}} {
		if _, err := s.record(lukas, c.off, "", c.entries...); code(err) != codes.InvalidArgument || status.Convert(err).Message() != c.name {
			t.Errorf("%s: %v", c.name, err)
		}
	}
	if _, err := s.svc.RecordCompletions(lukas, &epochsv1.RecordCompletionsRequest{IdempotencyKey: "x", OfferingId: off, Entries: []*epochsv1.CompletionEntry{entry(lara, done, "", nil, nil)}}); code(err) != codes.InvalidArgument {
		t.Errorf("key: %v", err)
	}
	if _, err := s.record(lukas, off, string(long), entry(lara, done, "", nil, nil)); status.Convert(err).Message() != "reason" {
		t.Errorf("reason: %v", err)
	}
}

// UJ-16.E6: after the closing week the call needs a reason, which is stored, badged and audited; it is never blocked.
func TestClosingWeekPassed(t *testing.T) {
	s := newSite(t)
	lara, ben := s.student("Lara", "Wenger"), s.student("Ben", "Kaufmann")
	off := s.offering("Holzwerkstatt III", 4, 1, 2, lara, ben)
	lukas := s.user("Lukas", "Meier")
	s.at(2027, 1, 6)

	if got, err := s.svc.GetCompletions(lukas, &epochsv1.GetCompletionsRequest{OfferingId: off}); err != nil || !got.ClosingPassed {
		t.Fatalf("closing week: %v %v", got, err)
	}
	if _, err := s.record(lukas, off, "  ", entry(lara, done, "", nil, nil)); status.Convert(err).Message() != "closing_week_passed" || code(err) != codes.FailedPrecondition {
		t.Fatalf("without a reason: %v", err)
	}
	if n := s.count(`SELECT count(*) FROM module_completions`); n != "0" {
		t.Fatalf("saved without a reason: %s", n)
	}
	got, err := s.record(lukas, off, " Lernkontrolle krankheitshalber nachgeholt ", entry(lara, done, "", nil, nil), entry(ben, not, "", nil, nil))
	if err != nil || got.Saved != 2 {
		t.Fatalf("with a reason: %v %v", got, err)
	}
	for _, r := range got.Completions.Rows {
		if r.LateReason != "Lernkontrolle krankheitshalber nachgeholt" {
			t.Errorf("badge: %v", r)
		}
	}
	if n := s.count(`SELECT count(*) FROM admin_audit_log WHERE action = 'COMPLETION_RECORDED_LATE' AND override AND field = 'CLOSING_WEEK_PASSED'
		AND reason = 'Lernkontrolle krankheitshalber nachgeholt' AND related_id = $1::uuid`, off); n != "2" {
		t.Fatalf("audit rows: %s", n)
	}
	// Nothing to save: no reason needed.
	if same, err := s.record(lukas, off, "", entry(lara, done, "", nil, nil)); err != nil || same.Saved != 0 {
		t.Fatalf("same: %v %v", same, err)
	}
}

// UJ-02.E9: the teacher of another offering, students, guardians and the secretary may not record; every teacher reads.
func TestCompletionsDenied(t *testing.T) {
	s := newSite(t)
	lara := s.student("Lara", "Wenger")
	off := s.offering("Holzwerkstatt III", 4, 1, 2, lara)
	s.at(2026, 12, 15)
	one := entry(lara, done, "", nil, nil)

	simon := s.user("Simon", "Hunziker")
	if _, err := s.record(simon, off, "", one); code(err) != codes.PermissionDenied || status.Convert(err).Message() != "offering" {
		t.Fatalf("another teacher: %v", err)
	}
	got, err := s.svc.GetCompletions(simon, &epochsv1.GetCompletionsRequest{OfferingId: off})
	if err != nil || !got.ReadOnly || got.CanRecord || len(got.Rows) != 1 {
		t.Fatalf("another teacher reads: %v %v", got, err)
	}
	studentCtx := s.as(s.id(`SELECT user_id::text FROM students WHERE student_id = $1::uuid`, lara))
	guardian := s.as(s.id(`SELECT g.user_id::text FROM student_guardians sg JOIN guardians g ON g.guardian_id = sg.guardian_id WHERE sg.student_id = $1::uuid AND g.user_id IS NOT NULL LIMIT 1`, lara))
	for name, ctx := range map[string]context.Context{"student": studentCtx, "guardian": guardian, "secretary": s.staff(authz.RoleSecretary)} {
		if _, err := s.record(ctx, off, "", one); code(err) != codes.PermissionDenied {
			t.Errorf("%s records: %v", name, err)
		}
		if _, err := s.svc.GetCompletions(ctx, &epochsv1.GetCompletionsRequest{OfferingId: off}); code(err) != codes.PermissionDenied {
			t.Errorf("%s reads: %v", name, err)
		}
	}
	if _, err := s.record(context.Background(), off, "", one); code(err) != codes.Unauthenticated {
		t.Errorf("no session: %v", err)
	}
	// The school admin records for any offering; an unknown or unreleased offering is NOT_FOUND.
	if got, err := s.record(s.staff(authz.RoleSchoolAdmin), off, "", one); err != nil || got.Saved != 1 {
		t.Fatalf("admin: %v %v", got, err)
	}
	if _, err := s.record(simon, uuid.New().String(), "", one); code(err) != codes.NotFound {
		t.Errorf("unknown: %v", err)
	}
	if _, err := s.svc.GetCompletions(simon, &epochsv1.GetCompletionsRequest{OfferingId: uuid.New().String()}); code(err) != codes.NotFound {
		t.Errorf("unknown read: %v", err)
	}
	if n := s.count(`SELECT count(*) FROM module_completions`); n != "1" {
		t.Errorf("completions: %s", n)
	}
}

// The reads fail one call at a time: each failure is INTERNAL, none is swallowed.
func TestGetCompletionsFailures(t *testing.T) {
	s := newSite(t)
	lara := s.student("Lara", "Wenger")
	off := s.offering("Holzwerkstatt III", 4, 1, 2, lara)
	lukas := s.user("Lukas", "Meier")
	for n := 1; ; n++ {
		restore := s.svc.FailAt(n)
		got, err := s.svc.GetCompletions(lukas, &epochsv1.GetCompletionsRequest{OfferingId: off})
		restore()
		if err == nil {
			if n < 3 || len(got.Rows) != 1 {
				t.Fatalf("passed after %d calls: %v", n, got)
			}
			return
		}
		if code(err) != codes.Internal {
			t.Fatalf("call %d: %v", n, err)
		}
	}
}

// The notices read in the language of the reader, with the first name for the family and the full name for the coach.
func TestRenderers(t *testing.T) {
	completions.RegisterTopics()
	r := completions.Renderers()
	st := func(own bool) *notify.Student {
		return &notify.Student{ID: "s1", FirstName: "Lara", LastName: "Wenger", Sight: authz.StudentSight{Own: own}}
	}
	got := r[completions.KindRecorded].Render(i18n.DeCH, notify.View{Student: st(true), Params: notify.Params{Before: "Holzwerkstatt III", After: "COMPLETED"}})
	if got.What != "Abschluss eingetragen: Lara in «Holzwerkstatt III»: Abgeschlossen." || got.Link != "/plan" || got.Topic != "Abschluss" {
		t.Errorf("recorded: %+v", got)
	}
	got = r[completions.KindChanged].Render(i18n.En, notify.View{Student: st(false), Params: notify.Params{Before: "Wood", After: "COMPLETED", Message: "NOT_COMPLETED"}})
	if got.What != "Completion changed: Lara Wenger in “Wood”: Not completed → Completed." || got.Link != "/coachees?student=s1" {
		t.Errorf("changed: %+v", got)
	}
	if got = r[completions.KindRecorded].Render(i18n.DeCH, notify.View{}); got.What != "" || got.Link != "/plan" {
		t.Errorf("no student: %+v", got)
	}
}

// PROFILES §3, *Changes and who is informed*: the student's own account, each guardian with custody or academic view, and the coach
// get one notice per completion saved; a guardian who is info-only gets none, and neither does the person who recorded it.
func TestCompletionNotices(t *testing.T) {
	s := newSite(t)
	ben, tim := s.student("Ben", "Kaufmann"), s.student("Tim", "Aebi")
	off := s.offering("Holzwerkstatt III", 4, 1, 2, ben, tim)
	s.at(2026, 12, 15)
	lukas := s.user("Lukas", "Meier")
	guardians := func(student string) []string {
		found, err := s.pool.Query(context.Background(), `SELECT g.user_id::text FROM student_guardians sg JOIN guardians g ON g.guardian_id = sg.guardian_id
			WHERE sg.student_id = $1::uuid ORDER BY g.user_id`, student)
		if err != nil {
			t.Fatal(err)
		}
		defer found.Close()
		var out []string
		for found.Next() {
			var id string
			if err := found.Scan(&id); err != nil {
				t.Fatal(err)
			}
			out = append(out, id)
		}
		return out
	}
	// The second guardian of each child is info-only.
	benG, timG := guardians(ben), guardians(tim)
	if len(benG) != 2 || len(timG) != 2 {
		t.Fatalf("guardians: %v %v", benG, timG)
	}
	for _, g := range []string{benG[1], timG[1]} {
		if _, err := s.pool.Exec(context.Background(), `UPDATE student_guardians SET custody = false, academic_view = false, info_only = true WHERE guardian_id = (SELECT guardian_id FROM guardians WHERE user_id = $1::uuid)`, g); err != nil {
			t.Fatal(err)
		}
	}
	coach := func(student string) string {
		return s.id(`SELECT coalesce(se.coach_user_id, c.class_teacher_user_id)::text FROM student_enrollments se LEFT JOIN classes c ON c.class_id = se.class_id WHERE se.student_id = $1::uuid`, student)
	}
	if _, err := s.record(lukas, off, "", entry(ben, done, "", nil, nil), entry(tim, not, "", nil, nil)); err != nil {
		t.Fatal(err)
	}
	told := func(user, student string) string {
		return s.count(`SELECT count(*) FROM notifications WHERE kind = $1 AND user_id = $2::uuid AND subject_id = $3::uuid`, completions.KindRecorded, user, student)
	}
	timUser := s.id(`SELECT user_id::text FROM students WHERE student_id = $1::uuid`, tim)
	for _, c := range []struct {
		who, user, student, want string
	}{
		{"Tim, her own account", timUser, tim, "1"},
		{"Tim's guardian with custody", timG[0], tim, "1"},
		{"Tim's info-only guardian", timG[1], tim, "0"},
		{"Ben's guardian with custody", benG[0], ben, "1"},
		{"Ben's info-only guardian", benG[1], ben, "0"},
		{"Ben's coach", coach(ben), ben, "1"},
		{"Lukas, Tim's coach and the recorder", s.userID("Lukas", "Meier"), tim, "0"},
	} {
		if got := told(c.user, c.student); got != c.want {
			t.Errorf("%s: %s notices, want %s", c.who, got, c.want)
		}
	}
	if n := s.notices(completions.KindRecorded); n != "4" {
		t.Errorf("notices: %s, want 4 (Tim, a guardian of each child, Ben's coach)", n)
	}
}

package safety_test

import (
	"context"
	"crypto/sha512"
	"slices"
	"strings"
	"testing"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/importantinfo"
	"github.com/helios57/schulkern/backend/internal/core/jobs"
	"github.com/helios57/schulkern/backend/internal/core/presence"
	"github.com/helios57/schulkern/backend/internal/core/session"
	"github.com/helios57/schulkern/backend/internal/domain/safety"
	corev1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/core/v1"
	safetyv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/safety/v1"
	"github.com/helios57/schulkern/backend/internal/testfx"
)

func (s *checkIn) column(sql string, args ...any) (out []string) {
	s.t.Helper()
	rows, err := s.pool.Query(context.Background(), sql, args...)
	if err != nil {
		s.t.Fatal(err)
	}
	defer rows.Close()
	for rows.Next() {
		var x string
		if err := rows.Scan(&x); err != nil {
			s.t.Fatal(err)
		}
		out = append(out, x)
	}
	if err := rows.Err(); err != nil {
		s.t.Fatal(err)
	}
	return out
}

// A list that is not finished at its deadline reminds its team and the secretary, and after five minutes every school admin (UJ-09.E1); on the first school day
// after the change of the clocks it is 08:30 in Zurich too (E7). No guardian hears of it.
// @UJ-09.E7
func TestRollCall_deadline(t *testing.T) {
	t.Parallel()
	s := newCheckIn(t, true, true)
	s.exec(`INSERT INTO roll_call_rules (site_id, level_id, ticking, morning_due, afternoon_due) SELECT $1::uuid, level_id, true, '', '' FROM school_levels WHERE level_id::text <> $2`, s.lernwil, s.level)
	s.exec(`INSERT INTO roll_call_rules (site_id, level_id, ticking, morning_due, afternoon_due) SELECT $1::uuid, level_id, true, '', '' FROM school_levels`, s.spielhausen)
	told := func() []string {
		t.Helper()
		return s.column(`SELECT DISTINCT u.first_name FROM notifications n JOIN users u USING (user_id) WHERE n.kind = $1 ORDER BY 1`, safety.KindRollCall)
	}
	// due runs the jobs of the deadlines that are due now, as the runner does.
	due := func() {
		t.Helper()
		for _, x := range s.column(`DELETE FROM background_jobs WHERE kind = $1 AND run_at <= $2 RETURNING convert_from(payload, 'UTF8')`, safety.JobRollDue, s.clock.Now()) {
			s.run(s.rolls.Due, x)
		}
	}
	zurich := s.clock.Now().Location()
	at := func(m time.Month, d, hour, minute int) {
		s.clock.Set(time.Date(2027, m, d, hour, minute, 0, 0, zurich))
	}
	at(3, 30, 0, 5)
	s.run(s.rolls.PlanDay, "")
	if next := s.text(`SELECT to_char(run_at AT TIME ZONE 'Europe/Zurich', 'YYYY-MM-DD HH24:MI') FROM background_jobs WHERE kind = $1`, safety.JobRollDay); next != "2027-03-31 00:05" {
		t.Errorf("the next day is planned for %s", next)
	}
	at(3, 30, 8, 29)
	due()
	if got := told(); len(got) != 0 {
		t.Errorf("before the deadline %v hear it", got)
	}
	if n := s.text(`SELECT count(*)::text FROM background_jobs WHERE kind = $1 AND run_at = '2027-03-30 06:30:00+00'`, safety.JobRollDue); n != "1" {
		t.Error("the deadline is not 08:30 in Zurich")
	}
	at(3, 30, 8, 30)
	due()
	if got := told(); !slices.Equal(got, []string{"Andrea", "Claudia", "Daniel", "Petra"}) {
		t.Errorf("at the deadline %v hear it", got)
	}
	if !s.mine(karin).Overdue {
		t.Error("the list does not say that it is overdue")
	}
	at(3, 30, 8, 35)
	due()
	if got := told(); !slices.Contains(got, "Karin") {
		t.Errorf("after five minutes %v have heard it", got)
	}

	// Finished in time: nobody is reminded in the afternoon, but of a child who was to come later and did not.
	s.exec(`DELETE FROM notifications`)
	at(3, 30, 13, 20)
	s.half = afternoon
	s.absent.list = []presence.Span{{StudentID: s.julia, Day: time.Date(2027, 3, 30, 0, 0, 0, 0, time.UTC), From: "13:00", Until: "14:00", Why: presence.Absent}}
	if e := s.row(petra, s.julia); e.From != "14:00" {
		t.Errorf("she comes later: %v", e)
	}
	var marks []*safetyv1.RollCallMark
	for _, e := range s.mine(petra).Entries {
		if e.From == "" {
			marks = append(marks, said(e.StudentId, isHere, 0))
		}
	}
	s.must(second(s.rolls.MarkRollCall(s.as(petra), &safetyv1.MarkRollCallRequest{Day: on(3, 30), Part: afternoon, Marks: marks})))
	s.must(s.finish(petra))
	at(3, 30, 13, 45)
	due()
	if got := told(); len(got) != 0 {
		t.Errorf("a finished list reminds %v", got)
	}
	if s.row(petra, s.julia).State != isOpen {
		t.Error("nobody has said anything about her")
	}
	at(3, 30, 14, 15)
	due()
	if got := told(); len(got) != 4 {
		t.Errorf("a child who did not come later: %v hear it", got)
	}

	// A reminder of yesterday, a payload that is none, and a day without school.
	s.run(s.rolls.Due, `{"day":"2027-03-29","half":1,"due":"08:30","what":"due"}`)
	if err := s.rolls.Due(context.Background(), jobs.Job{Payload: []byte("x")}); jobs.Class(err) != "payload" {
		t.Errorf("a payload that is none: %v", err)
	}
	at(4, 3, 0, 5)
	s.exec(`DELETE FROM background_jobs`)
	s.run(s.rolls.PlanDay, "")
	if n := s.text(`SELECT count(*)::text FROM background_jobs WHERE kind = $1`, safety.JobRollDue); n != "0" {
		t.Errorf("a Saturday has %s deadlines", n)
	}
}

// The settings (UJ-09.S31): what is wrong is refused, a rule of a level holds before the one of the school, and the deadlines of today follow.
func TestRollCall_settings(t *testing.T) {
	t.Parallel()
	s := newCheckIn(t, false, false)
	get := func() *safetyv1.RollCallSettings {
		t.Helper()
		out, err := s.rolls.GetRollCallSettings(s.as(karin), nil)
		if err != nil {
			t.Fatal(err)
		}
		return out.Settings
	}
	save := func(who string, w *safetyv1.RollCallSettings) error {
		return second(s.rolls.SaveRollCallSettings(s.as(who), &safetyv1.SaveRollCallSettingsRequest{IdempotencyKey: key(), Settings: w}))
	}
	w := get()
	if w.WindowMinutes != 15 || w.LateCount != 5 || w.LateWeeks != 4 || w.TellsInfoOnly || w.School.MorningDue != "08:30" || w.School.AfternoonDue != "13:45" || len(w.Rules) < 2 || w.Rules[0].Own {
		t.Errorf("a new school: %v", w)
	}
	for _, c := range []struct {
		field  string
		change func(w *safetyv1.RollCallSettings)
	}{
		{"window_minutes", func(w *safetyv1.RollCallSettings) { w.WindowMinutes = 45 }},
		{"late_count", func(w *safetyv1.RollCallSettings) { w.LateCount = 0 }},
		{"late_weeks", func(w *safetyv1.RollCallSettings) { w.LateWeeks = 53 }},
		{"due", func(w *safetyv1.RollCallSettings) { w.School.MorningDue = "8.30h" }},
		{"due", func(w *safetyv1.RollCallSettings) { w.Rules[0].AfternoonDue = "25:00" }},
		{"rules", func(w *safetyv1.RollCallSettings) { w.Rules[0].LevelId = "x" }},
		{"rules", func(w *safetyv1.RollCallSettings) { w.Rules[0].LevelId, w.Rules[0].Own = key(), true }},
	} {
		x := get()
		c.change(x)
		want(t, c.field, save(karin, x), codes.InvalidArgument, c.field)
	}
	want(t, "the secretary saves", save(andrea, w), codes.PermissionDenied, "settings")
	want(t, "the secretary reads", second(s.rolls.GetRollCallSettings(s.as(andrea), nil)), codes.PermissionDenied, "settings")
	w.WindowMinutes, w.School.MorningDue, w.TellsInfoOnly, w.LateCount = 20, "08:45", true, 4
	i := slices.IndexFunc(w.Rules, func(r *safetyv1.RollCallRule) bool { return r.SiteId == s.lernwil && r.LevelId == s.level })
	w.Rules[i].Own, w.Rules[i].Ticking, w.Rules[i].ParentsWait, w.Rules[i].MorningDue, w.Rules[i].AfternoonDue = true, true, true, "08:20", ""
	s.must(save(karin, w))
	want(t, "an old form", save(karin, w), codes.Aborted, "stale")
	if l := s.mine(petra); !l.Ticking || !l.ParentsWait || l.Due != "08:20" {
		t.Errorf("the own rule: %v", l)
	}
	again := get()
	s.must(save(karin, again))
	if get().Version != again.Version {
		t.Error("the same settings again are a change")
	}
	if n := s.text(`SELECT count(*)::text FROM admin_audit_log WHERE field = 'roll_call'`); n != "1" {
		t.Errorf("%s audit rows", n)
	}
	if n := s.column(`SELECT to_char(run_at AT TIME ZONE 'Europe/Zurich', 'HH24:MI') FROM background_jobs WHERE kind = $1 ORDER BY run_at`, safety.JobRollDue); !slices.Equal(n, []string{"08:20", "08:45", "13:45", "13:45"}) {
		t.Errorf("the deadlines of today: %v", n)
	}
}

// Whatever a request says wrong is refused by its field.
func TestRollCall_requests(t *testing.T) {
	t.Parallel()
	s := newCheckIn(t, true, true)
	for _, c := range []struct {
		field string
		mark  *safetyv1.RollCallMark
	}{
		{"mark_id", &safetyv1.RollCallMark{Id: "x", StudentId: s.julia, State: isHere}},
		{"student_id", &safetyv1.RollCallMark{Id: key(), StudentId: "x", State: isHere}},
		{"state", said(s.julia, isExcused, 0)},
		{"arrived", &safetyv1.RollCallMark{Id: key(), StudentId: s.julia, State: isHere, Arrived: "8.30"}},
		{"arrived", &safetyv1.RollCallMark{Id: key(), StudentId: s.julia, State: isMissing, Arrived: "08:30"}},
		{"last_seen", &safetyv1.RollCallMark{Id: key(), StudentId: s.julia, State: isMissing, LastSeen: strings.Repeat("x", 121)}},
		{"replaces", said(s.julia, isHere, 0, "x")},
		{"ago_ms", said(s.julia, isHere, -time.Minute)},
	} {
		want(t, c.field, s.mark(petra, c.mark), codes.InvalidArgument, c.field)
	}
	want(t, "no ticks", s.mark(petra), codes.InvalidArgument, "marks")
	want(t, "nobody of the school", s.mark(petra, said(key(), isHere, 0)), codes.NotFound, "student")
	admin := s.as(karin)
	get := func(req *safetyv1.GetRollCallsRequest) error { return second(s.rolls.GetRollCalls(admin, req)) }
	end := func(req *safetyv1.FinishRollCallRequest) error {
		req.IdempotencyKey = key()
		return second(s.rolls.FinishRollCall(admin, req))
	}
	want(t, "no site", get(&safetyv1.GetRollCallsRequest{}), codes.InvalidArgument, "site_id")
	want(t, "the midday", get(&safetyv1.GetRollCallsRequest{SiteId: s.lernwil, Part: corev1.DayPart_DAY_PART_MIDDAY}), codes.InvalidArgument, "part")
	want(t, "a day that is none", get(&safetyv1.GetRollCallsRequest{SiteId: s.lernwil, Day: on(2, 30)}), codes.InvalidArgument, "day")
	want(t, "no day of the ticks", second(s.rolls.MarkRollCall(admin, &safetyv1.MarkRollCallRequest{Part: morning})), codes.InvalidArgument, "day")
	want(t, "no half of the ticks", second(s.rolls.MarkRollCall(admin, &safetyv1.MarkRollCallRequest{})), codes.InvalidArgument, "part")
	want(t, "no half", end(&safetyv1.FinishRollCallRequest{SiteId: s.lernwil}), codes.InvalidArgument, "part")
	want(t, "no level", end(&safetyv1.FinishRollCallRequest{SiteId: s.lernwil, Part: morning, LevelId: key()}), codes.InvalidArgument, "level_id")
	want(t, "no site of the end", end(&safetyv1.FinishRollCallRequest{Part: morning}), codes.InvalidArgument, "site_id")
	for _, day := range []int{13, 16} { // tomorrow, and a Saturday
		out, err := s.rolls.GetRollCalls(admin, &safetyv1.GetRollCallsRequest{SiteId: s.lernwil, Day: on(1, day), Part: morning})
		if err != nil || len(out.Lists) != 0 {
			t.Errorf("a day to come: %v, %v", out, err)
		}
	}
	nobody := context.Background()
	for what, err := range map[string]error{
		"lists": second(s.rolls.GetRollCalls(nobody, nil)), "ticks": second(s.rolls.MarkRollCall(nobody, nil)), "the end": second(s.rolls.FinishRollCall(nobody, nil)),
		"a child": second(s.rolls.GetRollCallChild(nobody, nil)), "the overview": second(s.rolls.GetAttendanceOverview(nobody, nil)),
		"the file": second(s.rolls.ExportAttendanceOverview(nobody, nil)), "the settings": second(s.rolls.SaveRollCallSettings(nobody, nil)),
		"taking": second(s.missing.TakeMissingCase(nobody, nil)), "a call": second(s.missing.AddMissingCall(nobody, nil)),
	} {
		if status.Code(err) != codes.Unauthenticated {
			t.Errorf("%s without a session: %v", what, err)
		}
	}
}

// The window on a name (UJ-09.S99): the numbers and who may fetch her for the team and the teachers; the important information only for the coach and the office,
// after the second factor, with an entry in the access log.
func TestRollCall_child(t *testing.T) {
	t.Parallel()
	s := newCheckIn(t, true, true)
	s.grandmother()
	tx, err := s.pool.Begin(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := importantinfo.Save(context.Background(), tx, s.keys, s.clock.Now(), s.julia, "", 0, "Allergie auf Wespen"); err != nil {
		t.Fatal(err)
	}
	s.must(tx.Commit(context.Background()))
	child := func(ctx context.Context, id string, info bool) (*safetyv1.GetRollCallChildResponse, error) {
		return s.rolls.GetRollCallChild(ctx, &safetyv1.GetRollCallChildRequest{StudentId: id, OpenInfo: info})
	}
	got, err := child(s.as(claudia), s.julia, false)
	if err != nil || got.FullName != "Julia Widmer" || got.ClassName == "" || got.MayOpenInfo || got.HasPage {
		t.Errorf("for the care staff: %v, %v", got, err)
	}
	fetch := map[string]bool{}
	for _, p := range got.GetPersons() {
		fetch[p.Name] = p.MayFetch
	}
	if !fetch["Urs Widmer"] || !fetch["Ruth Widmer"] {
		t.Errorf("who may fetch her: %v", got.GetPersons())
	}
	want(t, "the care staff opens the information", second(child(s.as(claudia), s.julia, true)), codes.PermissionDenied, "info")
	want(t, "a child of another site for the care staff", second(child(s.as(claudia), s.id("Leo Keller"), false)), codes.PermissionDenied, "student")
	want(t, "nobody", second(child(s.as(claudia), key(), false)), codes.NotFound, "student")
	id := s.id("Daniel Ryser")
	coach := func(at time.Time) context.Context {
		hash := sha512.Sum512([]byte(key()))
		sid := s.text(`INSERT INTO auth_sessions (user_id, session_hash, session_expires_at, refresh_hash, refresh_expires_at, generation, method, created_at, last_seen_at, second_factor_at)
			VALUES ($1::uuid, $2, $4::timestamptz + interval '3 hours', $3, $4::timestamptz + interval '3 years', 1, 'MAGIC_LINK', $4, $4, $4) RETURNING session_id::text`, id, hash[:32], hash[32:], at)
		return session.WithPrincipal(context.Background(), session.Principal{UserID: id, SessionID: sid, Roles: authz.RoleTeacher})
	}
	s.exec(`INSERT INTO auth_totp (user_id, secret, created_at, confirmed_at) VALUES ($1::uuid, '\x00', $2, $2) ON CONFLICT DO NOTHING`, id, s.clock.Now())
	if got, err := child(s.as(daniel), s.julia, false); err != nil || !got.MayOpenInfo || got.InfoOpened || got.Info != "" || !got.HasPage {
		t.Errorf("for the coach: %v, %v", got, err)
	}
	if err := second(child(coach(s.clock.Now().Add(-time.Hour)), s.julia, true)); status.Code(err) != codes.FailedPrecondition {
		t.Errorf("without the second factor: %v", err)
	}
	if got, err := child(coach(s.clock.Now()), s.julia, true); err != nil || got.Info != "Allergie auf Wespen" || !got.InfoOpened {
		t.Errorf("the coach opens it: %v, %v", got, err)
	}
	if n := s.text(`SELECT count(*)::text FROM audit.entries WHERE purpose = 'CHECK_IN'`); n != "1" {
		t.Errorf("%s entries in the access log", n)
	}
}

// How often somebody was away or late (UJ-09.S10): for the coach her coachees, for the office everybody, without a reason; the file names nobody.
func TestRollCall_overview(t *testing.T) {
	t.Parallel()
	s := newCheckIn(t, true, true)
	s.exec(`INSERT INTO roll_call_results (student_id, day, half, result) SELECT $1::uuid, d, 1, 'LATE' FROM unnest('{2027-01-04,2027-01-05,2027-01-06,2027-01-07,2027-01-08,2027-01-11,2026-09-01}'::date[]) d`, s.julia)
	s.exec(`INSERT INTO roll_call_results (student_id, day, half, result) VALUES ($1::uuid, '2027-01-04', 3, 'REPORTED'), ($1::uuid, '2027-01-05', 3, 'UNREPORTED'), ($1::uuid, '2026-06-01', 3, 'UNREPORTED')`, s.julia)
	over := func(who, class string) (*safetyv1.GetAttendanceOverviewResponse, error) {
		return s.rolls.GetAttendanceOverview(s.as(who), &safetyv1.GetAttendanceOverviewRequest{ClassId: class})
	}
	got, err := over(daniel, "")
	if err != nil || len(got.Classes) != 1 || got.MayExport || got.LateCount != 5 || got.LateWeeks != 4 {
		t.Fatalf("for the class teacher: %v, %v", got, err)
	}
	i := slices.IndexFunc(got.Students, func(x *safetyv1.AttendanceCount) bool { return x.StudentId == s.julia })
	if x := got.Students[i]; x.Late != 7 || x.LateNow != 6 || !x.Often || x.Reported != 1 || x.Unreported != 1 || x.Leave != 0 || x.Name != "Julia Widmer" {
		t.Errorf("Julia: %v", x)
	}
	if j := slices.IndexFunc(got.Students, func(x *safetyv1.AttendanceCount) bool { return x.StudentId != s.julia && x.Often }); j >= 0 {
		t.Errorf("marked: %v", got.Students[j])
	}
	all, err := over(andrea, "")
	if err != nil || len(all.Classes) < 3 || !all.MayExport {
		t.Errorf("for the office: %v, %v", all, err)
	}
	mine := got.Classes[0].Id
	if one, err := over(andrea, mine); err != nil || len(one.Students) < len(got.Students) {
		t.Errorf("one class: %v, %v", one, err)
	}
	other := all.Classes[slices.IndexFunc(all.Classes, func(c *safetyv1.AttendanceClass) bool { return c.Id != mine })].Id
	want(t, "the class of somebody else", second(over(daniel, other)), codes.PermissionDenied, "overview")
	s.exec(`UPDATE student_enrollments SET coach_user_id = NULL WHERE coach_user_id = $1::uuid`, s.id("Petra Lang"))
	s.exec(`UPDATE classes SET class_teacher_user_id = NULL WHERE class_teacher_user_id = $1::uuid`, s.id("Petra Lang"))
	want(t, "a teacher without a class", second(over(petra, "")), codes.PermissionDenied, "overview")
	want(t, "the care staff", second(over(claudia, "")), codes.PermissionDenied, "overview")
	want(t, "the file for a teacher", second(s.rolls.ExportAttendanceOverview(s.as(daniel), nil)), codes.PermissionDenied, "overview")
	file, err := s.rolls.ExportAttendanceOverview(s.as(andrea), nil)
	if err != nil || !strings.HasSuffix(file.FileName, ".csv") || !strings.Contains(string(file.Data), "5./6. Klasse,1,9,1,1,7") || strings.Contains(string(file.Data), "Widmer") {
		t.Errorf("the file: %s, %v", file.GetData(), err)
	}
}

func TestRollCall_aLostDatabase(t *testing.T) {
	t.Parallel()
	s := newCheckIn(t, true, false)
	s.exec(`UPDATE roll_call_settings SET tells_info_only = true`)
	pool, cut := testfx.Faulty(t, s.pool)
	good := s.pool
	broken := s.rollCalls(pool, s.keys)
	s.pool = pool
	missing := s.cases()
	s.pool = good
	admin := s.as(karin)
	state := `SELECT concat_ws('|', (SELECT count(*) FROM roll_call_marks), (SELECT string_agg(coalesce(done_at::text, ''), ',') FROM roll_calls), (SELECT count(*) FROM roll_call_results),
		(SELECT string_agg(row_version || coalesce(outcome, ''), ',') FROM missing_child_cases), (SELECT count(*) FROM missing_child_told), (SELECT count(*) FROM missing_child_calls),
		(SELECT count(*) FROM notifications), (SELECT count(*) FROM background_jobs), (SELECT row_version FROM roll_call_settings))`
	loses := func(what string, do func() error) {
		t.Helper()
		cut.EveryStatement(t, good, what, state, do)
	}
	job := func(run func(context.Context, jobs.Job) error, payload string) func() error {
		return func() error {
			if err := run(context.Background(), jobs.Job{Payload: []byte(payload)}); err != nil {
				return status.Error(codes.Internal, jobs.Class(err))
			}
			return nil
		}
	}
	mark := func(marks ...*safetyv1.RollCallMark) func() error {
		return func() error {
			return second(broken.MarkRollCall(admin, &safetyv1.MarkRollCallRequest{Day: on(1, 12), Part: morning, Marks: marks}))
		}
	}
	loses("the lists", func() error {
		return second(broken.GetRollCalls(admin, &safetyv1.GetRollCallsRequest{SiteId: s.lernwil}))
	})
	loses("a deadline", job(broken.Due, `{"day":"2027-01-12","half":1,"due":"08:30","what":"due"}`))
	loses("a new day", job(broken.PlanDay, ""))
	var marks []*safetyv1.RollCallMark
	for _, e := range s.mine(karin).Entries {
		if e.StudentId != s.julia {
			marks = append(marks, said(e.StudentId, isHere, 0))
		}
	}
	loses("a tick", mark(marks...))
	loses("the end", func() error {
		return second(broken.FinishRollCall(admin, &safetyv1.FinishRollCallRequest{IdempotencyKey: key(), Part: morning, SiteId: s.lernwil, LevelId: s.level, MissingIds: []string{s.julia}}))
	})
	look := s.text(`SELECT convert_from(payload, 'UTF8') FROM background_jobs WHERE kind = $1 AND payload LIKE '%later%'::bytea`, safety.JobRollDue)
	s.absent.list = []presence.Span{{StudentID: s.id("Emma Vogel"), Day: tuesday, Halves: presence.Whole, Why: presence.Absent}}
	loses("a look at the finished list", job(broken.Due, look))
	loses("a child is expected again", func() error {
		if err := safety.Expected(context.Background(), pool, broken, s.clock.Now(), s.julia); err != nil {
			return status.Error(codes.Internal, jobs.Class(err))
		}
		return nil
	})
	id := s.open(karin).Id
	loses("the office is called", job(missing.Silent, id))
	loses("taking a case", func() error {
		return second(missing.TakeMissingCase(admin, &safetyv1.TakeMissingCaseRequest{IdempotencyKey: key(), CaseId: id}))
	})
	loses("a call", func() error {
		return second(missing.AddMissingCall(admin, &safetyv1.AddMissingCallRequest{IdempotencyKey: key(), CaseId: id, Name: "x"}))
	})
	loses("reading the case", func() error {
		return second(missing.GetMissingCase(admin, &safetyv1.GetMissingCaseRequest{CaseId: id}))
	})
	late := said(s.julia, isHere, 0)
	loses("a late child", mark(late))
	loses("a child who is gone", mark(said(s.julia, isMissing, 0, late.Id)))
	loses("the window", func() error {
		return second(broken.GetRollCallChild(admin, &safetyv1.GetRollCallChildRequest{StudentId: s.julia}))
	})
	loses("the overview", func() error { return second(broken.GetAttendanceOverview(admin, nil)) })
	loses("the file", func() error { return second(broken.ExportAttendanceOverview(admin, nil)) })
	loses("the settings", func() error { return second(broken.GetRollCallSettings(admin, nil)) })
	w, err := s.rolls.GetRollCallSettings(admin, nil)
	if err != nil {
		t.Fatal(err)
	}
	w.Settings.Rules[0].Own, w.Settings.WindowMinutes = true, 9
	loses("saving the settings", func() error {
		return second(broken.SaveRollCallSettings(admin, &safetyv1.SaveRollCallSettingsRequest{IdempotencyKey: key(), Settings: w.Settings}))
	})
}

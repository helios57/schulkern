package catalog_test

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"testing"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/jobs"
	"github.com/helios57/schulkern/backend/internal/core/notify"
	"github.com/helios57/schulkern/backend/internal/core/session"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/catalog"
	commonv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/common/v1"
	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
	"github.com/helios57/schulkern/backend/internal/i18n"
)

func ld(y, m, d int) *commonv1.LocalDate {
	return &commonv1.LocalDate{Year: int32(y), Month: int32(m), Day: int32(d)}
}

// setYear sets (or, with a nil date, clears) the year planning as the school admin.
func (s *site) setYear(date *commonv1.LocalDate) (*epochsv1.SetYearPlanningDateResponse, error) {
	s.t.Helper()
	return s.svc.SetYearPlanningDate(s.admin, &epochsv1.SetYearPlanningDateRequest{IdempotencyKey: key(), Date: date})
}

func (s *site) notices() int {
	return s.count(`SELECT count(*) FROM notifications WHERE kind = $1`, catalog.KindYearPlanningOpen)
}

// yearJobs are the queued year-planning jobs that are due.
func (s *site) yearJobs() []jobs.Job {
	s.t.Helper()
	rows, err := s.pool.Query(context.Background(), `SELECT payload FROM background_jobs WHERE kind = $1 AND status = 'QUEUED' AND run_at <= $2 ORDER BY run_at`, catalog.JobYearPlanningOpen, s.clock.Now())
	if err != nil {
		s.t.Fatal(err)
	}
	defer rows.Close()
	var out []jobs.Job
	for rows.Next() {
		var j jobs.Job
		if err := rows.Scan(&j.Payload); err != nil {
			s.t.Fatal(err)
		}
		out = append(out, j)
	}
	return out
}

// UJ-17.S82 UJ-17.E63 (Go side): the date of the year planning is saved, moved and cleared with one audit row and one live
// event per change; it may not lie after the close of the last window; the epochs carry the date and the day they take
// enrolments from.
func TestSetYearPlanningDate(t *testing.T) {
	s := newSite(t)
	audits := func() int {
		return s.count(`SELECT count(*) FROM admin_audit_log WHERE field = $1`, catalog.YearAuditField)
	}
	events := func() int {
		return s.count(`SELECT count(*) FROM domain_events WHERE type = $1`, catalog.YearEventType)
	}
	list := func() *epochsv1.ListEpochsResponse {
		out, err := s.svc.ListEpochs(s.admin, &epochsv1.ListEpochsRequest{})
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	if list().GetYearPlanningFrom() != nil {
		t.Fatal("a date before any was set")
	}
	// After the close of the last window of 2026/27: refused, nothing saved.
	for _, bad := range []*commonv1.LocalDate{ld(2027, 6, 30), ld(2026, 2, 30)} {
		_, err := s.setYear(bad)
		want := "year_planning_date"
		if bad.GetDay() == 30 && bad.GetMonth() == 2 {
			want = "date"
		}
		if code(err) != codes.InvalidArgument || status.Convert(err).Message() != want {
			t.Fatalf("%v: %v", bad, err)
		}
	}
	if _, err := s.svc.SetYearPlanningDate(s.admin, &epochsv1.SetYearPlanningDateRequest{IdempotencyKey: "x", Date: ld(2026, 10, 20)}); code(err) != codes.InvalidArgument {
		t.Fatalf("a key that is no UUID: %v", err)
	}
	if _, err := s.svc.SetYearPlanningDate(s.admin, &epochsv1.SetYearPlanningDateRequest{IdempotencyKey: key(), YearId: "x"}); code(err) != codes.InvalidArgument {
		t.Fatalf("a year that is no UUID: %v", err)
	}
	if _, err := s.svc.SetYearPlanningDate(s.admin, &epochsv1.SetYearPlanningDateRequest{IdempotencyKey: key(), YearId: "00000000-0000-4000-8000-000000000001"}); code(err) != codes.InvalidArgument {
		t.Fatalf("an unknown year: %v", err)
	}
	if _, err := s.svc.SetYearPlanningDate(context.Background(), &epochsv1.SetYearPlanningDateRequest{IdempotencyKey: key()}); code(err) != codes.Unauthenticated {
		t.Fatalf("no session: %v", err)
	}
	if audits() != 0 || s.count(`SELECT count(*) FROM epoch_year_settings`) != 0 {
		t.Fatal("a refused date left something")
	}

	// A date in the future: saved, audited once, live once, no notice, one job.
	req := &epochsv1.SetYearPlanningDateRequest{IdempotencyKey: key(), Date: ld(2026, 10, 20)}
	first, err := s.svc.SetYearPlanningDate(s.admin, req)
	if err != nil || first.GetYearPlanningFrom().GetDay() != 20 {
		t.Fatalf("%v %v", first, err)
	}
	// The same key again is the same answer and writes nothing more.
	if again, err := s.svc.SetYearPlanningDate(s.admin, req); err != nil || again.GetYearId() != first.GetYearId() || audits() != 1 {
		t.Fatalf("replay: %v %d", err, audits())
	}
	queued := s.count(`SELECT count(*) FROM background_jobs WHERE kind = $1 AND status = 'QUEUED'`, catalog.JobYearPlanningOpen)
	if audits() != 1 || events() != 1 || s.notices() != 0 || queued != 1 || len(s.yearJobs()) != 0 {
		t.Fatalf("audit %d, events %d, notices %d, jobs %d", audits(), events(), s.notices(), queued)
	}
	// Saving the same date under another key changes nothing: no audit row, no event.
	if _, err := s.setYear(ld(2026, 10, 20)); err != nil || audits() != 1 || events() != 1 {
		t.Fatalf("the same date: %v %d %d", err, audits(), events())
	}
	got := list()
	if got.GetYearPlanningFrom().GetDay() != 20 {
		t.Fatalf("ListEpochs: %v", got.GetYearPlanningFrom())
	}
	// Epoch 3's window has not opened (on 2026-10-06): it takes enrolments from the date, not yet.
	e3 := got.GetEpochs()[2]
	if e3.GetYearPlanningOpen() || e3.GetEnrolmentFrom().GetMonth() != 10 || e3.GetEnrolmentFrom().GetDay() != 20 {
		t.Fatalf("epoch 3 before the date: %v", e3)
	}
	// Epoch 2's window is open and epoch 1 is over: no day to wait for.
	if got.GetEpochs()[1].GetEnrolmentFrom() != nil || got.GetEpochs()[0].GetEnrolmentFrom() != nil {
		t.Fatal("an epoch past its opening names a first day")
	}

	// The date is reached: epoch 3 is open through the year planning, and the one job tells everybody once.
	s.clock.Set(at(2026, time.October, 20, 8, 0))
	if open := list().GetEpochs()[2]; !open.GetYearPlanningOpen() || open.GetEnrolmentFrom().GetDay() != 20 {
		t.Fatalf("epoch 3 on the date: %v", open)
	}
	run := s.runJobs
	run()
	told := s.notices()
	var students, guardians int
	_ = s.pool.QueryRow(context.Background(), `SELECT count(*) FROM notifications n JOIN students s ON s.user_id = n.user_id WHERE n.kind = $1`, catalog.KindYearPlanningOpen).Scan(&students)
	_ = s.pool.QueryRow(context.Background(), `SELECT count(*) FROM notifications n JOIN guardians g ON g.user_id = n.user_id WHERE n.kind = $1`, catalog.KindYearPlanningOpen).Scan(&guardians)
	if told == 0 || students == 0 || guardians == 0 {
		t.Fatalf("told %d, students %d, guardians %d", told, students, guardians)
	}
	if dup := s.count(`SELECT count(*) FROM (SELECT user_id FROM notifications WHERE kind = $1 GROUP BY user_id HAVING count(*) > 1) d`, catalog.KindYearPlanningOpen); dup != 0 {
		t.Fatalf("%d people got it twice", dup)
	}
	if s.count(`SELECT count(*) FROM epoch_year_settings WHERE opened_notice_at IS NOT NULL`) != 1 {
		t.Fatal("the school year is not marked as told")
	}
	// Run again, and move the date: nothing more goes out, once sent never again.
	run()
	if _, err := s.setYear(ld(2026, 10, 27)); err != nil {
		t.Fatal(err)
	}
	s.clock.Set(at(2026, time.October, 27, 8, 0))
	run()
	if _, err := s.setYear(ld(2026, 10, 21)); err != nil {
		t.Fatal(err)
	}
	if s.notices() != told {
		t.Fatalf("told again: %d, was %d", s.notices(), told)
	}

	// Cleared: the epochs wait for their windows again, one audit row and one event more, the settings row stays.
	before := audits()
	if _, err := s.setYear(nil); err != nil {
		t.Fatal(err)
	}
	if audits() != before+1 || list().GetYearPlanningFrom() != nil || list().GetEpochs()[2].GetYearPlanningOpen() {
		t.Fatalf("after clearing: %d audit rows, %v", audits(), list().GetYearPlanningFrom())
	}
	if e3 := list().GetEpochs()[2]; e3.GetEnrolmentFrom().GetDay() == 20 {
		t.Fatalf("the window's own opening: %v", e3.GetEnrolmentFrom())
	}
}

// UJ-17.S82 (Go side): a date of today or earlier tells at once, in the saving transaction; saving it again, or moving it,
// tells nobody twice. A date moved before it is reached tells at the new date, and the first date's job finds it gone.
func TestSetYearPlanningDate_tellsAtTheDate(t *testing.T) {
	s := newSite(t)
	// The third clone of UJ-17.E63: the date of the day, 2026-08-10, before the school year begins, goes out at once to the
	// students and guardians of the year.
	s.clock.Set(at(2026, time.August, 10, 9, 0))
	if _, err := s.setYear(ld(2026, 8, 10)); err != nil {
		t.Fatal(err)
	}
	told := s.notices()
	if n := s.count(`SELECT count(*) FROM background_jobs WHERE kind = $1`, catalog.JobYearPlanningOpen); told == 0 || n != 0 {
		t.Fatalf("at once: %d notices, %d jobs", told, n)
	}
	// Saving the same date again under a new key sends nothing more.
	if _, err := s.setYear(ld(2026, 8, 10)); err != nil || s.notices() != told {
		t.Fatalf("saved again: %v %d", err, s.notices())
	}

	// The second clone of UJ-17.E63: 17.08.2026 saved on 2026-08-12 and moved to 19.08.2026 on 2026-08-14: nothing after quiesce on
	// 2026-08-17, the one notice on 2026-08-19.
	s = newSite(t)
	s.clock.Set(at(2026, time.August, 12, 9, 0))
	if _, err := s.setYear(ld(2026, 8, 17)); err != nil {
		t.Fatal(err)
	}
	s.clock.Set(at(2026, time.August, 14, 9, 0))
	if _, err := s.setYear(ld(2026, 8, 19)); err != nil {
		t.Fatal(err)
	}
	if n := s.count(`SELECT count(*) FROM background_jobs WHERE kind = $1 AND status = 'QUEUED'`, catalog.JobYearPlanningOpen); n != 2 {
		t.Fatalf("one job per date: %d", n)
	}
	s.clock.Set(at(2026, time.August, 17, 8, 0))
	s.runJobs()
	if s.notices() != 0 {
		t.Fatalf("told on the first date after it moved: %d", s.notices())
	}
	s.clock.Set(at(2026, time.August, 19, 8, 0))
	s.runJobs()
	if s.notices() == 0 {
		t.Fatal("nobody told on the new date")
	}
	first := s.notices()
	s.runJobs()
	if s.notices() != first {
		t.Fatalf("told twice: %d then %d", first, s.notices())
	}
	// A payload that cannot be read ends the job.
	if err := s.svc.YearOpenJob(context.Background(), jobs.Job{Payload: []byte{0xff}}); err != nil {
		t.Fatal(err)
	}
}

func TestYearRenderer_isNeutral(t *testing.T) {
	for _, l := range []i18n.Locale{i18n.DeCH, i18n.FrCH, i18n.ItCH, i18n.En} {
		text := catalog.YearRenderer().Render(l, notify.View{Kind: catalog.KindYearPlanningOpen})
		if text.Topic == "" || text.What == "" || text.Link != "/plan" {
			t.Fatalf("%s: %+v", l, text)
		}
	}
	// The words, with no parameter: no child and no module can be in them.
	text := catalog.YearRenderer().Render(i18n.DeCH, notify.View{Kind: catalog.KindYearPlanningOpen})
	if text.Topic != "Einschreibung offen" || text.What != "Einschreibung für das ganze Schuljahr offen" {
		t.Fatalf("%+v", text)
	}
}

// UJ-17.E63 (Go side): a key another person used is refused, a cleared date has nothing to tell, the topics are registered and
// the epoch has a wire form for the offerings' list.
func TestSetYearPlanningDate_edges(t *testing.T) {
	s := newSite(t)
	catalog.RegisterTopic()
	req := &epochsv1.SetYearPlanningDateRequest{IdempotencyKey: key(), Date: ld(2026, 10, 20)}
	if _, err := s.svc.SetYearPlanningDate(s.admin, req); err != nil {
		t.Fatal(err)
	}
	other := session.WithPrincipal(context.Background(), session.Principal{UserID: "00000000-0000-4000-8000-000000000009", SessionID: "x", Roles: authz.RoleSchoolAdmin})
	if _, err := s.svc.SetYearPlanningDate(other, req); code(err) != codes.InvalidArgument {
		t.Fatalf("a key of another person: %v", err)
	}
	// Cleared before the date: the queued job finds no date and tells nobody.
	if _, err := s.setYear(nil); err != nil {
		t.Fatal(err)
	}
	s.clock.Set(at(2026, time.October, 21, 8, 0))
	s.runJobs()
	if s.notices() != 0 {
		t.Fatalf("told with no date: %d", s.notices())
	}
	e, err := catalog.Get(context.Background(), s.pool, s.list()[2].GetId())
	if err != nil || catalog.EpochProto(e, s.clock.Now()).GetNumber() != 3 {
		t.Fatalf("%v", err)
	}
	if _, found, err := catalog.LastClose(context.Background(), s.pool, "00000000-0000-4000-8000-000000000001"); err != nil || found {
		t.Fatalf("an unknown year has no window: %v %v", found, err)
	}
}

// A database that does not answer is an error, never an empty year.
func TestYearReads_failWithTheDatabase(t *testing.T) {
	s := newSite(t)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := catalog.YearPlanning(ctx, s.pool, "00000000-0000-4000-8000-000000000001"); err == nil {
		t.Fatal("YearPlanning answered")
	}
	if _, _, err := catalog.LastClose(ctx, s.pool, "00000000-0000-4000-8000-000000000001"); err == nil {
		t.Fatal("LastClose answered")
	}
	if _, err := catalog.Get(ctx, s.pool, "00000000-0000-4000-8000-000000000001"); err == nil || errors.Is(err, catalog.ErrNotFound) {
		t.Fatalf("Get without a database: %v", err)
	}
	if err := catalog.LockYear(ctx, s.pool, "00000000-0000-4000-8000-000000000001"); err == nil {
		t.Fatal("LockYear answered")
	}
	if _, err := catalog.Find(ctx, s.pool, "00000000-0000-4000-8000-000000000001"); err == nil || errors.Is(err, catalog.ErrNotFound) {
		t.Fatalf("Find without a database: %v", err)
	}
	if _, err := catalog.Update(ctx, s.pool, "00000000-0000-4000-8000-000000000001", catalog.Dates{}, catalog.Override{}); err == nil {
		t.Fatal("Update answered")
	}
	if _, err := catalog.Insert(ctx, s.pool, "00000000-0000-4000-8000-000000000001", catalog.Dates{}, 1, catalog.Override{}); !errors.Is(err, catalog.ErrInvalid) {
		t.Fatalf("Insert of no dates: %v", err)
	}
	if _, _, err := catalog.YearAheadUntil(ctx, s.pool, "00000000-0000-4000-8000-000000000001", s.clock.Now()); err == nil {
		t.Fatal("YearAheadUntil answered")
	}
	if _, _, err := catalog.ChooseYear(ctx, s.pool, s.clock.Now(), ""); err == nil {
		t.Fatal("ChooseYear answered")
	}
	if _, err := catalog.Years(ctx, s.pool); err == nil {
		t.Fatal("Years answered")
	}
	if _, _, _, err := catalog.NextYear(ctx, s.pool, catalog.Year{}); err == nil {
		t.Fatal("NextYear answered")
	}
	payload := yearJobPayload(t, s)
	if err := s.svc.YearOpenJob(ctx, jobs.Job{Payload: payload}); err == nil {
		t.Fatal("the job ran without a database")
	}
	if _, err := s.svc.SetYearPlanningDate(session.WithPrincipal(ctx, session.Principal{UserID: "00000000-0000-4000-8000-000000000009", SessionID: "x", Roles: authz.RoleSchoolAdmin}),
		&epochsv1.SetYearPlanningDateRequest{IdempotencyKey: key()}); code(err) != codes.Internal {
		t.Fatalf("saving without a database: %v", err)
	}
}

// yearJobPayload is the payload of a job of the school year of the site's clock.
func yearJobPayload(t *testing.T, s *site) []byte {
	t.Helper()
	if _, err := s.setYear(ld(2026, 10, 20)); err != nil {
		t.Fatal(err)
	}
	var payload []byte
	if err := s.pool.QueryRow(context.Background(), `SELECT payload FROM background_jobs WHERE kind = $1`, catalog.JobYearPlanningOpen).Scan(&payload); err != nil {
		t.Fatal(err)
	}
	return payload
}

// UJ-17.S82 (Go side): the notice goes to the students with a login and the guardians with custody or academic view, once
// each, and to nobody else; it holds no child and no module.
func TestTellYearOpen_recipients(t *testing.T) {
	s := newSite(t)
	ctx := context.Background()
	two, err := s.pool.Query(ctx, `
		SELECT g.guardian_id::text, g.user_id::text FROM guardians g WHERE g.user_id IS NOT NULL
		  AND (SELECT count(*) FROM student_guardians sg WHERE sg.guardian_id = g.guardian_id) = 1 ORDER BY g.guardian_id LIMIT 2`)
	if err != nil {
		t.Fatal(err)
	}
	type guardian struct{ id, user string }
	var singles []guardian
	for two.Next() {
		var g guardian
		if err := two.Scan(&g.id, &g.user); err != nil {
			t.Fatal(err)
		}
		singles = append(singles, g)
	}
	two.Close()
	if len(singles) != 2 {
		t.Fatalf("%d guardians with one child and a login", len(singles))
	}
	// One is information only, the other has neither custody nor academic view.
	if _, err := s.pool.Exec(ctx, `UPDATE student_guardians SET info_only = true WHERE guardian_id = $1::uuid`, singles[0].id); err != nil {
		t.Fatal(err)
	}
	if _, err := s.pool.Exec(ctx, `UPDATE student_guardians SET custody = false, academic_view = false, info_only = false WHERE guardian_id = $1::uuid`, singles[1].id); err != nil {
		t.Fatal(err)
	}
	if _, err := s.setYear(ld(2026, 10, 6)); err != nil {
		t.Fatal(err)
	}
	told := map[string]int{}
	rows, err := s.pool.Query(ctx, `SELECT user_id::text FROM notifications WHERE kind = $1`, catalog.KindYearPlanningOpen)
	if err != nil {
		t.Fatal(err)
	}
	for rows.Next() {
		var u string
		if err := rows.Scan(&u); err != nil {
			t.Fatal(err)
		}
		told[u]++
	}
	rows.Close()
	// The expected set, written down apart from the code: students with a login enrolled in the year, guardians with a qualifying link, both
	// only once invited (nobody not yet invited has an account to read it).
	want := map[string]bool{}
	exp, err := s.pool.Query(ctx, `
		SELECT st.user_id::text FROM students st JOIN student_enrollments se ON se.student_id = st.student_id AND se.active_period && (SELECT period FROM academic_years LIMIT 1)
		WHERE st.user_id IS NOT NULL AND st.user_id IN (SELECT user_id FROM users WHERE status <> 'NOT_INVITED')
		UNION
		SELECT g.user_id::text FROM guardians g JOIN student_guardians sg ON sg.guardian_id = g.guardian_id AND sg.valid_period && (SELECT period FROM academic_years LIMIT 1)
		JOIN student_enrollments se ON se.student_id = sg.student_id AND se.active_period && (SELECT period FROM academic_years LIMIT 1)
		WHERE g.user_id IN (SELECT user_id FROM users WHERE status <> 'NOT_INVITED') AND (sg.custody OR sg.academic_view) AND NOT sg.info_only`)
	if err != nil {
		t.Fatal(err)
	}
	for exp.Next() {
		var u string
		if err := exp.Scan(&u); err != nil {
			t.Fatal(err)
		}
		want[u] = true
	}
	exp.Close()
	if len(want) == 0 || len(told) != len(want) {
		t.Fatalf("told %d people, want %d", len(told), len(want))
	}
	for u, n := range told {
		if !want[u] || n != 1 {
			t.Errorf("%s was told %d times, expected %v", u, n, want[u])
		}
	}
	for _, g := range singles {
		if told[g.user] != 0 {
			t.Errorf("the guardian %s was told though her link does not qualify", g.id)
		}
	}
	// A student without a login is not told: nobody is told who has no account to read it.
	if n := s.count(`SELECT count(*) FROM students WHERE user_id IS NULL`); n == 0 {
		t.Fatal("the fixture has no student without a login")
	}
	// A guardian of two children gets one notice.
	var mirjam string
	if err := s.pool.QueryRow(ctx, `SELECT g.user_id::text FROM guardians g WHERE g.user_id IS NOT NULL
		AND (SELECT count(*) FROM student_guardians sg WHERE sg.guardian_id = g.guardian_id AND sg.custody AND NOT sg.info_only) >= 2 LIMIT 1`).Scan(&mirjam); err != nil {
		t.Fatal(err)
	}
	if told[mirjam] != 1 {
		t.Fatalf("a guardian of two children was told %d times", told[mirjam])
	}
	// The notice is about the own account and holds no child, no module and no parameter.
	if n := s.count(`SELECT count(*) FROM notifications WHERE kind = $1 AND (subject_kind <> 'ACCOUNT' OR subject_id <> user_id OR related_id IS NOT NULL OR length(payload) > 0)`, catalog.KindYearPlanningOpen); n != 0 {
		t.Fatalf("%d notices name something", n)
	}
}

// runJobs runs the due jobs through the jobs runner on the settable clock, as quiesce does.
func (s *site) runJobs() {
	s.t.Helper()
	r := jobs.NewRunner(s.pool, s.clock, slog.New(slog.NewTextHandler(io.Discard, nil)))
	r.Register(catalog.JobYearPlanningOpen, s.svc.YearOpenJob)
	if _, err := r.RunDue(context.Background()); err != nil {
		s.t.Fatal(err)
	}
}

// A date for a school year that has not begun is no date before its first day; a date reached after the last window closed
// tells nobody and leaves the year unmarked; people who left before the date are not told.
func TestTellYearOpen_limits(t *testing.T) {
	s := newSite(t)
	ctx := context.Background()
	// Who left before the date: her enrolment ends before 2026-10-20.
	var leaver string
	if err := s.pool.QueryRow(ctx, `SELECT st.user_id::text FROM students st JOIN student_enrollments se USING (student_id)
		WHERE st.user_id IS NOT NULL ORDER BY st.user_id LIMIT 1`).Scan(&leaver); err != nil {
		t.Fatal(err)
	}
	if _, err := s.pool.Exec(ctx, `UPDATE student_enrollments SET active_period = daterange(lower(active_period), '2026-09-01')
		WHERE student_id = (SELECT student_id FROM students WHERE user_id = $1::uuid)`, leaver); err != nil {
		t.Fatal(err)
	}
	if _, err := s.setYear(ld(2026, 10, 6)); err != nil {
		t.Fatal(err)
	}
	if s.count(`SELECT count(*) FROM notifications WHERE kind = $1 AND user_id = $2::uuid`, catalog.KindYearPlanningOpen, leaver) != 0 || s.notices() == 0 {
		t.Fatal("a student who left before the date was told, or nobody was")
	}

	// After the close of the last window nothing is sent and the year stays unmarked.
	s = newSite(t)
	if _, err := s.setYear(ld(2027, 3, 1)); err != nil {
		t.Fatal(err)
	}
	s.clock.Set(at(2027, time.May, 1, 8, 0))
	s.runJobs()
	if s.notices() != 0 || s.count(`SELECT count(*) FROM epoch_year_settings WHERE opened_notice_at IS NOT NULL`) != 0 {
		t.Fatal("a date reached after the last window closed told somebody or marked the year")
	}
}

// UJ-17.S85 (Go side): a date of the next school year inside the running one is accepted; its notice waits until the next year is
// the year of today and goes to the students of the next year and their guardians, not to a student who leaves at the end of the
// running year, nor to guardians who have no child in the next year.
func TestSetYearPlanningDate_nextYearNotice(t *testing.T) {
	s := newSite(t)
	ctx := context.Background()
	s.clock.Set(at(2027, time.January, 11, 8, 0))
	var next string
	if err := s.pool.QueryRow(ctx, `INSERT INTO academic_years (name, period, released_at) VALUES ('2027/28', '[2027-08-16,2028-08-01)', '2026-08-17') RETURNING academic_year_id::text`).Scan(&next); err != nil {
		t.Fatal(err)
	}
	if _, err := s.svc.SaveEpoch(s.admin, &epochsv1.SaveEpochRequest{IdempotencyKey: key(), YearId: next, Dates: nextYearDates(16, 1)}); err != nil {
		t.Fatal(err)
	}
	// Norah leaves at the end of 2026/27; every other student goes on, and the guardians' links run on.
	var leaver, leaverUser string
	if err := s.pool.QueryRow(ctx, `SELECT student_id::text, user_id::text FROM students WHERE first_name = 'Norah' AND last_name = 'Keller'`).Scan(&leaver, &leaverUser); err != nil {
		t.Fatal(err)
	}
	// A second leaver whose guardians have no other child: one with an account and custody, invited, linked to her alone.
	var second string
	var alone []string
	arows, err := s.pool.Query(ctx, `
		SELECT sg.student_id::text, g.user_id::text FROM student_guardians sg JOIN guardians g ON g.guardian_id = sg.guardian_id
		JOIN users u ON u.user_id = g.user_id AND u.status <> 'NOT_INVITED'
		WHERE sg.custody AND NOT sg.info_only AND sg.student_id <> $1::uuid AND sg.valid_period @> '2027-01-11'::date
		  AND NOT EXISTS (SELECT 1 FROM student_guardians o WHERE o.guardian_id = g.guardian_id AND o.student_id <> sg.student_id)
		ORDER BY sg.student_id, g.user_id`, leaver)
	if err != nil {
		t.Fatal(err)
	}
	for arows.Next() {
		var st, u string
		if err := arows.Scan(&st, &u); err != nil {
			t.Fatal(err)
		}
		if second == "" {
			second = st
		}
		if st == second {
			alone = append(alone, u)
		}
	}
	arows.Close()
	if second == "" || len(alone) == 0 {
		t.Fatal("the fixture has no student whose guardians have no other child")
	}
	if _, err := s.pool.Exec(ctx, `
		INSERT INTO student_enrollments (student_id, active_period, grade, class_id, coach_user_id)
		SELECT se.student_id, daterange('2027-08-16', '2028-08-01'), se.grade + 1, se.class_id, se.coach_user_id
		FROM student_enrollments se WHERE se.active_period @> '2027-01-11'::date AND se.student_id NOT IN ($1::uuid, $2::uuid)`, leaver, second); err != nil {
		t.Fatal(err)
	}
	// 2027-06-01 lies inside 2026/27.
	if _, err := s.svc.SetYearPlanningDate(s.admin, &epochsv1.SetYearPlanningDateRequest{IdempotencyKey: key(), YearId: next, Date: ld(2027, 6, 1)}); err != nil {
		t.Fatal(err)
	}
	s.clock.Set(at(2027, time.June, 2, 8, 0))
	s.runJobs()
	if s.notices() != 0 {
		t.Fatalf("told while the running year is the year of today: %d", s.notices())
	}
	s.clock.Set(at(2027, time.July, 3, 8, 0))
	s.runJobs()

	told := map[string]int{}
	rows, err := s.pool.Query(ctx, `SELECT user_id::text FROM notifications WHERE kind = $1`, catalog.KindYearPlanningOpen)
	if err != nil {
		t.Fatal(err)
	}
	for rows.Next() {
		var u string
		if err := rows.Scan(&u); err != nil {
			t.Fatal(err)
		}
		told[u]++
	}
	rows.Close()
	// The exact set: the students of 2027/28 with an account and the guardians with custody or academic view of them.
	want := map[string]bool{}
	exp, err := s.pool.Query(ctx, `
		SELECT st.user_id::text FROM students st JOIN student_enrollments se ON se.student_id = st.student_id AND se.active_period && '[2027-08-16,2028-08-01)'::daterange
		WHERE st.user_id IN (SELECT user_id FROM users WHERE status <> 'NOT_INVITED')
		UNION
		SELECT g.user_id::text FROM guardians g JOIN student_guardians sg ON sg.guardian_id = g.guardian_id AND sg.valid_period && '[2027-08-16,2028-08-01)'::daterange
		JOIN student_enrollments se ON se.student_id = sg.student_id AND se.active_period && '[2027-08-16,2028-08-01)'::daterange
		WHERE g.user_id IN (SELECT user_id FROM users WHERE status <> 'NOT_INVITED') AND (sg.custody OR sg.academic_view) AND NOT sg.info_only`)
	if err != nil {
		t.Fatal(err)
	}
	for exp.Next() {
		var u string
		if err := exp.Scan(&u); err != nil {
			t.Fatal(err)
		}
		want[u] = true
	}
	exp.Close()
	if len(want) == 0 || len(told) != len(want) {
		t.Fatalf("told %d people, want %d", len(told), len(want))
	}
	for u, n := range told {
		if !want[u] || n != 1 {
			t.Errorf("%s was told %d times, expected %v", u, n, want[u])
		}
	}
	if told[leaverUser] != 0 {
		t.Error("the student who leaves was told")
	}
	// Guardians whose only child leaves have no child in the next year and are not told.
	for _, u := range alone {
		if told[u] != 0 {
			t.Errorf("a guardian whose only child leaves was told")
		}
	}
}

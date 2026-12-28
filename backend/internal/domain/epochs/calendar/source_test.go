package calendar_test

import (
	"context"
	"io"
	"log/slog"
	"slices"
	"strings"
	"testing"
	"time"
	"uuid"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/helios57/schulkern/backend/internal/clock"
	"github.com/helios57/schulkern/backend/internal/clock/clocktest"
	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/ical"
	"github.com/helios57/schulkern/backend/internal/core/session"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/calendar"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/offerings"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/plans"
	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
	"github.com/helios57/schulkern/backend/internal/testfx"
)

// The calendar source of the epochs feature on a clone (slice 2E.2; UJ-15.S18, E9, UJ-16.S14, UJ-17.E39): only confirmed enrolments of
// released offerings with a fixed time, one event per date of the epoch, title, time and room, the current state at every call.

type site struct {
	t     *testing.T
	pool  *pgxpool.Pool
	clock *clocktest.FakeClock
	svc   *plans.Service
	off   *offerings.Service
}

func newSite(t *testing.T) *site {
	t.Helper()
	pool := testfx.NewPool(t)
	clk := clocktest.NewFakeClock(time.Date(2026, 10, 6, 10, 0, 0, 0, clock.Zurich))
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	svc, off := plans.NewService(pool, clk, log), offerings.NewService(pool, clk, log)
	off.Places = svc
	off.UseOverrides(svc.Overrides())
	return &site{t: t, pool: pool, clock: clk, svc: svc, off: off}
}

func (s *site) id(sql string, args ...any) string {
	s.t.Helper()
	var id string
	if err := s.pool.QueryRow(context.Background(), sql, args...).Scan(&id); err != nil {
		s.t.Fatalf("%s: %v", sql, err)
	}
	return id
}

func (s *site) exec(sql string, args ...any) {
	s.t.Helper()
	if _, err := s.pool.Exec(context.Background(), sql, args...); err != nil {
		s.t.Fatalf("%s: %v", sql, err)
	}
}

func (s *site) as(userID string) context.Context {
	s.t.Helper()
	var roles int32
	if err := s.pool.QueryRow(context.Background(), `SELECT roles FROM users WHERE user_id = $1::uuid`, userID).Scan(&roles); err != nil {
		s.t.Fatal(err)
	}
	return session.WithPrincipal(context.Background(), session.Principal{UserID: userID, SessionID: "s", Roles: authz.Role(roles)})
}

func key() string { return uuid.New().String() }

// offer creates and releases an offering of a module of the catalog in Epoch 2 as the school admin; weekday 0 is no fixed time.
func (s *site) offer(module string, weekday, first, last, max int, release bool) string {
	s.t.Helper()
	admin := s.as(s.id(`SELECT user_id::text FROM users WHERE roles & $1 <> 0 ORDER BY user_id LIMIT 1`, int32(authz.RoleSchoolAdmin)))
	made, err := s.off.CreateOffering(admin, &epochsv1.CreateOfferingRequest{IdempotencyKey: key(),
		TeacherId: s.id(`SELECT owner_user_id::text FROM modules WHERE title = $1`, module),
		ModuleId:  s.id(`SELECT module_id::text FROM modules WHERE title = $1`, module),
		Fields: &epochsv1.OfferingFields{EpochId: s.id(`SELECT epoch_id::text FROM epochs WHERE number = 2`), NoFixedTime: weekday == 0,
			Weekday: int32(weekday), FirstWindow: int32(first), LastWindow: int32(last), MaxParticipants: int32(max)}})
	if err != nil {
		s.t.Fatalf("offering %s: %v", module, err)
	}
	if release {
		if _, err := s.off.ReleaseOffering(admin, &epochsv1.ReleaseOfferingRequest{IdempotencyKey: key(), OfferingId: made.Offering.Id, OverrideReason: "test"}); err != nil {
			s.t.Fatalf("release %s: %v", module, err)
		}
	}
	return made.Offering.Id
}

func (s *site) enrol(ctx context.Context, offering string) *epochsv1.Enrolment {
	s.t.Helper()
	got, err := s.svc.Enrol(ctx, &epochsv1.EnrolRequest{IdempotencyKey: key(), OfferingId: offering})
	if err != nil {
		s.t.Fatal(err)
	}
	return got.Enrolment
}

func (s *site) events(student string, today time.Time) []ical.Event {
	s.t.Helper()
	got, err := calendar.Source{}.StudentEvents(context.Background(), s.pool, ical.Asked{From: today, Today: today}, student)
	if err != nil {
		s.t.Fatal(err)
	}
	return got
}

var today = time.Date(2026, 10, 6, 0, 0, 0, 0, time.UTC)

func titles(events []ical.Event) []string {
	var out []string
	for _, e := range events {
		if !slices.Contains(out, e.Summary) {
			out = append(out, e.Summary)
		}
	}
	slices.Sort(out)
	return out
}

// UJ-15.S18, UJ-15.E9: Holzwerkstatt II on eight Tuesdays 13:30-15:45 with its room; the self module without a time, the waiting enrolment,
// the one that waits for the draw and the draft are not in the calendar.
func TestStudentEvents_onlyConfirmedWithAFixedTime(t *testing.T) {
	s := newSite(t)
	userID := s.id(`SELECT user_id::text FROM students WHERE user_id IS NOT NULL ORDER BY user_id LIMIT 1`)
	nora := s.as(userID)
	student := s.id(`SELECT student_id::text FROM students WHERE user_id = $1::uuid`, userID)

	holz := s.offer("Holzwerkstatt II", 2, 4, 5, 0, true)
	s.exec(`UPDATE module_offerings SET room_id = (SELECT room_id FROM rooms WHERE name = 'Werkraum'), group_label = 'G2' WHERE offering_id = $1::uuid`, holz)
	limited := s.offer("Töpfern", 1, 4, 4, 1, true)
	clash := s.offer("Theater", 2, 4, 5, 0, true)
	free := s.offer("Zeichnen", 0, 0, 0, 0, true)
	draft := s.offer("Mathematik: Prozentrechnen", 1, 4, 4, 0, false)
	if st := s.enrol(nora, holz); st.Status != epochsv1.EnrolmentStatus_ENROLMENT_STATUS_CONFIRMED {
		t.Fatalf("holz: %v", st)
	}
	if st := s.enrol(nora, free); st.Status != epochsv1.EnrolmentStatus_ENROLMENT_STATUS_CONFIRMED {
		t.Fatalf("free: %v", st)
	}
	if st := s.enrol(nora, clash); st.Status != epochsv1.EnrolmentStatus_ENROLMENT_STATUS_PENDING {
		t.Fatalf("clash: %v", st)
	}
	if st := s.enrol(nora, limited); st.Status != epochsv1.EnrolmentStatus_ENROLMENT_STATUS_REQUESTED {
		t.Fatalf("limited: %v", st)
	}
	_ = draft

	got := s.events(student, today)
	if len(got) != 8 {
		t.Fatalf("%d events, want 8 Tuesdays: %v", len(got), got)
	}
	title := "Holzwerkstatt II · G2"
	if names := titles(got); len(names) != 1 || names[0] != title {
		t.Fatalf("titles %v, want only %q", names, title)
	}
	first, last := got[0], got[len(got)-1]
	if first.Start.Format("2006-01-02 15:04") != "2026-10-27 13:30" || first.End.Format("15:04") != "15:45" || last.Start.Format(time.DateOnly) != "2026-12-15" {
		t.Errorf("first %v last %v", first, last)
	}
	for _, e := range got {
		if e.Location != "Werkraum" || e.Start.Weekday() != time.Tuesday || e.UID == "" {
			t.Errorf("%+v", e)
		}
	}
	// A day without school in the middle of the epoch: the module does not take place, for her and for her teacher.
	s.exec(`INSERT INTO school_holidays (academic_year_id, name, first_day, last_day) SELECT academic_year_id, 'Lehrpersonentagung', '2026-11-03', '2026-11-04' FROM academic_years WHERE period @> '2026-11-03'::date`)
	off := func(events []ical.Event) bool {
		return slices.ContainsFunc(events, func(e ical.Event) bool { return e.Start.Format(time.DateOnly) == "2026-11-03" })
	}
	hers, err := calendar.Source{}.TeacherEvents(context.Background(), s.pool, ical.Asked{From: today}, s.id(`SELECT owner_user_id::text FROM modules WHERE title = 'Holzwerkstatt II'`))
	if left := s.events(student, today); err != nil || len(left) != 7 || off(left) || len(hers) == 0 || off(hers) {
		t.Errorf("on a day without school: %d events, %v", len(left), err)
	}
	s.exec(`DELETE FROM school_holidays WHERE name = 'Lehrpersonentagung'`)
	// The UIDs are stable and differ per date.
	again := s.events(student, today)
	for i := range got {
		if got[i].UID != again[i].UID || (i > 0 && got[i].UID == got[i-1].UID) {
			t.Fatalf("UID %d: %s %s", i, got[i].UID, again[i].UID)
		}
	}

	// UJ-17.E39: the room is read at every call, so a renamed room shows at once; a move of the time too.
	s.exec(`UPDATE rooms SET name = 'Holzwerkstatt' WHERE name = 'Werkraum'`)
	s.exec(`UPDATE module_offerings SET first_window = 1, last_window = 1 WHERE offering_id = $1::uuid`, holz)
	moved := s.events(student, today)
	if moved[0].Location != "Holzwerkstatt" || moved[0].Start.Format("15:04") == "13:30" {
		t.Errorf("after the change: %+v", moved[0])
	}

	// A cancelled offering and an enrolment that ended leave the calendar; so does another student's: nothing leaks across.
	other := s.id(`SELECT student_id::text FROM students WHERE student_id <> $1::uuid ORDER BY student_id LIMIT 1`, student)
	if n := len(s.events(other, today)); n != 0 {
		t.Errorf("another student has %d events", n)
	}
	s.exec(`UPDATE module_offerings SET status = 'CANCELLED' WHERE offering_id = $1::uuid`, holz)
	if n := len(s.events(student, today)); n != 0 {
		t.Errorf("a cancelled offering leaves %d events", n)
	}
}

// An epoch that is over has no events any more; one that is not over keeps every week, also those that have passed.
func TestStudentEvents_epochsThatAreOverAreLeftOut(t *testing.T) {
	s := newSite(t)
	userID := s.id(`SELECT user_id::text FROM students WHERE user_id IS NOT NULL ORDER BY user_id LIMIT 1`)
	student := s.id(`SELECT student_id::text FROM students WHERE user_id = $1::uuid`, userID)
	s.enrol(s.as(userID), s.offer("Holzwerkstatt II", 2, 4, 5, 0, true))
	if n := len(s.events(student, time.Date(2026, 12, 18, 0, 0, 0, 0, time.UTC))); n != 8 {
		t.Errorf("on the last day of the epoch: %d", n)
	}
	if n := len(s.events(student, time.Date(2026, 12, 19, 0, 0, 0, 0, time.UTC))); n != 0 {
		t.Errorf("after the epoch: %d", n)
	}
}

// A self module with a time is in the calendar once the coach approved it, one without a time or still waiting is not.
func TestStudentEvents_approvedSelfModules(t *testing.T) {
	s := newSite(t)
	userID := s.id(`SELECT user_id::text FROM students WHERE user_id IS NOT NULL ORDER BY user_id LIMIT 1`)
	student := s.id(`SELECT student_id::text FROM students WHERE user_id = $1::uuid`, userID)
	epoch := s.id(`SELECT epoch_id::text FROM epochs WHERE number = 2`)
	insert := func(title, state string, weekday, position any) {
		s.exec(`INSERT INTO self_modules (student_id, epoch_id, title, workload_ws, weekday, window_position, state, submitted_at, decided_at, created_at, updated_at)
			VALUES ($1::uuid, $2::uuid, $3, 1.5, $4, $5, $6::text, $7::timestamptz, CASE WHEN $6::text = 'PROPOSED' THEN NULL ELSE $7::timestamptz END, $7::timestamptz, $7::timestamptz)`,
			student, epoch, title, weekday, position, state, s.clock.Now())
	}
	insert("Eigenes Projekt", "APPROVED", 4, 2)
	insert("Wartet", "PROPOSED", 4, 3)
	insert("Ohne Zeit", "APPROVED", nil, nil)
	got := s.events(student, today)
	if names := titles(got); len(names) != 1 || names[0] != "Eigenes Projekt" || len(got) != 8 {
		t.Errorf("%d events %v", len(got), names)
	}
}

// UJ-16.S14: a teacher's offerings with a fixed time and the fixed blocks of the grid; no participant names; a draft and a cancelled offering are left out.
func TestTeacherEvents_offeringsAndFixedBlocks(t *testing.T) {
	s := newSite(t)
	teacher := s.id(`SELECT owner_user_id::text FROM modules WHERE title = 'Holzwerkstatt II'`)
	holz := s.offer("Holzwerkstatt II", 2, 4, 5, 0, true)
	s.exec(`UPDATE module_offerings SET room_id = (SELECT room_id FROM rooms WHERE name = 'Werkraum') WHERE offering_id = $1::uuid`, holz)
	s.offer("Holzwerkstatt I", 3, 1, 1, 0, false)
	s.offer("Holzwerkstatt III", 0, 0, 0, 0, true)
	nora := s.as(s.id(`SELECT user_id::text FROM students WHERE user_id IS NOT NULL ORDER BY user_id LIMIT 1`))
	s.enrol(nora, holz)

	got, err := calendar.Source{}.TeacherEvents(context.Background(), s.pool, ical.Asked{From: today, Today: today}, teacher)
	if err != nil {
		t.Fatal(err)
	}
	var holzEvents, coaching int
	for _, e := range got {
		switch {
		case e.Summary == "Holzwerkstatt II":
			holzEvents++
			if e.Location != "Werkraum" || e.Start.Format("15:04") != "13:30" {
				t.Errorf("%+v", e)
			}
		case e.Summary == "Coaching":
			coaching++
			if e.Location != "" || (e.Start.Weekday() != time.Wednesday && e.Start.Weekday() != time.Friday) || e.Start.Format("15:04") != "11:00" {
				t.Errorf("%+v", e)
			}
		default:
			t.Errorf("an entry that is no offering of hers: %+v", e)
		}
		if strings.Contains(e.Summary+e.Location, "Nora") {
			t.Errorf("a participant in %+v", e)
		}
	}
	if holzEvents != 8 || coaching == 0 {
		t.Errorf("%d offering events, %d coaching blocks", holzEvents, coaching)
	}
	// Someone who teaches nothing has the fixed blocks of the default grid and nothing of another teacher.
	none, err := calendar.Source{}.TeacherEvents(context.Background(), s.pool, ical.Asked{From: today, Today: today}, s.id(`SELECT user_id::text FROM users WHERE user_id <> $1::uuid AND roles & $2 <> 0 ORDER BY user_id LIMIT 1`, teacher, int32(authz.RoleTeacher)))
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range none {
		if e.Summary != "Coaching" {
			t.Errorf("another teacher's entry: %+v", e)
		}
	}
}

// A database that cannot answer is an error, never an empty calendar.
func TestEvents_aFailingDatabaseIsAnError(t *testing.T) {
	s := newSite(t)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := (calendar.Source{}).StudentEvents(ctx, s.pool, ical.Asked{From: today, Today: today}, uuid.New().String()); err == nil {
		t.Error("student: no error")
	}
	if _, err := (calendar.Source{}).TeacherEvents(ctx, s.pool, ical.Asked{From: today, Today: today}, uuid.New().String()); err == nil {
		t.Error("teacher: no error")
	}
	// A malformed ID is a scan or query error too, not a panic.
	if _, err := (calendar.Source{}).StudentEvents(context.Background(), s.pool, ical.Asked{From: today, Today: today}, "no-uuid"); err == nil {
		t.Error("a malformed ID: no error")
	}
}

// A page asks for a month and gets the days up to its last one; it reads again when a plan, an offering or a special day changes.
func TestStudentEvents_aPageEndsWithItsLastDay(t *testing.T) {
	s := newSite(t)
	userID := s.id(`SELECT user_id::text FROM students WHERE user_id IS NOT NULL ORDER BY user_id LIMIT 1`)
	s.enrol(s.as(userID), s.offer("Holzwerkstatt II", 2, 4, 5, 0, true))
	student := s.id(`SELECT student_id::text FROM students WHERE user_id = $1::uuid`, userID)
	got, err := calendar.Source{}.StudentEvents(context.Background(), s.pool, ical.Asked{From: today, Today: today, Until: time.Date(2026, 11, 10, 0, 0, 0, 0, time.UTC)}, student)
	if err != nil || len(got) != 3 {
		t.Errorf("%d events up to 10 November, want 3: %v", len(got), err)
	}
	if live := (calendar.Source{}).Live(); len(live) != 3 {
		t.Errorf("live: %v", live)
	}
}

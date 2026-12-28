package completions_test

import (
	"context"
	"io"
	"log/slog"
	"strconv"
	"sync"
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
	commonv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/common/v1"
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
	done    = epochsv1.CompletionStatus_COMPLETION_STATUS_COMPLETED
	not     = epochsv1.CompletionStatus_COMPLETION_STATUS_NOT_COMPLETED
	upgrade = epochsv1.CompletionStatus_COMPLETION_STATUS_COMPLETED_UPGRADE
	visited = epochsv1.CompletionStatus_COMPLETION_STATUS_ATTENDED
	missing = epochsv1.CompletionStatus_COMPLETION_STATUS_WORK_MISSING
	removal = epochsv1.CompletionStatus_COMPLETION_STATUS_REMOVAL_REQUESTED
)

func (s *site) record(ctx context.Context, offering string, entries ...*epochsv1.CompletionEntry) (*epochsv1.RecordCompletionsResponse, error) {
	return s.svc.RecordCompletions(ctx, &epochsv1.RecordCompletionsRequest{IdempotencyKey: key(), OfferingId: offering, Entries: entries})
}

// sheetNotices counts the notices a sheet can send: only the request of *Bitte abmelden*.
func (s *site) sheetNotices() string {
	return s.count(`SELECT count(*) FROM notifications WHERE kind = $1`, completions.KindRemovalRequested)
}

// UJ-16.S11, E7: recording, the live event, the open rows; a percent outside 0-100 is not saved while the other values and rows are;
// saving tells nobody.
func TestRecordCompletions(t *testing.T) {
	s := newSite(t)
	lara, ben, tim := s.student("Lara", "Wenger"), s.student("Ben", "Kaufmann"), s.student("Tim", "Aebi")
	off := s.offering("Holzwerkstatt III", 4, 1, 2, lara, ben, tim)
	s.at(2026, 12, 15)
	lukas := s.user("Lukas", "Meier")

	got, err := s.svc.GetCompletions(lukas, &epochsv1.GetCompletionsRequest{OfferingId: off})
	if err != nil || len(got.Rows) != 3 || !got.CanRecord || got.ReadOnly {
		t.Fatalf("before: %v %v", got, err)
	}
	for _, r := range got.Rows {
		if r.Status != epochsv1.CompletionStatus_COMPLETION_STATUS_UNSPECIFIED || r.RecordedOn != nil {
			t.Fatalf("a row is not open: %v", r)
		}
	}

	// A first recording: Lara complete, Ben with 120 % in the tests: his status and comment are saved, the 120 is not.
	first := key()
	req := &epochsv1.RecordCompletionsRequest{IdempotencyKey: first, OfferingId: off, Entries: []*epochsv1.CompletionEntry{
		entry(lara, done, "  Sauber gearbeitet. ", pct(80), pct(95)),
		entry(ben, not, "Fehlte oft.", pct(120), pct(40)),
	}}
	out, err := s.svc.RecordCompletions(lukas, req)
	if err != nil || out.Saved != 2 || len(out.Errors) != 1 || out.Errors[0].StudentId != ben || out.Errors[0].Field != "tests_percent" || out.Errors[0].Code != "range" {
		t.Fatalf("record: %v %v", out, err)
	}
	rows := map[string]*epochsv1.CompletionRow{}
	for _, r := range out.Completions.Rows {
		rows[r.StudentId] = r
	}
	if r := rows[lara]; r.Status != done || r.Comment != "Sauber gearbeitet." || r.TestsPercent == nil || *r.TestsPercent != 80 || *r.AssignmentsPercent != 95 || r.RecordedByName != "Lukas Meier" {
		t.Fatalf("lara: %v", r)
	}
	if r := rows[ben]; r.Status != not || r.Comment != "Fehlte oft." || r.TestsPercent != nil || r.AssignmentsPercent == nil || *r.AssignmentsPercent != 40 {
		t.Fatalf("ben keeps what fits: %v", r)
	}
	if rows[tim].Status != epochsv1.CompletionStatus_COMPLETION_STATUS_UNSPECIFIED || rows[tim].RecordedOn != nil {
		t.Fatalf("the rest stays open: %v", rows[tim])
	}
	// The error does not take back a value that was saved: 120 again keeps 70, the comment changes.
	if ch, err := s.record(lukas, off, entry(ben, not, "Fehlte oft.", pct(70), pct(40))); err != nil || ch.Saved != 1 || len(ch.Errors) != 0 {
		t.Fatalf("ben 70: %v %v", ch, err)
	}
	if ch, err := s.record(lukas, off, entry(ben, not, "Fehlte sehr oft.", pct(120), pct(40))); err != nil || ch.Saved != 1 || len(ch.Errors) != 1 {
		t.Fatalf("ben 120: %v %v", ch, err)
	} else {
		for _, r := range ch.Completions.Rows {
			if r.StudentId == ben && (r.Comment != "Fehlte sehr oft." || *r.TestsPercent != 70) {
				t.Fatalf("a saved value is lost: %v", r)
			}
		}
	}
	// Saving tells nobody; the live event reaches the office and the teachers.
	if n := s.sheetNotices(); n != "0" {
		t.Fatalf("saving told %s people", n)
	}
	if n := s.count(`SELECT count(*) FROM domain_events WHERE type = $1 AND scopes @> ARRAY['office', 'teachers']`, completions.EventType); n != "3" {
		t.Fatalf("live events: %s", n)
	}
	// The same key again returns the same answer and records nothing twice.
	if again, err := s.svc.RecordCompletions(lukas, req); err != nil || again.Saved != 2 {
		t.Fatalf("repeat: %v %v", again, err)
	}
	if n := s.count(`SELECT count(*) FROM domain_events WHERE type = $1`, completions.EventType); n != "3" {
		t.Fatalf("a repeat sent an event: %s", n)
	}
	// An entry equal to the saved one changes nothing.
	if same, err := s.record(lukas, off, entry(lara, done, "Sauber gearbeitet.", pct(80), pct(95))); err != nil || same.Saved != 0 {
		t.Fatalf("same: %v %v", same, err)
	}
	// A student who is no participant, a comment that is too long and a percent below 0.
	other := s.student("Noah", "Stucki")
	long := make([]byte, 501)
	for i := range long {
		long[i] = 'x'
	}
	bad, err := s.record(lukas, off, entry(other, done, "", nil, nil), entry(lara, done, string(long), pct(80), pct(95)), entry(tim, done, "", nil, pct(-1)))
	if err != nil || bad.Saved != 1 || len(bad.Errors) != 3 {
		t.Fatalf("errors: %v %v", bad, err)
	}
	for _, r := range bad.Completions.Rows {
		if r.StudentId == lara && r.Comment != "Sauber gearbeitet." {
			t.Errorf("a comment that is too long replaced the saved one: %q", r.Comment)
		}
		if r.StudentId == tim && (r.Status != done || r.AssignmentsPercent != nil) {
			t.Errorf("tim: %v", r)
		}
	}
	for _, c := range []struct {
		name    string
		entries []*epochsv1.CompletionEntry
		off     string
	}{{"entries", nil, off}, {"entries", []*epochsv1.CompletionEntry{entry(lara, done, "", nil, nil), entry(lara, not, "", nil, nil)}, off},
		{"status", []*epochsv1.CompletionEntry{entry(lara, 0, "", nil, nil)}, off}, {"status", []*epochsv1.CompletionEntry{entry(lara, 99, "", nil, nil)}, off},
		{"offering_id", []*epochsv1.CompletionEntry{entry(lara, done, "", nil, nil)}, "x"}} {
		if _, err := s.record(lukas, c.off, c.entries...); code(err) != codes.InvalidArgument || status.Convert(err).Message() != c.name {
			t.Errorf("%s: %v", c.name, err)
		}
	}
	if _, err := s.svc.RecordCompletions(lukas, &epochsv1.RecordCompletionsRequest{IdempotencyKey: "x", OfferingId: off, Entries: []*epochsv1.CompletionEntry{entry(lara, done, "", nil, nil)}}); code(err) != codes.InvalidArgument {
		t.Errorf("key: %v", err)
	}
}

// UJ-16.S51, S11: all six statuses are stored and read back; *Abgeschlossen mit Upgrade* needs no upgrade; upgrades keep their order and
// are any number with an optional date and an optional percent; the WS of the three completed ones count (mine.go).
func TestSixStatusesAndUpgrades(t *testing.T) {
	s := newSite(t)
	lara, ben, tim := s.student("Lara", "Wenger"), s.student("Ben", "Kaufmann"), s.student("Tim", "Aebi")
	off := s.offering("Holzwerkstatt III", 4, 1, 2, lara, ben, tim)
	s.at(2026, 12, 16)
	lukas := s.user("Lukas", "Meier")
	for i, st := range []epochsv1.CompletionStatus{done, upgrade, not, visited, missing, removal} {
		out, err := s.record(lukas, off, entry(lara, st, "", nil, nil))
		if err != nil || out.Saved != 1 || len(out.Errors) != 0 {
			t.Fatalf("status %v: %v %v", st, out, err)
		}
		for _, r := range out.Completions.Rows {
			if r.StudentId == lara && (r.Status != st || len(r.Upgrades) != 0) {
				t.Fatalf("%d: %v", i, r)
			}
		}
	}
	// Two upgrades on a sheet with an assessment date: the first with a date only, the second with a percent only; in their order.
	up := func(on *commonv1.LocalDate, percent *int32) *epochsv1.Upgrade {
		return &epochsv1.Upgrade{On: on, Percent: percent}
	}
	e := entry(tim, missing, "", nil, nil)
	e.AssessedOn = day(2026, 12, 15)
	if _, err := s.record(lukas, off, e); err != nil {
		t.Fatal(err)
	}
	e.Status = upgrade
	e.Upgrades = []*epochsv1.Upgrade{up(day(2027, 1, 8), nil)}
	if out, err := s.record(lukas, off, e); err != nil || out.Saved != 1 {
		t.Fatalf("first upgrade: %v %v", out, err)
	}
	e.Upgrades = append(e.Upgrades, up(nil, pct(80)))
	out, err := s.record(lukas, off, e)
	if err != nil || out.Saved != 1 || len(out.Errors) != 0 {
		t.Fatalf("second upgrade: %v %v", out, err)
	}
	for _, r := range out.Completions.Rows {
		if r.StudentId == tim && (r.Status != upgrade || len(r.Upgrades) != 2 || r.Upgrades[0].On.Day != 8 || r.Upgrades[0].Percent != nil ||
			r.Upgrades[1].On != nil || *r.Upgrades[1].Percent != 80) {
			t.Fatalf("upgrades: %v", r)
		}
	}
	// An upgrade with neither date nor percent is saved too; the same list again changes nothing.
	e.Upgrades = append(e.Upgrades, up(nil, nil))
	if out, err := s.record(lukas, off, e); err != nil || out.Saved != 1 || len(out.Errors) != 0 {
		t.Fatalf("empty upgrade: %v %v", out, err)
	}
	if out, err := s.record(lukas, off, e); err != nil || out.Saved != 0 {
		t.Fatalf("same list: %v %v", out, err)
	}
	// An upgrade before the assessment, one with 120 % and a date that does not exist are errors with their position and are not
	// saved; the valid one in between and the other values of the sheet are saved.
	e.Comment = "Nachgereicht"
	e.Upgrades = []*epochsv1.Upgrade{up(day(2027, 1, 8), nil), up(day(2026, 12, 10), nil), up(nil, pct(120)), up(day(2027, 1, 20), pct(90)), up(day(2027, 2, 30), nil)}
	out, err = s.record(lukas, off, e)
	if err != nil || out.Saved != 1 || len(out.Errors) != 3 {
		t.Fatalf("errors: %v %v", out, err)
	}
	want := map[int32]string{1: "upgrade_on:before_assessment", 2: "upgrade_percent:range", 4: "upgrade_on:invalid"}
	for _, er := range out.Errors {
		if want[er.Index] != er.Field+":"+er.Code {
			t.Errorf("error %v", er)
		}
	}
	for _, r := range out.Completions.Rows {
		if r.StudentId == tim && (r.Comment != "Nachgereicht" || len(r.Upgrades) != 4 || r.Upgrades[0].On.Day != 8 || r.Upgrades[1].Percent == nil || *r.Upgrades[1].Percent != 80 ||
			r.Upgrades[2].On != nil || r.Upgrades[3].On.Month != 1 || r.Upgrades[3].On.Day != 20 || *r.Upgrades[3].Percent != 90) {
			// The invalid ones at positions 1 and 2 keep what was saved there, position 4 had none and is left out; position 3 is new.
			t.Errorf("tim after the errors: %v", r)
		}
	}
	// More than 50 upgrades are refused as a whole.
	many := make([]*epochsv1.Upgrade, 51)
	for i := range many {
		many[i] = up(nil, pct(1))
	}
	e.Upgrades = many
	if out, err := s.record(lukas, off, e); err != nil || len(out.Errors) != 1 || out.Errors[0].Field != "upgrades" || out.Errors[0].Code != "too_many" {
		t.Fatalf("too many: %v %v", out, err)
	}
	// Moving the assessment date behind a saved upgrade does not delete it.
	e.Upgrades = []*epochsv1.Upgrade{up(day(2027, 1, 8), nil)}
	e.AssessedOn = day(2027, 1, 12)
	if out, err := s.record(lukas, off, e); err != nil || len(out.Errors) != 1 || out.Errors[0].Code != "before_assessment" {
		t.Fatalf("assessment behind the upgrade: %v %v", out, err)
	}
}

// The WS of *Abgeschlossen*, *Abgeschlossen mit Upgrade* and *Besucht* count as completed; *LK oder Produkt fehlt* and *Nicht
// abgeschlossen* as enrolled only; *Bitte abmelden* is open and the family sees neither it nor its comment.
func TestWsOfTheSixStatuses(t *testing.T) {
	for st, counts := range map[string]bool{"COMPLETED": true, "COMPLETED_UPGRADE": true, "ATTENDED": true, "NOT_COMPLETED": false,
		"WORK_MISSING": false, "REMOVAL_REQUESTED": false, "": false} {
		if completions.CountsAsCompleted(st) != counts {
			t.Errorf("%q counts as completed: %t", st, !counts)
		}
	}
}

// UJ-16.E41: sheets of the previous binary (before 0152: upgrades NULL, a second attempt in retake_on and retake_percent) read as
// upgrades; the migration rewrote nothing; the next save stores the new form and the second attempt counts once.
//
// @UJ-16.E41
func TestSheetsOfThePreviousBinary(t *testing.T) {
	s := newSite(t)
	jonas, mia, elin := s.student("Lara", "Wenger"), s.student("Ben", "Kaufmann"), s.student("Tim", "Aebi")
	off := s.offering("Holzwerkstatt III", 4, 1, 2, jonas, mia, elin)
	s.at(2027, 1, 6)
	lukas := s.user("Lukas", "Meier")
	// What the previous binary wrote: status COMPLETED or NOT_COMPLETED, the second attempt, a late reason; upgrades stays NULL.
	legacy := func(student, status, retake string, percent int, late string) {
		t.Helper()
		if _, err := s.pool.Exec(context.Background(), `
			INSERT INTO module_completions (enrolment_id, status, comment, retake_on, retake_percent, late_reason, recorded_by, recorded_at)
			VALUES ((SELECT en.enrolment_id FROM enrolments en JOIN epoch_plans pl ON pl.plan_id = en.plan_id
			         WHERE pl.student_id = $1::uuid AND en.offering_id = $2::uuid),
			        $3, '', NULLIF($4, '')::date, NULLIF($5, 0), NULLIF($6, ''), $7::uuid, $8)`,
			student, off, status, retake, percent, late, s.userID("Lukas", "Meier"), s.clock.Now()); err != nil {
			t.Fatal(err)
		}
	}
	legacy(jonas, "COMPLETED", "2026-12-17", 70, "")
	legacy(mia, "NOT_COMPLETED", "2026-12-17", 40, "")
	legacy(elin, "COMPLETED", "", 0, "Lernkontrolle krankheitshalber nachgeholt")
	if n := s.count(`SELECT count(*) FROM module_completions WHERE upgrades IS NULL`); n != "3" {
		t.Fatalf("upgrades of the legacy rows: %s", n)
	}
	sheet := func(student string) *epochsv1.CompletionRow {
		t.Helper()
		got, err := s.svc.GetCompletionSheet(lukas, &epochsv1.GetCompletionSheetRequest{OfferingId: off, StudentId: student})
		if err != nil {
			t.Fatal(err)
		}
		return got.Row
	}
	if r := sheet(jonas); r.Status != upgrade || len(r.Upgrades) != 1 || r.Upgrades[0].On.Day != 17 || *r.Upgrades[0].Percent != 70 {
		t.Errorf("jonas: %v", r)
	}
	if r := sheet(mia); r.Status != not || len(r.Upgrades) != 1 || r.Upgrades[0].On.Month != 12 || *r.Upgrades[0].Percent != 40 {
		t.Errorf("mia: %v", r)
	}
	if r := sheet(elin); r.Status != done || len(r.Upgrades) != 0 {
		t.Errorf("elin shows no reason and no upgrade: %v", r)
	}
	// Reading rewrote nothing and told nobody.
	if n := s.count(`SELECT count(*) FROM module_completions WHERE upgrades IS NULL AND status IN ('COMPLETED', 'NOT_COMPLETED')`); n != "3" {
		t.Errorf("reading rewrote a sheet: %s", n)
	}
	// Mia's sheet is saved once more with a comment: it holds exactly one upgrade, stored in the new form; the second attempt is not added twice.
	mine := sheet(mia)
	e := entry(mia, not, "Nachgetragen", nil, nil)
	e.Upgrades = mine.Upgrades
	if out, err := s.record(lukas, off, e); err != nil || out.Saved != 1 || len(out.Errors) != 0 {
		t.Fatalf("save: %v %v", out, err)
	}
	if r := sheet(mia); r.Comment != "Nachgetragen" || len(r.Upgrades) != 1 || *r.Upgrades[0].Percent != 40 {
		t.Errorf("mia after: %v", r)
	}
	if n := s.count(`SELECT count(*) FROM module_completions WHERE upgrades IS NOT NULL`); n != "1" {
		t.Errorf("sheets in the new form: %s", n)
	}
	// A legacy sheet saved unchanged from what the screen showed (Jonas as COMPLETED_UPGRADE with his upgrade) changes nothing.
	same := entry(jonas, upgrade, "", nil, nil)
	same.Upgrades = sheet(jonas).Upgrades
	if out, err := s.record(lukas, off, same); err != nil || out.Saved != 0 {
		t.Errorf("unchanged: %v %v", out, err)
	}
	if n := s.sheetNotices(); n != "0" {
		t.Errorf("notices: %s", n)
	}
	// The student reads the same: Jonas' module completed through the upgrade, with its WS.
	got, err := s.svc.GetMyCompletions(s.as(s.id(`SELECT user_id::text FROM students WHERE student_id = $1::uuid`, jonas)), &epochsv1.GetMyCompletionsRequest{})
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, ep := range got.Epochs {
		for _, r := range ep.Rows {
			if r.EnrolmentId != "" && r.Status == upgrade && len(r.Upgrades) == 1 {
				found = true
			}
		}
	}
	if !found {
		t.Errorf("the student's list: %v", got)
	}
}

// UJ-16.E6: after the closing week an entry needs no reason, shows no badge, writes no audit row and tells nobody.
func TestLateEntryIsNormal(t *testing.T) {
	s := newSite(t)
	lara, ben := s.student("Lara", "Wenger"), s.student("Ben", "Kaufmann")
	off := s.offering("Holzwerkstatt III", 4, 1, 2, lara, ben)
	lukas := s.user("Lukas", "Meier")
	s.at(2027, 1, 6)
	got, err := s.record(lukas, off, entry(lara, done, "", nil, nil), entry(ben, not, "", nil, nil))
	if err != nil || got.Saved != 2 {
		t.Fatalf("late: %v %v", got, err)
	}
	if n := s.count(`SELECT count(*) FROM module_completions WHERE late_reason IS NOT NULL`); n != "0" {
		t.Errorf("a late reason was stored: %s", n)
	}
	if n := s.count(`SELECT count(*) FROM admin_audit_log WHERE action = 'COMPLETION_RECORDED_LATE'`); n != "0" {
		t.Errorf("an audit row: %s", n)
	}
	if n := s.sheetNotices(); n != "0" {
		t.Errorf("notices: %s", n)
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
	if _, err := s.record(simon, off, one); code(err) != codes.PermissionDenied || status.Convert(err).Message() != "offering" {
		t.Fatalf("another teacher: %v", err)
	}
	got, err := s.svc.GetCompletions(simon, &epochsv1.GetCompletionsRequest{OfferingId: off})
	if err != nil || !got.ReadOnly || got.CanRecord || len(got.Rows) != 1 {
		t.Fatalf("another teacher reads: %v %v", got, err)
	}
	studentCtx := s.as(s.id(`SELECT user_id::text FROM students WHERE student_id = $1::uuid`, lara))
	guardian := s.as(s.id(`SELECT g.user_id::text FROM student_guardians sg JOIN guardians g ON g.guardian_id = sg.guardian_id WHERE sg.student_id = $1::uuid AND g.user_id IS NOT NULL LIMIT 1`, lara))
	for name, ctx := range map[string]context.Context{"student": studentCtx, "guardian": guardian, "secretary": s.staff(authz.RoleSecretary)} {
		if _, err := s.record(ctx, off, one); code(err) != codes.PermissionDenied {
			t.Errorf("%s records: %v", name, err)
		}
		if _, err := s.svc.GetCompletions(ctx, &epochsv1.GetCompletionsRequest{OfferingId: off}); code(err) != codes.PermissionDenied {
			t.Errorf("%s reads: %v", name, err)
		}
	}
	if _, err := s.record(context.Background(), off, one); code(err) != codes.Unauthenticated {
		t.Errorf("no session: %v", err)
	}
	// The school admin records for any offering; an unknown or unreleased offering is NOT_FOUND.
	if got, err := s.record(s.staff(authz.RoleSchoolAdmin), off, one); err != nil || got.Saved != 1 {
		t.Fatalf("admin: %v %v", got, err)
	}
	if _, err := s.record(simon, uuid.New().String(), one); code(err) != codes.NotFound {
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

// UJ-16.S50: *Bitte abmelden* tells the student's coach and her deputy of the day once each with the teacher's comment, never the
// teacher, the student or her guardians; saving the same status again, or the comment, tells nobody again; a later status tells nobody.
func TestRemovalRequestNotice(t *testing.T) {
	s := newSite(t)
	ben, tim := s.student("Ben", "Kaufmann"), s.student("Tim", "Aebi")
	off := s.offering("Holzwerkstatt III", 4, 1, 2, ben, tim)
	s.at(2026, 10, 28)
	lukas := s.user("Lukas", "Meier")
	coach := s.id(`SELECT coalesce(se.coach_user_id, c.class_teacher_user_id)::text FROM student_enrollments se LEFT JOIN classes c ON c.class_id = se.class_id WHERE se.student_id = $1::uuid`, ben)
	deputy := s.userID("Simon", "Hunziker")
	if coach == deputy || coach == s.userID("Lukas", "Meier") {
		t.Fatal("the fixture has no coach apart from the teacher and the deputy")
	}
	if _, err := s.pool.Exec(context.Background(), `INSERT INTO coach_deputies (coach_user_id, deputy_user_id, period, set_at) VALUES ($1::uuid, $2::uuid, '[2026-10-01,2026-11-30)', $3)`, coach, deputy, s.clock.Now()); err != nil {
		t.Fatal(err)
	}
	if out, err := s.record(lukas, off, entry(ben, removal, "Falsch eingeschrieben, er hatte das Modul schon.", nil, nil)); err != nil || out.Saved != 1 {
		t.Fatalf("record: %v %v", out, err)
	}
	told := func(user string) string {
		return s.count(`SELECT count(*) FROM notifications WHERE kind = $1 AND user_id = $2::uuid AND subject_id = $3::uuid AND related_id = $4::uuid`,
			completions.KindRemovalRequested, user, ben, off)
	}
	if told(coach) != "1" || told(deputy) != "1" {
		t.Fatalf("coach %s, deputy %s", told(coach), told(deputy))
	}
	if n := s.sheetNotices(); n != "2" {
		t.Fatalf("notices in all: %s", n)
	}
	// The comment and the teacher's name are in the text the coach reads.
	completions.RegisterTopics()
	got := completions.Renderers()[completions.KindRemovalRequested].Render(i18n.DeCH, notify.View{
		Student: &notify.Student{ID: "s1", FirstName: "Ben", LastName: "Kaufmann"},
		Params:  notify.Params{Before: "Holzwerkstatt III", Subject: "Lukas Meier", Message: "Falsch eingeschrieben."}})
	if got.What != "Lukas Meier bittet, Ben Kaufmann aus «Holzwerkstatt III» abzumelden. Kommentar: Falsch eingeschrieben." || got.Link != "/coachees?student=s1" {
		t.Errorf("text: %+v", got)
	}
	// The comment changes, the same status is saved again: no second notice.
	if _, err := s.record(lukas, off, entry(ben, removal, "Er hatte das Modul schon, siehe Zeugnis.", nil, nil)); err != nil {
		t.Fatal(err)
	}
	// The teacher takes it back: the to-do is gone, nobody is told; asking again tells again.
	if _, err := s.record(lukas, off, entry(ben, done, "", nil, nil)); err != nil {
		t.Fatal(err)
	}
	if n := s.sheetNotices(); n != "2" {
		t.Fatalf("notices after the changes: %s", n)
	}
	if _, err := s.record(lukas, off, entry(ben, removal, "Doch falsch.", nil, nil)); err != nil {
		t.Fatal(err)
	}
	if told(coach) != "2" || told(deputy) != "2" {
		t.Errorf("a second request: coach %s, deputy %s", told(coach), told(deputy))
	}
	// A teacher who is the coach of the student herself is not told of her own request; the student's own list sees the module as open,
	// without status, comment or sheet, and its WS do not count as completed.
	if _, err := s.record(lukas, off, entry(tim, removal, "Nicht für die Familie", pct(50), nil)); err != nil {
		t.Fatal(err)
	}
	if n := s.count(`SELECT count(*) FROM notifications WHERE kind = $1 AND subject_id = $2::uuid`, completions.KindRemovalRequested, tim); n != "0" {
		t.Errorf("Tim's coach is the teacher: %s notices", n)
	}
	got2, err := s.svc.GetMyCompletions(s.as(s.id(`SELECT user_id::text FROM students WHERE student_id = $1::uuid`, tim)), &epochsv1.GetMyCompletionsRequest{})
	if err != nil {
		t.Fatal(err)
	}
	seen := 0
	for _, ep := range got2.Epochs {
		for _, r := range ep.Rows {
			if r.EnrolmentId == "" {
				continue
			}
			seen++
			if r.Status != epochsv1.CompletionStatus_COMPLETION_STATUS_UNSPECIFIED || r.Comment != "" || r.RecordedByName != "" || r.TestsPercent != nil || len(r.Upgrades) != 0 {
				t.Errorf("the family sees %v", r)
			}
			if ep.Totals.CompletedTenths != 0 {
				t.Errorf("completed WS: %d", ep.Totals.CompletedTenths)
			}
		}
	}
	if seen == 0 {
		t.Error("the module is not listed for the student")
	}
}

// Saving a sheet tells nobody, whatever the status: the student, her guardians and her coach get no notice from an entry
// (PROFILES §3, *Changes and who is informed*); the live events are the only effect.
func TestSavingTellsNobody(t *testing.T) {
	s := newSite(t)
	ben, tim := s.student("Ben", "Kaufmann"), s.student("Tim", "Aebi")
	off := s.offering("Holzwerkstatt III", 4, 1, 2, ben, tim)
	s.at(2026, 12, 15)
	lukas := s.user("Lukas", "Meier")
	for _, st := range []epochsv1.CompletionStatus{done, upgrade, not, visited, missing} {
		if _, err := s.record(lukas, off, entry(ben, st, "x"+st.String(), pct(50), nil), entry(tim, st, "", nil, nil)); err != nil {
			t.Fatal(err)
		}
	}
	if n := s.sheetNotices(); n != "0" {
		t.Errorf("notices: %s", n)
	}
}

// plant makes every write of the kind fail until the returned function is called (a trigger that raises).
func (s *site) plant(table, op string) func() {
	s.t.Helper()
	ctx := context.Background()
	if _, err := s.pool.Exec(ctx, `CREATE OR REPLACE FUNCTION planted_failure() RETURNS trigger LANGUAGE plpgsql AS $$
		BEGIN RAISE EXCEPTION 'planted'; END $$`); err != nil {
		s.t.Fatal(err)
	}
	if _, err := s.pool.Exec(ctx, `CREATE TRIGGER planted BEFORE `+op+` ON `+table+` FOR EACH ROW EXECUTE FUNCTION planted_failure()`); err != nil {
		s.t.Fatal(err)
	}
	return func() {
		if _, err := s.pool.Exec(ctx, `DROP TRIGGER planted ON `+table); err != nil {
			s.t.Fatal(err)
		}
	}
}

// A write that fails in the middle of a recording is INTERNAL and rolls the whole call back: no sheet, no notice, no event; the same
// call goes through once the table works again. A sheet whose stored upgrades cannot be read is INTERNAL too, never a wrong list.
func TestRecordCompletions_failingWrites(t *testing.T) {
	s := newSite(t)
	ben := s.student("Ben", "Kaufmann")
	off := s.offering("Holzwerkstatt III", 4, 1, 2, ben)
	s.at(2026, 12, 15)
	lukas := s.user("Lukas", "Meier")
	for _, table := range []string{"module_completions", "notifications", "domain_events"} {
		unplant := s.plant(table, "INSERT")
		_, err := s.record(lukas, off, entry(ben, removal, "Falsch.", nil, nil))
		unplant()
		if code(err) != codes.Internal {
			t.Errorf("planted %s: %v", table, err)
		}
		if n := s.count(`SELECT count(*) FROM module_completions`); n != "0" {
			t.Errorf("planted %s: a sheet was saved (%s)", table, n)
		}
	}
	if out, err := s.record(lukas, off, entry(ben, removal, "Falsch.", nil, nil)); err != nil || out.Saved != 1 {
		t.Fatalf("after the failures: %v %v", out, err)
	}
	if _, err := s.pool.Exec(context.Background(), `UPDATE module_completions SET upgrades = '\xff'`); err != nil {
		t.Fatal(err)
	}
	if _, err := s.record(lukas, off, entry(ben, done, "", nil, nil)); code(err) != codes.Internal {
		t.Errorf("an unreadable list of upgrades on save: %v", err)
	}
	if _, err := s.svc.GetCompletions(lukas, &epochsv1.GetCompletionsRequest{OfferingId: off}); code(err) != codes.Internal {
		t.Errorf("an unreadable list of upgrades on read: %v", err)
	}
}

// *Bitte abmelden* of a student who has no coach tells nobody and still saves.
func TestRemovalRequest_withoutACoach(t *testing.T) {
	s := newSite(t)
	ben := s.student("Ben", "Kaufmann")
	off := s.offering("Holzwerkstatt III", 4, 1, 2, ben)
	s.at(2026, 12, 15)
	if _, err := s.pool.Exec(context.Background(), `UPDATE student_enrollments SET coach_user_id = NULL WHERE student_id = $1::uuid`, ben); err != nil {
		t.Fatal(err)
	}
	if _, err := s.pool.Exec(context.Background(), `UPDATE classes SET class_teacher_user_id = NULL`); err != nil {
		t.Fatal(err)
	}
	if out, err := s.record(s.user("Lukas", "Meier"), off, entry(ben, removal, "x", nil, nil)); err != nil || out.Saved != 1 {
		t.Fatalf("record: %v %v", out, err)
	}
	if n := s.sheetNotices(); n != "0" {
		t.Errorf("notices: %s", n)
	}
}

// A notice stored before slice 2F.9 (Params in the stored wire format) is still listed and read: the first name for the family, the full
// name and the link to the coachee for the coach.
func TestRenderers_storedLegacyNotices(t *testing.T) {
	completions.RegisterTopics()
	r := completions.Renderers()
	stored := notify.Params{Before: "Holzwerkstatt III", After: "COMPLETED", Message: "NOT_COMPLETED"}.Marshal()
	params, err := notify.ParseParams(stored)
	if err != nil {
		t.Fatal(err)
	}
	st := func(own bool) *notify.Student {
		return &notify.Student{ID: "s1", FirstName: "Lara", LastName: "Wenger", Sight: authz.StudentSight{Own: own}}
	}
	got := r[completions.KindChanged].Render(i18n.DeCH, notify.View{Student: st(true), Params: params})
	if got.What != "Abschluss geändert: Lara in «Holzwerkstatt III»: Nicht abgeschlossen → Abgeschlossen." || got.Link != "/plan" {
		t.Errorf("changed: %+v", got)
	}
	got = r[completions.KindRecorded].Render(i18n.En, notify.View{Student: st(false), Params: params})
	if got.What != "Completion recorded: Lara Wenger in “Holzwerkstatt III”: Completed." || got.Link != "/coachees?student=s1" {
		t.Errorf("recorded: %+v", got)
	}
	if got = r[completions.KindRecorded].Render(i18n.DeCH, notify.View{}); got.What != "" || got.Link != "/plan" {
		t.Errorf("no student: %+v", got)
	}
}

// UJ-16.S66, REQ-CUST-ACAD-018: a module of the *Modulform Angebot* counts as a module and adds no WS; *Lernzeit* counts as neither.
func TestTheModulformAngebotCountsAsAModule(t *testing.T) {
	s := newSite(t)
	nora := s.student("Lara", "Wenger")
	for title, kind := range map[string]string{"Tanzen": "OFFER", "Aufgabenzeit": "STUDY_TIME"} {
		s.id(`INSERT INTO modules (code, title, kind, description, owner_user_id, created_at, updated_at)
			SELECT 'MOD-90' || length($2::text), $1, $2, 'Text.', owner_user_id, created_at, updated_at FROM modules WHERE title = 'Holzwerkstatt I' RETURNING module_id::text`, title, kind)
	}
	dance := s.offering("Tanzen", 1, 1, 1, nora)
	s.offering("Aufgabenzeit", 2, 1, 1, nora)
	s.offering("Holzwerkstatt I", 4, 4, 4, nora)
	s.at(2026, 12, 15)
	if _, err := s.record(s.staff(authz.RoleSchoolAdmin), dance, entry(nora, done, "", nil, nil)); err != nil {
		t.Fatal(err)
	}
	got, err := s.svc.GetMyCompletions(s.as(s.id(`SELECT user_id::text FROM students WHERE student_id = $1::uuid`, nora)), &epochsv1.GetMyCompletionsRequest{})
	if err != nil {
		t.Fatal(err)
	}
	ep := got.Epochs[len(got.Epochs)-1]
	if len(ep.Rows) != 3 || ep.Totals.Modules != 2 || ep.Totals.CompletedModules != 1 || ep.Totals.EnrolledTenths == 0 || ep.Totals.CompletedTenths != 0 {
		t.Errorf("rows %d, totals %v", len(ep.Rows), ep.Totals)
	}
}

// Two teachers of one offering: a row that was opened before the other one saved is refused alone and overwrites nothing, the other rows are saved,
// and an entry without a version (a client of before) or equal to the saved sheet is never refused. At the same moment exactly one wins.
func TestAStaleSheetIsRefusedAlone(t *testing.T) {
	s := newSite(t)
	ben, tim := s.student("Ben", "Kaufmann"), s.student("Tim", "Aebi")
	off := s.offering("Holzwerkstatt III", 4, 1, 2, ben, tim)
	s.at(2026, 12, 15)
	lukas := s.user("Lukas", "Meier")
	on := func(e *epochsv1.CompletionEntry, version int64) *epochsv1.CompletionEntry {
		e.RowVersion = &version
		return e
	}
	row := func(out *epochsv1.GetCompletionsResponse, student string) *epochsv1.CompletionRow {
		for _, r := range out.GetRows() {
			if r.StudentId == student {
				return r
			}
		}
		return nil
	}
	first, err := s.record(lukas, off, on(entry(ben, done, "von Lukas", nil, nil), 0))
	if err != nil || len(first.Errors) != 0 || row(first.Completions, ben).RowVersion == 0 || row(first.Completions, tim).RowVersion != 0 {
		t.Fatalf("the first save: %v %v", first, err)
	}
	// Ben's row was opened while nothing was recorded; its bad percent is not reported either, for nothing of the entry counts.
	got, err := s.record(lukas, off, on(entry(ben, done, "alt", pct(300), nil), 0), on(entry(tim, done, "neu", nil, nil), 0))
	if err != nil || got.Saved != 1 || len(got.Errors) != 1 || got.Errors[0].Field != "sheet" || got.Errors[0].Code != "stale" || got.Errors[0].StudentId != ben {
		t.Fatalf("an older row: %v %v", got, err)
	}
	if row(got.Completions, ben).Comment != "von Lukas" || row(got.Completions, tim).Comment != "neu" {
		t.Errorf("saved: %v", got.Completions)
	}
	// In this order: the save without a version changes what holds.
	for _, c := range []struct {
		name  string
		entry *epochsv1.CompletionEntry
	}{{"equal to what holds", on(entry(ben, done, "von Lukas", nil, nil), 0)}, {"without a version", entry(ben, done, "ohne", nil, nil)}} {
		if got, err := s.record(lukas, off, c.entry); err != nil || len(got.Errors) != 0 {
			t.Errorf("%s: %v %v", c.name, got.GetErrors(), err)
		}
	}
	for round := range 6 {
		held, err := s.svc.GetCompletions(lukas, &epochsv1.GetCompletionsRequest{OfferingId: off})
		if err != nil {
			t.Fatal(err)
		}
		texts, outs := []string{"a" + strconv.Itoa(round), "b" + strconv.Itoa(round)}, make([]*epochsv1.RecordCompletionsResponse, 2)
		var wg sync.WaitGroup
		for i := range texts {
			wg.Go(func() {
				outs[i], _ = s.record(lukas, off, on(entry(ben, done, texts[i], nil, nil), row(held, ben).RowVersion))
			})
		}
		wg.Wait()
		if outs[0] == nil || outs[1] == nil || len(outs[0].Errors)+len(outs[1].Errors) != 1 {
			t.Fatalf("round %d: %v %v", round, outs[0], outs[1])
		}
	}
}

// A wrong sheet is taken back (issue 572): the participant is open again everywhere, the to-do of *Bitte abmelden* goes with it, nobody is told,
// and who was told that the epoch is recorded is not told again. The rights and the version are those of recording.
func TestASheetIsTakenBack(t *testing.T) {
	s := newSite(t)
	ben, tim := s.student("Ben", "Kaufmann"), s.student("Tim", "Aebi")
	off := s.offering("Holzwerkstatt III", 4, 1, 2, ben, tim)
	s.at(2026, 12, 15)
	lukas := s.user("Lukas", "Meier")
	clear := func(student string, version int64) *epochsv1.CompletionEntry {
		return &epochsv1.CompletionEntry{StudentId: student, Clear: true, RowVersion: &version}
	}
	row := func(out *epochsv1.RecordCompletionsResponse, err error) *epochsv1.CompletionRow {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		for _, r := range out.GetCompletions().GetRows() {
			if r.StudentId == ben {
				return r
			}
		}
		t.Fatal("no row")
		return nil
	}
	notices := func() string { return s.count(`SELECT count(*) FROM notifications`) }
	first := row(s.record(lukas, off, entry(ben, done, "gut", pct(80), nil)))
	told := s.count(`SELECT coalesce(max(completions_notified_at)::text, '') FROM epoch_plans pl JOIN enrolments en ON en.plan_id = pl.plan_id WHERE en.offering_id = $1::uuid AND pl.student_id = $2::uuid`, off, ben)
	before := notices()
	if told == "" {
		t.Fatal("the only module of the epoch is recorded, and nobody was told")
	}
	// An older version, somebody who does not teach the offering, and a status beside clear change nothing.
	if out, err := s.record(lukas, off, clear(ben, first.RowVersion-1)); err != nil || len(out.Errors) != 1 || out.Errors[0].Code != "stale" || row(out, err).Status != done {
		t.Errorf("an older version: %v %v", out, err)
	}
	if _, err := s.record(s.user("Petra", "Lang"), off, clear(ben, first.RowVersion)); code(err) != codes.PermissionDenied {
		t.Errorf("another teacher: %v", err)
	}
	if _, err := s.record(lukas, off, &epochsv1.CompletionEntry{StudentId: ben, Clear: true, Status: done}); code(err) != codes.InvalidArgument {
		t.Errorf("clear with a status: %v", err)
	}
	s.clock.Advance(time.Minute)
	out, err := s.record(lukas, off, clear(ben, first.RowVersion), clear(tim, 0))
	if got := row(out, err); out.Saved != 1 || len(out.Errors) != 0 || got.Status != epochsv1.CompletionStatus_COMPLETION_STATUS_UNSPECIFIED || got.Comment != "" || got.TestsPercent != nil || got.RowVersion != 0 || !got.GoalsOpen {
		t.Errorf("taken back: %v", out)
	}
	if n := s.count(`SELECT count(*) FROM domain_events WHERE type = $1`, completions.EventType); n != "2" {
		t.Errorf("live events: %s", n)
	}
	// Written again it is a new sheet: the version of the first one does not fit it, and nobody is told a second time.
	again := row(s.record(lukas, off, entry(ben, not, "", nil, nil)))
	if again.RowVersion == first.RowVersion {
		t.Error("the new sheet has the version of the first one")
	}
	if notices() != before {
		t.Errorf("notices: %s before, %s after", before, notices())
	}
	// *Bitte abmelden* taken back leaves nothing for the coach to do.
	row(s.record(lukas, off, entry(ben, removal, "Falsch eingeschrieben.", nil, nil)))
	before = notices()
	row(s.record(lukas, off, &epochsv1.CompletionEntry{StudentId: ben, Clear: true}))
	if n := s.count(`SELECT count(*) FROM module_completions mc JOIN enrolments en USING (enrolment_id) WHERE en.offering_id = $1::uuid`, off); n != "0" || notices() != before {
		t.Errorf("%s sheets, notices %s before, %s after", n, before, notices())
	}
}

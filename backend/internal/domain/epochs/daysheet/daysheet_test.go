package daysheet_test

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"log/slog"
	"regexp"
	"strconv"
	"strings"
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
	"github.com/helios57/schulkern/backend/internal/core/session"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/daysheet"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/offerings"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/plans"
	commonv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/common/v1"
	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
	"github.com/helios57/schulkern/backend/internal/pdf/pdftest"
	"github.com/helios57/schulkern/backend/internal/testfx"
	"github.com/helios57/schulkern/backend/internal/testfx/namedfx"
)

// The day sheet and the marks *nicht da* of slice 2E.6 against a clone of the fixtures (REQ-CUST-ACAD-034, -035; UJ-17.S64, S65,
// E32, E33, E34). Epoch 2 runs 2026-10-26 to 2026-12-18; Monday has five windows from 08:30, Wednesday two and a fixed block.

type site struct {
	t     *testing.T
	pool  *pgxpool.Pool
	clock *clocktest.FakeClock
	svc   *daysheet.Service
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
	return &site{t: t, pool: pool, clock: clk, svc: daysheet.NewService(pool, clk, log), plans: p, off: off}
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

func (s *site) count(sql string, args ...any) string { return s.id(sql, args...) }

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

func (s *site) student(first, last string) string {
	s.t.Helper()
	return s.id(`SELECT student_id::text FROM students WHERE first_name = $1 AND last_name = $2`, first, last)
}

func key() string { return uuid.New().String() }

func code(err error) codes.Code { return status.Code(err) }

func date(y, m, d int) *commonv1.LocalDate {
	return &commonv1.LocalDate{Year: int32(y), Month: int32(m), Day: int32(d)}
}

// window is the ID of the window of a weekday by its position in the default grid.
func (s *site) window(weekday, position int) string {
	return s.id(`SELECT time_window_id::text FROM time_windows WHERE weekday = $1 AND position = $2 AND grid_id = default_time_grid_id()`, weekday, position)
}

// offering creates and releases an offering of a module in epoch 2 (windows first to last, or an own time when start is set).
func (s *site) offering(module string, weekday, first, last int, own ...string) string {
	s.t.Helper()
	admin := s.staff(authz.RoleSchoolAdmin)
	f := &epochsv1.OfferingFields{EpochId: s.id(`SELECT epoch_id::text FROM epochs WHERE number = 2`), Weekday: int32(weekday), FirstWindow: int32(first), LastWindow: int32(last)}
	if len(own) == 2 {
		f.FirstWindow, f.LastWindow, f.OwnStart, f.OwnEnd = 0, 0, own[0], own[1]
	}
	if weekday == 0 {
		f.NoFixedTime, f.FirstWindow, f.LastWindow = true, 0, 0
	}
	made, err := s.off.CreateOffering(admin, &epochsv1.CreateOfferingRequest{IdempotencyKey: key(),
		TeacherId: s.id(`SELECT owner_user_id::text FROM modules WHERE title = $1`, module),
		ModuleId:  s.id(`SELECT module_id::text FROM modules WHERE title = $1`, module), Fields: f})
	if err != nil {
		s.t.Fatalf("offering %s: %v", module, err)
	}
	if _, err := s.off.ReleaseOffering(admin, &epochsv1.ReleaseOfferingRequest{IdempotencyKey: key(), OfferingId: made.Offering.Id, OverrideReason: "test"}); err != nil {
		s.t.Fatalf("release %s: %v", module, err)
	}
	return made.Offering.Id
}

// enrol puts the students into the offering as the school admin does for them, in the window of the planning.
func (s *site) enrol(offering string, students ...string) {
	s.t.Helper()
	admin := s.staff(authz.RoleSchoolAdmin)
	for _, st := range students {
		if _, err := s.plans.Enrol(admin, &epochsv1.EnrolRequest{IdempotencyKey: key(), StudentId: st, OfferingId: offering}); err != nil {
			s.t.Fatalf("enrol %s: %v", st, err)
		}
	}
}

func (s *site) at(y, m, d int) { s.clock.Set(time.Date(y, time.Month(m), d, 8, 0, 0, 0, clock.Zurich)) }

var setTj = regexp.MustCompile(`\(((?:\\.|[^\\)])*)\) Tj`)

// text are the lines of text a PDF of the in-house writer sets.
func text(doc []byte) []string {
	var out []string
	for _, m := range setTj.FindAllSubmatch(pdftest.Plain(doc), -1) {
		raw := bytes.ReplaceAll(bytes.ReplaceAll(bytes.ReplaceAll(m[1], []byte(`\(`), []byte("(")), []byte(`\)`), []byte(")")), []byte(`\\`), []byte(`\`))
		var b strings.Builder
		for _, c := range raw {
			switch c {
			case 0x96:
				b.WriteString("–")
			case 0xb7:
				b.WriteString("·")
			default:
				b.WriteRune(rune(c))
			}
		}
		out = append(out, b.String())
	}
	return out
}

func has(lines []string, want string) bool {
	for _, l := range lines {
		if l == want {
			return true
		}
	}
	return false
}

func marksOn(t *testing.T, s *site, ctx context.Context, d *commonv1.LocalDate) []*epochsv1.NotThereMark {
	t.Helper()
	got, err := s.svc.ListNotThere(ctx, &epochsv1.ListNotThereRequest{Date: d})
	if err != nil {
		t.Fatal(err)
	}
	return got.Marks
}

// UJ-17.S64 UJ-17.E32 UJ-17.E33
func TestNotThere_marksAndRights(t *testing.T) {
	s := newSite(t)
	s.at(2026, 11, 2)
	andrea, karin, lukas, simon := s.staff(authz.RoleSecretary), s.staff(authz.RoleSchoolAdmin), s.user("Lukas", "Meier"), s.user("Simon", "Hunziker")
	lara, ben, elin, tim, noah := s.student("Lara", "Wenger"), s.student("Ben", "Kaufmann"), s.student("Elin", "Bucher"), s.student("Tim", "Aebi"), s.student("Noah", "Stucki")
	math := s.offering("Mathematik: Prozentrechnen", 1, 4, 4)
	s.at(2026, 10, 6)
	s.enrol(math, noah)
	s.at(2026, 11, 2)
	monday := date(2026, 11, 2)
	notices, audits := s.count(`SELECT count(*) FROM notifications`), s.count(`SELECT count(*) FROM admin_audit_log`)

	set := func(ctx context.Context, student string, d *commonv1.LocalDate, window string) error {
		_, err := s.svc.SetNotThere(ctx, &epochsv1.SetNotThereRequest{IdempotencyKey: key(), StudentId: student, Date: d, WindowId: window})
		return err
	}
	clear := func(ctx context.Context, student string, d *commonv1.LocalDate, window string) error {
		_, err := s.svc.ClearNotThere(ctx, &epochsv1.ClearNotThereRequest{IdempotencyKey: key(), StudentId: student, Date: d, WindowId: window})
		return err
	}
	w1, w2, w3, w4 := s.window(1, 1), s.window(1, 2), s.window(1, 3), s.window(1, 4)
	for _, c := range []struct {
		who     context.Context
		student string
		window  string
	}{{andrea, lara, w1}, {andrea, lara, w2}, {karin, ben, w4}, {karin, elin, w3}, {lukas, tim, w4}, {lukas, noah, w4}} {
		if err := set(c.who, c.student, monday, c.window); err != nil {
			t.Fatalf("mark: %v", err)
		}
	}
	if err := clear(karin, elin, monday, w3); err != nil {
		t.Fatal(err)
	}
	// Five marks remain, each with who and when, by window and name.
	got := marksOn(t, s, lukas, monday)
	if len(got) != 5 {
		t.Fatalf("%d marks: %v", len(got), got)
	}
	by := map[string]string{}
	for _, m := range got {
		by[m.StudentName+"/"+string(rune('0'+m.Position))] = m.MarkedByName
		if m.MarkedAt.AsTime().IsZero() || m.ClassName == "" {
			t.Errorf("a mark lacks its time or class: %v", m)
		}
	}
	for want, who := range map[string]string{"Lara Wenger/1": "Andrea", "Lara Wenger/2": "Andrea", "Ben Kaufmann/4": "Karin", "Tim Aebi/4": "Lukas Meier", "Noah Stucki/4": "Lukas Meier"} {
		if !strings.HasPrefix(by[want], strings.Split(who, " ")[0]) {
			t.Errorf("%s was marked by %q, want %s", want, by[want], who)
		}
	}
	if got[0].StudentName != "Lara Wenger" || got[1].StudentName != "Lara Wenger" || got[2].Position != 4 {
		t.Errorf("the marks are not in the order of window and name: %v", got)
	}
	// Elin's mark is gone without a trace; nobody was told, nothing was audited.
	if n := s.count(`SELECT count(*) FROM not_there_marks WHERE student_id = $1::uuid`, elin); n != "0" {
		t.Errorf("Elin's mark remains: %s", n)
	}
	if n := s.count(`SELECT count(*) FROM notifications`); n != notices {
		t.Errorf("a mark told somebody: %s notices, was %s", n, notices)
	}
	if n := s.count(`SELECT count(*) FROM admin_audit_log`); n != audits {
		t.Errorf("a mark was audited: %s rows, was %s", n, audits)
	}
	// The live event goes to the office and the teachers only and names the date.
	if n := s.count(`SELECT count(*) FROM domain_events WHERE type = $1 AND scopes = ARRAY['office', 'teachers'] AND convert_from(payload, 'UTF8') LIKE '%2026-11-02%'`, daysheet.EventType); n != "7" {
		t.Errorf("%s events, want 7 (six marks and one removal)", n)
	}
	// Marking again changes nothing and sends nothing; so does removing what is not there.
	if err := set(andrea, lara, monday, w1); err != nil || s.count(`SELECT count(*) FROM domain_events WHERE type = $1`, daysheet.EventType) != "7" {
		t.Errorf("marking again: %v", err)
	}
	if err := clear(andrea, elin, monday, w3); err != nil || s.count(`SELECT count(*) FROM domain_events WHERE type = $1`, daysheet.EventType) != "7" {
		t.Errorf("removing what is not there: %v", err)
	}
	// One idempotency key, one mark.
	again := key()
	for i := 0; i < 2; i++ {
		if _, err := s.svc.SetNotThere(andrea, &epochsv1.SetNotThereRequest{IdempotencyKey: again, StudentId: elin, Date: monday, WindowId: w1}); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := s.svc.ClearNotThere(andrea, &epochsv1.ClearNotThereRequest{IdempotencyKey: again, StudentId: elin, Date: monday, WindowId: w1}); code(err) != codes.InvalidArgument {
		t.Errorf("the key of another method: %v", err)
	}
	if err := clear(andrea, elin, monday, w1); err != nil {
		t.Fatal(err)
	}

	// UJ-17.E32: a teacher whose level is not Ben's and who neither teaches nor coaches him, a student and a guardian are refused.
	before := s.count(`SELECT count(*) FROM not_there_marks`)
	if err := set(simon, ben, monday, w1); code(err) != codes.PermissionDenied {
		t.Errorf("Simon marks Ben: %v", err)
	}
	if err := clear(simon, ben, monday, w4); code(err) != codes.PermissionDenied {
		t.Errorf("Simon removes Karin's mark of Ben: %v", err)
	}
	for name, who := range map[string]context.Context{
		"student":  s.as(s.id(`SELECT user_id::text FROM students WHERE user_id IS NOT NULL ORDER BY user_id LIMIT 1`)),
		"guardian": s.as(s.id(`SELECT user_id::text FROM guardians ORDER BY user_id LIMIT 1`)),
	} {
		if err := set(who, tim, monday, w1); code(err) != codes.PermissionDenied {
			t.Errorf("a %s marks: %v", name, err)
		}
		if err := clear(who, tim, monday, w1); code(err) != codes.PermissionDenied {
			t.Errorf("a %s removes: %v", name, err)
		}
		if _, err := s.svc.ListNotThere(who, &epochsv1.ListNotThereRequest{Date: monday}); code(err) != codes.PermissionDenied {
			t.Errorf("a %s lists: %v", name, err)
		}
		if _, err := s.svc.GetDaySheet(who, &epochsv1.GetDaySheetRequest{}); code(err) != codes.PermissionDenied {
			t.Errorf("a %s reads the screen: %v", name, err)
		}
		if _, err := s.svc.GetDaySheetPdf(who, &epochsv1.GetDaySheetPdfRequest{Weekday: 1}); code(err) != codes.PermissionDenied {
			t.Errorf("a %s reads the PDF: %v", name, err)
		}
	}
	if err := set(context.Background(), tim, monday, w1); code(err) != codes.Unauthenticated {
		t.Errorf("without a session: %v", err)
	}
	if s.count(`SELECT count(*) FROM not_there_marks`) != before {
		t.Error("a refused mark was stored")
	}
	// Every teacher reads the marks (ADR-27).
	if got := marksOn(t, s, simon, monday); len(got) != 5 {
		t.Errorf("Simon reads %d marks", len(got))
	}

	// UJ-17.E33: a fixed block takes no mark; a date outside every epoch, a weekend, another weekday's window and a student not
	// enrolled that day are refused, and nothing is stored.
	coaching := s.window(3, 3)
	if err := set(andrea, lara, date(2026, 10, 28), coaching); code(err) != codes.FailedPrecondition || status.Convert(err).Message() != "fixed_block" {
		t.Errorf("a fixed block: %v", err)
	}
	for name, c := range map[string]struct {
		d    *commonv1.LocalDate
		w    string
		code codes.Code
		msg  string
	}{
		"between epochs":  {date(2026, 12, 21), w1, codes.FailedPrecondition, "outside_epoch"},
		"a Saturday":      {date(2026, 11, 7), w1, codes.FailedPrecondition, "weekend"},
		"another weekday": {date(2026, 11, 3), w1, codes.FailedPrecondition, "window_day"},
		"no such window":  {monday, key(), codes.NotFound, "window"},
		"a bad window":    {monday, "x", codes.InvalidArgument, "window_id"},
		"an impossible":   {date(2026, 2, 30), w1, codes.InvalidArgument, "date"},
		"no date":         {nil, w1, codes.InvalidArgument, "date"},
	} {
		err := set(andrea, lara, c.d, c.w)
		if code(err) != c.code || status.Convert(err).Message() != c.msg {
			t.Errorf("%s: %v, want %s %s", name, err, c.code, c.msg)
		}
	}
	if err := set(andrea, "x", monday, w1); code(err) != codes.InvalidArgument {
		t.Errorf("a bad student: %v", err)
	}
	if err := set(andrea, key(), monday, w1); code(err) != codes.NotFound {
		t.Errorf("an unknown student: %v", err)
	}
	if _, err := s.svc.SetNotThere(andrea, &epochsv1.SetNotThereRequest{IdempotencyKey: "x", StudentId: lara, Date: monday, WindowId: w1}); code(err) != codes.InvalidArgument {
		t.Errorf("a bad key: %v", err)
	}
	if s.count(`SELECT count(*) FROM not_there_marks`) != before {
		t.Error("a refused mark was stored")
	}
	if _, err := s.svc.ListNotThere(andrea, &epochsv1.ListNotThereRequest{Date: date(2026, 12, 21)}); code(err) != codes.FailedPrecondition {
		t.Errorf("the marks of a date outside: %v", err)
	}
	if _, err := s.svc.ListNotThere(andrea, &epochsv1.ListNotThereRequest{}); code(err) != codes.InvalidArgument {
		t.Errorf("the marks of no date: %v", err)
	}
}

// A teacher marks the participants of her offerings and her coachees, also as a deputy, and nobody of another level (REQ-CUST-ACAD-035).
func TestNotThere_teachersOwnStudents(t *testing.T) {
	s := newSite(t)
	s.at(2026, 10, 6)
	noah, tim, small := s.student("Noah", "Stucki"), s.student("Tim", "Aebi"), s.student("Ben", "Aeschlimann")
	// The staff plan has Petra with the upper level; her one coachee in the primary school gets another coach.
	s.inPlan(s.id(`SELECT user_id::text FROM users WHERE last_name = 'Lang' AND first_name = 'Petra'`), "", "Orientierungsschule")
	s.exec(`UPDATE student_enrollments SET coach_user_id = (SELECT user_id FROM users WHERE last_name = 'Ryser') WHERE student_id = $1::uuid`, s.student("Emma", "Vogel"))
	s.enrol(s.offering("Mathematik: Prozentrechnen", 1, 4, 4), noah)
	s.at(2026, 11, 2)
	lukas, petra := s.user("Lukas", "Meier"), s.user("Petra", "Lang")
	w4, monday := s.window(1, 4), date(2026, 11, 2)
	mark := func(ctx context.Context, student string) error {
		_, err := s.svc.SetNotThere(ctx, &epochsv1.SetNotThereRequest{IdempotencyKey: key(), StudentId: student, Date: monday, WindowId: w4})
		return err
	}
	// Lukas teaches Noah's offering; Petra Lang is Noah's coach and not her teacher.
	for name, c := range map[string]struct {
		who     context.Context
		student string
		ok      bool
	}{"participant": {lukas, noah, true}, "coachee": {lukas, tim, true}, "coach": {petra, noah, true}, "of another level": {lukas, small, false}, "of her level": {petra, tim, true}, "of a level she does not work in": {petra, s.student("Ben", "Kaufmann"), false}} {
		if err := mark(c.who, c.student); (err == nil) != c.ok || (err != nil && code(err) != codes.PermissionDenied) {
			t.Errorf("%s: %v", name, err)
		}
	}
	// A deputy marks her coach's coachees for the days of the deputy period.
	s.exec(`INSERT INTO coach_deputies (coach_user_id, deputy_user_id, period, set_at) VALUES ($1::uuid, $2::uuid, daterange('2026-11-01', '2026-11-08'), $3)`,
		s.id(`SELECT user_id::text FROM users WHERE last_name = 'Lang' AND first_name = 'Petra'`), s.id(`SELECT user_id::text FROM users WHERE last_name = 'Hunziker'`), s.clock.Now())
	if err := mark(s.user("Simon", "Hunziker"), noah); err != nil {
		t.Errorf("a deputy marks the coachee of her coach: %v", err)
	}
	// The screen tells a teacher whom she may mark.
	got, err := s.svc.GetDaySheet(petra, &epochsv1.GetDaySheetRequest{Date: monday})
	if err != nil {
		t.Fatal(err)
	}
	for _, st := range got.Students {
		if want := strings.HasPrefix(st.ClassName, "OS "); st.CanMark != want {
			t.Errorf("Petra may mark %s of %s on the screen: %t", st.Name, st.ClassName, st.CanMark)
		}
	}
	office, err := s.svc.GetDaySheet(s.staff(authz.RoleSecretary), &epochsv1.GetDaySheetRequest{Date: monday})
	if err != nil {
		t.Fatal(err)
	}
	for _, st := range office.Students {
		if !st.CanMark {
			t.Errorf("the office may mark %s", st.Name)
		}
	}
	// A student who joins later is not on the sheet before she is enrolled.
	if err := mark(s.staff(authz.RoleSecretary), s.id(`INSERT INTO students (first_name, last_name, preferred_locale, created_at, updated_at) VALUES ('Zora', 'Neu', 'de-CH', $1, $1) RETURNING student_id::text`, s.clock.Now())); code(err) != codes.NotFound {
		t.Errorf("a student without an enrolment: %v", err)
	}
}

// inPlan enters where the staff plan has somebody on Tuesdays from 1 September on; no level is the whole site.
func (s *site) inPlan(userID, siteName, level string) {
	s.t.Helper()
	s.exec(`WITH m AS (INSERT INTO staff_members (user_id, updated_at) VALUES ($1::uuid, $4) ON CONFLICT (user_id) DO UPDATE SET updated_at = $4 RETURNING member_id),
		p AS (INSERT INTO staff_plans (member_id, valid_from) SELECT member_id, DATE '2026-09-01' FROM m ON CONFLICT DO NOTHING)
		INSERT INTO staff_plan_parts (member_id, valid_from, weekday, part, site_id, level_id)
		SELECT m.member_id, DATE '2026-09-01', 2, (SELECT coalesce(max(part), 0) + 1 FROM staff_plan_parts x WHERE x.member_id = m.member_id),
		       (SELECT site_id FROM sites WHERE name = $2), (SELECT level_id FROM school_levels WHERE name = $3) FROM m`, userID, siteName, level, s.clock.Now())
}

// UJ-17.S220 UJ-17.E224: a teacher marks every child of a site and a level where the staff plan has her on any weekday, and takes away whoever's mark there;
// the site alone or the level alone is not enough. Without an entry she marks the participants of her offerings and her coachees.
func TestNotThere_ownSiteAndLevel(t *testing.T) {
	s := newSite(t)
	s.at(2026, 10, 6)
	s.exec(`INSERT INTO sites (name) VALUES ('Spielhausen')`)
	s.exec(`UPDATE classes SET site_id = (SELECT site_id FROM sites)`)
	s.exec(`WITH l AS (INSERT INTO sites (name) VALUES ('Lernwil') RETURNING site_id) UPDATE classes SET site_id = (SELECT site_id FROM l) WHERE name IN ('5./6. Klasse', 'OS 8/9')`)
	tim, noah, ben, leo, sara := s.student("Tim", "Aebi"), s.student("Noah", "Stucki"), s.student("Ben", "Kaufmann"), s.student("Leo", "Keller"), s.student("Sara", "Ramadani")
	math := s.offering("Mathematik: Prozentrechnen", 1, 4, 4)
	s.enrol(math, noah)
	s.at(2026, 11, 2)
	id := func(last string) string {
		return s.id(`SELECT user_id::text FROM users WHERE last_name = $1 AND roles & $2 <> 0`, last, int32(authz.RoleTeacher))
	}
	monday, w1 := date(2026, 11, 2), s.window(1, 1)
	andrea := s.staff(authz.RoleSecretary)
	// may marks and takes away the mark of the office, and compares both with the switch of the screen.
	may := func(why, who, student string, want bool) {
		t.Helper()
		ctx := s.as(who)
		set := &epochsv1.SetNotThereRequest{IdempotencyKey: key(), StudentId: student, Date: monday, WindowId: w1}
		_, err := s.svc.SetNotThere(ctx, set)
		if (err == nil) != want || err != nil && (code(err) != codes.PermissionDenied || status.Convert(err).Message() != "student") {
			t.Errorf("%s: marking: %v", why, err)
		}
		set.IdempotencyKey = key()
		if _, err := s.svc.SetNotThere(andrea, set); err != nil {
			t.Fatal(err)
		}
		_, err = s.svc.ClearNotThere(ctx, &epochsv1.ClearNotThereRequest{IdempotencyKey: key(), StudentId: student, Date: monday, WindowId: w1})
		if (err == nil) != want || err != nil && code(err) != codes.PermissionDenied {
			t.Errorf("%s: taking away: %v", why, err)
		}
		left := map[bool]string{true: "0", false: "1"}[want]
		if n := s.count(`SELECT count(*) FROM not_there_marks`); n != left {
			t.Errorf("%s: %s marks remain", why, n)
		}
		s.exec(`DELETE FROM not_there_marks`)
		got, err := s.svc.GetDaySheet(ctx, &epochsv1.GetDaySheetRequest{Date: monday})
		if err != nil {
			t.Fatal(err)
		}
		for _, st := range got.Students {
			if st.StudentId == student && st.CanMark != want {
				t.Errorf("%s: the screen says %t", why, st.CanMark)
			}
		}
	}

	// Simon has the class OS 8/9 in Lernwil: without an entry the class gives him nothing, and his entry of a Tuesday holds for the Monday.
	simon, robin := id("Hunziker"), s.student("Robin", "Portmann")
	s.exec(`UPDATE student_enrollments SET coach_user_id = $1::uuid WHERE student_id = ANY($2::uuid[])`, id("Ammann"), []string{sara, robin})
	may("the class without an entry", simon, sara, false)
	s.inPlan(simon, "Lernwil", "Orientierungsschule")
	may("the staff plan", simon, sara, true)
	may("her level at another site", simon, tim, false)
	may("her site in another level", simon, ben, false)
	// Lukas works in the primary school of Spielhausen and in the upper level of Lernwil: not in the primary school of Lernwil.
	lukas := id("Meier")
	s.exec(`UPDATE student_enrollments SET coach_user_id = $1::uuid WHERE coach_user_id = $2::uuid`, id("Ammann"), lukas)
	s.inPlan(lukas, "Spielhausen", "Primarschule")
	s.inPlan(lukas, "Lernwil", "Orientierungsschule")
	may("one place of two", lukas, leo, true)
	may("the other place", lukas, robin, true)
	may("the site of the one with the level of the other", lukas, ben, false)
	// Without an entry: the participants of her offering and her coachees, also as a deputy, and nobody else of their site and level.
	alma := s.id(`INSERT INTO users (email, first_name, last_name, roles, status, preferred_locale, created_at, updated_at)
		VALUES ('neu@example.ch', 'Alma', 'Neu', $1, 'ACTIVE', 'de-CH', $2, $2) RETURNING user_id::text`, int32(authz.RoleTeacher), s.clock.Now())
	may("nobody of her own", alma, tim, false)
	s.exec(`INSERT INTO module_offering_teachers (offering_id, user_id) VALUES ($1::uuid, $2::uuid)`, math, alma)
	may("a participant", alma, noah, true)
	may("the level of her offering", alma, tim, false)
	s.exec(`INSERT INTO coach_deputies (coach_user_id, deputy_user_id, period, set_at) VALUES ($1::uuid, $2::uuid, daterange('2026-11-01', '2026-11-08'), $3)`, id("Ammann"), alma, s.clock.Now())
	may("a coach's deputy", alma, robin, true)
	s.exec(`DELETE FROM coach_deputies`)
	// An entry without a level is the whole site.
	s.inPlan(alma, "Lernwil", "")
	may("the whole site", alma, ben, true)
	may("another site than the entry's", alma, tim, false)
	// Her own child is no child of her level: she marks him where she teaches or coaches him, as before.
	petra := id("Lang")
	s.exec(`WITH g AS (INSERT INTO guardians (user_id, created_at, updated_at) VALUES ($1::uuid, $3, $3) RETURNING guardian_id)
		INSERT INTO student_guardians SELECT $2::uuid, guardian_id, true, true, false, false, false, false, '[2026-08-01,)' FROM g`, petra, tim, s.clock.Now())
	s.inPlan(petra, "Spielhausen", "Orientierungsschule")
	may("her level", petra, noah, true)
	may("her own child", petra, tim, false)
	// Whoever is no teacher any more marks nobody, and neither does the care.
	s.exec(`UPDATE users SET roles = $2 WHERE user_id = $1::uuid`, simon, int32(authz.RoleCareStaff))
	if _, err := s.svc.SetNotThere(s.as(simon), &epochsv1.SetNotThereRequest{IdempotencyKey: key(), StudentId: sara, Date: monday, WindowId: w1}); code(err) != codes.PermissionDenied {
		t.Errorf("no teacher any more: %v", err)
	}
}

// UJ-10.E50, UJ-17.E224: a child whom a pickup restriction keeps from the teacher gives her no place, however the child is hers, and after a move neither: for
// every child the server allows what the switch shows, so no answer tells where the child is.
func TestNotThere_keptChildGivesNoPlace(t *testing.T) {
	s := newSite(t)
	s.at(2026, 10, 6)
	s.exec(`INSERT INTO sites (name) VALUES ('Spielhausen')`)
	s.exec(`UPDATE classes SET site_id = (SELECT site_id FROM sites)`)
	s.exec(`WITH l AS (INSERT INTO sites (name) VALUES ('Lernwil') RETURNING site_id) UPDATE classes SET site_id = (SELECT site_id FROM l) WHERE name IN ('5./6. Klasse', 'OS 8/9')`)
	noah, tim, sara, ben := s.student("Noah", "Stucki"), s.student("Tim", "Aebi"), s.student("Sara", "Ramadani"), s.student("Ben", "Kaufmann")
	math := s.offering("Mathematik: Prozentrechnen", 1, 4, 4)
	s.enrol(math, noah)
	s.at(2026, 11, 2)
	monday, w1 := date(2026, 11, 2), s.window(1, 1)
	const rpc = "/schulkern.epochs.v1.DaySheetService/"
	for _, x := range []struct {
		name, kept string
		// planned is whether the staff plan has her at the child's place: then she marks the others there, the same before and after the move.
		planned bool
		hers    func(teacher string)
	}{
		{"Offering", noah, false, func(id string) {
			s.exec(`INSERT INTO module_offering_teachers (offering_id, user_id) VALUES ($1::uuid, $2::uuid)`, math, id)
		}},
		{"Plan", tim, true, func(id string) { s.inPlan(id, "Spielhausen", "Orientierungsschule") }},
		{"Coach", ben, false, func(id string) {
			s.exec(`UPDATE student_enrollments SET coach_user_id = $1::uuid WHERE student_id = $2::uuid`, id, ben)
		}},
	} {
		id := s.id(`INSERT INTO users (email, first_name, last_name, roles, status, preferred_locale, created_at, updated_at)
			VALUES ($1 || '@example.ch', 'Alma', $1, $2, 'ACTIVE', 'de-CH', $3, $3) RETURNING user_id::text`, x.name, int32(authz.RoleTeacher), s.clock.Now())
		x.hers(id)
		ctx := s.as(id)
		pool, guard := namedfx.Named(t, ctx, s.pool, s.clock, x.kept)
		svc := daysheet.NewService(pool, s.clock, slog.New(slog.DiscardHandler))
		// compare says how many children are free for her.
		compare := func(when string) int {
			t.Helper()
			get := &epochsv1.GetDaySheetRequest{Date: monday}
			sheet, err := svc.GetDaySheet(guard(ctx, rpc+"GetDaySheet", get), get)
			if err != nil {
				t.Fatal(err)
			}
			free, wrong := 0, 0
			for _, st := range sheet.Students {
				if st.StudentId == x.kept {
					t.Fatalf("%s, %s: the kept child is on the sheet", x.name, when)
				}
				set := &epochsv1.SetNotThereRequest{IdempotencyKey: key(), StudentId: st.StudentId, Date: monday, WindowId: w1}
				_, err := svc.SetNotThere(guard(ctx, rpc+"SetNotThere", set), set)
				if err != nil && code(err) != codes.PermissionDenied {
					t.Fatal(err)
				}
				if st.CanMark {
					free++
				}
				if st.CanMark != (err == nil) {
					wrong++
				}
			}
			if wrong > 0 || (free > 0) != x.planned {
				t.Errorf("%s, %s: of %d children %d switches say something else than the server, %d are free", x.name, when, len(sheet.Students), wrong, free)
			}
			s.exec(`DELETE FROM not_there_marks`)
			return free
		}
		before := compare("before the move")
		// To the class of another site and level.
		s.exec(`UPDATE student_enrollments e SET class_id = o.class_id, grade = o.grade FROM student_enrollments o
			WHERE e.student_id = $1::uuid AND e.active_period @> DATE '2026-11-02' AND o.student_id = $2::uuid AND o.active_period @> DATE '2026-11-02'`,
			x.kept, map[bool]string{true: sara, false: s.student("Leo", "Keller")}[x.kept != noah])
		if after := compare("after the move"); after != before {
			t.Errorf("%s: %d children free before the move of the kept one, %d after it", x.name, before, after)
		}
	}
}

// UJ-17.S64 UJ-17.S65: the screen lists the students of the grid by class and name with the offering of each window.
func TestGetDaySheet(t *testing.T) {
	s := newSite(t)
	s.at(2026, 10, 6)
	noah, tim := s.student("Noah", "Stucki"), s.student("Tim", "Aebi")
	math := s.offering("Mathematik: Prozentrechnen", 1, 4, 4)
	wood := s.offering("Holzwerkstatt III", 4, 0, 0, "13:45", "15:15")
	pending := s.offering("Theater", 1, 4, 5)
	s.enrol(math, noah)
	s.enrol(wood, tim)
	s.enrol(pending, tim)
	s.exec(`UPDATE enrolments SET status = 'PENDING', warnings = ARRAY['CLASH'] WHERE offering_id = $1::uuid`, pending)
	s.at(2026, 11, 2)
	andrea := s.staff(authz.RoleSecretary)

	got, err := s.svc.GetDaySheet(andrea, &epochsv1.GetDaySheetRequest{Date: date(2026, 11, 2)})
	if err != nil {
		t.Fatal(err)
	}
	if got.Epoch.Number != 2 || len(got.Epochs) < 3 || got.Weekday != 1 || len(got.Windows) != 5 || got.Date.Day != 2 || len(got.Grids) != 0 {
		t.Fatalf("the screen: epoch %d of %d, weekday %d, %d windows, %d grids", got.Epoch.Number, len(got.Epochs), got.Weekday, len(got.Windows), len(got.Grids))
	}
	if w := got.Windows[0]; w.Position != 1 || w.StartsAt != "08:30" || w.EndsAt != "09:30" || w.Fixed {
		t.Errorf("window 1: %v", w)
	}
	if len(got.Students) != 55 {
		t.Fatalf("%d students, want the 55 of the school", len(got.Students))
	}
	byName := map[string]*epochsv1.DaySheetStudent{}
	for i, st := range got.Students {
		byName[st.Name] = st
		if i > 0 && got.Students[i-1].ClassName > st.ClassName {
			t.Errorf("not ordered by class: %s before %s", got.Students[i-1].ClassName, st.ClassName)
		}
	}
	if c := byName["Noah Stucki"].Cells; len(c) != 1 || c[0].Title != "Mathematik: Prozentrechnen" || c[0].WindowId != got.Windows[3].Id {
		t.Errorf("Noah's cells: %v", c)
	}
	if c := byName["Tim Aebi"].Cells; len(c) != 0 {
		t.Errorf("Tim has no Monday offering that counts (pending, and Holzwerkstatt III is on Thursday): %v", c)
	}
	// Without a date the weekday is asked for, and no day shows.
	thu, err := s.svc.GetDaySheet(andrea, &epochsv1.GetDaySheetRequest{EpochId: got.Epoch.Id, Weekday: 4})
	if err != nil || thu.Date != nil || thu.Weekday != 4 {
		t.Fatalf("Thursday: %v %v", thu, err)
	}
	var cells []*epochsv1.DaySheetCell
	for _, st := range thu.Students {
		if st.Name == "Tim Aebi" {
			cells = st.Cells
		}
	}
	if len(cells) != 2 || cells[0].Times != "13:45–15:15" || cells[0].WindowId != thu.Windows[3].Id || cells[1].WindowId != thu.Windows[4].Id {
		t.Errorf("Tim's own-time offering stands in both windows with its real times: %v", cells)
	}
	// Today decides without a date and without a weekday: Monday 2026-11-02.
	if today, err := s.svc.GetDaySheet(andrea, &epochsv1.GetDaySheetRequest{}); err != nil || today.Weekday != 1 || today.Epoch.Number != 2 {
		t.Errorf("today: %v %v", today, err)
	}
	s.at(2026, 11, 7)
	if sat, err := s.svc.GetDaySheet(andrea, &epochsv1.GetDaySheetRequest{}); err != nil || sat.Weekday != 1 {
		t.Errorf("a Saturday shows Monday: %v %v", sat, err)
	}
	s.at(2026, 11, 2)

	for name, c := range map[string]struct {
		req  *epochsv1.GetDaySheetRequest
		code codes.Code
		msg  string
	}{
		"a bad epoch":   {&epochsv1.GetDaySheetRequest{EpochId: "x"}, codes.InvalidArgument, "epoch_id"},
		"no such epoch": {&epochsv1.GetDaySheetRequest{EpochId: key()}, codes.NotFound, "epoch"},
		"a bad grid":    {&epochsv1.GetDaySheetRequest{GridId: "x"}, codes.InvalidArgument, "grid_id"},
		"no such grid":  {&epochsv1.GetDaySheetRequest{GridId: key()}, codes.NotFound, "grid"},
		"a bad weekday": {&epochsv1.GetDaySheetRequest{Weekday: 6}, codes.InvalidArgument, "weekday"},
		"a bad date":    {&epochsv1.GetDaySheetRequest{Date: date(2026, 13, 1)}, codes.InvalidArgument, "date"},
		"outside":       {&epochsv1.GetDaySheetRequest{Date: date(2026, 12, 21)}, codes.FailedPrecondition, "outside_epoch"},
		"a weekend":     {&epochsv1.GetDaySheetRequest{Date: date(2026, 11, 8)}, codes.FailedPrecondition, "weekend"},
		"another epoch": {&epochsv1.GetDaySheetRequest{EpochId: s.id(`SELECT epoch_id::text FROM epochs WHERE number = 3`), Date: date(2026, 11, 2)}, codes.FailedPrecondition, "other_epoch"},
		"the other one": {&epochsv1.GetDaySheetRequest{EpochId: key(), Date: date(2026, 11, 2)}, codes.NotFound, "epoch"},
	} {
		if _, err := s.svc.GetDaySheet(andrea, c.req); code(err) != c.code || status.Convert(err).Message() != c.msg {
			t.Errorf("%s: %v, want %s %s", name, err, c.code, c.msg)
		}
	}
}

// UJ-17.S65 UJ-17.E34: the PDF holds the people of the weekday and the marks of the date; a date without marks shows none.
func TestGetDaySheetPdf(t *testing.T) {
	s := newSite(t)
	s.at(2026, 10, 6)
	lara, noah := s.student("Lara", "Wenger"), s.student("Noah", "Stucki")
	math := s.offering("Mathematik: Prozentrechnen", 1, 4, 4)
	wood := s.offering("Holzwerkstatt III", 4, 0, 0, "13:45", "15:15")
	s.enrol(math, noah)
	s.enrol(wood, lara)
	s.exec(`UPDATE enrolments SET trial = true WHERE offering_id = $1::uuid`, wood)
	s.at(2026, 11, 2)
	andrea := s.staff(authz.RoleSecretary)
	if _, err := s.svc.SetNotThere(andrea, &epochsv1.SetNotThereRequest{IdempotencyKey: key(), StudentId: lara, Date: date(2026, 11, 2), WindowId: s.window(1, 1)}); err != nil {
		t.Fatal(err)
	}
	pdf := func(ctx context.Context, req *epochsv1.GetDaySheetPdfRequest) ([]byte, *epochsv1.ExportFile) {
		t.Helper()
		got, err := s.svc.GetDaySheetPdf(ctx, req)
		if err != nil {
			t.Fatal(err)
		}
		return got.File.Data, got.File
	}
	doc, f := pdf(andrea, &epochsv1.GetDaySheetPdfRequest{Date: date(2026, 11, 2)})
	lines := text(doc)
	for _, want := range []string{"Tagblatt · Montag 02.11.2026 · Epoche 2", "W1", "08:30–09:30", "W5", "14:45–15:45", "Notizen", "Lara Wenger", "nicht da", "Prozentrechnen", "Lehrperson", "Lukas Meier"} {
		if !has(lines, want) {
			t.Errorf("the sheet lacks %q", want)
		}
	}
	if f.FileName != "tagblatt-epoche-2-mo-2026-11-02.pdf" || f.ContentType != "application/pdf" || f.Rows != 56 || !bytes.Contains(doc, []byte("/MediaBox [0 0 595.28 841.89]")) {
		t.Errorf("the file: %v", f)
	}
	// Without a date there is no mark.
	doc, f = pdf(andrea, &epochsv1.GetDaySheetPdfRequest{Weekday: 1, EpochId: f.GetFileName()[:0]})
	if lines := text(doc); has(lines, "nicht da") || !has(lines, "Tagblatt · Montag · Epoche 2") || f.FileName != "tagblatt-epoche-2-mo.pdf" {
		t.Errorf("a sheet without a date: %v", f.FileName)
	}
	// Thursday: the offering with an own time, Lara's trial.
	doc, _ = pdf(s.user("Lukas", "Meier"), &epochsv1.GetDaySheetPdfRequest{Date: date(2026, 11, 5)})
	lines = text(doc)
	if n := strings.Count(strings.Join(lines, "\n"), "13:45–15:15"); n != 4 || !has(lines, "Schnuppern") {
		t.Errorf("Thursday: own time %d times, trial %v", n, has(lines, "Schnuppern"))
	}
	// A language of the reader.
	s.exec(`UPDATE users SET preferred_locale = 'en' WHERE roles & $1 <> 0`, int32(authz.RoleSecretary))
	doc, _ = pdf(andrea, &epochsv1.GetDaySheetPdfRequest{Date: date(2026, 11, 2)})
	if lines := text(doc); !has(lines, "Day sheet · Monday 02.11.2026 · Epoch 2") || !has(lines, "not there") {
		t.Errorf("English: %v", lines[:6])
	}

	for name, c := range map[string]struct {
		req  *epochsv1.GetDaySheetPdfRequest
		code codes.Code
		msg  string
	}{
		"no weekday":   {&epochsv1.GetDaySheetPdfRequest{Weekday: 9}, codes.InvalidArgument, "weekday"},
		"outside":      {&epochsv1.GetDaySheetPdfRequest{Date: date(2026, 12, 21)}, codes.FailedPrecondition, "outside_epoch"},
		"another grid": {&epochsv1.GetDaySheetPdfRequest{Weekday: 1, GridId: key()}, codes.NotFound, "grid"},
	} {
		if _, err := s.svc.GetDaySheetPdf(andrea, c.req); code(err) != c.code || status.Convert(err).Message() != c.msg {
			t.Errorf("%s: %v, want %s %s", name, err, c.code, c.msg)
		}
	}
	defer daysheet.SetMaxFile(100)()
	if _, err := s.svc.GetDaySheetPdf(andrea, &epochsv1.GetDaySheetPdfRequest{Weekday: 1}); code(err) != codes.FailedPrecondition || status.Convert(err).Message() != "too_large" {
		t.Errorf("a file over the limit: %v", err)
	}
}

// A school without a school year for today has no epoch to show: the screen is empty and the PDF is not found.
func TestDaySheet_noEpoch(t *testing.T) {
	s := newSite(t)
	s.exec(`DELETE FROM not_there_marks`)
	s.at(2035, 3, 1)
	andrea := s.staff(authz.RoleSecretary)
	got, err := s.svc.GetDaySheet(andrea, &epochsv1.GetDaySheetRequest{})
	if err != nil || got.Epoch != nil || len(got.Students) != 0 {
		t.Errorf("the screen: %v %v", got, err)
	}
	if _, err := s.svc.GetDaySheetPdf(andrea, &epochsv1.GetDaySheetPdfRequest{Weekday: 1}); code(err) != codes.NotFound {
		t.Errorf("the PDF: %v", err)
	}
}

// A school with a grid of its own for a level: the office chooses the grid, and every person is on the sheet of her own grid. An
// offering of another grid stands where its real times overlap, with those times; the colour of an Art wins over the subject's.
func TestDaySheet_twoGrids(t *testing.T) {
	s := newSite(t)
	s.at(2026, 10, 6)
	grid := s.id(`INSERT INTO time_grids (name, level_id) VALUES ('Orientierungsstufe', (SELECT level_id FROM school_levels WHERE grade_from = 9)) RETURNING time_grid_id::text`)
	for i, w := range [][2]string{{"08:00", "09:15"}, {"09:30", "11:00"}} {
		s.exec(`INSERT INTO time_windows (grid_id, weekday, position, starts_at, ends_at, kind) VALUES ($1::uuid, 1, $2, $3, $4, 'MODULE')`, grid, i+1, w[0], w[1])
	}
	s.exec(`INSERT INTO offering_types (grid_id, kind, label, colour, position) VALUES ($1::uuid, 'GUIDED', NULL, 7, 0)`, grid)
	admin := s.staff(authz.RoleSchoolAdmin)
	made, err := s.off.CreateOffering(admin, &epochsv1.CreateOfferingRequest{IdempotencyKey: key(),
		TeacherId: s.id(`SELECT owner_user_id::text FROM modules WHERE title = 'Zeichnen'`), ModuleId: s.id(`SELECT module_id::text FROM modules WHERE title = 'Zeichnen'`),
		Fields: &epochsv1.OfferingFields{EpochId: s.id(`SELECT epoch_id::text FROM epochs WHERE number = 2`), Weekday: 1, FirstWindow: 1, LastWindow: 1, GridId: grid}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.off.ReleaseOffering(admin, &epochsv1.ReleaseOfferingRequest{IdempotencyKey: key(), OfferingId: made.Offering.Id, OverrideReason: "test"}); err != nil {
		t.Fatal(err)
	}
	lara, ben := s.student("Lara", "Wenger"), s.student("Ben", "Kaufmann")
	// Ben of the default grid has the offering of the other grid unlocked and holds a place in it.
	s.exec(`INSERT INTO student_grid_unlocks (student_id, grid_id, academic_year_id, unlocked_at) VALUES ($1::uuid, $2::uuid, (SELECT academic_year_id FROM epochs WHERE number = 2), $3)`, ben, grid, s.clock.Now())
	s.enrol(made.Offering.Id, lara, ben)
	s.at(2026, 11, 2)
	andrea := s.staff(authz.RoleSecretary)

	// The default grid holds the students of the other levels, the new one the Orientierungsstufe.
	def, err := s.svc.GetDaySheet(andrea, &epochsv1.GetDaySheetRequest{Date: date(2026, 11, 2)})
	if err != nil || len(def.Grids) != 2 || def.Grids[0].Name != "Standardraster" || def.GridId != def.Grids[0].Id {
		t.Fatalf("the default grid: %v %v", def.GetGrids(), err)
	}
	other, err := s.svc.GetDaySheet(andrea, &epochsv1.GetDaySheetRequest{Date: date(2026, 11, 2), GridId: grid})
	if err != nil || len(other.Windows) != 2 || len(other.Students) == 0 || len(other.Students)+len(def.Students) != 55 {
		t.Fatalf("the grid: %d windows, %d + %d students: %v", len(other.GetWindows()), len(other.GetStudents()), len(def.Students), err)
	}
	// Who names no grid gets her own: the one she teaches in. The answer does not depend on her role.
	owner := s.as(s.id(`SELECT owner_user_id::text FROM modules WHERE title = 'Zeichnen'`))
	if own, err := s.svc.GetDaySheet(owner, &epochsv1.GetDaySheetRequest{Date: date(2026, 11, 2)}); err != nil || own.GridId != grid {
		t.Errorf("the grid of who teaches in the new one: %s, %v", own.GetGridId(), err)
	}
	// A default grid nobody stands in is not what the page opens on.
	s.exec(`INSERT INTO time_grids (name, level_id) SELECT 'Raster ' || level_id, level_id FROM school_levels WHERE grade_from <> 9 AND level_id NOT IN (SELECT level_id FROM time_grids WHERE level_id IS NOT NULL)`)
	if full, err := s.svc.GetDaySheet(andrea, &epochsv1.GetDaySheetRequest{Date: date(2026, 11, 2)}); err != nil || full.GridId == def.GridId || len(full.Students) == 0 {
		t.Errorf("with an empty default grid: %s with %d students, %v", full.GetGridId(), len(full.GetStudents()), err)
	}
	s.exec(`DELETE FROM time_grids WHERE name LIKE 'Raster %'`)
	cellsOf := func(list *epochsv1.GetDaySheetResponse, student string) []*epochsv1.DaySheetCell {
		for _, st := range list.Students {
			if st.StudentId == student {
				return st.Cells
			}
		}
		return nil
	}
	// Her own grid: the Art's colour, also without a label of its own, no times.
	if c := cellsOf(other, lara); len(c) != 1 || c[0].Title != "Zeichnen" || c[0].Colour != 7 || c[0].Times != "" || c[0].WindowId != other.Windows[0].Id {
		t.Errorf("Lara: %v", c)
	}
	// Ben of the default grid: the offering of the other grid by its real times, in the window of his grid that they overlap.
	if c := cellsOf(def, ben); len(c) != 1 || c[0].Times != "08:00–09:15" || c[0].WindowId != def.Windows[0].Id || c[0].Colour != 7 {
		t.Errorf("Ben: %v", c)
	}
	for _, st := range def.Students {
		if st.StudentId == lara {
			t.Error("Lara is on the sheet of the default grid")
		}
	}
	// The PDF names the grid and holds Ruth Ammann, who teaches an offering of the grid, and not Lukas Meier of the default grid.
	doc, err := s.svc.GetDaySheetPdf(andrea, &epochsv1.GetDaySheetPdfRequest{Date: date(2026, 11, 2), GridId: grid})
	if err != nil {
		t.Fatal(err)
	}
	lines := text(doc.File.Data)
	if !has(lines, "Zeitraster") || !has(lines, "Orientierungsstufe") || !has(lines, "Ruth Ammann") || has(lines, "Lukas Meier") || !has(lines, "08:00–09:15") {
		t.Errorf("the sheet of the grid: %v", lines[:12])
	}
}

// The reads answer INTERNAL when the database fails at any call, and nothing else.
func TestReads_databaseFails(t *testing.T) {
	s := newSite(t)
	s.at(2026, 10, 6)
	s.enrol(s.offering("Mathematik: Prozentrechnen", 1, 4, 4), s.student("Noah", "Stucki"))
	s.at(2026, 11, 2)
	lukas := s.user("Lukas", "Meier")
	calls := map[string]func() error{
		"screen": func() error {
			_, err := s.svc.GetDaySheet(lukas, &epochsv1.GetDaySheetRequest{EpochId: s.id(`SELECT epoch_id::text FROM epochs WHERE number = 2`), Date: date(2026, 11, 2)})
			return err
		},
		"screen without a date": func() error {
			_, err := s.svc.GetDaySheet(lukas, &epochsv1.GetDaySheetRequest{})
			return err
		},
		"pdf": func() error {
			_, err := s.svc.GetDaySheetPdf(lukas, &epochsv1.GetDaySheetPdfRequest{Date: date(2026, 11, 2)})
			return err
		},
		"check-ins": func() error {
			return second(s.svc.ListModuleCheckIns(lukas, &epochsv1.ListModuleCheckInsRequest{Date: date(2026, 11, 2)}))
		},
		"marks": func() error {
			_, err := s.svc.ListNotThere(lukas, &epochsv1.ListNotThereRequest{Date: date(2026, 11, 2)})
			return err
		},
	}
	for name, call := range calls {
		for n := 1; ; n++ {
			restore := s.svc.FailAt(n)
			err := call()
			restore()
			if err == nil {
				if n < 3 {
					t.Errorf("%s: only %d calls of the database", name, n-1)
				}
				break
			}
			if code(err) != codes.Internal {
				t.Fatalf("%s: the call %d failed with %v, want INTERNAL", name, n, err)
			}
		}
	}
}

// Setting and removing the same mark at the same moment never panics and never answers anything but the mark or a clean
// refusal; what remains is the last write (the race detector watches the service).
func TestNotThere_setAndClearAtTheSameTime(t *testing.T) {
	s := newSite(t)
	s.at(2026, 11, 2)
	andrea := s.staff(authz.RoleSecretary)
	lara, monday, w1 := s.student("Lara", "Wenger"), date(2026, 11, 2), s.window(1, 1)
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(2)
		go func() {
			defer wg.Done()
			got, err := s.svc.SetNotThere(andrea, &epochsv1.SetNotThereRequest{IdempotencyKey: key(), StudentId: lara, Date: monday, WindowId: w1})
			if err == nil && got.GetMark().GetStudentId() != lara {
				t.Errorf("the answer is not the mark: %v", got)
			}
			if err != nil && code(err) != codes.Aborted {
				t.Errorf("set: %v", err)
			}
		}()
		go func() {
			defer wg.Done()
			if _, err := s.svc.ClearNotThere(andrea, &epochsv1.ClearNotThereRequest{IdempotencyKey: key(), StudentId: lara, Date: monday, WindowId: w1}); err != nil {
				t.Errorf("clear: %v", err)
			}
		}()
	}
	wg.Wait()
	if _, err := s.svc.ClearNotThere(andrea, &epochsv1.ClearNotThereRequest{IdempotencyKey: key(), StudentId: lara, Date: monday, WindowId: w1}); err != nil {
		t.Fatal(err)
	}
	if n := s.count(`SELECT count(*) FROM not_there_marks`); n != "0" {
		t.Errorf("%s marks remain after the last removal", n)
	}
}

// UJ-17.S220: two teachers of the level mark the same child in the same window at the same moment: no error, one mark, one event.
func TestNotThere_twoTeachersAtTheSameTime(t *testing.T) {
	s := newSite(t)
	s.at(2026, 11, 2)
	tim, monday := s.student("Tim", "Aebi"), date(2026, 11, 2)
	for _, last := range []string{"Lang", "Hunziker"} {
		s.inPlan(s.id(`SELECT user_id::text FROM users WHERE last_name = $1 AND roles & $2 <> 0`, last, int32(authz.RoleTeacher)), "", "Orientierungsschule")
	}
	for i, w := range []string{s.window(1, 1), s.window(1, 2), s.window(1, 3)} {
		var wg sync.WaitGroup
		start, by := make(chan struct{}), [2]string{}
		for n, who := range []context.Context{s.user("Petra", "Lang"), s.user("Simon", "Hunziker")} {
			wg.Go(func() {
				<-start
				got, err := s.svc.SetNotThere(who, &epochsv1.SetNotThereRequest{IdempotencyKey: key(), StudentId: tim, Date: monday, WindowId: w})
				if err != nil {
					t.Errorf("marking at the same moment: %v", err)
				}
				by[n] = got.GetMark().GetMarkedByName()
			})
		}
		close(start)
		wg.Wait()
		if by[0] == "" || by[0] != by[1] {
			t.Errorf("the answers name %q", by)
		}
		if n := s.count(`SELECT count(*) FROM not_there_marks`); n != strconv.Itoa(i+1) {
			t.Errorf("%s marks, want %d", n, i+1)
		}
		if n := s.count(`SELECT count(*) FROM domain_events WHERE type = $1`, daysheet.EventType); n != strconv.Itoa(i+1) {
			t.Errorf("%s events, want %d", n, i+1)
		}
	}
}

// UJ-17.S65: the cell holds the title and the group of the offering; a teacher without a relation learns nothing about a student
// (UJ-17.E32); a window of another time grid takes no mark of a student.
func TestDaySheet_groupAndProbes(t *testing.T) {
	s := newSite(t)
	s.at(2026, 10, 6)
	noah := s.student("Noah", "Stucki")
	math := s.offering("Mathematik: Prozentrechnen", 1, 4, 4)
	s.exec(`UPDATE module_offerings SET group_label = 'G1' WHERE offering_id = $1::uuid`, math)
	s.enrol(math, noah)
	s.at(2026, 11, 2)
	andrea := s.staff(authz.RoleSecretary)
	doc, err := s.svc.GetDaySheetPdf(andrea, &epochsv1.GetDaySheetPdfRequest{Date: date(2026, 11, 2)})
	if err != nil || !strings.Contains(strings.Join(text(doc.File.Data), " "), "Prozentrechnen · G1") {
		t.Errorf("the group is not in the cell: %v", err)
	}
	// A teacher without a relation gets PERMISSION_DENIED for a student who is not enrolled that day, as for an enrolled one.
	gone := s.id(`INSERT INTO students (first_name, last_name, preferred_locale, created_at, updated_at) VALUES ('Zora', 'Neu', 'de-CH', $1, $1) RETURNING student_id::text`, s.clock.Now())
	simon := s.user("Simon", "Hunziker")
	for _, student := range []string{gone, s.student("Ben", "Kaufmann"), key()} {
		_, err := s.svc.SetNotThere(simon, &epochsv1.SetNotThereRequest{IdempotencyKey: key(), StudentId: student, Date: date(2026, 11, 2), WindowId: s.window(1, 1)})
		if code(err) != codes.PermissionDenied {
			t.Errorf("a teacher without a relation: %v", err)
		}
	}
	// A window of another grid is refused.
	grid := s.id(`INSERT INTO time_grids (name, level_id) VALUES ('Orientierungsstufe', (SELECT level_id FROM school_levels WHERE grade_from = 9)) RETURNING time_grid_id::text`)
	other := s.id(`INSERT INTO time_windows (grid_id, weekday, position, starts_at, ends_at, kind) VALUES ($1::uuid, 1, 1, '08:00', '09:15', 'MODULE') RETURNING time_window_id::text`, grid)
	lara := s.student("Lara", "Wenger")
	if _, err := s.svc.SetNotThere(andrea, &epochsv1.SetNotThereRequest{IdempotencyKey: key(), StudentId: s.student("Ben", "Kaufmann"), Date: date(2026, 11, 2), WindowId: other}); code(err) != codes.FailedPrecondition || status.Convert(err).Message() != "window_grid" {
		t.Errorf("a window of another grid: %v", err)
	}
	if _, err := s.svc.SetNotThere(andrea, &epochsv1.SetNotThereRequest{IdempotencyKey: key(), StudentId: lara, Date: date(2026, 11, 2), WindowId: other}); err != nil {
		t.Errorf("a window of her own grid: %v", err)
	}
}

// Slice 6A.1: core asks whom a teacher teaches on a day: the students confirmed in her offering of the epoch that holds the day, a trial included, never
// one who is only waiting, and nobody in another epoch.
func TestTeaching(t *testing.T) {
	s := newSite(t)
	s.at(2026, 10, 6)
	noah, tim := s.student("Noah", "Stucki"), s.student("Tim", "Aebi")
	s.enrol(s.offering("Mathematik: Prozentrechnen", 1, 4, 4), noah)
	owner := s.id(`SELECT owner_user_id::text FROM modules WHERE title = 'Mathematik: Prozentrechnen'`)
	petra := s.id(`SELECT user_id::text FROM users WHERE last_name = 'Lang' AND first_name = 'Petra'`)
	in, before := time.Date(2026, 11, 2, 8, 0, 0, 0, clock.Zurich), time.Date(2026, 8, 24, 8, 0, 0, 0, clock.Zurich)
	teaches := func(day time.Time, user, student string) bool {
		t.Helper()
		ok, err := (daysheet.Teaching{}).Teaches(context.Background(), s.pool, day, user, student)
		if err != nil {
			t.Fatal(err)
		}
		return ok
	}
	for name, c := range map[string]struct {
		day           time.Time
		user, student string
		want          bool
	}{
		"her student": {in, owner, noah, true}, "another epoch": {before, owner, noah, false}, "not in her offering": {in, owner, tim, false}, "not her offering": {in, petra, noah, false},
	} {
		if got := teaches(c.day, c.user, c.student); got != c.want {
			t.Errorf("%s: %t", name, got)
		}
	}
	// All of hers at once, with since when and who entered them: the first day of the epoch, else the day of the entry.
	taught := func(day time.Time, user string) string {
		t.Helper()
		list, err := (daysheet.Teaching{}).Taught(context.Background(), s.pool, day, user)
		if err != nil {
			t.Fatal(err)
		}
		x, ok := list[noah]
		if len(list) == 0 {
			return "nobody"
		}
		return fmt.Sprintf("%d %t %s %t", len(list), ok, x.Since.Format(time.DateOnly), x.EnteredBy == owner)
	}
	first := s.id(`SELECT lower(active_period)::text FROM epochs WHERE active_period @> '2026-11-02'::date`)
	s.exec(`UPDATE enrolments SET entered_by = NULL, created_at = '2026-10-06', updated_at = '2026-10-30 12:00+01' WHERE status = 'CONFIRMED'`)
	if got := taught(in, owner); got != "1 true "+first+" false" {
		t.Errorf("before the epoch, by her family: %s", got)
	}
	s.exec(`UPDATE enrolments SET entered_by = $1::uuid WHERE status = 'CONFIRMED'`, owner)
	if got := taught(in, owner); got != "1 true 2026-10-30 true" {
		t.Errorf("by the teacher herself, in the epoch: %s", got)
	}
	if got := taught(before, owner) + ", " + taught(in, petra); got != "nobody, nobody" {
		t.Errorf("another epoch, another teacher: %s", got)
	}
	s.exec(`UPDATE enrolments SET trial = true WHERE status = 'CONFIRMED'`)
	if !teaches(in, owner, noah) {
		t.Error("a trial counts")
	}
	s.exec(`UPDATE enrolments SET trial = false, status = 'WAITLISTED' WHERE status = 'CONFIRMED'`)
	if teaches(in, owner, noah) {
		t.Error("a student on the waiting list is not taught")
	}
	gone, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := (daysheet.Teaching{}).Teaches(gone, s.pool, in, owner, noah); err == nil {
		t.Error("an answer without a database")
	}
	if _, err := (daysheet.Teaching{}).Taught(gone, s.pool, in, owner); err == nil {
		t.Error("a list without a database")
	}
}

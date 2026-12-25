package onsite_test

import (
	"context"
	"io"
	"log/slog"
	"slices"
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
	"github.com/helios57/schulkern/backend/internal/core/audit"
	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/events"
	"github.com/helios57/schulkern/backend/internal/core/notify"
	"github.com/helios57/schulkern/backend/internal/core/onsite"
	"github.com/helios57/schulkern/backend/internal/core/presence"
	"github.com/helios57/schulkern/backend/internal/core/session"
	"github.com/helios57/schulkern/backend/internal/core/settings"
	commonv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/common/v1"
	corev1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/core/v1"
	"github.com/helios57/schulkern/backend/internal/testfx"
)

// The staff plan of slice 7B.2 against a clone of the fixtures: Monday 11 January 2027, 08:00, with the sites Lernwil and Spielhausen.
const (
	am  = corev1.DayPart_DAY_PART_MORNING
	mid = corev1.DayPart_DAY_PART_MIDDAY
	pm  = corev1.DayPart_DAY_PART_AFTERNOON
)

type site struct {
	t                    *testing.T
	pool                 *pgxpool.Pool
	clock                *clocktest.FakeClock
	svc                  *onsite.Service
	lernwil, spielhausen string
	primary              string // the level Primarschule
}

func newSite(t *testing.T) *site {
	t.Helper()
	pool := testfx.NewPool(t)
	clk := clocktest.NewFakeClock(time.Date(2027, 1, 11, 8, 0, 0, 0, clock.Zurich))
	s := &site{t: t, pool: pool, clock: clk, svc: onsite.NewService(pool, clk, slog.New(slog.NewTextHandler(io.Discard, nil)), nil)}
	s.lernwil = s.text(`INSERT INTO sites (name) VALUES ('Lernwil') RETURNING site_id::text`)
	s.spielhausen = s.text(`INSERT INTO sites (name) VALUES ('Spielhausen') RETURNING site_id::text`)
	s.primary = s.text(`SELECT level_id::text FROM school_levels WHERE name = 'Primarschule'`)
	return s
}

func (s *site) text(sql string, args ...any) string {
	s.t.Helper()
	var v string
	if err := s.pool.QueryRow(context.Background(), sql, args...).Scan(&v); err != nil {
		s.t.Fatalf("%s: %v", sql, err)
	}
	return v
}

func (s *site) exec(sql string, args ...any) {
	s.t.Helper()
	if _, err := s.pool.Exec(context.Background(), sql, args...); err != nil {
		s.t.Fatalf("%s: %v", sql, err)
	}
}

func (s *site) user(name string) string {
	s.t.Helper()
	return s.text(`SELECT user_id::text FROM users WHERE first_name || ' ' || last_name = $1`, name)
}

func (s *site) as(name string) context.Context {
	s.t.Helper()
	id := s.user(name)
	roles, _ := strconv.Atoi(s.text(`SELECT roles::text FROM users WHERE user_id = $1::uuid`, id))
	return session.WithPrincipal(context.Background(), session.Principal{UserID: id, SessionID: "s", Roles: authz.Role(roles)})
}

func key() string { return uuid.New().String() }

func on(m, d int) *commonv1.LocalDate {
	return &commonv1.LocalDate{Year: 2027, Month: int32(m), Day: int32(d)}
}

func want(t *testing.T, err error, code codes.Code, message string) {
	t.Helper()
	if status.Code(err) != code || status.Convert(err).Message() != message {
		t.Errorf("%v, want %s %q", err, code, message)
	}
}

// slots writes "1 am mid, 2 pm" at a site and level.
func slots(site, level, text string) []*corev1.StaffSlot {
	var out []*corev1.StaffSlot
	for _, day := range strings.Split(text, ", ") {
		f := strings.Fields(day)
		if len(f) == 0 {
			continue
		}
		weekday, _ := strconv.Atoi(f[0])
		for _, part := range f[1:] {
			out = append(out, &corev1.StaffSlot{Weekday: int32(weekday), Part: map[string]corev1.DayPart{"am": am, "mid": mid, "pm": pm}[part], SiteId: site, LevelId: level})
		}
	}
	return out
}

func (s *site) plan(name string, version int64, from *commonv1.LocalDate, week []*corev1.StaffSlot) (int64, error) {
	out, err := s.svc.SaveStaffPlan(s.as("Andrea Brunner"), &corev1.SaveStaffPlanRequest{IdempotencyKey: key(), PersonId: s.user(name), ExpectedVersion: version, From: from, Slots: week})
	return out.GetVersion(), err
}

func (s *site) mustPlan(name string, version int64, from *commonv1.LocalDate, week []*corev1.StaffSlot) int64 {
	s.t.Helper()
	v, err := s.plan(name, version, from, week)
	if err != nil {
		s.t.Fatal(err)
	}
	return v
}

// week is what the office sees of a person from a Monday on: "Mo am@Lernwil/Primarschule, Tu -pm" (- away, * differs, ! not there).
func (s *site) week(name string, monday *commonv1.LocalDate) string {
	s.t.Helper()
	got, err := s.svc.ListStaffPlans(s.as("Andrea Brunner"), &corev1.ListStaffPlansRequest{Week: monday})
	if err != nil {
		s.t.Fatal(err)
	}
	for _, w := range got.Weeks {
		if w.Person.FirstName+" "+w.Person.LastName == name {
			return s.shown(w)
		}
	}
	return "no plan"
}

func (s *site) shown(w *corev1.StaffWeek) string {
	names := map[string]string{s.lernwil: "Lernwil", s.spielhausen: "Spielhausen", s.primary: "/Primarschule", "": ""}
	var out []string
	for _, p := range w.Presences {
		text := strconv.Itoa(int(p.Day.Day)) + map[corev1.DayPart]string{am: " am", mid: " mid", pm: " pm"}[p.Part]
		switch {
		case p.Away:
			text += " away"
		case p.There:
			text += "@" + names[p.SiteId] + names[p.LevelId]
		default:
			text += " none"
		}
		if p.Differs {
			text += "*"
		}
		out = append(out, text)
	}
	return strings.Join(out, ", ")
}

func (s *site) told(kind string) string {
	s.t.Helper()
	return s.text(`SELECT coalesce(string_agg(u.first_name || ' ' || u.last_name, ', ' ORDER BY u.first_name), '') FROM notifications n JOIN users u USING (user_id) WHERE n.kind = $1`, kind)
}

// The week of a person holds from its day until the next one; a plan from a day on replaces what was planned later, never a day before it; the
// table names who has none (REQ-CUST-GOV-055, UJ-09.S80).
func TestStaffPlan(t *testing.T) {
	s := newSite(t)
	office := s.as("Andrea Brunner")
	list := func(monday *commonv1.LocalDate) *corev1.ListStaffPlansResponse {
		t.Helper()
		out, err := s.svc.ListStaffPlans(office, &corev1.ListStaffPlansRequest{Week: monday})
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	without := func(name string) bool {
		return slices.ContainsFunc(list(on(1, 11)).WithoutPlan, func(p *corev1.StaffPerson) bool { return p.FirstName+" "+p.LastName == name })
	}
	if len(list(on(1, 11)).Weeks) != 0 || !without("Petra Lang") {
		t.Fatal("somebody has a plan before any was entered, or Petra is missing among those without one")
	}
	v := s.mustPlan("Petra Lang", 0, on(1, 11), slots(s.lernwil, s.primary, "1 am mid, 2 am pm"))
	if got := s.week("Petra Lang", on(1, 11)); got != "11 am@Lernwil/Primarschule, 11 mid@Lernwil/Primarschule, 12 am@Lernwil/Primarschule, 12 pm@Lernwil/Primarschule" {
		t.Errorf("the first week: %s", got)
	}
	if without("Petra Lang") || s.told(notify.KindStaffPlan) != "Petra Lang" {
		t.Errorf("without a plan: %v, told: %s", without("Petra Lang"), s.told(notify.KindStaffPlan))
	}
	v = s.mustPlan("Petra Lang", v, on(2, 1), slots(s.spielhausen, "", "3 am"))
	if a, b := s.week("Petra Lang", on(1, 25)), s.week("Petra Lang", on(2, 1)); !strings.HasPrefix(a, "25 am@Lernwil") || b != "3 am@Spielhausen" {
		t.Errorf("before and after 1 February: %s | %s", a, b)
	}
	for _, w := range list(on(1, 11)).Weeks {
		if len(w.Plans) != 2 || w.Plans[0].From.Month != 1 || len(w.Plans[0].Slots) != 4 || w.Plans[1].From.Month != 2 || len(w.Plans[1].Slots) != 1 {
			t.Errorf("the plans of the form: %v", w.Plans)
		}
	}
	// From a Wednesday in January on: February's week goes, Monday and Tuesday of that week stay.
	v = s.mustPlan("Petra Lang", v, on(1, 20), slots(s.lernwil, "", "1 am, 3 am"))
	if a, b := s.week("Petra Lang", on(1, 18)), s.week("Petra Lang", on(2, 1)); a != "18 am@Lernwil/Primarschule, 18 mid@Lernwil/Primarschule, 19 am@Lernwil/Primarschule, 19 pm@Lernwil/Primarschule, 20 am@Lernwil" || b != "1 am@Lernwil, 3 am@Lernwil" {
		t.Errorf("replaced from 20 January: %s | %s", a, b)
	}
	// No parts: she is in no plan from then on.
	s.mustPlan("Petra Lang", v, on(1, 25), nil)
	if got := s.week("Petra Lang", on(1, 25)); got != "no plan" {
		t.Errorf("after the end: %s", got)
	}
	// A holiday: the plan does not hold, and a day entered for itself does.
	s.exec(`INSERT INTO school_holidays (academic_year_id, name, first_day, last_day) SELECT academic_year_id, 'Frei', '2027-01-12', '2027-01-12' FROM academic_years WHERE period @> '2027-01-12'::date`)
	if got := s.week("Petra Lang", on(1, 11)); got != "11 am@Lernwil/Primarschule, 11 mid@Lernwil/Primarschule" {
		t.Errorf("a day without school: %s", got)
	}
	// A school without a midday shows none and keeps it.
	s.exec(`UPDATE school_settings SET midday_from = NULL, midday_until = NULL`)
	if got := s.week("Petra Lang", on(1, 11)); got != "11 am@Lernwil/Primarschule" || list(on(1, 11)).Places.HasMidday {
		t.Errorf("without a midday: %s", got)
	}
}

// Week, single day and absence for one part of a day, in every combination: away goes before everything, the day before the week.
func TestStaff_whatHolds(t *testing.T) {
	s := newSite(t)
	office, lukas := s.as("Andrea Brunner"), s.user("Lukas Meier")
	for _, c := range []struct {
		week, away bool
		day        string // "", "nowhere" or "place"
		want       string
	}{
		{false, false, "", "no plan"}, {true, false, "", "13 am@Lernwil"},
		{true, false, "nowhere", "13 am none*"}, {true, false, "place", "13 am@Spielhausen*"},
		{false, false, "place", "13 am@Spielhausen*"}, {true, true, "", "13 am away"},
		{true, true, "place", "13 am away*"}, {false, true, "place", "13 am away*"},
		{true, true, "nowhere", "13 am none*"}, {false, true, "", ""}, // the last one stands there for the absence alone
	} {
		s.exec(`DELETE FROM staff_members`)
		if c.week {
			s.mustPlan("Lukas Meier", 0, on(1, 11), slots(s.lernwil, "", "3 am"))
		}
		if c.day != "" {
			req := &corev1.SaveStaffDayRequest{IdempotencyKey: key(), PersonId: lukas, Day: on(1, 13), Part: am}
			req.What = &corev1.SaveStaffDayRequest_Nowhere{Nowhere: true}
			if c.day == "place" {
				req.What = &corev1.SaveStaffDayRequest_Place{Place: &corev1.StaffPlace{SiteId: s.spielhausen}}
			}
			if _, err := s.svc.SaveStaffDay(office, req); err != nil {
				t.Fatal(err)
			}
		}
		if c.away {
			if _, err := s.svc.SaveStaffAbsence(office, &corev1.SaveStaffAbsenceRequest{IdempotencyKey: key(), PersonId: lukas, FirstDay: on(1, 12), LastDay: on(1, 14), Parts: []corev1.DayPart{am}}); err != nil {
				t.Fatal(err)
			}
		}
		if got := s.week("Lukas Meier", on(1, 11)); got != c.want {
			t.Errorf("week %v, day %q, away %v: %s, want %s", c.week, c.day, c.away, got, c.want)
		}
	}
	// As planned again: the day has no entry any more.
	if _, err := s.svc.SaveStaffDay(office, &corev1.SaveStaffDayRequest{IdempotencyKey: key(), PersonId: lukas, Day: on(1, 13), Part: am, What: &corev1.SaveStaffDayRequest_AsPlanned{AsPlanned: true}}); err != nil {
		t.Fatal(err)
	}
	if n := s.text(`SELECT count(*)::text FROM staff_days`); n != "0" {
		t.Errorf("%s days stay", n)
	}
}

// Lukas enters his own days and absences; the office is told, and he of what the office changes (UJ-09.S81, PROFILES §3).
func TestStaff_ownDays(t *testing.T) {
	s := newSite(t)
	lukas := s.as("Lukas Meier")
	s.mustPlan("Lukas Meier", 0, on(1, 11), slots(s.lernwil, s.primary, "2 am pm, 3 am, 4 am"))
	got, err := s.svc.SaveStaffAbsence(lukas, &corev1.SaveStaffAbsenceRequest{IdempotencyKey: key(), FirstDay: on(1, 13), LastDay: on(1, 15), Parts: []corev1.DayPart{am, mid, pm}})
	if err != nil {
		t.Fatal(err)
	}
	offices := s.text(`SELECT string_agg(first_name || ' ' || last_name, ', ' ORDER BY first_name) FROM users WHERE roles & 264 <> 0 AND status NOT IN ('LOCKED', 'NOT_INVITED')`)
	if told := s.told(notify.KindStaffAway); told != offices || strings.Contains(told, "Lukas") {
		t.Errorf("told of the absence: %s, want %s", told, offices)
	}
	if _, err := s.svc.SaveStaffDay(lukas, &corev1.SaveStaffDayRequest{IdempotencyKey: key(), Day: on(1, 12), Part: pm, What: &corev1.SaveStaffDayRequest_Place{Place: &corev1.StaffPlace{SiteId: s.spielhausen}}}); err != nil {
		t.Fatal(err)
	}
	mine := func() string {
		t.Helper()
		out, err := s.svc.GetMyStaffWeek(lukas, &corev1.GetMyStaffWeekRequest{Week: on(1, 11)})
		if err != nil {
			t.Fatal(err)
		}
		return s.shown(out.Week)
	}
	if w := mine(); w != "12 am@Lernwil/Primarschule, 12 pm@Spielhausen*, 13 am away, 14 am away" {
		t.Errorf("his week: %s", w)
	}
	// The office shortens it; an older form of his is refused, and he is told once.
	office := s.as("Andrea Brunner")
	short := &corev1.SaveStaffAbsenceRequest{IdempotencyKey: key(), AbsenceId: got.Id, ExpectedVersion: got.Version, FirstDay: on(1, 13), LastDay: on(1, 13), Parts: []corev1.DayPart{am, mid, pm}}
	if _, err := s.svc.SaveStaffAbsence(office, short); err != nil {
		t.Fatal(err)
	}
	if n := s.text(`SELECT count(*)::text FROM notifications WHERE kind = $1 AND user_id = $2::uuid`, notify.KindStaffAway, s.user("Lukas Meier")); n != "1" {
		t.Errorf("he is told %s times", n)
	}
	short.IdempotencyKey = key()
	_, err = s.svc.SaveStaffAbsence(lukas, short)
	want(t, err, codes.Aborted, "stale")
	if w := mine(); w != "12 am@Lernwil/Primarschule, 12 pm@Spielhausen*, 13 am away, 14 am@Lernwil/Primarschule" {
		t.Errorf("shortened: %s", w)
	}
	// Removed on its first day it is gone; removed on a later one it ends the day before.
	if _, err := s.svc.SaveStaffAbsence(office, &corev1.SaveStaffAbsenceRequest{IdempotencyKey: key(), AbsenceId: got.Id, ExpectedVersion: got.Version + 1, FirstDay: on(1, 13), LastDay: on(1, 15), Parts: []corev1.DayPart{am, mid, pm}}); err != nil {
		t.Fatal(err)
	}
	s.clock.Set(time.Date(2027, 1, 14, 8, 0, 0, 0, clock.Zurich))
	if _, err := s.svc.RemoveStaffAbsence(lukas, &corev1.RemoveStaffAbsenceRequest{IdempotencyKey: key(), AbsenceId: got.Id, ExpectedVersion: got.Version + 2}); err != nil {
		t.Fatal(err)
	}
	if days := s.text(`SELECT first_day || ' ' || last_day FROM staff_absences`); days != "2027-01-13 2027-01-13" {
		t.Errorf("back on Thursday: %s", days)
	}
	next, err := s.svc.SaveStaffAbsence(lukas, &corev1.SaveStaffAbsenceRequest{IdempotencyKey: key(), FirstDay: on(1, 20), LastDay: on(1, 20), Parts: []corev1.DayPart{am}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.svc.RemoveStaffAbsence(lukas, &corev1.RemoveStaffAbsenceRequest{IdempotencyKey: key(), AbsenceId: next.Id, ExpectedVersion: next.Version}); err != nil {
		t.Fatal(err)
	}
	if n := s.text(`SELECT count(*)::text FROM staff_absences`); n != "1" {
		t.Errorf("%s absences", n)
	}
}

// Somebody without a login is in the plan until her last day, in no list of people, and can be prolonged (UJ-09.S94).
func TestStaff_withoutALogin(t *testing.T) {
	s := newSite(t)
	office := s.as("Andrea Brunner")
	users := s.text(`SELECT count(*)::text FROM users`)
	nina, err := s.svc.SaveStaffMember(office, &corev1.SaveStaffMemberRequest{IdempotencyKey: key(), FirstName: " Nina ", LastName: "Baumgartner", SiteId: s.lernwil, LastDay: on(1, 19)})
	if err != nil {
		t.Fatal(err)
	}
	plan := func(version int64, from *commonv1.LocalDate) (*corev1.SaveStaffPlanResponse, error) {
		return s.svc.SaveStaffPlan(office, &corev1.SaveStaffPlanRequest{IdempotencyKey: key(), PersonId: nina.Id, ExpectedVersion: version, From: from, Slots: slots(s.lernwil, "", "1 am, 2 am, 3 am")})
	}
	_, err = plan(nina.Version, on(1, 20))
	want(t, err, codes.InvalidArgument, "after_last_day")
	saved, err := plan(nina.Version, on(1, 11))
	if err != nil {
		t.Fatal(err)
	}
	if a, b := s.week("Nina Baumgartner", on(1, 18)), s.week("Nina Baumgartner", on(1, 25)); a != "18 am@Lernwil, 19 am@Lernwil" || b != "no plan" {
		t.Errorf("her last weeks: %s | %s", a, b)
	}
	if n := s.text(`SELECT count(*)::text FROM users`); n != users {
		t.Error("she got an account")
	}
	if n := s.text(`SELECT count(*)::text FROM notifications`); n != "0" {
		t.Errorf("%s notices about somebody without a login", n)
	}
	_, err = s.svc.SaveStaffDay(office, &corev1.SaveStaffDayRequest{IdempotencyKey: key(), PersonId: nina.Id, Day: on(1, 20), Part: am, What: &corev1.SaveStaffDayRequest_Nowhere{Nowhere: true}})
	want(t, err, codes.InvalidArgument, "after_last_day")
	after, err := s.svc.ListStaffPlans(office, &corev1.ListStaffPlansRequest{Week: on(1, 25)})
	if err != nil || len(after.Ended) != 1 || after.Ended[0].Id != nina.Id || after.Ended[0].LastDay.Day != 19 {
		t.Errorf("ended: %v, %v", after.GetEnded(), err)
	}
	// Prolonged, with an older form refused first.
	longer := &corev1.SaveStaffMemberRequest{IdempotencyKey: key(), PersonId: nina.Id, ExpectedVersion: nina.Version, FirstName: "Nina", LastName: "Baumgartner", SiteId: s.lernwil, LastDay: on(3, 31)}
	_, err = s.svc.SaveStaffMember(office, longer)
	want(t, err, codes.Aborted, "stale")
	longer.IdempotencyKey, longer.ExpectedVersion = key(), saved.Version
	if _, err = s.svc.SaveStaffMember(office, longer); err != nil {
		t.Fatal(err)
	}
	if got := s.week("Nina Baumgartner", on(1, 25)); got != "25 am@Lernwil, 26 am@Lernwil, 27 am@Lernwil" {
		t.Errorf("prolonged: %s", got)
	}
	longer.IdempotencyKey, longer.PersonId = key(), s.user("Petra Lang")
	_, err = s.svc.SaveStaffMember(office, longer)
	want(t, err, codes.NotFound, "person") // an account is changed under Personen
}

// @UJ-09.E80
func TestStaff_refused(t *testing.T) {
	s := newSite(t)
	office, lukas, petra := s.as("Andrea Brunner"), s.as("Lukas Meier"), s.user("Petra Lang")
	v := s.mustPlan("Petra Lang", 0, on(1, 11), slots(s.lernwil, s.primary, "1 am"))
	s.mustPlan("Petra Lang", v, on(1, 18), slots(s.spielhausen, "", "1 am"))
	_, err := s.plan("Petra Lang", v, on(1, 18), nil)
	want(t, err, codes.Aborted, "stale")
	if got := s.week("Petra Lang", on(1, 18)); got != "18 am@Spielhausen" {
		t.Errorf("the second save lost the first: %s", got)
	}
	for _, c := range []struct {
		from  *commonv1.LocalDate
		week  []*corev1.StaffSlot
		field string
	}{
		{on(1, 10), nil, "from"}, {nil, nil, "from"}, {&commonv1.LocalDate{Year: 2029, Month: 6, Day: 1}, nil, "from"},
		{on(1, 18), slots("", "", "1 am"), "site_id"}, {on(1, 18), slots(key(), "", "1 am"), "site_id"}, {on(1, 18), slots(s.lernwil, key(), "1 am"), "level_id"},
		{on(1, 18), slots(s.lernwil, "", "6 am"), "slots"}, {on(1, 18), slots(s.lernwil, "", "1 am am"), "slots"}, {on(1, 18), slots(s.lernwil, "", "1 night"), "slots"},
	} {
		_, err := s.plan("Petra Lang", v+1, c.from, c.week)
		want(t, err, codes.InvalidArgument, c.field)
	}
	member := func(first, last string, end *commonv1.LocalDate) error {
		_, err := s.svc.SaveStaffMember(office, &corev1.SaveStaffMemberRequest{IdempotencyKey: key(), FirstName: first, LastName: last, SiteId: s.lernwil, LastDay: end})
		return err
	}
	want(t, member(" ", "Baumgartner", on(1, 29)), codes.InvalidArgument, "first_name")
	want(t, member("Nina", strings.Repeat("a", 61), on(1, 29)), codes.InvalidArgument, "last_name")
	want(t, member("Nina", "Baumgartner", nil), codes.InvalidArgument, "last_day")
	want(t, member("Nina", "Baumgartner", on(1, 10)), codes.InvalidArgument, "last_day")
	day := func(ctx context.Context, person string, d *commonv1.LocalDate, part corev1.DayPart) error {
		_, err := s.svc.SaveStaffDay(ctx, &corev1.SaveStaffDayRequest{IdempotencyKey: key(), PersonId: person, Day: d, Part: part, What: &corev1.SaveStaffDayRequest_Nowhere{Nowhere: true}})
		return err
	}
	want(t, day(office, petra, on(1, 10), am), codes.InvalidArgument, "day")
	want(t, day(office, petra, on(1, 16), am), codes.InvalidArgument, "day") // a Saturday
	want(t, day(office, petra, on(1, 13), 0), codes.InvalidArgument, "part")
	want(t, day(office, "x", on(1, 13), am), codes.InvalidArgument, "person_id")
	want(t, day(office, key(), on(1, 13), am), codes.NotFound, "person")
	want(t, day(office, s.user("Mirjam Keller"), on(1, 13), am), codes.NotFound, "person") // a guardian works nowhere
	away := func(ctx context.Context, person string, first, last *commonv1.LocalDate, parts ...corev1.DayPart) error {
		_, err := s.svc.SaveStaffAbsence(ctx, &corev1.SaveStaffAbsenceRequest{IdempotencyKey: key(), PersonId: person, FirstDay: first, LastDay: last, Parts: parts})
		return err
	}
	want(t, away(office, petra, on(1, 14), on(1, 13), am), codes.InvalidArgument, "days")
	want(t, away(office, petra, on(1, 4), on(1, 8), am), codes.InvalidArgument, "days")
	want(t, away(office, petra, on(1, 13), on(1, 13)), codes.InvalidArgument, "parts")
	want(t, away(office, petra, on(1, 13), on(1, 13), am, am), codes.InvalidArgument, "parts")
	_, err = s.svc.ListStaffPlans(office, &corev1.ListStaffPlansRequest{Week: on(1, 12)})
	want(t, err, codes.InvalidArgument, "week")
	_, err = s.svc.GetMyStaffWeek(lukas, &corev1.GetMyStaffWeekRequest{})
	want(t, err, codes.InvalidArgument, "week")

	// A teacher changes nobody else, and keeps no plan, not even her own.
	want(t, day(lukas, petra, on(1, 13), am), codes.PermissionDenied, "person")
	want(t, away(lukas, petra, on(1, 13), on(1, 13), am), codes.PermissionDenied, "person")
	if err := away(office, petra, on(1, 13), on(1, 13), am); err != nil {
		t.Fatal(err)
	}
	_, err = s.svc.RemoveStaffAbsence(lukas, &corev1.RemoveStaffAbsenceRequest{IdempotencyKey: key(), AbsenceId: s.text(`SELECT absence_id::text FROM staff_absences`)})
	want(t, err, codes.PermissionDenied, "person")
	_, err = s.svc.RemoveStaffAbsence(lukas, &corev1.RemoveStaffAbsenceRequest{IdempotencyKey: key(), AbsenceId: key()})
	want(t, err, codes.NotFound, "absence")
	for _, name := range []string{"Lukas Meier", "Mirjam Keller"} {
		_, err = s.svc.ListStaffPlans(s.as(name), &corev1.ListStaffPlansRequest{Week: on(1, 11)})
		want(t, err, codes.PermissionDenied, "staff_plan")
		_, err = s.svc.SaveStaffPlan(s.as(name), &corev1.SaveStaffPlanRequest{IdempotencyKey: key(), PersonId: petra, From: on(1, 18)})
		want(t, err, codes.PermissionDenied, "staff_plan")
		_, err = s.svc.SaveStaffMember(s.as(name), &corev1.SaveStaffMemberRequest{IdempotencyKey: key(), FirstName: "Nina", LastName: "Baumgartner", SiteId: s.lernwil, LastDay: on(1, 29)})
		want(t, err, codes.PermissionDenied, "staff_plan")
	}
	for _, err := range []error{
		func() error {
			_, err := s.svc.GetMyStaffWeek(context.Background(), &corev1.GetMyStaffWeekRequest{Week: on(1, 11)})
			return err
		}(), day(context.Background(), "", on(1, 13), am), away(context.Background(), "", on(1, 13), on(1, 13), am),
	} {
		want(t, err, codes.Unauthenticated, "no session")
	}
	// What a plan of today or later names is kept by the settings; what only the past names is not.
	uses, err := onsite.Uses{}.ListUses(context.Background(), s.pool, s.clock.Now())
	if err != nil || uses.Sites[s.lernwil] != 1 || uses.Sites[s.spielhausen] != 1 || uses.Levels[s.primary] != 1 {
		t.Errorf("in use now: %+v, %v", uses, err)
	}
	if uses, err = (onsite.Uses{}).ListUses(context.Background(), s.pool, s.clock.Now().AddDate(0, 0, 14)); err != nil || uses.Sites[s.lernwil] != 0 || uses.Sites[s.spielhausen] != 1 || uses.Levels[s.primary] != 0 {
		t.Errorf("in use on 25 January: %+v, %v", uses, err)
	}

	// A locked account and a role that works nowhere are in no plan.
	s.exec(`UPDATE users SET status = 'LOCKED' WHERE user_id = $1::uuid`, petra)
	if got := s.week("Petra Lang", on(1, 18)); got != "no plan" {
		t.Errorf("a locked account: %s", got)
	}

	// Neither do they keep a site in use, nor say that it has a plan.
	if uses, err = (onsite.Uses{}).ListUses(context.Background(), s.pool, s.clock.Now()); err != nil || len(uses.Sites)+len(uses.Levels) != 0 {
		t.Errorf("in use by a locked account: %+v, %v", uses, err)
	}
	h := onsite.NewHooks(&presence.Hooks{})
	if d, err := h.On(context.Background(), s.pool, s.clock.Now(), date(1, 12)); err != nil || len(d.Planned) != 0 {
		t.Errorf("planned by a locked account: %+v, %v", d.Planned, err)
	}
}

// Two people of the office save the first plan of the same person at the same moment: one is stored, the other one is told.
func TestStaffPlan_atOnce(t *testing.T) {
	s := newSite(t)
	petra, offices := s.user("Petra Lang"), []context.Context{s.as("Andrea Brunner"), s.as("Karin Tobler")}
	errs := make([]error, len(offices))
	var wg sync.WaitGroup
	for i, ctx := range offices {
		wg.Go(func() {
			_, errs[i] = s.svc.SaveStaffPlan(ctx, &corev1.SaveStaffPlanRequest{IdempotencyKey: key(), PersonId: petra, From: on(1, 11), Slots: slots(s.lernwil, "", strconv.Itoa(i+1)+" am")})
		})
	}
	wg.Wait()
	slices.SortFunc(errs, func(a, b error) int { return int(status.Code(a)) - int(status.Code(b)) })
	if errs[0] != nil {
		t.Errorf("nobody could save: %v", errs)
	}
	want(t, errs[1], codes.Aborted, "stale")
	if n := s.text(`SELECT count(*)::text FROM staff_plan_parts`); n != "1" {
		t.Errorf("%s parts", n)
	}
}

// A school without sites plans without one.
func TestStaffPlan_withoutSites(t *testing.T) {
	s := newSite(t)
	s.exec(`DELETE FROM sites`)
	_, err := s.plan("Petra Lang", 0, on(1, 11), slots(s.lernwil, "", "1 am"))
	want(t, err, codes.InvalidArgument, "site_id")
	s.mustPlan("Petra Lang", 0, on(1, 11), slots("", "", "1 am"))
	if got := s.week("Petra Lang", on(1, 11)); got != "11 am@" {
		t.Errorf("the week: %s", got)
	}
	adults, err := onsite.Adults(context.Background(), s.pool, time.Date(2027, 1, 11, 0, 0, 0, 0, time.UTC), time.Date(2027, 1, 11, 0, 0, 0, 0, time.UTC), "")
	if err != nil || len(adults) != 1 || !adults[0].Login() || !adults[0].Days[time.Date(2027, 1, 11, 0, 0, 0, 0, time.UTC)][settings.Morning].There {
		t.Errorf("the adults: %+v, %v", adults, err)
	}
}

func TestStaff_noDatabase(t *testing.T) {
	s := newSite(t)
	office := s.as("Andrea Brunner")
	gone, cancel := context.WithCancel(office)
	cancel()
	_, a := s.svc.ListStaffPlans(gone, &corev1.ListStaffPlansRequest{Week: on(1, 11)})
	_, b := s.svc.GetMyStaffWeek(gone, &corev1.GetMyStaffWeekRequest{Week: on(1, 11)})
	want(t, a, codes.Internal, "internal")
	want(t, b, codes.Internal, "internal")
	if _, err := onsite.Adults(gone, s.pool, time.Time{}, time.Time{}, ""); err == nil {
		t.Error("the adults without a database")
	}
	if _, err := (onsite.Uses{}).ListUses(gone, s.pool, s.clock.Now()); err == nil {
		t.Error("the uses without a database")
	}
	for _, table := range []string{"staff_absences", "staff_plan_parts"} {
		s.exec(`ALTER TABLE ` + table + ` RENAME TO gone_` + table)
		_, err := s.svc.ListStaffPlans(office, &corev1.ListStaffPlansRequest{Week: on(1, 11)})
		want(t, err, codes.Internal, "internal")
	}
}

// A change of the plan reaches the open lists of who is where: the teachers and the care staff read again, and hear nothing of whom it is about.
func TestStaff_theOpenListsHearOfIt(t *testing.T) {
	s := newSite(t)
	office, petra := s.as("Andrea Brunner"), s.user("Petra Lang")
	var absence *corev1.SaveStaffAbsenceResponse
	for _, c := range []struct {
		name string
		do   func() error
	}{
		{"a plan", func() error { _, err := s.plan("Petra Lang", 0, on(1, 11), slots(s.lernwil, "", "1 am")); return err }},
		{"a day", func() error {
			_, err := s.svc.SaveStaffDay(office, &corev1.SaveStaffDayRequest{IdempotencyKey: key(), PersonId: petra, Day: on(1, 13), Part: am, What: &corev1.SaveStaffDayRequest_Nowhere{Nowhere: true}})
			return err
		}},
		{"an absence", func() (err error) {
			absence, err = s.svc.SaveStaffAbsence(office, &corev1.SaveStaffAbsenceRequest{IdempotencyKey: key(), PersonId: petra, FirstDay: on(1, 11), LastDay: on(1, 11), Parts: []corev1.DayPart{am}})
			return err
		}},
		{"no absence any more", func() error {
			_, err := s.svc.RemoveStaffAbsence(office, &corev1.RemoveStaffAbsenceRequest{IdempotencyKey: key(), AbsenceId: absence.Id, ExpectedVersion: absence.Version})
			return err
		}},
		{"somebody without a login", func() error {
			_, err := s.svc.SaveStaffMember(office, &corev1.SaveStaffMemberRequest{IdempotencyKey: key(), FirstName: "Nina", LastName: "Baumgartner", SiteId: s.lernwil, LastDay: on(1, 29)})
			return err
		}},
	} {
		s.exec(`DELETE FROM domain_events`)
		if err := c.do(); err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		// One event for the office and the person, which names her row, and one for the lists, which names the school alone and holds nothing.
		if n := s.text(`SELECT count(*)::text FROM domain_events WHERE type = $1`, onsite.EventType); n != "2" {
			t.Errorf("%s: %s events", c.name, n)
		}
		if n := s.text(`SELECT count(*)::text FROM domain_events WHERE type = $1 AND scopes @> ARRAY[$2, $3] AND cardinality(scopes) = 2 AND entity_id::text = $4 AND length(payload) = 0`,
			onsite.EventType, events.ScopeTeachers, events.ScopeCare, audit.SchoolID); n != "1" {
			t.Errorf("%s: %s events for the open lists", c.name, n)
		}
		if n := s.text(`SELECT count(*)::text FROM domain_events e JOIN staff_members m ON m.member_id::text = e.entity_id::text WHERE $1 = ANY(e.scopes) OR $2 = ANY(e.scopes)`, events.ScopeTeachers, events.ScopeCare); n != "0" {
			t.Errorf("%s: %s events tell the lists whom it is about", c.name, n)
		}
	}
}

// An absence or a day of somebody without a plan stands on the office's list, now and for later (UJ-09.S81): who entered it can be found and changed.
func TestStaff_absentWithoutAPlan(t *testing.T) {
	s := newSite(t)
	of := func(name string, monday *commonv1.LocalDate) *corev1.StaffWeek {
		t.Helper()
		got, err := s.svc.ListStaffPlans(s.as("Andrea Brunner"), &corev1.ListStaffPlansRequest{Week: monday})
		if err != nil {
			t.Fatal(err)
		}
		without := slices.ContainsFunc(got.WithoutPlan, func(p *corev1.StaffPerson) bool { return p.FirstName+" "+p.LastName == name })
		i := slices.IndexFunc(got.Weeks, func(w *corev1.StaffWeek) bool { return w.Person.FirstName+" "+w.Person.LastName == name })
		if !without {
			t.Errorf("%s is not among those without a plan", name)
		}
		if i < 0 {
			return nil
		}
		return got.Weeks[i]
	}
	if w := of("Lukas Meier", on(1, 11)); w != nil {
		t.Errorf("without anything: %v", w)
	}
	away, err := s.svc.SaveStaffAbsence(s.as("Lukas Meier"), &corev1.SaveStaffAbsenceRequest{IdempotencyKey: key(), FirstDay: on(1, 20), LastDay: on(1, 21), Parts: []corev1.DayPart{am, mid, pm}})
	if err != nil {
		t.Fatal(err)
	}
	for _, monday := range []*commonv1.LocalDate{on(1, 11), on(1, 18)} {
		if w := of("Lukas Meier", monday); w == nil || len(w.Absences) != 1 || w.Absences[0].Id != away.Id {
			t.Errorf("the week of %v: %v", monday, w)
		}
	}
	if w := of("Lukas Meier", on(1, 25)); w != nil {
		t.Errorf("after it: %v", w)
	}
	if _, err := s.svc.SaveStaffAbsence(s.as("Andrea Brunner"), &corev1.SaveStaffAbsenceRequest{IdempotencyKey: key(), AbsenceId: away.Id, ExpectedVersion: away.Version, FirstDay: on(1, 20), LastDay: on(1, 20), Parts: []corev1.DayPart{am, mid, pm}}); err != nil {
		t.Errorf("the office shortens it: %v", err)
	}
	if _, err := s.svc.SaveStaffDay(s.as("Petra Lang"), &corev1.SaveStaffDayRequest{IdempotencyKey: key(), Day: on(1, 26), Part: am, What: &corev1.SaveStaffDayRequest_Place{Place: &corev1.StaffPlace{SiteId: s.lernwil}}}); err != nil {
		t.Fatal(err)
	}
	if of("Petra Lang", on(1, 11)) == nil || of("Petra Lang", on(1, 25)) == nil || of("Petra Lang", on(2, 1)) != nil {
		t.Error("a day of a later week")
	}
}

// Whoever stands in the table for a single day of a later week alone has that day beside her name, in every week before it.
func TestStaffPlans_nextDay(t *testing.T) {
	s := newSite(t)
	office := s.as("Andrea Brunner")
	if _, err := s.svc.SaveStaffDay(office, &corev1.SaveStaffDayRequest{IdempotencyKey: key(), PersonId: s.user("Petra Lang"), Day: on(1, 27), Part: pm,
		What: &corev1.SaveStaffDayRequest_Place{Place: &corev1.StaffPlace{SiteId: s.lernwil}}}); err != nil {
		t.Fatal(err)
	}
	for monday, want := range map[*commonv1.LocalDate]string{on(1, 11): "27.1", on(1, 18): "27.1", on(1, 25): "none"} {
		out, err := s.svc.ListStaffPlans(office, &corev1.ListStaffPlansRequest{Week: monday})
		if err != nil {
			t.Fatal(err)
		}
		got := "missing"
		for _, w := range out.Weeks {
			if w.Person.LastName == "Lang" {
				if got = "none"; w.NextDay != nil {
					got = strconv.Itoa(int(w.NextDay.Day)) + "." + strconv.Itoa(int(w.NextDay.Month))
				}
			}
		}
		if got != want {
			t.Errorf("the week of %d January: next day %s, want %s", monday.Day, got, want)
		}
	}
}

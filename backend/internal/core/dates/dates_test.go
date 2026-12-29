package dates_test

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/protobuf/proto"

	"github.com/helios57/schulkern/backend/internal/clock"
	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/dates"
	"github.com/helios57/schulkern/backend/internal/core/ical"
	"github.com/helios57/schulkern/backend/internal/core/notify"
	corev1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/core/v1"
)

// Step UJ-17.E142 (Go): who sees which date, by site and level, for the team and the parents, as a draft; the page and the calendars give the same answer.
//
// @UJ-17.E142
func TestWhoSeesWhat(t *testing.T) {
	s := newSite(t)
	for i, d := range []*corev1.SchoolDate{
		{Title: "Alle"},
		{Title: "OS-Lernwil", Places: at(s.lernwil, s.os)},
		{Title: "Spielhausen", Places: at(s.spielhausen, "")},
		{Title: "Primar", Places: at("", s.primary)},
		{Title: "OS-Spielhausen", Places: at(s.spielhausen, s.os)},
		{Title: "Team", TeamOnly: true, Places: at(s.lernwil, s.os)},
		{Title: "Entwurf", Draft: true},
	} {
		d.KindId, d.FirstDay = s.evening, day(time.Date(2027, 2, 1+i, 0, 0, 0, 0, time.UTC).Format(time.DateOnly))
		draft := d.Draft
		if _, told := s.save(d); (told == 0) != draft {
			t.Errorf("%s: a new date of the running year tells %d people", d.Title, told)
		}
	}
	// Lukas works in Spielhausen, Petra nowhere in particular: she sees every date.
	s.exec(`INSERT INTO staff_places (user_id, site_id) VALUES ($1::uuid, $2::uuid)`, s.user(lukas), s.spielhausen)
	const all = "Alle OS-Lernwil Spielhausen Primar OS-Spielhausen Team"
	for who, want := range map[string]string{
		karin: all + " Entwurf", office: all + " Entwurf", petra: all, lukas: "Alle Spielhausen Primar OS-Spielhausen",
		mirjam: "Alle:Leo+Norah OS-Lernwil:Norah Spielhausen:Leo Primar:Leo", nora: "Alle:Norah OS-Lernwil:Norah", sandra: "Alle:Mael Spielhausen:Mael Primar:Mael",
	} {
		if got := s.titles(who); got != want {
			t.Errorf("%s sees %q, want %q", who, got, want)
		}
	}

	// The calendars: the child's page and subscription, and a member of the staff.
	src, ctx := dates.CalendarSource{Clock: s.clock}, context.Background()
	q := ical.Asked{From: time.Date(2027, 1, 11, 0, 0, 0, 0, time.UTC)}
	names := func(list []ical.Event, err error) string {
		if err != nil {
			t.Fatal(err)
		}
		var out []string
		for _, e := range list {
			out = append(out, e.Summary)
		}
		return strings.Join(out, " ")
	}
	if got := names(src.StudentEvents(ctx, s.pool, q, s.student("Leo Keller"))); got != "Alle Spielhausen Primar" {
		t.Errorf("Leo's calendar: %s", got)
	}
	if got := names(src.TeacherEvents(ctx, s.pool, q, s.user(lukas))); got != "Alle Spielhausen Primar OS-Spielhausen" {
		t.Errorf("the calendar of Lukas: %s", got)
	}
	if got := names(src.TeacherEvents(ctx, s.pool, q, s.user(karin))); got != all {
		t.Errorf("the calendar of the school admin: %s", got)
	}

	// A teacher who is a mother sees in her view as a guardian what a guardian sees; whom a restriction names learns nothing about the child.
	s.exec(`UPDATE users SET roles = roles | $2 WHERE user_id = $1::uuid`, s.user(mirjam), int32(authz.RoleTeacher))
	out, err := s.svc.ListSchoolDates(s.as(mirjam), &corev1.ListSchoolDatesRequest{View: corev1.Role_ROLE_GUARDIAN.Enum()})
	if err != nil || slices.ContainsFunc(out.GetDates(), func(d *corev1.SchoolDate) bool { return d.TeamOnly || d.Title == "OS-Spielhausen" }) {
		t.Errorf("in her view as a guardian: %v %v", out.GetDates(), err)
	}
	s.exec(`UPDATE users SET roles = $2 WHERE user_id = $1::uuid`, s.user(mirjam), int32(authz.RoleGuardian))
	s.exec(`INSERT INTO pickup_restrictions (student_id, guardian_id, reference, valid_period, recorded_at)
			SELECT $1::uuid, guardian_id, 'KESB 1', '[2026-10-01,)', $3 FROM guardians WHERE user_id = $2::uuid`, s.student("Leo Keller"), s.user(mirjam), s.clock.Now())
	if got := s.titles(mirjam); got != "Alle:Norah OS-Lernwil:Norah" {
		t.Errorf("a restricted guardian sees %s", got)
	}
}

// A child has the dates of the days she is at the school: one who left has none of the later ones, and the summer counts as the last day of school.
func TestWhoSeesWhat_overTheYear(t *testing.T) {
	s := newSite(t)
	for title, on := range map[string]string{"Bald": "2027-01-20", "Später": "2027-03-20", "Sommer": "2027-07-20"} {
		s.save(&corev1.SchoolDate{Title: title, KindId: s.evening, FirstDay: day(on)})
	}
	s.save(&corev1.SchoolDate{Title: "Lager", KindId: s.evening, FirstDay: day("2027-01-30"), LastDay: day("2027-02-03")})
	if got := s.titles(sandra); got != "Bald:Mael Lager:Mael Später:Mael Sommer:Mael" {
		t.Errorf("Mael's mother: %s", got)
	}
	s.exec(`UPDATE student_enrollments SET active_period = daterange(lower(active_period), '2027-02-01') WHERE student_id = $1::uuid`, s.student("Mael Wyss"))
	if got := s.titles(sandra); got != "Bald:Mael Lager:Mael" {
		t.Errorf("Mael leaves in January: %s", got)
	}
}

// A date that moves or is cancelled tells everyone it was for the old and the new; whoever it is no longer for reads that it is cancelled for her.
func TestNotices(t *testing.T) {
	s := newSite(t)
	s.exec(`INSERT INTO staff_places (user_id, site_id) VALUES ($1::uuid, $2::uuid)`, s.user(petra), s.lernwil)
	s.exec(`INSERT INTO staff_places (user_id, site_id) VALUES ($1::uuid, $2::uuid)`, s.user(lukas), s.spielhausen)
	d, told := s.save(&corev1.SchoolDate{Title: "Elternabend", KindId: s.evening, FirstDay: day("2027-03-04"), StartsAt: "19:00", EndsAt: "21:00", Places: at(s.spielhausen, s.primary)})
	if got := s.told(dates.KindNew); told == 0 || !has(got, mirjam) || !has(got, sandra) || !has(got, lukas) || !has(got, office) || has(got, karin) || has(got, nora) || has(got, petra) {
		t.Errorf("new: %d, %s", told, got)
	}
	s.forget()
	d.Note = "Medienkonsum"
	if d, told = s.save(d); told != 0 {
		t.Errorf("another topic tells %d", told)
	}
	d.FirstDay, d.LastDay, d.Place = day("2027-03-11"), day("2027-03-11"), "Aula"
	d, told = s.save(d)
	if iso(d.MovedFrom) != "2027-03-04" || iso(d.MovedFromLast) != "2027-03-04" {
		t.Errorf("moved from %v", d.MovedFrom)
	}
	if got := s.told(dates.KindMoved); told == 0 || !has(got, mirjam) || !has(got, sandra) || !has(got, lukas) || !has(got, office) || has(got, karin) || has(got, nora) || has(got, petra) {
		t.Errorf("moved: %d, %s", told, got)
	}
	reg, topics := notify.NewRegistry(), notify.NewTopics()
	dates.Register(reg, topics)
	if _, ok := topics.Find(dates.Category); !ok {
		t.Error("nobody can choose how the email comes")
	}
	entries, _, err := notify.NewReader(reg).List(context.Background(), s.pool, authz.Subject{UserID: s.user(sandra), Roles: authz.RoleGuardian}, s.clock.Now(), "de-CH", 10)
	if err != nil || len(entries) != 1 || entries[0].What != "Elternabend: neu 11.03.2027, 19:00–21:00, Aula (bisher 04.03.2027, 19:00–21:00)" || entries[0].Link != "/dates" {
		t.Errorf("the entry: %+v %v", entries, err)
	}

	// It holds for Lernwil from now on: the families and the staff of Spielhausen read that it is cancelled for them; Mirjam has Nora in Lernwil.
	s.forget()
	d.Places = at(s.lernwil, "")
	d, _ = s.save(d)
	if got := s.told(dates.KindCancelled); !has(got, sandra) || !has(got, lukas) || has(got, mirjam) || has(got, office) || s.told(dates.KindMoved) != "" {
		t.Errorf("no longer for them: %s", got)
	}
	if got := s.told(dates.KindNew); !has(got, nora) || !has(got, petra) || has(got, mirjam) || has(got, sandra) || has(got, office) {
		t.Errorf("newly for them: %s", got)
	}
	s.forget()
	if out, err := s.remove(d); err != nil || out.GetTold() == 0 {
		t.Fatal(out, err)
	}
	if got := s.told(dates.KindCancelled); !has(got, mirjam) || !has(got, nora) || !has(got, petra) || has(got, sandra) {
		t.Errorf("cancelled: %s", got)
	}

	// What is for the team tells no family; a draft and what is over tell nobody.
	s.forget()
	move := func(d *corev1.SchoolDate, to string) int32 {
		d, _ = s.save(d)
		s.forget()
		d.FirstDay, d.LastDay = day(to), day(to)
		_, told := s.save(d)
		return told
	}
	move(&corev1.SchoolDate{Title: "Teamtag", KindId: s.evening, FirstDay: day("2027-03-06"), TeamOnly: true}, "2027-03-13")
	if got := s.told(dates.KindMoved); !has(got, lukas) || has(got, mirjam) {
		t.Errorf("for the team: %s", got)
	}
	if n := move(&corev1.SchoolDate{Title: "Entwurf", KindId: s.evening, FirstDay: day("2027-03-06"), Draft: true}, "2027-03-13"); n != 0 {
		t.Errorf("a draft tells %d", n)
	}
	if n := move(&corev1.SchoolDate{Title: "Vorbei", KindId: s.evening, FirstDay: day("2026-11-05")}, "2026-11-06"); n != 0 {
		t.Errorf("what is over tells %d", n)
	}
	if n := move(&corev1.SchoolDate{Title: "Nachgeholt", KindId: s.evening, FirstDay: day("2026-11-05")}, "2027-04-06"); n == 0 {
		t.Error("a date that is caught up on tells nobody")
	}
}

// What a request may not say, and what the rules of a year and a kind refuse.
func TestSave_refusals(t *testing.T) {
	s := newSite(t)
	good := func(change func(d *corev1.SchoolDate)) *corev1.SchoolDate {
		d := &corev1.SchoolDate{Title: "Elternabend", KindId: s.evening, FirstDay: day("2027-03-04"), LastDay: day("2027-03-04"), StartsAt: "19:00", EndsAt: "21:00"}
		if change != nil {
			change(d)
		}
		return d
	}
	for _, c := range []struct {
		why    string
		code   codes.Code
		change func(d *corev1.SchoolDate)
	}{
		{"kind_id", codes.InvalidArgument, func(d *corev1.SchoolDate) { d.KindId = "x" }},
		{"kind", codes.NotFound, func(d *corev1.SchoolDate) { d.KindId = key() }},
		{"title", codes.InvalidArgument, func(d *corev1.SchoolDate) { d.Title = " " }},
		{"place", codes.InvalidArgument, func(d *corev1.SchoolDate) { d.Place = strings.Repeat("a", 101) }},
		{"note", codes.InvalidArgument, func(d *corev1.SchoolDate) { d.Note = strings.Repeat("a", 501) }},
		{"first_day", codes.InvalidArgument, func(d *corev1.SchoolDate) { d.FirstDay = nil }},
		{"first_day", codes.InvalidArgument, func(d *corev1.SchoolDate) { d.FirstDay, d.LastDay = day("2072-03-04"), nil }},
		{"last_day", codes.InvalidArgument, func(d *corev1.SchoolDate) { d.LastDay = day("2027-03-03") }},
		{"last_day", codes.InvalidArgument, func(d *corev1.SchoolDate) { d.LastDay = day("2072-03-04") }},
		{"starts_at", codes.InvalidArgument, func(d *corev1.SchoolDate) { d.StartsAt = "7" }},
		{"ends_at", codes.InvalidArgument, func(d *corev1.SchoolDate) { d.EndsAt = "x" }},
		{"ends_at", codes.InvalidArgument, func(d *corev1.SchoolDate) { d.EndsAt = "18:00" }},
		{"places", codes.InvalidArgument, func(d *corev1.SchoolDate) { d.Places = at("", "") }},
		{"places", codes.InvalidArgument, func(d *corev1.SchoolDate) { d.Places = make([]*corev1.SchoolPlace, dates.MaxPlaces+1) }},
		{"stale", codes.Aborted, func(d *corev1.SchoolDate) { d.Places = at(key(), "") }},
		{"date", codes.NotFound, func(d *corev1.SchoolDate) { d.Id = "x" }},
		{"date", codes.NotFound, func(d *corev1.SchoolDate) { d.Id = key() }},
	} {
		_, err := s.try(good(c.change))
		s.refused(c.why, err, c.code, c.why)
	}

	saved, _ := s.save(good(nil))
	old := proto.Clone(saved).(*corev1.SchoolDate)
	saved, _ = s.save(saved)
	_, err := s.try(old)
	s.refused("an old form", err, codes.Aborted, "stale")
	_, err = s.remove(old)
	s.refused("an old page removes nothing", err, codes.Aborted, "stale")
	saved.Draft = true
	_, err = s.try(saved)
	s.refused("a released date is no draft again", err, codes.FailedPrecondition, "released")
	saved.Draft, saved.KindId = false, s.holidays
	_, err = s.try(saved)
	s.refused("a date does not become a holiday", err, codes.InvalidArgument, "kind_id")
	_, err = s.remove(&corev1.SchoolDate{Id: key()})
	s.refused("nothing to remove", err, codes.NotFound, "date")
	for _, c := range []struct {
		year, why string
		code      codes.Code
	}{{"", "year_id", codes.InvalidArgument}, {"x", "year_id", codes.InvalidArgument}, {key(), "year", codes.NotFound}} {
		_, err := s.svc.SaveSchoolDate(s.as(karin), &corev1.SaveSchoolDateRequest{IdempotencyKey: key(), YearId: c.year, Date: good(nil)})
		s.refused("year "+c.year, err, c.code, c.why)
	}
	s.exec(`INSERT INTO school_dates (academic_year_id, kind_id, title, first_day, last_day) SELECT $1::uuid, $2::uuid, 'x', '2027-02-01', '2027-02-01' FROM generate_series(1, $3)`, s.year, s.evening, dates.MaxDates)
	_, err = s.try(good(nil))
	s.refused("one more than a year has", err, codes.FailedPrecondition, "too_many")
	s.exec(`INSERT INTO school_holidays (academic_year_id, name, first_day, last_day) SELECT $1::uuid, 'x', '2027-02-01', '2027-02-01' FROM generate_series(1, $2)`, s.year, dates.MaxDaysOff)
	_, err = s.try(good(func(d *corev1.SchoolDate) { d.KindId = s.dayOff }))
	s.refused("one more day off", err, codes.FailedPrecondition, "too_many")
	s.clock.Set(time.Date(2027, 9, 1, 8, 0, 0, 0, clock.Zurich))
	_, err = s.try(good(nil))
	s.refused("a year that is over", err, codes.FailedPrecondition, "year_over")
	_, err = s.svc.SaveSchoolDate(context.Background(), &corev1.SaveSchoolDateRequest{Date: good(nil)})
	s.refused("nobody", err, codes.Unauthenticated, "no session")
}

// How a date stands in a calendar.
func TestCalendar_times(t *testing.T) {
	s := newSite(t)
	for _, d := range []*corev1.SchoolDate{
		{Title: "offen", FirstDay: day("2027-02-01"), StartsAt: "18:00", Place: "Aula"},
		{Title: "Lager", FirstDay: day("2027-02-08"), LastDay: day("2027-02-10"), StartsAt: "08:00", EndsAt: "16:00"},
		{Title: "Tage", FirstDay: day("2027-02-15"), LastDay: day("2027-02-16"), StartsAt: "08:00"},
		{Title: "vorbei", FirstDay: day("2026-11-05")},
	} {
		d.KindId = s.evening
		s.save(d)
	}
	list, err := dates.CalendarSource{Clock: s.clock}.TeacherEvents(context.Background(), s.pool, ical.Asked{From: time.Date(2027, 1, 11, 0, 0, 0, 0, time.UTC)}, s.user(lukas))
	if err != nil || len(list) != 3 {
		t.Fatal(list, err)
	}
	const minute = "2006-01-02T15:04"
	for i, want := range []string{"offen Aula 2027-02-01T18:00 2027-02-01T19:00", "Lager  2027-02-08T08:00 2027-02-10T16:00", "Tage  2027-02-15T00:00 2027-02-16T00:00"} {
		e := list[i]
		if got := e.Summary + " " + e.Location + " " + e.Start.Format(minute) + " " + e.End.Format(minute); got != want || e.AllDay != (i == 2) || !e.Shared {
			t.Errorf("%s, want %s", got, want)
		}
	}
	if got := (dates.CalendarSource{}).Live(); !slices.Equal(got, []string{dates.EventType}) {
		t.Error(got)
	}
}

// A correction: the day was typed wrong and never was one. Nobody hears of it, and the date does not say that it moved (issue #447, 25.12.2026).
func TestCorrection(t *testing.T) {
	s := newSite(t)
	correct := func(d *corev1.SchoolDate, to string) *corev1.SchoolDate {
		t.Helper()
		d.FirstDay, d.LastDay = day(to), day(to)
		s.forget()
		out, err := s.svc.SaveSchoolDate(s.as(karin), &corev1.SaveSchoolDateRequest{IdempotencyKey: key(), YearId: s.year, Date: d, Correction: true})
		if err != nil || out.Told != 0 {
			t.Fatalf("%s: %v %v", d.Title, out, err)
		}
		return s.find(out.Id)
	}
	for _, kind := range []string{s.evening, s.dayOff} {
		d, _ := s.save(&corev1.SchoolDate{Title: "Tag", KindId: kind, FirstDay: day("2027-03-04")})
		if d = correct(d, "2027-03-05"); d.MovedFrom != nil {
			t.Errorf("a correction moved it from %v", d.MovedFrom)
		}
		d.FirstDay, d.LastDay = day("2027-03-12"), day("2027-03-12")
		if d, _ = s.save(d); iso(d.MovedFrom) != "2027-03-05" {
			t.Errorf("moved from %v", d.MovedFrom)
		}
		d.FirstDay, d.LastDay = day("2027-03-19"), day("2027-03-19")
		if d, _ = s.save(d); iso(d.MovedFrom) != "2027-03-05" {
			t.Errorf("moved twice, from %v: the day it was announced for", d.MovedFrom)
		}
		if d = correct(d, "2027-03-18"); iso(d.MovedFrom) != "2027-03-05" {
			t.Errorf("corrected after a move: from %v", d.MovedFrom)
		}
		d.FirstDay, d.LastDay = day("2027-03-05"), day("2027-03-05")
		if d, _ = s.save(d); d.MovedFrom != nil {
			t.Errorf("back on its day, moved from %v", d.MovedFrom)
		}
	}
	// Whom it is for is no typing error: they are told also with a correction of the day.
	d, _ := s.save(&corev1.SchoolDate{Title: "Abend", KindId: s.evening, FirstDay: day("2027-03-04"), Places: at(s.spielhausen, "")})
	s.forget()
	d.FirstDay, d.LastDay, d.Places = day("2027-03-05"), day("2027-03-05"), at(s.lernwil, "")
	if _, err := s.svc.SaveSchoolDate(s.as(karin), &corev1.SaveSchoolDateRequest{IdempotencyKey: key(), YearId: s.year, Date: d, Correction: true}); err != nil {
		t.Fatal(err)
	}
	if gone, fresh := s.told(dates.KindCancelled), s.told(dates.KindNew); !has(gone, sandra) || !has(fresh, nora) || s.told(dates.KindMoved) != "" {
		t.Errorf("cancelled for %s, new for %s", gone, fresh)
	}
}

// The dates with which a year begins send no single notices; once they are released, a new one does (issue #447, 25.12.2026).
func TestNewDates_afterTheRelease(t *testing.T) {
	s := newSite(t)
	next := s.nextYear()
	s.exec(`INSERT INTO classes (name, academic_year_id, site_id) SELECT name, $1::uuid, site_id FROM classes WHERE academic_year_id = $2::uuid`, next, s.year)
	save := func(d *corev1.SchoolDate) (string, int32) {
		t.Helper()
		d.KindId = s.evening
		out, err := s.svc.SaveSchoolDate(s.as(karin), &corev1.SaveSchoolDateRequest{IdempotencyKey: key(), YearId: next, Date: d})
		if err != nil {
			t.Fatal(err)
		}
		return out.Id, out.Told
	}
	release := func(ids ...string) int32 {
		t.Helper()
		out, err := s.svc.ReleaseSchoolDates(s.as(karin), &corev1.ReleaseSchoolDatesRequest{IdempotencyKey: key(), YearId: next, DateIds: ids})
		if err != nil || int(out.Released) != len(ids) {
			t.Fatal(out, err)
		}
		return out.Told
	}
	tells := func() string {
		l := s.list(karin, next)
		return map[bool]string{true: "new"}[l.NewTells] + map[bool]string{true: "release"}[l.ReleaseTells]
	}
	if _, told := save(&corev1.SchoolDate{Title: "Gleich sichtbar", FirstDay: day("2027-09-01")}); told != 0 || tells() != "" {
		t.Errorf("while the year is planned a date tells %d, %s", told, tells())
	}
	a, _ := save(&corev1.SchoolDate{Title: "A", FirstDay: day("2027-09-02"), Draft: true})
	b, _ := save(&corev1.SchoolDate{Title: "B", FirstDay: day("2027-09-03"), Draft: true})
	c, _ := save(&corev1.SchoolDate{Title: "C", FirstDay: day("2027-09-04"), Draft: true})
	if told := release(a); told != 0 || tells() != "" {
		t.Errorf("the first of the drafts tells %d, %s", told, tells())
	}
	if told := release(b, c); told != 0 || tells() != "newrelease" {
		t.Errorf("the common release tells %d, %s", told, tells())
	}
	if _, told := save(&corev1.SchoolDate{Title: "D", FirstDay: day("2027-09-05")}); told == 0 || !has(s.told(dates.KindNew), lukas) {
		t.Errorf("a new date after the release tells %d", told)
	}
	s.forget()
	e, told := save(&corev1.SchoolDate{Title: "E", FirstDay: day("2027-09-06"), Draft: true, TeamOnly: true})
	if told != 0 {
		t.Errorf("a draft tells %d", told)
	}
	if told := release(e); told == 0 || !has(s.told(dates.KindNew), lukas) || has(s.told(dates.KindNew), mirjam) {
		t.Errorf("a draft released later tells %d: %s", told, s.told(dates.KindNew))
	}
	// The box of the draft taken out of the form is a release too.
	s.forget()
	f, _ := save(&corev1.SchoolDate{Title: "F", FirstDay: day("2027-09-07"), Draft: true})
	if _, told := save(&corev1.SchoolDate{Id: f, RowVersion: 1, Title: "F", FirstDay: day("2027-09-08")}); told == 0 || s.told(dates.KindMoved) != "" {
		t.Errorf("released in the form it tells %d", told)
	}
	// What is over tells nobody.
	if _, told := s.save(&corev1.SchoolDate{Title: "Vorbei", KindId: s.evening, FirstDay: day("2027-01-08")}); told != 0 {
		t.Errorf("a date that is over tells %d", told)
	}
}

// A copied date stays on its weekday, however many years on.
func TestMoved_keepsTheWeekday(t *testing.T) {
	day := time.Date(2026, 10, 14, 0, 0, 0, 0, time.UTC)
	for years, want := range map[int]string{0: "2026-10-14", 1: "2027-10-13", 2: "2028-10-11"} {
		if got := dates.Moved(day, years); got.Format(time.DateOnly) != want || got.Weekday() != day.Weekday() {
			t.Errorf("%d years on: %s, want %s", years, got.Format("Mon 2006-01-02"), want)
		}
	}
}

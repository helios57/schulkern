package dates_test

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"google.golang.org/grpc/codes"

	"github.com/helios57/schulkern/backend/internal/clock"
	"github.com/helios57/schulkern/backend/internal/core/dates"
	"github.com/helios57/schulkern/backend/internal/core/ical"
	corev1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/core/v1"
	"github.com/helios57/schulkern/backend/internal/testfx"
)

// Step UJ-17.E143 (Go): the holidays have one source. A holiday saved on the page of the dates stands in the calendar of the settings and the other way
// round; a save of the settings keeps its kind and its note, and a move there tells everyone too.
//
// @UJ-17.E143
func TestHolidays_oneSource(t *testing.T) {
	s := newSite(t)
	get := func() *corev1.SchoolSettings {
		out, err := s.settings.GetSchoolSettings(s.as(karin), &corev1.GetSchoolSettingsRequest{})
		if err != nil {
			t.Fatal(err)
		}
		return out.GetSettings()
	}
	names := func() string {
		var out []string
		for _, h := range get().GetCalendar().GetHolidays() {
			out = append(out, h.Name+" "+iso(h.FirstDay))
		}
		return strings.Join(out, ", ")
	}
	// The holidays the school had before stand on the page, with the kind that fits their length.
	of := map[string]int{}
	for _, d := range s.list(mirjam, "").GetDates() {
		of[d.KindId]++
	}
	if of[s.holidays] == 0 || of[s.dayOff] == 0 || of[s.holidays]+of[s.dayOff] != len(get().GetCalendar().GetHolidays()) {
		t.Fatalf("%v of %s", of, names())
	}

	version := get().GetVersion()
	bridge, told := s.save(&corev1.SchoolDate{Title: "Brückentag", KindId: s.holidays, FirstDay: day("2027-03-19"), Note: "Der Hort ist offen.", TeamOnly: true, Draft: true, Place: "x",
		StartsAt: "08:00", Places: at(s.lernwil, "")})
	if told == 0 || !bridge.DayOff || bridge.TeamOnly || bridge.Draft || len(bridge.Places) > 0 || bridge.StartsAt != "" || !strings.Contains(names(), "Brückentag 2027-03-19") || get().GetVersion() != version+1 {
		t.Fatalf("%v, %s", bridge, names())
	}
	if s.text(`SELECT count(*)::text FROM admin_audit_log WHERE action = 'SETTINGS_CHANGED' AND field = 'calendar'`) != "1" {
		t.Error("the change of the calendar is not in the trail")
	}

	s.forget()
	// The settings save the whole list again and move the day: the row keeps its kind and its note, and everybody is told.
	now := get()
	for _, h := range now.Calendar.Holidays {
		if h.Name == "Brückentag" {
			h.FirstDay, h.LastDay = day("2027-03-26"), day("2027-03-26")
		}
	}
	if _, err := s.settings.SaveSchoolSettings(s.as(karin), &corev1.SaveSchoolSettingsRequest{IdempotencyKey: key(), ExpectedVersion: now.Version,
		Section: &corev1.SaveSchoolSettingsRequest_Calendar{Calendar: now.Calendar}}); err != nil {
		t.Fatal(err)
	}
	if got := s.told(dates.KindMoved); !has(got, mirjam) || !has(got, nora) || !has(got, lukas) || has(got, karin) {
		t.Errorf("moved in the settings: %s", got)
	}
	list := s.list(karin, "").GetDates()
	i := slices.IndexFunc(list, func(d *corev1.SchoolDate) bool { return d.Id == bridge.Id })
	if i < 0 || iso(list[i].FirstDay) != "2027-03-26" || list[i].Note != bridge.Note || list[i].KindId != s.holidays || iso(list[i].MovedFrom) != "2027-03-19" {
		t.Fatalf("after the settings: %d %v", i, list)
	}
	_, err := s.try(bridge)
	s.refused("the form of before", err, codes.Aborted, "stale")

	// Moved and removed here, it is another day and gone there.
	s.forget()
	moved := list[i]
	moved.Title, moved.FirstDay, moved.LastDay = "Brücke", day("2027-03-25"), day("2027-03-26")
	if moved, told = s.save(moved); told == 0 || !strings.Contains(names(), "Brücke 2027-03-25") {
		t.Errorf("moved here: %d, %s", told, names())
	}
	s.forget()
	if _, err := s.remove(moved); err != nil || strings.Contains(names(), "Brücke 2027") || !has(s.told(dates.KindCancelled), sandra) {
		t.Errorf("removed here: %v, %s", err, names())
	}
}

// The kinds are the school's list: the one it begins with, its own ones, and one that dates have is no longer offered instead of gone.
func TestKinds(t *testing.T) {
	s := newSite(t)
	stored := func() string {
		return s.text(`SELECT string_agg(name || '|' || description || '|' || day_off, E'\n' ORDER BY position) FROM date_kinds WHERE NOT retired`)
	}
	start := stored()
	if err := pgx.BeginFunc(context.Background(), s.pool, func(tx pgx.Tx) error { return dates.ResetKinds(context.Background(), tx) }); err != nil || stored() != start {
		t.Fatalf("the list of the migration and of the reset differ: %v\n%s\n%s", err, start, stored())
	}
	s.kinds()
	save := func(k *corev1.DateKind) (string, error) {
		out, err := s.svc.SaveDateKind(s.as(karin), &corev1.SaveDateKindRequest{IdempotencyKey: key(), Kind: k})
		return out.GetId(), err
	}
	remove := func(id string) (int32, error) {
		out, err := s.svc.RemoveDateKind(s.as(karin), &corev1.RemoveDateKindRequest{IdempotencyKey: key(), Id: id})
		return out.GetKept(), err
	}
	id, err := save(&corev1.DateKind{Name: " Papiersammlung ", Description: "Mit den Kindern."})
	if err != nil || s.text(`SELECT name FROM date_kinds ORDER BY position DESC LIMIT 1`) != "Papiersammlung" {
		t.Fatal(id, err)
	}
	if _, err := save(&corev1.DateKind{Id: id, RowVersion: 1, Name: "Altpapier"}); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		k    *corev1.DateKind
		code codes.Code
		why  string
	}{
		{&corev1.DateKind{}, codes.InvalidArgument, "name"},
		{&corev1.DateKind{Name: "x", Description: strings.Repeat("a", 301)}, codes.InvalidArgument, "description"},
		{&corev1.DateKind{Id: id, RowVersion: 2, Name: "x", DayOff: true}, codes.InvalidArgument, "day_off"},
		{&corev1.DateKind{Name: "elternabend"}, codes.AlreadyExists, "name"},
		{&corev1.DateKind{Id: id, RowVersion: 1, Name: "x"}, codes.Aborted, "stale"},
		{&corev1.DateKind{Id: "x", Name: "x"}, codes.NotFound, "kind"},
		{&corev1.DateKind{Id: key(), Name: "x"}, codes.NotFound, "kind"},
	} {
		_, err := save(c.k)
		s.refused(c.why, err, c.code, c.why)
	}
	if kept, err := remove(id); err != nil || kept != 0 || s.text(`SELECT count(*)::text FROM date_kinds WHERE kind_id = $1::uuid`, id) != "0" {
		t.Errorf("unused: %d %v", kept, err)
	}
	_, err = remove(id)
	s.refused("gone already", err, codes.NotFound, "kind")

	d, _ := s.save(&corev1.SchoolDate{Title: "Elternabend", KindId: s.evening, FirstDay: day("2027-03-04")})
	for i := range int32(2) { // the second time it is retired already
		if kept, err := remove(s.evening); err != nil || kept != 1-i {
			t.Fatal(kept, err)
		}
	}
	if !slices.ContainsFunc(s.list(mirjam, "").GetKinds(), func(k *corev1.DateKind) bool { return k.Id == s.evening && k.Retired }) {
		t.Error("the kind of a date is gone")
	}
	d.Title = "Elternabend mit Film"
	if d, _ = s.save(d); d.KindId != s.evening {
		t.Error("the date lost its kind")
	}
	_, err = s.try(&corev1.SchoolDate{Title: "x", KindId: s.evening, FirstDay: day("2027-03-05")})
	s.refused("a kind that is no longer offered", err, codes.InvalidArgument, "kind_id")
	_, err = save(&corev1.DateKind{Id: s.evening, RowVersion: 2, Name: "x"})
	s.refused("a retired kind", err, codes.Aborted, "stale")
	if _, err := remove(s.dayOff); err != nil {
		t.Fatal(err)
	}
	_, err = remove(s.holidays)
	s.refused("the last kind of days off", err, codes.FailedPrecondition, "last_day_off")
}

func (s *site) nextYear() string {
	s.exec(`INSERT INTO academic_years (name, period, released_at) VALUES ('2027/28', '[2027-08-16,2028-07-08)', '2026-08-17')`)
	return s.text(`SELECT academic_year_id::text FROM academic_years WHERE name = '2027/28'`)
}

// Copying a school year: 52 weeks later on the same weekday, as drafts, without the days off, and a second time only what is new.
func TestCopyAndRelease(t *testing.T) {
	s := newSite(t)
	copied := func(year, date string) (*corev1.CopySchoolDatesResponse, error) {
		return s.svc.CopySchoolDates(s.as(karin), &corev1.CopySchoolDatesRequest{IdempotencyKey: key(), YearId: year, DateId: date})
	}
	a, _ := s.save(&corev1.SchoolDate{Title: "Elternabend", KindId: s.evening, FirstDay: day("2027-03-04"), StartsAt: "19:00", Places: at(s.lernwil, s.os, s.spielhausen, "")})
	b, _ := s.save(&corev1.SchoolDate{Title: "Teamtag", KindId: s.talk, FirstDay: day("2027-06-01"), LastDay: day("2027-06-03"), TeamOnly: true})
	if s.list(karin, "").GetHasNextYear() {
		t.Error("there is no next year")
	}
	_, err := copied(s.year, "")
	s.refused("without a next year", err, codes.FailedPrecondition, "no_next_year")
	next := s.nextYear()
	if !s.list(karin, "").GetHasNextYear() || s.list(lukas, "").GetHasNextYear() {
		t.Error("the next year is for the school admin")
	}
	for _, c := range []struct {
		date        string
		new, before int32
	}{{a.Id, 1, 0}, {"", 1, 1}, {"", 0, 2}} {
		if out, err := copied(s.year, c.date); err != nil || out.Copied != c.new || out.Already != c.before || out.NextYearId != next {
			t.Fatal(out, err)
		}
	}
	copies := s.list(karin, next).GetDates()
	if len(copies) != 2 {
		t.Fatalf("%v", copies)
	}
	for i, from := range []*corev1.SchoolDate{a, b} {
		c := copies[i]
		was, _ := time.Parse(time.DateOnly, iso(from.FirstDay))
		is, _ := time.Parse(time.DateOnly, iso(c.FirstDay))
		if was.Weekday() != is.Weekday() || is.Sub(was) != 364*24*time.Hour || !c.Draft || c.Title != from.Title || c.TeamOnly != from.TeamOnly || len(c.Places) != len(from.Places) || c.StartsAt != from.StartsAt {
			t.Errorf("%v of %v", c, from)
		}
	}
	if iso(copies[1].LastDay) != "2028-06-01" { // 2028 has a 29 February
		t.Errorf("the last day: %v", copies[1].LastDay)
	}
	release := func(year string, ids ...string) (int32, error) {
		out, err := s.svc.ReleaseSchoolDates(s.as(karin), &corev1.ReleaseSchoolDatesRequest{IdempotencyKey: key(), YearId: year, DateIds: ids})
		return out.GetReleased(), err
	}
	seen := func() int { return len(s.list(lukas, next).GetDates()) }
	if seen() != 0 {
		t.Error("a teacher sees a draft")
	}
	if n, err := release(next, copies[0].Id, a.Id); err != nil || n != 1 || seen() != 1 || s.told(dates.KindMoved)+s.told(dates.KindCancelled) != "" {
		t.Errorf("released: %d %v, and it tells nobody", n, err)
	}
	if n, err := release(next, copies[0].Id); err != nil || n != 0 {
		t.Fatal(n, err)
	}
	_, err = release(next)
	s.refused("nothing", err, codes.InvalidArgument, "date_ids")
	_, err = release("", a.Id)
	s.refused("no year", err, codes.InvalidArgument, "year_id")
	holiday := s.text(`SELECT holiday_id::text FROM school_holidays LIMIT 1`)
	for _, c := range []struct {
		year, date, why string
		code            codes.Code
	}{{"", "", "year_id", codes.InvalidArgument}, {"x", "", "year_id", codes.InvalidArgument}, {s.year, "x", "date", codes.NotFound}, {s.year, key(), "date", codes.NotFound},
		{s.year, holiday, "date", codes.NotFound}, {next, "", "no_next_year", codes.FailedPrecondition}} {
		_, err := copied(c.year, c.date)
		s.refused("copy "+c.year+" "+c.date, err, c.code, c.why)
	}
	s.exec(`INSERT INTO school_dates (academic_year_id, kind_id, title, first_day, last_day) SELECT $1::uuid, $2::uuid, 'x', '2027-02-01', '2027-02-01' FROM generate_series(1, $3)`, s.year, s.evening, dates.MaxDates)
	_, err = copied(s.year, "")
	s.refused("more than a year has", err, codes.FailedPrecondition, "too_many")
}

// Where somebody works: kept by the school admin, with one row of the trail; an old form changes nothing.
func TestStaffPlaces(t *testing.T) {
	s := newSite(t)
	save := func(id string, opened, list []*corev1.SchoolPlace) error {
		_, err := s.svc.SaveStaffPlaces(s.as(karin), &corev1.SaveStaffPlacesRequest{IdempotencyKey: key(), UserId: id, Opened: opened, Places: list})
		return err
	}
	who := s.user(lukas)
	two := at(s.lernwil, s.os, s.spielhausen, "", s.spielhausen, "")
	if err := save(who, nil, two); err != nil {
		t.Fatal(err)
	}
	out, err := s.svc.GetStaffPlaces(s.as(office), &corev1.GetStaffPlacesRequest{UserId: who})
	if err != nil || len(out.Places) != 2 || len(out.Sites) != 2 || len(out.Levels) != 4 {
		t.Fatal(out, err)
	}
	if got := s.text(`SELECT coalesce(before_value, '') || '>' || after_value FROM admin_audit_log WHERE action = 'STAFF_PLACES_CHANGED'`); got != ">Lernwil · Orientierungsschule, Spielhausen" {
		t.Errorf("the trail: %s", got)
	}
	if err := save(who, two, two); err != nil {
		t.Error(err)
	}
	s.refused("an old form", save(who, nil, nil), codes.Aborted, "stale")
	s.refused("a site that is gone", save(who, two, at(key(), "")), codes.Aborted, "stale")
	s.refused("no place", save(who, two, at("", "")), codes.InvalidArgument, "places")
	s.refused("no place before", save(who, at("", ""), nil), codes.InvalidArgument, "places")
	for _, id := range []string{"x", s.user(mirjam)} {
		s.refused("nobody of the staff", save(id, nil, two), codes.NotFound, "person")
		_, err := s.svc.GetStaffPlaces(s.as(karin), &corev1.GetStaffPlacesRequest{UserId: id})
		s.refused("nobody of the staff", err, codes.NotFound, "person")
	}
	if err := save(who, two, nil); err != nil || s.text(`SELECT count(*)::text FROM staff_places`) != "0" {
		t.Error("everywhere again", err)
	}
	// A site that a date names is in use, although no class is there any more.
	s.save(&corev1.SchoolDate{Title: "x", KindId: s.evening, FirstDay: day("2027-02-01"), Places: at(s.spielhausen, "")})
	s.exec(`UPDATE classes SET site_id = NULL`)
	if _, err := s.pool.Exec(context.Background(), `DELETE FROM sites WHERE site_id = $1::uuid`, s.spielhausen); err == nil {
		t.Error("the site of a date is gone")
	}
}

// The letters: a family are the children who share a guardian, and it has the letter when each of its children is ticked.
func TestLetters(t *testing.T) {
	s := newSite(t)
	list := func(year string) *corev1.ListDateLettersResponse {
		out, err := s.svc.ListDateLetters(s.as(office), &corev1.ListDateLettersRequest{YearId: year})
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	// The first letter about the child.
	family := func(child string) *corev1.LetterFamily {
		for _, f := range list("").GetFamilies() {
			if slices.ContainsFunc(f.Children, func(c *corev1.LetterChild) bool { return c.Name == child }) {
				return f
			}
		}
		t.Fatalf("%s is in no letter", child)
		return nil
	}
	letters := func(child string) (out []string) { // "Reto Wyss: Mael Wyss"
		for _, f := range list("").GetFamilies() {
			var names []string
			for _, c := range f.Children {
				names = append(names, c.Name)
			}
			if slices.Contains(names, child) {
				out = append(out, strings.Join(f.Guardians, "+")+": "+strings.Join(names, "+"))
			}
		}
		slices.Sort(out)
		return out
	}
	set := func(on string, names ...string) error {
		req := &corev1.SetDateLetterRequest{IdempotencyKey: key(), YearId: s.year, GuardianIds: []string{s.guardian(mirjam)}}
		for _, n := range names {
			req.StudentIds = append(req.StudentIds, s.student(n))
		}
		if on != "" {
			req.ReceivedOn = day(on)
		}
		_, err := s.svc.SetDateLetter(s.as(office), req)
		return err
	}
	keller := family("Leo Keller")
	if len(keller.Children) != 2 || keller.Children[1].Name != "Norah Keller" || keller.Children[1].ClassName != "OS 7/8" || !slices.Equal(keller.Guardians, []string{"Mirjam Keller"}) || keller.ReceivedOn != nil {
		t.Errorf("the family Keller: %v", keller)
	}
	// Mael's parents live apart: a letter each. In one household they get one, until she reads about another child too.
	want := func(what, child string, list ...string) {
		t.Helper()
		if got := letters(child); !slices.Equal(got, list) {
			t.Errorf("%s: %q, want %q", what, got, list)
		}
	}
	want("two homes", "Mael Wyss", "Reto Wyss: Mael Wyss", "Sandra Wyss: Mael Wyss")
	s.exec(`WITH h AS (INSERT INTO households (postal_code, town, country_code) VALUES ('9998', 'Lernwil', 'CH') RETURNING household_id)
		UPDATE guardians SET household_id = (SELECT household_id FROM h) WHERE guardian_id IN (SELECT guardian_id FROM student_guardians WHERE student_id = $1::uuid)`, s.student("Mael Wyss"))
	want("one home", "Mael Wyss", "Reto Wyss+Sandra Wyss: Mael Wyss")
	s.exec(`INSERT INTO student_guardians (student_id, guardian_id, custody, academic_view, billing, pickup, consent_authority, info_only, valid_period)
		SELECT $1::uuid, guardian_id, true, true, false, false, false, false, '[2026-08-17,)' FROM guardians WHERE user_id = $2::uuid`, s.student("Jonas Flury"), s.user(sandra))
	want("her child from another relationship", "Mael Wyss", "Reto Wyss: Mael Wyss", "Sandra Wyss: Jonas Flury+Mael Wyss")
	// The tick is of the letter: hers says nothing about his.
	if _, err := s.svc.SetDateLetter(s.as(office), &corev1.SetDateLetterRequest{IdempotencyKey: key(), YearId: s.year, ReceivedOn: day("2027-01-08"), GuardianIds: []string{s.guardian(sandra)},
		StudentIds: []string{s.student("Jonas Flury"), s.student("Mael Wyss")}}); err != nil {
		t.Fatal(err)
	}
	for _, f := range list("").Families {
		if hers := slices.Contains(f.Guardians, "Sandra Wyss"); (f.ReceivedOn != nil) != hers {
			t.Errorf("only hers is received: %v", f)
		}
	}
	// A child about whom no guardian may read has a letter without a recipient.
	s.exec(`UPDATE student_guardians SET info_only = true, custody = false, academic_view = false, billing = false, pickup = false, consent_authority = false WHERE student_id = $1::uuid`, s.student("Lara Wenger"))
	want("nobody", "Lara Wenger", ": Lara Wenger")
	if _, err := s.svc.SetDateLetter(s.as(office), &corev1.SetDateLetterRequest{IdempotencyKey: key(), YearId: s.year, ReceivedOn: day("2027-01-08"), StudentIds: []string{s.student("Lara Wenger")}}); err != nil || family("Lara Wenger").ReceivedOn == nil {
		t.Errorf("her letter: %v", err)
	}
	if err := set("2027-01-08", "Leo Keller"); err != nil || family("Leo Keller").ReceivedOn != nil {
		t.Error("one child of two is ticked", err)
	}
	if err := set("2027-01-11", "Leo Keller", "Norah Keller"); err != nil || iso(family("Leo Keller").ReceivedOn) != "2027-01-11" {
		t.Error("both are ticked", err)
	}
	if err := set("", "Leo Keller", "Norah Keller"); err != nil || family("Leo Keller").ReceivedOn != nil {
		t.Error("taken back", err)
	}
	s.refused("tomorrow", set("2027-01-12", "Leo Keller"), codes.InvalidArgument, "received_on")
	s.refused("nobody", set("2027-01-11"), codes.InvalidArgument, "student_ids")
	leo, bad := []string{s.student("Leo Keller")}, day("2027-01-11")
	bad.Month = 13
	for _, c := range []struct {
		req  *corev1.SetDateLetterRequest
		code codes.Code
		why  string
	}{
		{&corev1.SetDateLetterRequest{StudentIds: leo}, codes.InvalidArgument, "year_id"},
		{&corev1.SetDateLetterRequest{YearId: key(), StudentIds: leo}, codes.NotFound, "year"},
		{&corev1.SetDateLetterRequest{YearId: s.year, StudentIds: []string{key()}}, codes.Aborted, "stale"},
		{&corev1.SetDateLetterRequest{YearId: s.year, StudentIds: leo, GuardianIds: []string{s.guardian(sandra)}}, codes.Aborted, "stale"},
		{&corev1.SetDateLetterRequest{YearId: s.year, StudentIds: leo, GuardianIds: []string{"x"}}, codes.InvalidArgument, "guardian_ids"},
		{&corev1.SetDateLetterRequest{YearId: s.year, StudentIds: leo, ReceivedOn: bad}, codes.InvalidArgument, "received_on"},
	} {
		c.req.IdempotencyKey = key()
		_, err := s.svc.SetDateLetter(s.as(karin), c.req)
		s.refused(c.why, err, c.code, c.why)
	}
	_, err := s.svc.SetDateLetter(context.Background(), &corev1.SetDateLetterRequest{})
	s.refused("nobody signed in", err, codes.Unauthenticated, "no session")
	// Whoever left needs no letter.
	s.exec(`UPDATE student_enrollments SET active_period = daterange(lower(active_period), '2027-01-01') WHERE student_id = $1::uuid`, leo[0])
	if f := family("Norah Keller"); len(f.Children) != 1 {
		t.Errorf("Leo left: %v", f)
	}

	// The list of a coming and of a former year; when all are over, the last one.
	next := s.nextYear()
	if out := list(next); len(out.Families) != 0 || len(out.Years) != 2 {
		t.Error(out)
	}
	s.clock.Set(time.Date(2028, 9, 1, 8, 0, 0, 0, clock.Zurich))
	if out := list(s.year); len(out.Families) == 0 || !out.Years[1].Over || list("").YearId != next {
		t.Error("the years that are over")
	}
	_, err = s.svc.ListDateLetters(s.as(karin), &corev1.ListDateLettersRequest{YearId: "x"})
	s.refused("no year", err, codes.InvalidArgument, "year_id")
	_, err = s.svc.ListSchoolDates(s.as(karin), &corev1.ListSchoolDatesRequest{YearId: key()})
	s.refused("no year", err, codes.NotFound, "year")
	_, err = s.svc.ListSchoolDates(context.Background(), &corev1.ListSchoolDatesRequest{})
	s.refused("nobody signed in", err, codes.Unauthenticated, "no session")
}

// A database that goes away in the middle of a call leaves nothing half stored.
func TestEveryStatement(t *testing.T) {
	s := newSite(t)
	s.nextYear()
	d, _ := s.save(&corev1.SchoolDate{Title: "Elternabend", KindId: s.evening, FirstDay: day("2027-03-04"), Places: at(s.spielhausen, "")})
	draft, _ := s.save(&corev1.SchoolDate{Title: "Entwurf", KindId: s.evening, FirstDay: day("2027-03-04"), Draft: true})
	off, _ := s.save(&corev1.SchoolDate{Title: "Brückentag", KindId: s.dayOff, FirstDay: day("2027-03-19")})
	admin, mother, teacher, lukasID, leo := s.as(karin), s.as(mirjam), s.as(lukas), s.user(lukas), s.student("Leo Keller")
	// A few accounts are enough: each more is told by the same statements.
	s.exec(`UPDATE users SET status = 'NOT_INVITED' WHERE email::text <> ALL ($1::text[])`, []string{karin, mirjam, lukas})
	file := icsFile("x Klausurtag 2027-06-15 2027-06-15")
	if _, err := s.take(s.year, icsFile("s Auffahrtsferien 2027-05-13 2027-05-14"), "Auffahrtsferien"); err != nil {
		t.Fatal(err)
	}
	offDraft, hers := s.titled(s.year, "Auffahrtsferien"), s.guardian(mirjam)
	second, cut := testfx.Faulty(t, s.pool)
	s.with(second)
	const state = `SELECT concat((SELECT string_agg(row_version || title || first_day, ',' ORDER BY date_id) FROM school_dates), (SELECT count(*) FROM school_date_places),
		(SELECT string_agg(row_version || name || first_day, ',' ORDER BY holiday_id) FROM school_holidays), (SELECT count(*) FROM date_kinds), (SELECT count(*) FROM school_date_team), (SELECT count(*) FROM staff_places),
		(SELECT count(*) FROM date_letter_receipts), (SELECT string_agg(dates_released || letter_text, ',') FROM school_date_years), (SELECT count(*) FROM school_date_imports), (SELECT count(*) FROM notifications), (SELECT count(*) FROM admin_audit_log), (SELECT count(*) FROM processed_commands),
		(SELECT version FROM school_settings), (SELECT count(*) FROM domain_events), (SELECT count(*) FROM background_jobs))`
	save := func(d *corev1.SchoolDate) func(string) error {
		return func(key string) error {
			_, err := s.svc.SaveSchoolDate(admin, &corev1.SaveSchoolDateRequest{IdempotencyKey: key, YearId: s.year, Date: d})
			return err
		}
	}
	d.FirstDay, d.LastDay = day("2027-03-11"), day("2027-03-11")
	off.FirstDay, off.LastDay = day("2027-03-22"), day("2027-03-22")
	for _, c := range []struct {
		what string
		do   func(key string) error
	}{
		{"reading as a mother", func(string) error {
			_, err := s.svc.ListSchoolDates(mother, &corev1.ListSchoolDatesRequest{})
			return err
		}},
		{"reading as a teacher", func(string) error {
			_, err := s.svc.ListSchoolDates(teacher, &corev1.ListSchoolDatesRequest{})
			return err
		}},
		{"the letters", func(string) error {
			_, err := s.svc.ListDateLetters(admin, &corev1.ListDateLettersRequest{})
			return err
		}},
		{"where she works", func(string) error {
			_, err := s.svc.GetStaffPlaces(admin, &corev1.GetStaffPlacesRequest{UserId: lukasID})
			return err
		}},
		{"a new date", save(&corev1.SchoolDate{Title: "Neu", KindId: s.evening, FirstDay: day("2027-03-05"), Places: at(s.lernwil, s.os)})},
		{"a moved date", save(d)},
		{"a moved day off", save(off)},
		{"a new day off", save(&corev1.SchoolDate{Title: "Kurs", KindId: s.dayOff, FirstDay: day("2027-03-23")})},
		{"who is there", func(key string) error {
			_, err := s.svc.ChangeDateTeam(admin, &corev1.ChangeDateTeamRequest{IdempotencyKey: key, DateId: d.Id, AddUserIds: []string{lukasID}})
			return err
		}},
		{"herself", func(key string) error {
			_, err := s.svc.ChangeDateTeam(teacher, &corev1.ChangeDateTeamRequest{IdempotencyKey: key, DateId: d.Id, RemoveUserIds: []string{lukasID}})
			return err
		}},
		{"a removed day off", func(key string) error {
			_, err := s.svc.RemoveSchoolDate(admin, &corev1.RemoveSchoolDateRequest{IdempotencyKey: key, Id: off.Id, RowVersion: off.RowVersion + 1})
			return err
		}},
		{"a removed date", func(key string) error {
			_, err := s.svc.RemoveSchoolDate(admin, &corev1.RemoveSchoolDateRequest{IdempotencyKey: key, Id: d.Id, RowVersion: d.RowVersion + 1})
			return err
		}},
		{"a copy", func(key string) error {
			_, err := s.svc.CopySchoolDates(admin, &corev1.CopySchoolDatesRequest{IdempotencyKey: key, YearId: s.year})
			return err
		}},
		{"a release", func(key string) error {
			_, err := s.svc.ReleaseSchoolDates(admin, &corev1.ReleaseSchoolDatesRequest{IdempotencyKey: key, YearId: s.year, DateIds: []string{draft.Id}})
			return err
		}},
		{"a release of a day off", func(key string) error {
			_, err := s.svc.ReleaseSchoolDates(admin, &corev1.ReleaseSchoolDatesRequest{IdempotencyKey: key, YearId: s.year, DateIds: []string{offDraft.Id}})
			return err
		}},
		{"a preview of a file", func(string) error {
			_, err := s.svc.PreviewHolidayFile(admin, &corev1.PreviewHolidayFileRequest{YearId: s.year, File: file})
			return err
		}},
		{"an import", func(key string) error {
			_, err := s.svc.ImportHolidayFile(admin, &corev1.ImportHolidayFileRequest{IdempotencyKey: key, YearId: s.year, File: file,
				Choices: []*corev1.HolidayFileChoice{{Key: "x", State: corev1.HolidayFileState_HOLIDAY_FILE_STATE_NEW}}})
			return err
		}},
		{"the letter", func(string) error {
			_, err := s.svc.GetDateLetter(admin, &corev1.GetDateLetterRequest{GuardianId: hers})
			return err
		}},
		{"the paper", func(string) error {
			return s.svc.ExportDateLetterPdf(&corev1.ExportDateLetterPdfRequest{}, &pieces{ctx: admin})
		}},
		{"the text", func(key string) error {
			_, err := s.svc.SaveDateLetterText(admin, &corev1.SaveDateLetterTextRequest{IdempotencyKey: key, YearId: s.year, Text: "Liebe Eltern"})
			return err
		}},
		{"a kind", func(key string) error {
			_, err := s.svc.SaveDateKind(admin, &corev1.SaveDateKindRequest{IdempotencyKey: key, Kind: &corev1.DateKind{Id: s.talk, RowVersion: 1, Name: "Gespräche"}})
			return err
		}},
		{"a kind that goes", func(key string) error {
			_, err := s.svc.RemoveDateKind(admin, &corev1.RemoveDateKindRequest{IdempotencyKey: key, Id: s.talk})
			return err
		}},
		{"places", func(key string) error {
			_, err := s.svc.SaveStaffPlaces(admin, &corev1.SaveStaffPlacesRequest{IdempotencyKey: key, UserId: lukasID, Places: at(s.lernwil, "")})
			return err
		}},
		{"a letter", func(key string) error {
			_, err := s.svc.SetDateLetter(admin, &corev1.SetDateLetterRequest{IdempotencyKey: key, YearId: s.year, StudentIds: []string{leo}, GuardianIds: []string{hers}, ReceivedOn: day("2027-01-11")})
			return err
		}},
	} {
		once := key()
		cut.EveryStatement(t, s.pool, c.what, state, func() error { return c.do(once) })
	}
}

// One save makes the year longer and moves its last holidays into the new days: the families hear of it, although their children's enrolments only follow now.
func TestDaysOff_theYearMovesToo(t *testing.T) {
	s := newSite(t)
	in, err := s.settings.GetSchoolSettings(s.as(karin), &corev1.GetSchoolSettingsRequest{})
	if err != nil {
		t.Fatal(err)
	}
	c := in.GetSettings().GetCalendar()
	last := time.Date(int(c.LastDay.Year), time.Month(c.LastDay.Month), int(c.LastDay.Day), 0, 0, 0, 0, time.UTC)
	summer := &corev1.Holiday{Name: "Sommerferien", FirstDay: day(last.AddDate(0, 0, 1).Format(time.DateOnly)), LastDay: day(last.AddDate(0, 0, 20).Format(time.DateOnly))}
	save := func() {
		t.Helper()
		if in, err = s.settings.GetSchoolSettings(s.as(karin), &corev1.GetSchoolSettingsRequest{}); err != nil {
			t.Fatal(err)
		}
		if _, err := s.settings.SaveSchoolSettings(s.as(karin), &corev1.SaveSchoolSettingsRequest{IdempotencyKey: key(), ExpectedVersion: in.GetSettings().GetVersion(),
			Section: &corev1.SaveSchoolSettingsRequest_Calendar{Calendar: c}}); err != nil {
			t.Fatal(err)
		}
		if in, err = s.settings.GetSchoolSettings(s.as(karin), &corev1.GetSchoolSettingsRequest{}); err != nil {
			t.Fatal(err)
		}
		c = in.GetSettings().GetCalendar()
	}
	c.Holidays = append(c.Holidays, summer)
	save()
	s.forget()
	for _, h := range c.Holidays {
		if h.Name == "Sommerferien" {
			h.FirstDay = day(last.AddDate(0, 0, 8).Format(time.DateOnly))
		}
	}
	c.LastDay = day(last.AddDate(0, 0, 7).Format(time.DateOnly))
	save()
	if got := s.told(dates.KindMoved); !has(got, mirjam) || !has(got, nora) || !has(got, sandra) || !has(got, lukas) {
		t.Errorf("told: %s", got)
	}
}

// A date of a year that is over holds no site and no level back: it keeps their names, is no longer for anybody, and copying the year leaves it out.
func TestPlaces_ofAYearThatIsOver(t *testing.T) {
	s := newSite(t)
	remove := func() error {
		in, err := s.settings.GetSchoolSettings(s.as(karin), &corev1.GetSchoolSettingsRequest{})
		if err != nil {
			t.Fatal(err)
		}
		levels := in.GetSettings().GetLevels()
		levels = slices.DeleteFunc(levels, func(l *corev1.Level) bool { return l.Id == s.primary })
		_, err = s.settings.SaveSchoolSettings(s.as(karin), &corev1.SaveSchoolSettingsRequest{IdempotencyKey: key(), ExpectedVersion: in.GetSettings().GetVersion(),
			Section: &corev1.SaveSchoolSettingsRequest_Levels{Levels: &corev1.LevelList{Levels: levels, GradeLabels: in.GetSettings().GetGradeLabels()}}})
		return err
	}
	s.save(&corev1.SchoolDate{Title: "Lesenacht", KindId: s.evening, FirstDay: day("2027-03-04"), Places: at(s.spielhausen, s.primary)})
	s.save(&corev1.SchoolDate{Title: "Lager", KindId: s.evening, FirstDay: day("2027-03-05"), Places: at(s.spielhausen, s.primary, s.lernwil, "")})
	next := s.nextYear()
	s.refused("the year still runs", remove(), codes.InvalidArgument, "level_used:Primarschule")
	s.clock.Set(time.Date(2027, 8, 20, 8, 0, 0, 0, clock.Zurich))
	if err := remove(); err != nil {
		t.Fatal(err)
	}
	places := map[string]string{}
	for _, d := range s.list(karin, s.year).GetDates() {
		for _, p := range d.Places {
			places[d.Title] += p.GetGone() + "|" + p.SiteId + ";"
		}
	}
	if places["Lesenacht"] != "Spielhausen · Primarschule|;" || len(strings.Split(places["Lager"], ";")) != 3 || !strings.Contains(places["Lager"], "|"+s.lernwil) {
		t.Errorf("the places: %v", places)
	}
	for _, d := range s.list(sandra, s.year).GetDates() {
		if d.Title == "Lesenacht" {
			t.Error("a family the date was not for sees it")
		}
	}
	out, err := s.svc.CopySchoolDates(s.as(karin), &corev1.CopySchoolDatesRequest{IdempotencyKey: key(), YearId: s.year})
	if err != nil || out.Copied != 1 {
		t.Fatal(out, err)
	}
	for _, d := range s.list(karin, next).GetDates() {
		if d.Title != "Lager" || len(d.Places) != 1 || d.Places[0].SiteId != s.lernwil {
			t.Errorf("the copy: %v", d)
		}
	}
}

// REQ-CUST-GOV-062: a school year in preparation and its dates are the office's. Nobody else finds the year, no calendar has its dates or holidays, and
// nobody hears that one moved.
func TestAYearInPreparation(t *testing.T) {
	s := newSite(t)
	next := s.nextYear()
	s.exec(`UPDATE academic_years SET released_at = NULL WHERE academic_year_id = $1::uuid`, next)
	s.exec(`INSERT INTO school_holidays (academic_year_id, name, first_day, last_day, kind_id) VALUES ($1::uuid, 'Herbstferien', '2027-10-11', '2027-10-22', $2::uuid)`, next, s.holidays)
	saved, err := s.svc.SaveSchoolDate(s.as(karin), &corev1.SaveSchoolDateRequest{IdempotencyKey: key(), YearId: next, Date: &corev1.SchoolDate{Title: "Startfest", KindId: s.evening, FirstDay: day("2027-08-20")}})
	if err != nil {
		t.Fatal(err)
	}
	for _, who := range []string{karin, office} {
		if got := s.list(who, next); len(got.GetDates()) != 2 || len(got.GetYears()) != 2 {
			t.Errorf("%s: %v", who, got)
		}
	}
	// After the last school day too the page opens on the year that ended, never on the one that nobody has released.
	s.clock.Set(time.Date(2027, 7, 20, 8, 0, 0, 0, time.UTC))
	if got := s.list(karin, ""); got.GetYearId() != s.year {
		t.Errorf("in the summer the page of the school admin opens on another year: %v", got.GetYears())
	}
	s.clock.Set(time.Date(2027, 1, 11, 8, 0, 0, 0, time.UTC))
	for _, who := range []string{lukas, mirjam, nora} {
		if got := s.list(who, ""); len(got.GetYears()) != 1 {
			t.Errorf("%s reads that there is a next year: %v", who, got.GetYears())
		}
		_, err := s.svc.ListSchoolDates(s.as(who), &corev1.ListSchoolDatesRequest{YearId: next})
		s.refused(who, err, codes.NotFound, "year")
	}
	q := ical.Asked{From: time.Date(2027, 8, 1, 0, 0, 0, 0, time.UTC)}
	calendars := func() (out string) {
		family, err := ical.Holidays{}.StudentEvents(context.Background(), s.pool, q, s.student("Leo Keller"))
		if err != nil {
			t.Fatal(err)
		}
		staff, err := dates.CalendarSource{Clock: s.clock}.TeacherEvents(context.Background(), s.pool, q, s.user(karin))
		if err != nil {
			t.Fatal(err)
		}
		for _, e := range append(family, staff...) {
			if !e.Start.Before(time.Date(2027, 8, 16, 0, 0, 0, 0, time.UTC)) { // the summer holidays are those of the year that is over
				out += " " + e.Summary
			}
		}
		return out
	}
	if got := calendars(); got != "" {
		t.Errorf("a calendar has%s of the year in preparation", got)
	}
	d := s.list(karin, next).GetDates()
	d = slices.DeleteFunc(d, func(x *corev1.SchoolDate) bool { return x.Id != saved.GetId() })
	d[0].FirstDay, d[0].LastDay = day("2027-08-27"), day("2027-08-27")
	if out, err := s.svc.SaveSchoolDate(s.as(karin), &corev1.SaveSchoolDateRequest{IdempotencyKey: key(), YearId: next, Date: d[0]}); err != nil || out.GetTold() != 0 {
		t.Errorf("moving it tells %d: %v", out.GetTold(), err)
	}
	s.exec(`UPDATE academic_years SET released_at = '2027-06-14' WHERE academic_year_id = $1::uuid`, next)
	if got := calendars(); got != " Herbstferien Startfest" {
		t.Errorf("released, a calendar has%s", got)
	}
	if got := s.list(lukas, next); len(got.GetDates()) != 2 {
		t.Errorf("released, a teacher reads %v", got.GetDates())
	}
}

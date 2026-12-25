package dates_test

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"

	"github.com/helios57/schulkern/backend/internal/clock"
	"github.com/helios57/schulkern/backend/internal/core/dates"
	"github.com/helios57/schulkern/backend/internal/core/ical"
	corev1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/core/v1"
	"github.com/helios57/schulkern/backend/internal/pdf"
	"github.com/helios57/schulkern/backend/internal/pdf/pdftest"
)

// icsFile is a calendar file of "uid title first last" entries, the last day inclusive.
func icsFile(entries ...string) []byte {
	var b strings.Builder
	b.WriteString("BEGIN:VCALENDAR\r\nVERSION:2.0\r\n")
	for _, e := range entries {
		f := strings.Fields(e)
		last, _ := time.Parse(time.DateOnly, f[3])
		fmt.Fprintf(&b, "BEGIN:VEVENT\r\nUID:%s\r\nSUMMARY:%s\r\nDTSTART;VALUE=DATE:%s\r\nDTEND;VALUE=DATE:%s\r\nEND:VEVENT\r\n", f[0], f[1], strings.ReplaceAll(f[2], "-", ""), last.AddDate(0, 0, 1).Format("20060102"))
	}
	b.WriteString("END:VCALENDAR\r\n")
	return []byte(b.String())
}

func (s *site) preview(year string, file []byte) *corev1.PreviewHolidayFileResponse {
	s.t.Helper()
	out, err := s.svc.PreviewHolidayFile(s.as(office), &corev1.PreviewHolidayFileRequest{YearId: year, File: file})
	if err != nil {
		s.t.Fatal(err)
	}
	return out
}

// states are the entries of a file as "title:NEW".
func (s *site) states(year string, file []byte) string {
	s.t.Helper()
	var out []string
	for _, e := range s.preview(year, file).Entries {
		out = append(out, e.Title+":"+strings.TrimPrefix(e.State.String(), "HOLIDAY_FILE_STATE_"))
	}
	return strings.Join(out, " ")
}

// take imports the entries with these titles as the secretary.
func (s *site) take(year string, file []byte, titles ...string) (*corev1.ImportHolidayFileResponse, error) {
	req := &corev1.ImportHolidayFileRequest{IdempotencyKey: key(), YearId: year, File: file}
	for _, e := range s.preview(year, file).Entries {
		if slices.Contains(titles, e.Title) {
			req.Choices = append(req.Choices, &corev1.HolidayFileChoice{Key: e.Key, State: e.State, RowVersion: e.RowVersion})
		}
	}
	return s.svc.ImportHolidayFile(s.as(office), req)
}

func (s *site) releaseAll(year string) *corev1.ReleaseSchoolDatesResponse {
	s.t.Helper()
	var ids []string
	for _, d := range s.list(karin, year).GetDates() {
		if d.Draft {
			ids = append(ids, d.Id)
		}
	}
	out, err := s.svc.ReleaseSchoolDates(s.as(karin), &corev1.ReleaseSchoolDatesRequest{IdempotencyKey: key(), YearId: year, DateIds: ids})
	if err != nil {
		s.t.Fatal(err)
	}
	return out
}

func (s *site) titled(year, title string) *corev1.SchoolDate {
	s.t.Helper()
	list := s.list(karin, year).GetDates()
	i := slices.IndexFunc(list, func(d *corev1.SchoolDate) bool { return d.Title == title })
	if i < 0 {
		s.t.Fatalf("%s is not there: %v", title, list)
	}
	return list[i]
}

// Step UJ-17.E146 (Go): what is read from a calendar file is a draft that changes nothing until its release, and the same file twice adds nothing. What the
// school changed or removed stays unless somebody chooses it.
//
// @UJ-17.E146
func TestHolidayFile(t *testing.T) {
	s := newSite(t)
	next := s.nextYear()
	const days = `SELECT concat((SELECT count(*) FROM school_holidays), ' ', (SELECT count(*) FROM school_days('2027-01-01', '2028-12-31')), ' ', (SELECT version FROM school_settings))`
	before := s.text(days)
	file := icsFile("h Herbstferien 2027-10-11 2027-10-22", "a Allerheiligen 2027-11-01 2027-11-01", "w Weihnachtsferien 2027-12-24 2028-01-07", "s Sommerferien 2028-07-10 2028-08-18", "alt Sportferien 2027-02-08 2027-02-12", "neu Herbstferien 2028-10-09 2028-10-20")
	if out := s.preview(next, file); out.Outside != 2 || out.Skipped != 0 {
		t.Errorf("outside the year: %v", out)
	}
	if got := s.states(next, file); got != "Herbstferien:NEW Allerheiligen:NEW Weihnachtsferien:NEW Sommerferien:NEW" {
		t.Fatal(got)
	}
	if out, err := s.take(next, file, "Herbstferien", "Allerheiligen", "Weihnachtsferien"); err != nil || out.Added != 3 || out.Changed != 0 {
		t.Fatal(out, err)
	}
	// Drafts: the office sees them, and no school day, half-day, lunch, list or calendar changes; nobody hears of them.
	if got := s.text(days); got != before {
		t.Errorf("a draft changes the calendar of the school: %s, before %s", got, before)
	}
	if got := s.states(next, file); got != "Herbstferien:UNCHANGED Allerheiligen:UNCHANGED Weihnachtsferien:UNCHANGED Sommerferien:NEW" {
		t.Errorf("the same file again: %s", got)
	}
	if d := s.titled(next, "Herbstferien"); !d.Draft || !d.DayOff || d.KindId != s.holidays || s.titled(next, "Allerheiligen").KindId != s.dayOff {
		t.Errorf("the draft: %v", d)
	}
	if n := len(s.list(mirjam, next).GetDates()) + len(s.list(lukas, next).GetDates()); n != 0 {
		t.Errorf("a family or a teacher sees %d drafts", n)
	}
	calendar := func() string {
		list, err := ical.Holidays{}.StudentEvents(context.Background(), s.pool, ical.Asked{From: time.Date(2027, 10, 1, 0, 0, 0, 0, time.UTC)}, s.student("Leo Keller"))
		if err != nil {
			t.Fatal(err)
		}
		staff, err := dates.CalendarSource{Clock: s.clock}.TeacherEvents(context.Background(), s.pool, ical.Asked{From: time.Date(2027, 10, 1, 0, 0, 0, 0, time.UTC)}, s.user(karin))
		if err != nil {
			t.Fatal(err)
		}
		out := ""
		for _, e := range append(list, staff...) {
			out += e.Summary + " "
		}
		return out
	}
	if got := calendar(); got != "" {
		t.Errorf("a calendar has the drafts %s", got)
	}
	// A draft is edited like any other date and stays one; the file changes, and what the school changed stays.
	d := s.titled(next, "Allerheiligen")
	d.Title, d.Draft = "Allerheiligen (schulfrei)", false
	if _, err := s.svc.SaveSchoolDate(s.as(karin), &corev1.SaveSchoolDateRequest{IdempotencyKey: key(), YearId: next, Date: d}); err != nil {
		t.Fatal(err)
	}
	if d = s.titled(next, "Allerheiligen (schulfrei)"); !d.Draft || !d.DayOff {
		t.Errorf("an edited draft: %v", d)
	}
	if out := s.releaseAll(next); out.Released != 3 || out.Told != 0 || s.text(`SELECT count(*)::text FROM notifications`) != "0" {
		t.Errorf("the release: %v, and it has no notice of its own", out)
	}
	if got := calendar(); got != "Herbstferien Allerheiligen (schulfrei) Weihnachtsferien " {
		t.Errorf("released, a calendar has %s", got)
	}
	if s.text(`SELECT count(*)::text FROM school_dates`) != "0" || s.text(`SELECT string_agg(name, ',' ORDER BY first_day) FROM school_holidays WHERE academic_year_id = $1::uuid`, next) != "Herbstferien,Allerheiligen (schulfrei),Weihnachtsferien" {
		t.Error("a holiday is a row of school_holidays alone")
	}
	if s.text(days) == before {
		t.Error("released, the school days are the same ones")
	}
	// The canton moves the autumn holidays; its program gives every entry another UID.
	file = icsFile("h2 Herbstferien 2027-10-18 2027-10-29", "a2 Allerheiligen 2027-11-01 2027-11-01", "w2 Weihnachtsferien 2027-12-24 2028-01-07")
	if got := s.states(next, file); got != "Herbstferien:CHANGED Allerheiligen:OWN Weihnachtsferien:UNCHANGED" {
		t.Errorf("a new file: %s", got)
	}
	if out, err := s.take(next, file, "Herbstferien"); err != nil || out.Added != 0 || out.Changed != 1 {
		t.Fatal(out, err)
	}
	if got := calendar(); !strings.Contains(got, "Herbstferien") || s.text(`SELECT first_day::text FROM school_holidays WHERE name = 'Herbstferien' AND academic_year_id = $1::uuid`, next) != "2027-10-11" {
		t.Errorf("the released holiday moved before the release: %s", got)
	}
	if got := s.states(next, file); got != "Herbstferien:UNCHANGED Allerheiligen:OWN Weihnachtsferien:UNCHANGED" {
		t.Errorf("while the draft waits: %s", got)
	}
	if out := s.releaseAll(next); out.Released != 1 || out.Told == 0 {
		t.Errorf("a released holiday that moves tells everyone: %v", out)
	}
	if d := s.titled(next, "Herbstferien"); d.Draft || iso(d.FirstDay) != "2027-10-18" || iso(d.MovedFrom) != "2027-10-11" || iso(d.MovedFromLast) != "2027-10-22" || s.text(`SELECT count(*)::text FROM school_holidays WHERE academic_year_id = $1::uuid`, next) != "3" {
		t.Errorf("moved: %v", d)
	}
	if got := s.states(next, file); got != "Herbstferien:UNCHANGED Allerheiligen:OWN Weihnachtsferien:UNCHANGED" {
		t.Errorf("after the release: %s", got)
	}
	// Chosen, the file wins over the school's own words; what she removed comes back only when it is chosen.
	if _, err := s.take(next, file, "Allerheiligen"); err != nil {
		t.Fatal(err)
	}
	s.releaseAll(next)
	if s.titled(next, "Allerheiligen").Draft {
		t.Error("the chosen entry is a draft still")
	}
	if _, err := s.remove(s.titled(next, "Weihnachtsferien")); err != nil {
		t.Fatal(err)
	}
	if got := s.states(next, file); got != "Herbstferien:UNCHANGED Allerheiligen:UNCHANGED Weihnachtsferien:REMOVED" {
		t.Errorf("removed: %s", got)
	}
	// Removed too when the file names it otherwise.
	if got := s.states(next, icsFile("w3 Weihnachtsferien 2027-12-24 2028-01-07")); got != "Weihnachtsferien:REMOVED" {
		t.Errorf("removed, under another UID: %s", got)
	}
}

// Holidays typed by hand are found by their days or their name and are the school's own; the same name twice is matched by its days alone.
func TestHolidayFile_typedByHand(t *testing.T) {
	s := newSite(t)
	next := s.nextYear()
	s.exec(`INSERT INTO school_holidays (academic_year_id, name, first_day, last_day) VALUES ($1::uuid, 'Herbst', '2027-10-11', '2027-10-22'), ($1::uuid, 'sommerferien', '2028-07-10', '2028-08-11'),
		($1::uuid, 'Feiertag', '2027-11-01', '2027-11-01'), ($1::uuid, 'Feiertag', '2027-12-08', '2027-12-08')`, next)
	file := icsFile("1 Herbstferien 2027-10-11 2027-10-22", "2 Sommerferien 2028-07-10 2028-08-18", "3 Feiertag 2027-11-01 2027-11-01", "4 Feiertag 2028-06-15 2028-06-15")
	if got := s.states(next, file); got != "Herbstferien:OWN Feiertag:UNCHANGED Feiertag:NEW Sommerferien:OWN" {
		t.Errorf("typed by hand: %s", got)
	}
	// A draft that is thrown away leaves the holiday as it is.
	if _, err := s.take(next, file, "Sommerferien"); err != nil {
		t.Fatal(err)
	}
	d := s.titled(next, "Sommerferien")
	if d.Replaces == "" || !d.Draft {
		t.Fatalf("the draft: %v", d)
	}
	if out, err := s.remove(d); err != nil || out.Told != 0 {
		t.Fatal(out, err)
	}
	if got := s.states(next, file); got != "Herbstferien:OWN Feiertag:UNCHANGED Feiertag:NEW Sommerferien:OWN" {
		t.Errorf("the draft is gone: %s", got)
	}
	// The holiday goes while a draft of it waits: the draft is a new one.
	if _, err := s.take(next, file, "Sommerferien"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.remove(s.titled(next, "sommerferien")); err != nil {
		t.Fatal(err)
	}
	if d := s.titled(next, "Sommerferien"); d.Replaces != "" {
		t.Errorf("it replaces nothing: %v", d)
	}
	s.releaseAll(next)
	if s.text(`SELECT count(*)::text FROM school_holidays WHERE name = 'Sommerferien' AND academic_year_id = $1::uuid`, next) != "1" {
		t.Error("the draft became no holiday")
	}
}

func TestHolidayFile_refusals(t *testing.T) {
	s := newSite(t)
	good := icsFile("x Brücke 2027-05-07 2027-05-07")
	for _, c := range []struct {
		year, why string
		file      []byte
		code      codes.Code
	}{
		{s.year, "file", []byte("%PDF"), codes.InvalidArgument}, {s.year, "file_size", make([]byte, ical.MaxFile+1), codes.InvalidArgument},
		{"", "year_id", good, codes.InvalidArgument}, {key(), "year", good, codes.NotFound},
	} {
		_, err := s.svc.PreviewHolidayFile(s.as(office), &corev1.PreviewHolidayFileRequest{YearId: c.year, File: c.file})
		s.refused("preview "+c.why, err, c.code, c.why)
		_, err = s.svc.ImportHolidayFile(s.as(office), &corev1.ImportHolidayFileRequest{IdempotencyKey: key(), YearId: c.year, File: c.file, Choices: []*corev1.HolidayFileChoice{{Key: "x"}}})
		s.refused("import "+c.why, err, c.code, c.why)
	}
	send := func(choices ...*corev1.HolidayFileChoice) error {
		_, err := s.svc.ImportHolidayFile(s.as(office), &corev1.ImportHolidayFileRequest{IdempotencyKey: key(), YearId: s.year, File: good, Choices: choices})
		return err
	}
	fresh := &corev1.HolidayFileChoice{Key: "x", State: corev1.HolidayFileState_HOLIDAY_FILE_STATE_NEW}
	s.refused("nothing chosen", send(), codes.InvalidArgument, "choices")
	s.refused("an entry of another file", send(&corev1.HolidayFileChoice{Key: "y"}), codes.Aborted, "stale")
	s.refused("the same one twice", send(fresh, fresh), codes.Aborted, "stale")
	s.exec(`INSERT INTO school_holidays (academic_year_id, name, first_day, last_day) SELECT $1::uuid, 'x', '2027-02-01', '2027-02-01' FROM generate_series(1, $2 - (SELECT count(*)::int FROM school_holidays WHERE academic_year_id = $1::uuid))`, s.year, dates.MaxDaysOff)
	s.refused("one more than a year has", send(fresh), codes.FailedPrecondition, "too_many")
	s.exec(`DELETE FROM school_holidays WHERE name = 'x'`)
	if err := send(fresh); err != nil {
		t.Fatal(err)
	}
	s.refused("a preview of before", send(fresh), codes.Aborted, "stale")
	s.clock.Set(time.Date(2027, 9, 1, 8, 0, 0, 0, clock.Zurich))
	s.refused("a year that is over", send(fresh), codes.FailedPrecondition, "year_over")
	_, err := s.svc.ImportHolidayFile(context.Background(), &corev1.ImportHolidayFileRequest{File: good, Choices: []*corev1.HolidayFileChoice{fresh}})
	s.refused("nobody", err, codes.Unauthenticated, "no session")
}

type pieces struct {
	grpc.ServerStream
	ctx  context.Context
	data []byte
	name string
}

func (p *pieces) Context() context.Context { return p.ctx }
func (p *pieces) Send(m *corev1.ExportDateLetterPdfResponse) error {
	p.data, p.name = append(p.data, m.File.Data...), m.File.FileName
	return nil
}

// Step UJ-17.E148 (Go): the letter has the released dates for the parents, those of a site and a level or those of the children of a family, each with their names;
// nothing for the team, no draft and nobody whom a pickup restriction keeps apart. The page and the paper say the same.
//
// @UJ-17.E148
func TestDateLetter(t *testing.T) {
	s := newSite(t)
	for _, d := range []*corev1.SchoolDate{
		{Title: "Fest", FirstDay: day("2026-09-04"), Place: "Schulwiese", StartsAt: "17:00", EndsAt: "22:00"},
		{Title: "Abend-OS", FirstDay: day("2027-03-02"), Places: at(s.lernwil, s.os), StartsAt: "19:00", Note: "Mit Frau Dvořák"},
		{Title: "Abend-Primar", FirstDay: day("2027-03-03"), Places: at(s.spielhausen, s.primary)},
		{Title: "Team", FirstDay: day("2027-03-04"), TeamOnly: true},
		{Title: "Entwurf", FirstDay: day("2027-03-05"), Draft: true},
		{Title: "Lager", FirstDay: day("2027-05-24"), LastDay: day("2027-05-28"), Places: at("", s.primary)},
	} {
		d.KindId = s.evening
		s.save(d)
	}
	moved := s.titled("", "Lager")
	moved.FirstDay, moved.LastDay = day("2027-05-31"), day("2027-06-04")
	s.save(moved)
	text := func(year, text string, version int64) error {
		_, err := s.svc.SaveDateLetterText(s.as(karin), &corev1.SaveDateLetterTextRequest{IdempotencyKey: key(), YearId: year, Text: text, TextVersion: version})
		return err
	}
	if err := text(s.year, "Liebe Eltern\r\n\r\nDas sind die Termine.", 0); err != nil {
		t.Fatal(err)
	}
	s.refused("an old form", text(s.year, "x", 0), codes.Aborted, "stale")
	s.refused("too long", text(s.year, strings.Repeat("ä", dates.MaxLetter+1), 1), codes.InvalidArgument, "text")
	s.refused("no year", text("", "x", 0), codes.InvalidArgument, "year_id")
	letter := func(req *corev1.GetDateLetterRequest) (string, *corev1.GetDateLetterResponse) {
		t.Helper()
		out, err := s.svc.GetDateLetter(s.as(office), req)
		if err != nil {
			t.Fatal(err)
		}
		var list []string
		for _, d := range out.Dates {
			if d.DayOff {
				continue
			}
			list = append(list, strings.TrimSuffix(d.Title+":"+strings.Join(d.Children, "+"), ":"))
		}
		return strings.Join(list, " "), out
	}
	paper := func(req *corev1.GetDateLetterRequest) string {
		t.Helper()
		out := &pieces{ctx: s.as(office)}
		if err := s.svc.ExportDateLetterPdf(&corev1.ExportDateLetterPdfRequest{Letter: req}, out); err != nil {
			t.Fatal(err)
		}
		if out.name != "termine-2026-27.pdf" {
			t.Errorf("the file is called %s", out.name)
		}
		return string(pdftest.Plain(out.data))
	}
	says := func(doc string, want bool, texts ...string) {
		t.Helper()
		for _, x := range texts {
			if strings.Contains(doc, string(pdf.Literal(x))) != want {
				t.Errorf("the paper has %q: %v", x, !want)
			}
		}
	}

	leo := &corev1.GetDateLetterRequest{GuardianId: strings.ToUpper(s.guardian(mirjam))}
	got, out := letter(leo)
	if got != "Fest:Leo+Norah Abend-OS:Norah Abend-Primar:Leo Lager:Leo" || len(out.Children) != 2 || out.TextVersion != 1 || out.Text != "Liebe Eltern\n\nDas sind die Termine." || out.YearId != s.year || out.School == "" {
		t.Errorf("the family Keller: %s, %v", got, out)
	}
	if !slices.ContainsFunc(out.Dates, func(d *corev1.SchoolDate) bool { return d.DayOff }) {
		t.Error("the holidays are missing")
	}
	doc := paper(leo)
	says(doc, true, "Termine des Schuljahres 2026/27", "Mirjam Keller", "Familie von Leo Keller (3./4. Klasse), Norah Keller (OS 7/8)", "Liebe Eltern", "Das sind die Termine.", "Fr, 04.09.2026", "17:00–22:00 · Schulwiese", "ab 19:00",
		"Mit Frau Dvořák", "Für Norah", "Für Leo, Norah", "Mo, 31.05. – Fr, 04.06.2027", "verschoben vom 24.05.–28.05.")
	says(doc, false, "Team", "Entwurf")

	upper := &corev1.GetDateLetterRequest{YearId: s.year, SiteId: strings.ToUpper(s.lernwil), LevelId: s.os}
	if got, out := letter(upper); got != "Fest Abend-OS" || len(out.Children) != 0 || len(out.Sites) != 2 {
		t.Errorf("Lernwil, OS: %s", got)
	}
	doc = paper(upper)
	says(doc, true, "Lernwil · Orientierungsschule", "Abend-OS")
	says(doc, false, "Abend-Primar", "Für Norah")
	if got, _ := letter(&corev1.GetDateLetterRequest{}); got != "Fest Abend-OS Abend-Primar Lager" {
		t.Errorf("the whole school: %s", got)
	}

	// Sandra becomes a guardian of Leo and Norah too: each letter names the children of its recipient, and nobody connects the families.
	link := func(address string, students ...string) {
		for _, x := range students {
			s.exec(`INSERT INTO student_guardians (student_id, guardian_id, custody, academic_view, billing, pickup, consent_authority, info_only, valid_period)
				SELECT $1::uuid, guardian_id, true, true, false, false, false, false, '[2026-08-17,)' FROM guardians WHERE user_id = $2::uuid`, s.student(x), s.user(address))
		}
	}
	names := func(req *corev1.GetDateLetterRequest) string {
		_, out := letter(req)
		var list []string
		for _, c := range out.Children {
			list = append(list, c.Name)
		}
		return strings.Join(out.Guardians, "+") + ": " + strings.Join(list, "+")
	}
	link(sandra, "Leo Keller", "Norah Keller")
	hers := &corev1.GetDateLetterRequest{GuardianId: s.guardian(sandra)}
	if a, b := names(leo), names(hers); a != "Mirjam Keller: Leo Keller+Norah Keller" || b != "Sandra Wyss: Leo Keller+Mael Wyss+Norah Keller" {
		t.Errorf("a letter each: %s, %s", a, b)
	}
	// A restriction for Leo that names her: his sister does not carry his name to her, neither on the page nor on the paper, also in one household with his mother.
	s.exec(`INSERT INTO pickup_restrictions (student_id, guardian_id, reference, valid_period, recorded_at)
		SELECT $1::uuid, guardian_id, 'KESB 1', '[2027-03-01,)', $3 FROM guardians WHERE user_id = $2::uuid`, s.student("Leo Keller"), s.user(sandra), s.clock.Now())
	s.exec(`WITH h AS (INSERT INTO households (postal_code, town, country_code) VALUES ('9998', 'Lernwil', 'CH') RETURNING household_id)
		UPDATE guardians SET household_id = (SELECT household_id FROM h) WHERE user_id = ANY($1::uuid[])`, []string{s.user(mirjam), s.user(sandra)})
	if a, b := names(leo), names(hers); a != "Mirjam Keller: Leo Keller+Norah Keller" || b != "Sandra Wyss: Mael Wyss+Norah Keller" {
		t.Errorf("a restriction: %s, %s", a, b)
	}
	if doc := paper(hers); strings.Contains(doc, "Leo") {
		t.Error("the paper names the child a restriction keeps from her")
	}
	// Two children from two relationships: the father of Leo alone reads nothing of Norah, though they live together.
	s.exec(`DELETE FROM student_guardians WHERE guardian_id = $1::uuid AND student_id = $2::uuid`, s.guardian(sandra), s.student("Mael Wyss"))
	if b := names(hers); b != "Sandra Wyss: Norah Keller" {
		t.Errorf("the father of one: %s", b)
	}
	if doc := paper(hers); strings.Contains(doc, "Leo") {
		t.Error("the paper for the parent of one names the other child")
	}

	for _, c := range []struct {
		req  *corev1.GetDateLetterRequest
		code codes.Code
		why  string
	}{
		{&corev1.GetDateLetterRequest{StudentId: "x"}, codes.InvalidArgument, "student_id"}, {&corev1.GetDateLetterRequest{GuardianId: "x"}, codes.InvalidArgument, "guardian_id"},
		{&corev1.GetDateLetterRequest{StudentId: s.student("Leo Keller")}, codes.NotFound, "letter"}, {&corev1.GetDateLetterRequest{SiteId: "x"}, codes.InvalidArgument, "site_id"},
		{&corev1.GetDateLetterRequest{LevelId: "x"}, codes.InvalidArgument, "level_id"}, {&corev1.GetDateLetterRequest{YearId: "x"}, codes.InvalidArgument, "year_id"},
		{&corev1.GetDateLetterRequest{GuardianId: key()}, codes.NotFound, "letter"}, {&corev1.GetDateLetterRequest{YearId: key()}, codes.NotFound, "year"},
	} {
		_, err := s.svc.GetDateLetter(s.as(office), c.req)
		s.refused(c.why, err, c.code, c.why)
		s.refused(c.why, s.svc.ExportDateLetterPdf(&corev1.ExportDateLetterPdfRequest{Letter: c.req}, &pieces{ctx: s.as(office)}), c.code, c.why)
	}
	s.refused("nobody", s.svc.ExportDateLetterPdf(&corev1.ExportDateLetterPdfRequest{}, &pieces{ctx: context.Background()}), codes.Unauthenticated, "no session")

	// Many dates go on over pages, and a year without any says so. A text alone keeps the year from being removed with a click.
	for i := range 60 {
		s.exec(`INSERT INTO school_dates (academic_year_id, kind_id, title, first_day, last_day, note) VALUES ($1::uuid, $2::uuid, 'Viele', '2027-04-01', '2027-04-01', $3)`, s.year, s.evening, fmt.Sprint("Nummer ", i))
	}
	if doc := paper(upper); strings.Count(doc, "/Type /Page ") < 3 {
		t.Error("sixty dates on fewer than three pages")
	}
	next := s.nextYear()
	if err := text(next, "Willkommen", 0); err != nil {
		t.Fatal(err)
	}
	if has, err := dates.HasDates(context.Background(), s.pool, next); err != nil || !has {
		t.Error("the text of the letter does not keep the year", err)
	}
	if got, out := letter(&corev1.GetDateLetterRequest{YearId: next}); got != "" || out.Text != "Willkommen" {
		t.Errorf("the next year: %s %v", got, out)
	}
}

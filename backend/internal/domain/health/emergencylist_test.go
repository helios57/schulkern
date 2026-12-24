package health_test

import (
	"bytes"
	"context"
	"slices"
	"strings"
	"testing"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"

	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/lists"
	"github.com/helios57/schulkern/backend/internal/crypto"
	"github.com/helios57/schulkern/backend/internal/domain/health"
	healthv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/health/v1"
	"github.com/helios57/schulkern/backend/internal/pdf/pdftest"
)

// The important information of these tests; leaks looks for its words everywhere.
const info = "Kinderallergologe anrufen, Spray im Rucksack"

// pieces collects what a stream sends.
type pieces[T any] struct {
	grpc.ServerStream
	ctx context.Context
	got []*T
}

func (p *pieces[T]) Context() context.Context { return p.ctx }
func (p *pieces[T]) Send(m *T) error          { p.got = append(p.got, m); return nil }

func (s *site) wall(ctx context.Context) ([]*healthv1.EmergencyListChild, error) {
	out := &pieces[healthv1.GetEmergencyListResponse]{ctx: ctx}
	err := s.svc.EmergencyList().GetEmergencyList(&healthv1.GetEmergencyListRequest{}, out)
	var all []*healthv1.EmergencyListChild
	for _, p := range out.got {
		all = append(all, p.Children...)
	}
	return all, err
}

// on is a child of the list a person reads.
func (s *site) on(ctx context.Context, id string) *healthv1.EmergencyListChild {
	s.t.Helper()
	all, err := s.wall(ctx)
	s.ok(err)
	i := slices.IndexFunc(all, func(c *healthv1.EmergencyListChild) bool { return c.Child.StudentId == id })
	if i < 0 {
		s.t.Fatal("the child is not on the list")
	}
	return all[i]
}

func (s *site) print(ctx context.Context, req *healthv1.PrintEmergencyListRequest) (string, []byte, error) {
	out := &pieces[healthv1.PrintEmergencyListResponse]{ctx: ctx}
	err := s.svc.EmergencyList().PrintEmergencyList(req, out)
	var file bytes.Buffer
	name := ""
	for i, p := range out.got {
		if i == 0 {
			name = p.File.FileName
		}
		file.Write(p.File.Data)
	}
	return name, file.Bytes(), err
}

func (s *site) important(ctx context.Context, id string) *healthv1.GetImportantInfoResponse {
	s.t.Helper()
	out, err := s.svc.EmergencyList().GetImportantInfo(ctx, &healthv1.GetImportantInfoRequest{StudentId: id})
	s.ok(err)
	return out
}

func (s *site) enter(ctx context.Context, id string, version int64, text string) (int64, error) {
	out, err := s.svc.EmergencyList().SaveImportantInfo(ctx, &healthv1.SaveImportantInfoRequest{IdempotencyKey: key(), StudentId: id, RowVersion: version, Text: text})
	return out.GetRowVersion(), err
}

func (s *site) report(ctx context.Context, id string, version int64, text string) error {
	_, err := s.svc.EmergencyList().ReportImportantInfo(ctx, &healthv1.ReportImportantInfoRequest{IdempotencyKey: key(), StudentId: id, RowVersion: version, Text: text})
	return err
}

func (s *site) decide(ctx context.Context, id string, version, report int64, confirm bool) error {
	_, err := s.svc.EmergencyList().DecideImportantInfoReport(ctx, &healthv1.DecideImportantInfoReportRequest{IdempotencyKey: key(), StudentId: id, RowVersion: version, ReportVersion: report, Confirm: confirm})
	return err
}

func (s *site) agree(ctx context.Context, id string, yes bool) error {
	_, err := s.svc.EmergencyList().SetEmergencyListConsent(ctx, &healthv1.SetEmergencyListConsentRequest{IdempotencyKey: key(), StudentId: id, Agree: yes})
	return err
}

func (s *site) tasks() *healthv1.GetEmergencyListTasksResponse {
	s.t.Helper()
	out, err := s.svc.EmergencyList().GetEmergencyListTasks(s.as("Andrea Brunner"), &healthv1.GetEmergencyListTasksRequest{})
	s.ok(err)
	return out
}

// Step UJ-06.S80 (Go): the office and the coach write the text, sealed and logged; the guardians and the coach are told without it.
func TestImportantInfo_enteredOnce(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	andrea, lukas, mirjam := s.as("Andrea Brunner"), s.as("Lukas Meier"), s.as("Mirjam Keller")
	if got := s.important(andrea, s.leo); got.RowVersion != 0 || got.Text.Text != "" || !got.CanChange || !got.CanDecide || got.CanReport || got.OnList {
		t.Fatalf("before: %+v", got)
	}
	v, err := s.enter(andrea, s.leo, 0, "  "+info+"\r\nzweite Zeile ")
	if err != nil || v != 1 {
		t.Fatalf("saved: %d, %v", v, err)
	}
	same(t, "told", s.told(health.KindImportantChanged), "Lukas Meier, Mirjam Keller")
	got := s.important(lukas, s.leo)
	if got.Text.Text != info+"\nzweite Zeile" || got.ChangedByName != "Andrea Brunner" || !got.CanChange || got.CanDecide || got.CanReport {
		t.Errorf("the coach reads %+v", got)
	}
	if v, err = s.enter(lukas, s.leo, 1, info); err != nil || v != 2 {
		t.Fatalf("the coach: %d, %v", v, err)
	}
	if v, err = s.enter(lukas, s.leo, 2, info); err != nil || v != 2 {
		t.Errorf("the same text again: %d, %v", v, err)
	}
	if got = s.important(mirjam, s.leo); got.Text.Text != info || got.CanChange || got.CanDecide || !got.CanReport {
		t.Errorf("the mother reads %+v", got)
	}
	_, err = s.enter(andrea, s.leo, 1, "alt")
	want(t, "an old version", err, codes.Aborted, "stale")
	_, err = s.enter(andrea, s.leo, 2, strings.Repeat("ä", 501))
	want(t, "too long", err, codes.InvalidArgument, "text")
	_, err = s.enter(andrea, "x", 2, "")
	want(t, "no child", err, codes.InvalidArgument, "student_id")
	if v, err = s.enter(andrea, s.leo, 2, " "); err != nil || v != 3 || s.important(andrea, s.leo).Text.Text != "" {
		t.Errorf("removed: %d, %v", v, err)
	}
	same(t, "the log", s.entries(), `CREATE Andrea Brunner/SECRETARY Leo important_info IMPORTANT_INFO
READ Lukas Meier/TEACHER Leo important_info IMPORTANT_INFO
UPDATE Lukas Meier/TEACHER Leo important_info IMPORTANT_INFO
READ Mirjam Keller/GUARDIAN Leo important_info IMPORTANT_INFO
DELETE Andrea Brunner/SECRETARY Leo important_info IMPORTANT_INFO`)
	s.valid()
	s.clock.Advance(11 * time.Minute)
	_, err = s.svc.EmergencyList().GetImportantInfo(andrea, &healthv1.GetImportantInfoRequest{StudentId: s.leo})
	want(t, "an old second factor", err, codes.FailedPrecondition, "STEP_UP_REQUIRED")
	_, err = s.enter(lukas, s.leo, 3, info)
	want(t, "saving with an old second factor", err, codes.FailedPrecondition, "STEP_UP_REQUIRED")
	_, err = s.wall(andrea)
	want(t, "the list with an old second factor", err, codes.FailedPrecondition, "STEP_UP_REQUIRED")
	_, _, err = s.print(andrea, &healthv1.PrintEmergencyListRequest{})
	want(t, "printing with an old second factor", err, codes.FailedPrecondition, "STEP_UP_REQUIRED")
	s.important(mirjam, s.leo) // a guardian owes none
}

// Steps UJ-06.S81 and E81 (Go): what a guardian reports holds once the office has confirmed it.
func TestImportantInfo_reported(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	andrea, lukas, mirjam := s.as("Andrea Brunner"), s.as("Lukas Meier"), s.as("Mirjam Keller")
	s.ok(s.report(mirjam, s.leo, 0, info))
	same(t, "told of the report", s.told(health.KindImportantReported), "Andrea Brunner")
	got := s.important(andrea, s.leo)
	if got.Text.Text != "" || got.Report.GetText().GetText() != info || got.Report.ReportedByName != "Mirjam Keller" {
		t.Fatalf("the report: %+v", got)
	}
	if x := s.important(lukas, s.leo); x.Report != nil {
		t.Errorf("the coach reads the report: %+v", x)
	}
	if x := s.tasks(); len(x.Reports) != 1 || x.Reports[0].StudentName != "Leo Keller" {
		t.Errorf("the task: %+v", x)
	}
	first := got.Report.RowVersion
	s.ok(s.report(mirjam, s.leo, 0, info+", neu"))
	want(t, "a report she has not seen", s.decide(andrea, s.leo, 0, first, true), codes.Aborted, "stale")
	want(t, "the coach decides", s.decide(lukas, s.leo, 0, first, true), codes.PermissionDenied, "student")
	next := s.important(mirjam, s.leo).Report.RowVersion
	if _, err := s.enter(lukas, s.leo, 0, "Bus Nummer 4"); err != nil {
		t.Fatal(err)
	}
	want(t, "over a text she has not seen", s.decide(andrea, s.leo, 0, next, true), codes.Aborted, "stale")
	want(t, "a report on an old text", s.report(mirjam, s.leo, 0, "x"), codes.Aborted, "stale")
	s.ok(s.decide(andrea, s.leo, 1, next, true))
	if got = s.important(mirjam, s.leo); got.Text.Text != info+", neu" || got.Report != nil || got.ChangedByName != "Andrea Brunner" {
		t.Errorf("confirmed: %+v", got)
	}
	want(t, "decided before", s.decide(andrea, s.leo, 2, next, true), codes.Aborted, "stale")

	// Not taken over: the old text holds, and whoever reported it is told.
	s.ok(s.report(mirjam, s.leo, 2, ""))
	s.ok(s.decide(andrea, s.leo, 2, s.important(andrea, s.leo).Report.RowVersion, false))
	same(t, "told", s.told(health.KindImportantDeclined), "Mirjam Keller")
	if got = s.important(mirjam, s.leo); got.Text.Text != info+", neu" || got.Report != nil {
		t.Errorf("not taken over: %+v", got)
	}
	// A report that says what holds takes the open one back; without one it is nothing.
	s.ok(s.report(mirjam, s.leo, 2, "anders"))
	s.ok(s.report(mirjam, s.leo, 2, info+", neu"))
	if got = s.important(mirjam, s.leo); got.Report != nil {
		t.Errorf("taken back: %+v", got.Report)
	}
	same(t, "nothing to take back", s.since(func() { s.ok(s.report(mirjam, s.leo, 2, info+", neu")) }), "")
}

// While the school has no active secretary, the school admins hear of a report.
func TestImportantInfo_withoutASecretary(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	s.as("Karin Tobler")
	s.exec(`UPDATE users SET status = 'LOCKED' WHERE roles = $1`, int32(authz.RoleSecretary))
	s.ok(s.report(s.as("Mirjam Keller"), s.leo, 0, info))
	if got := s.told(health.KindImportantReported); !strings.Contains(got, "Karin Tobler") {
		t.Errorf("told: %q", got)
	}
}

// Step UJ-06.S82 (Go): the text stands on the list once a guardian agrees, and only then.
func TestEmergencyList_consent(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	andrea, mirjam, claudia := s.as("Andrea Brunner"), s.as("Mirjam Keller"), s.as("Claudia Schmid")
	if c := s.on(claudia, s.leo); c.Important || c.Text != "" || c.Child.BirthDate != nil || len(c.Child.Emails) != 0 || c.ClassId == "" {
		t.Errorf("nothing entered: %+v", c)
	}
	_, err := s.enter(andrea, s.leo, 0, info)
	s.ok(err)
	same(t, "read without the consent", s.since(func() {
		if c := s.on(claudia, s.leo); !c.Important || c.Text != "" {
			t.Errorf("without the consent: %+v", c)
		}
	}), "")
	s.ok(s.agree(mirjam, s.leo, true))
	s.ok(s.agree(mirjam, s.leo, true))
	same(t, "read with it", s.since(func() {
		if c := s.on(claudia, s.leo); c.Text != info {
			t.Errorf("with the consent: %+v", c)
		}
	}), "READ Claudia Schmid/CARE_STAFF Leo important_info EMERGENCY_LIST")
	if got := s.important(mirjam, s.leo); !got.OnList || got.ConsentByName != "Mirjam Keller" || got.ConsentAt == nil {
		t.Errorf("the consent: %+v", got)
	}
	s.ok(s.agree(mirjam, s.leo, false))
	s.ok(s.agree(mirjam, s.leo, false))
	if c := s.on(claudia, s.leo); c.Text != "" || !c.Important {
		t.Errorf("taken back: %+v", c)
	}
	if got := s.important(mirjam, s.leo); got.OnList || got.ConsentAt == nil {
		t.Errorf("taken back: %+v", got)
	}
}

// Step UJ-06.S83 (Go): the page on the wall, its foot, and what a print leaves behind.
func TestPrintEmergencyList(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	andrea, karin, mirjam := s.as("Andrea Brunner"), s.as("Karin Tobler"), s.as("Mirjam Keller")
	mael := s.student("Mael", "Wyss")
	for _, id := range []string{s.leo, mael} {
		_, err := s.enter(andrea, id, 0, info)
		s.ok(err)
	}
	s.ok(s.agree(mirjam, s.leo, true))
	e := s.svc.EmergencyList()
	was, err := e.GetEmergencyListSettings(karin, &healthv1.GetEmergencyListSettingsRequest{})
	s.ok(err)
	if was.SchoolPhone != "" || !strings.Contains(was.Numbers, "145 Tox Info Suisse") || !strings.HasPrefix(was.Sentence, "Vertraulich: nur für das Team.") {
		t.Errorf("the foot at the start: %+v", was)
	}
	set := func(v int64, phone, numbers, sentence string) error {
		_, err := e.SaveEmergencyListSettings(karin, &healthv1.SaveEmergencyListSettingsRequest{IdempotencyKey: key(), RowVersion: v, SchoolPhone: phone, Numbers: numbers, Sentence: sentence})
		return err
	}
	want(t, "no number", set(1, "abc", "", ""), codes.InvalidArgument, "school_phone")
	want(t, "too long numbers", set(1, "", strings.Repeat("1", 301), ""), codes.InvalidArgument, "numbers")
	want(t, "a too long sentence", set(1, "", "", strings.Repeat("1", 301)), codes.InvalidArgument, "sentence")
	s.ok(set(1, "044 000 33 00", was.Numbers, "Nur im\nTeamzimmer aufhängen."))
	want(t, "an old version", set(1, "", "", ""), codes.Aborted, "stale")
	s.ok(set(2, "044 000 33 00", "", "Nur im Teamzimmer aufhängen.")) // the same again
	if got := s.text(`SELECT concat_ws('|', phone, numbers, sentence, row_version) FROM emergency_list_settings`); got != "+41440003300|Nur im Teamzimmer aufhängen.|2" {
		t.Errorf("stored: %s", got)
	}

	var file []byte
	var name string
	same(t, "the log", s.since(func() { name, file, err = s.print(andrea, &healthv1.PrintEmergencyListRequest{OnlyImportant: true}) }),
		"EXPORT Andrea Brunner/SECRETARY Leo important_info EMERGENCY_LIST")
	s.ok(err)
	text := string(pdftest.Plain(file))
	for _, w := range []string{"Notfallliste vom 18.11.2026", "Keller Leo", "Kinderallergologe anrufen", "Wyss Mael", "im Sekretariat nachfragen", "nur Kinder mit wichtigen Infos",
		"2 Kinder", "Schule +41 44 000 33 00", "144 Sanit", "Nur im Teamzimmer aufh"} {
		if !strings.Contains(text, w) {
			t.Errorf("the page has no %q", w)
		}
	}
	if name != "notfallliste-2026-11-18.pdf" || strings.Contains(text, "Keller Norah") {
		t.Errorf("%s holds a child without important information", name)
	}
	class := s.text(`SELECT class_id::text FROM classes WHERE name = '3./4. Klasse' ORDER BY class_id LIMIT 1`)
	siteID := s.text(`INSERT INTO sites (name) VALUES ('Spielhausen') RETURNING site_id::text`)
	level := s.on(andrea, s.leo).Child.LevelId
	_, file, err = s.print(andrea, &healthv1.PrintEmergencyListRequest{SiteId: siteID, LevelId: level, ClassId: class, ByFirstName: true})
	s.ok(err)
	if text = string(pdftest.Plain(file)); strings.Index(text, "Keller Leo") > strings.Index(text, "Wyss Mael") || !strings.Contains(text, "3./4. Klasse") {
		t.Error("the class by first name")
	}
	trail := s.text(`SELECT string_agg(after_value, E'\n' ORDER BY at, entry_id) FROM admin_audit_log WHERE action = 'EMERGENCY_LIST_PRINTED'`)
	if !strings.HasPrefix(trail, `{"only":true,"children":2}`) || !strings.Contains(trail, `"class":"3./4. Klasse"`) || strings.Contains(trail, "Leo") {
		t.Errorf("the trail: %s", trail)
	}
	_, _, err = s.print(andrea, &healthv1.PrintEmergencyListRequest{SiteId: "x"})
	want(t, "no site", err, codes.InvalidArgument, "site_id")
	_, _, err = s.print(andrea, &healthv1.PrintEmergencyListRequest{ClassId: key()})
	want(t, "an unknown class", err, codes.NotFound, "class")
	_, err = s.enter(andrea, s.leo, 1, "")
	s.ok(err)
	_, err = s.enter(andrea, mael, 1, "")
	s.ok(err)
	_, _, err = s.print(andrea, &healthv1.PrintEmergencyListRequest{OnlyImportant: true})
	want(t, "nobody", err, codes.FailedPrecondition, "empty")
}

// Step UJ-06.S84 (Go): a print is out of date once a text, a consent, a number or the children on it have changed, and only then.
func TestEmergencyListTasks_outdated(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	andrea, mirjam := s.as("Andrea Brunner"), s.as("Mirjam Keller")
	class := s.on(andrea, s.leo).ClassId
	print := func() {
		t.Helper()
		_, _, err := s.print(andrea, &healthv1.PrintEmergencyListRequest{ClassId: class})
		s.ok(err)
		if x := s.tasks().Outdated; len(x) != 0 {
			t.Fatalf("just printed: %+v", x)
		}
	}
	old := func(what string, yes bool) {
		t.Helper()
		x := s.tasks().Outdated
		if (len(x) == 1) != yes {
			t.Errorf("%s: %+v", what, x)
		}
		if yes && len(x) == 1 && (strings.Join(x[0].Places, ", ") != "3./4. Klasse" || x[0].PrintedByName != "Andrea Brunner" || x[0].ClassId != class) {
			t.Errorf("%s: %+v", what, x[0])
		}
	}
	print()
	_, err := s.enter(andrea, s.leo, 0, info)
	s.ok(err)
	old("a new text", true)
	print()
	s.ok(s.agree(mirjam, s.leo, true))
	old("the consent", true)
	print()
	_, err = s.enter(andrea, s.leo, 1, info+", neu")
	s.ok(err)
	old("another text", true)
	print()
	_, err = s.enter(andrea, s.nora, 0, info)
	s.ok(err)
	old("a child of another class", false)
	s.exec(`INSERT INTO guardian_phones (guardian_id, kind, number) SELECT guardian_id, 'WORK', '+41440001234' FROM guardians WHERE user_id = $1::uuid`, s.user("Mirjam Keller"))
	old("a number", true)
	print()
	s.exec(`UPDATE students SET email = 'leo@example.ch', birth_date = '2017-01-01' WHERE student_id = $1::uuid`, s.leo)
	old("what does not stand on it", false)

	// A list that does not hang any more is forgotten; once more is no error.
	s.exec(`UPDATE students SET mobile = '+41790004455' WHERE student_id = $1::uuid`, s.leo)
	id := s.tasks().Outdated[0].PrintId
	for range 2 {
		_, err = s.svc.EmergencyList().TakeDownEmergencyList(andrea, &healthv1.TakeDownEmergencyListRequest{IdempotencyKey: key(), PrintId: id})
		s.ok(err)
	}
	old("taken down", false)
	_, err = s.svc.EmergencyList().TakeDownEmergencyList(andrea, &healthv1.TakeDownEmergencyListRequest{IdempotencyKey: key(), PrintId: "x"})
	want(t, "no print", err, codes.InvalidArgument, "print_id")
}

// Step UJ-06.E80 (Go): who is not the coach, not the office and no guardian of the child reads and changes nothing, and the log says so.
func TestImportantInfo_denied(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	_, err := s.enter(s.as("Andrea Brunner"), s.leo, 0, info)
	s.ok(err)
	for _, name := range []string{"Petra Lang", "Sandra Wyss", "Reto Wyss"} {
		_, err := s.svc.EmergencyList().GetImportantInfo(s.as(name), &healthv1.GetImportantInfoRequest{StudentId: s.leo})
		want(t, name+" reads", err, codes.PermissionDenied, "student")
		_, err = s.enter(s.as(name), s.leo, 1, "x")
		want(t, name+" writes", err, codes.PermissionDenied, "student")
	}
	want(t, "another mother reports", s.report(s.as("Sandra Wyss"), s.leo, 1, "x"), codes.PermissionDenied, "student")
	want(t, "the office agrees for the parents", s.agree(s.as("Andrea Brunner"), s.leo, true), codes.PermissionDenied, "student")
	_, err = s.enter(s.as("Mirjam Keller"), s.leo, 1, "x")
	want(t, "the mother writes directly", err, codes.PermissionDenied, "student")
	_, err = s.svc.EmergencyList().GetImportantInfo(s.as("Andrea Brunner"), &healthv1.GetImportantInfoRequest{StudentId: key()})
	want(t, "an unknown child", err, codes.PermissionDenied, "student")
	if got := s.entries(); !strings.Contains(got, "DENIED Petra Lang/TEACHER Leo important_info NO_RIGHT") {
		t.Errorf("the log:\n%s", got)
	}
	sum := func(name string) *healthv1.GetHealthSummaryResponse {
		out, err := s.svc.GetHealthSummary(s.as(name), &healthv1.GetHealthSummaryRequest{StudentId: s.leo})
		s.ok(err)
		return out
	}
	s.ok(s.report(s.as("Mirjam Keller"), s.leo, 1, "neu"))
	if x := sum("Lukas Meier"); !x.CanKeepImportantInfo || x.ImportantInfoReported {
		t.Errorf("the coach's card: %+v", x)
	}
	if x := sum("Andrea Brunner"); !x.CanKeepImportantInfo || !x.ImportantInfoReported {
		t.Errorf("the office's card: %+v", x)
	}
}

// Step UJ-06.E82: about her own child, and about one a pickup restriction keeps from her, somebody of the staff reads and does what a guardian may; whom a
// restriction names is nobody to call.
//
// @UJ-06.E82
func TestEmergencyList_ownChildAndRestriction(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	andrea := s.as("Andrea Brunner")
	mael := s.student("Mael", "Wyss")
	_, err := s.enter(andrea, mael, 0, info)
	s.ok(err)
	_, err = s.enter(andrea, s.leo, 0, info)
	s.ok(err)
	s.ok(s.agree(s.as("Mirjam Keller"), s.leo, true))
	s.exec(`INSERT INTO guardian_phones (guardian_id, kind, number) SELECT guardian_id, 'MOBILE', '+41790007788' FROM guardians WHERE user_id = $1::uuid ON CONFLICT DO NOTHING`, s.user("Reto Wyss"))
	names := func(c *healthv1.EmergencyListChild) string {
		var out []string
		for _, p := range c.Child.Persons {
			out = append(out, p.FirstName)
		}
		return strings.Join(out, " ")
	}
	if got := names(s.on(andrea, mael)); !strings.Contains(got, "Reto") {
		t.Fatalf("whom to call about Mael: %q", got)
	}
	s.exec(`INSERT INTO pickup_restrictions (student_id, guardian_id, reference, valid_period, recorded_at)
		SELECT $1::uuid, guardian_id, 'KESB', daterange('2026-11-01', NULL), now() FROM guardians WHERE user_id = $2::uuid`, mael, s.user("Reto Wyss"))
	if c := s.on(andrea, mael); strings.Contains(names(c), "Reto") || strings.Join(c.Child.NotTo, "") != "Reto Wyss" {
		t.Errorf("with the restriction: %+v", c)
	}
	_, file, err := s.print(andrea, &healthv1.PrintEmergencyListRequest{ClassId: s.on(andrea, mael).ClassId})
	s.ok(err)
	if text := string(pdftest.Plain(file)); !strings.Contains(text, "Nicht an Reto Wyss") || strings.Contains(text, "000 77 88") {
		t.Error("the printed list")
	}

	// Mirjam becomes a secretary too: Leo stays her child. She reports, and somebody else decides.
	s.exec(`UPDATE users SET roles = roles | $2 WHERE user_id = $1::uuid`, s.user("Mirjam Keller"), int32(authz.RoleSecretary))
	mirjam := s.as("Mirjam Keller")
	if x := s.important(mirjam, s.leo); x.CanChange || x.CanDecide || !x.CanReport {
		t.Errorf("her own child: %+v", x)
	}
	s.ok(s.report(mirjam, s.leo, 1, "neu"))
	want(t, "she confirms her own report", s.decide(mirjam, s.leo, 1, s.important(mirjam, s.leo).Report.RowVersion, true), codes.PermissionDenied, "student")
	if c := s.on(mirjam, s.leo); c.Text != info || !c.Child.OwnChild {
		t.Errorf("her own child on the list: %+v", c)
	}
	// Without custody she reads of the text what the list says without a consent, and so does a colleague the child is kept from.
	s.exec(`UPDATE student_guardians SET custody = false WHERE student_id = $1::uuid`, s.leo)
	if c := s.on(mirjam, s.leo); c.Text != "" || !c.Important {
		t.Errorf("without custody: %+v", c)
	}
	_, err = s.svc.EmergencyList().GetImportantInfo(mirjam, &healthv1.GetImportantInfoRequest{StudentId: s.leo})
	want(t, "without custody", err, codes.PermissionDenied, "student")
}

// Without its key a text is never shown as nothing: the list says to ask, the page that it does not open, and the operator hears of it.
func TestImportantInfo_lostKey(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	s.exec(`INSERT INTO auth_totp (user_id, secret, created_at, confirmed_at) SELECT user_id, '\x00', now(), now() FROM users WHERE roles & 512 <> 0 ON CONFLICT DO NOTHING`)
	andrea, mirjam := s.as("Andrea Brunner"), s.as("Mirjam Keller")
	_, err := s.enter(andrea, s.leo, 0, info)
	s.ok(err)
	s.ok(s.report(mirjam, s.leo, 1, info+"!"))
	s.ok(s.agree(mirjam, s.leo, true))
	other, err := crypto.ParseKeys(strings.Replace(crypto.NewKeySpec(), "v1:", "v9:", 1))
	s.ok(err)
	s.with(other)
	got := s.important(andrea, s.leo)
	if !got.Text.Unreadable || !got.Report.Text.Unreadable {
		t.Errorf("the page: %+v", got)
	}
	want(t, "confirming what nobody reads", s.decide(andrea, s.leo, 1, got.Report.RowVersion, true), codes.FailedPrecondition, "unreadable")
	if c := s.on(andrea, s.leo); c.Text != "" || !c.Important {
		t.Errorf("the list: %+v", c)
	}
	if log := s.entries(); !strings.Contains(log, "FAILED Andrea Brunner/SECRETARY Leo important_info EMERGENCY_LIST") {
		t.Errorf("the log:\n%s", log)
	}
}

// A year after a child left, what was important about her goes with the consent.
func TestRetention_importantInfo(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	mirjam := s.as("Mirjam Keller")
	_, err := s.enter(s.as("Andrea Brunner"), s.leo, 0, info)
	s.ok(err)
	s.ok(s.report(mirjam, s.leo, 1, "neu"))
	s.ok(s.agree(mirjam, s.leo, true))
	s.ok(health.Retention(context.Background(), s.pool, s.clock.Now()))
	count := `SELECT ((SELECT count(*) FROM student_important_infos) + (SELECT count(*) FROM student_important_info_reports) + (SELECT count(*) FROM consents WHERE purpose = 'EMERGENCY_LIST'))::text`
	if got := s.text(count); got != "3" {
		t.Errorf("while she is at the school: %s", got)
	}
	s.exec(`DELETE FROM student_enrollments WHERE student_id = $1::uuid AND lower(active_period) > '2026-09-01'`, s.leo)
	s.ok(health.Retention(context.Background(), s.pool, s.clock.Now().AddDate(3, 0, 0)))
	if got := s.text(count); got != "0" {
		t.Errorf("a year after: %s", got)
	}
}

// Everybody of lists is nobody's guardian, so a digest never depends on who printed.
func TestDigest_doesNotDependOnTheReader(t *testing.T) {
	t.Parallel()
	a := lists.EmergencyRow{Important: true, Version: 1}
	a.ID, a.LastName = "a", "Keller"
	b := lists.EmergencyRow{}
	b.ID = "b"
	one, err := lists.Digest([]lists.EmergencyRow{a, b})
	if err != nil {
		t.Fatal(err)
	}
	two, _ := lists.Digest([]lists.EmergencyRow{b, a})
	if !bytes.Equal(one, two) {
		t.Error("the order counts")
	}
	a.Version = 2
	if two, _ = lists.Digest([]lists.EmergencyRow{a, b}); bytes.Equal(one, two) {
		t.Error("another text does not count")
	}
}

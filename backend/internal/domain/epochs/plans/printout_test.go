package plans_test

import (
	"bytes"
	"context"
	"regexp"
	"strings"
	"testing"
	"time"

	"google.golang.org/grpc/codes"

	"github.com/helios57/schulkern/backend/internal/clock"
	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/plans"
	commonv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/common/v1"
	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
	"github.com/helios57/schulkern/backend/internal/pdf/pdftest"
)

// The printouts of a plan (slice 2E.5; REQ-CUST-ACAD-023; UJ-16.S29, E13, UJ-15.S34, E23) against a clone of the fixtures: they show
// what the screens show, to whoever reads the plan, and nothing else.

var setText = regexp.MustCompile(`\(((?:\\.|[^\\)])*)\) Tj`)

// printed is the text a PDF of the in-house writer sets, one line per string.
func printed(doc []byte) string {
	var b strings.Builder
	for _, m := range setText.FindAllSubmatch(pdftest.Plain(doc), -1) {
		for _, c := range bytes.ReplaceAll(bytes.ReplaceAll(m[1], []byte(`\(`), []byte("(")), []byte(`\)`), []byte(")")) {
			switch c {
			case 0x96:
				b.WriteString("–")
			case 0x85:
				b.WriteString("…")
			default:
				b.WriteRune(rune(c))
			}
		}
		b.WriteByte('\n')
	}
	return b.String()
}

func wants(t *testing.T, doc []byte, in ...string) {
	t.Helper()
	got := printed(doc)
	flat, joined := strings.ReplaceAll(got, "\n", " "), strings.ReplaceAll(got, "\n", "")
	for _, w := range in {
		// A text wider than its cell continues on the next line of the cell.
		if !strings.Contains(got, w+"\n") && !strings.Contains(flat, w) && !strings.Contains(joined, strings.ReplaceAll(w, " ", "")) {
			t.Errorf("the PDF lacks %q in\n%s", w, got)
		}
	}
	if strings.Contains(got, "…") {
		t.Error("a line is cut")
	}
}

func lacks(t *testing.T, doc []byte, in ...string) {
	t.Helper()
	got := printed(doc)
	for _, w := range in {
		if strings.Contains(got, w) {
			t.Errorf("the PDF shows %q", w)
		}
	}
}

// UJ-15.S34 UJ-15.E23
func TestCataloguePdf(t *testing.T) {
	// Serial: it lowers the package-wide PDF limit (LimitPDF).
	s := newSite(t)
	nora, noraUser := s.id(`SELECT student_id::text FROM students WHERE user_id IS NOT NULL ORDER BY user_id LIMIT 1`), ""
	noraUser = s.id(`SELECT user_id::text FROM students WHERE student_id = $1::uuid`, nora)
	other := s.id(`SELECT student_id::text FROM students WHERE user_id IS NOT NULL AND student_id <> $1::uuid ORDER BY user_id LIMIT 1`, nora)
	otherUser := s.id(`SELECT user_id::text FROM students WHERE student_id = $1::uuid`, other)
	admin := s.as(s.id(`SELECT user_id::text FROM users WHERE roles & $1 <> 0 ORDER BY user_id LIMIT 1`, int32(authz.RoleSchoolAdmin)))

	limited := s.offer("Töpfern", 2, 4, 4, 8, true)
	s.offer("Mathematik: Prozentrechnen", 1, 4, 4, 0, true)
	s.offer("Geometrie: Dreiecke", 4, 2, 2, 0, false) // a draft
	s.offerOwn("Holzwerkstatt III", 4, "13:45", "15:15")
	s.offerOwn("Theater", 4, "16:00", "16:45")
	for _, student := range []string{nora, other} {
		if _, err := s.svc.Enrol(admin, &epochsv1.EnrolRequest{IdempotencyKey: key(), StudentId: student, OfferingId: limited}); err != nil {
			t.Fatal(err)
		}
	}
	// A personal offering of the other student only.
	made, err := s.off.CreateOffering(admin, &epochsv1.CreateOfferingRequest{IdempotencyKey: key(),
		TeacherId: s.id(`SELECT owner_user_id::text FROM modules WHERE title = 'Zeichnen'`), ModuleId: s.id(`SELECT module_id::text FROM modules WHERE title = 'Zeichnen'`),
		Fields: &epochsv1.OfferingFields{EpochId: s.id(`SELECT epoch_id::text FROM epochs WHERE number = 2`), NoFixedTime: true, PersonalForStudentId: other}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.off.ReleaseOffering(admin, &epochsv1.ReleaseOfferingRequest{IdempotencyKey: key(), OfferingId: made.Offering.Id}); err != nil {
		t.Fatal(err)
	}

	ask := func(ctx context.Context, student string) []byte {
		t.Helper()
		got, err := s.svc.GetCataloguePdf(ctx, &epochsv1.GetCataloguePdfRequest{StudentId: student})
		if err != nil || got.File.ContentType != "application/pdf" || !strings.HasPrefix(got.File.FileName, "modulkatalog-epoche-2") {
			t.Fatalf("catalogue: %v %v", got, err)
		}
		return got.File.Data
	}
	s.exec2(`UPDATE enrolments SET status = 'CONFIRMED' WHERE offering_id = $1::uuid`, limited)
	// Nora's catalogue: the released offerings by subject and title, the places that are free, an own time marked, no draft and no
	// personal offering of the other student.
	doc := ask(s.as(noraUser), "")
	wants(t, doc, "Modulkatalog", "Epoche 2 · 26.10.–18.12.2026", "Töpfern: 6 von 8 frei", "Mathematik: Prozentrechnen",
		"Holzwerkstatt III", "Do 13:45–15:15 · eigene Zeit", "Theater", "Do 16:00–16:45 · eigene Zeit", "Di 13:30–14:30")
	lacks(t, doc, "Geometrie: Dreiecke", "Zeichnen")
	// The other student has her personal offering, a guardian of a child reads the child's catalogue, and a student of the
	// other class the same one as Nora.
	wants(t, ask(s.as(otherUser), ""), "Zeichnen")
	mirjam, leo := s.as(s.user("mirjam@example.ch")), s.id(`SELECT student_id::text FROM students WHERE first_name = 'Leo' AND last_name = 'Keller'`)
	lacks(t, ask(mirjam, leo), "Zeichnen")
	// In English for a reader who has English.
	s.exec2(`UPDATE users SET preferred_locale = 'en' WHERE user_id = $1::uuid`, noraUser)
	wants(t, ask(s.as(noraUser), ""), "Module catalogue", "Töpfern: 6 of 8 free", "Thu 13:45–15:15 · own time")

	// Refused: another student, a guardian of another child, a bad ID, an unknown epoch.
	for name, c := range map[string]struct {
		ctx context.Context
		req *epochsv1.GetCataloguePdfRequest
		w   codes.Code
	}{
		"another student": {s.as(otherUser), &epochsv1.GetCataloguePdfRequest{StudentId: nora}, codes.PermissionDenied},
		"not her child":   {mirjam, &epochsv1.GetCataloguePdfRequest{StudentId: other}, codes.PermissionDenied},
		"bad student":     {s.as(noraUser), &epochsv1.GetCataloguePdfRequest{StudentId: "x"}, codes.InvalidArgument},
		"unknown epoch":   {s.as(noraUser), &epochsv1.GetCataloguePdfRequest{EpochId: key()}, codes.NotFound},
		"no session":      {context.Background(), &epochsv1.GetCataloguePdfRequest{}, codes.Unauthenticated},
	} {
		if _, err := s.svc.GetCataloguePdf(c.ctx, c.req); code(err) != c.w {
			t.Errorf("%s: %v", name, err)
		}
	}
	defer plans.LimitPDF(10)()
	if _, err := s.svc.GetCataloguePdf(s.as(noraUser), &epochsv1.GetCataloguePdfRequest{}); code(err) != codes.FailedPrecondition {
		t.Errorf("too large: %v", err)
	}
}

func (s *site) exec2(sql string, args ...any) {
	s.t.Helper()
	if _, err := s.pool.Exec(context.Background(), sql, args...); err != nil {
		s.t.Fatalf("%s: %v", sql, err)
	}
}

// UJ-16.E13 UJ-15.S31
func TestWeekPlanPdf(t *testing.T) {
	// Serial: it lowers the package-wide PDF limit (LimitPDF).
	s := newSite(t)
	nora := s.id(`SELECT student_id::text FROM students WHERE user_id IS NOT NULL ORDER BY user_id LIMIT 1`)
	noraUser := s.id(`SELECT user_id::text FROM students WHERE student_id = $1::uuid`, nora)
	other := s.as(s.id(`SELECT user_id::text FROM students WHERE user_id IS NOT NULL AND student_id <> $1::uuid ORDER BY user_id LIMIT 1`, nora))
	math := s.offer("Mathematik: Prozentrechnen", 1, 4, 4, 0, true)
	clash := s.offer("Zeichnen", 1, 4, 4, 0, true)
	free := s.offer("Geschichte: Entdeckungen", 0, 0, 0, 0, true)
	if _, err := s.enrol(s.as(noraUser), math, ""); err != nil {
		t.Fatal(err)
	}
	if got, err := s.enrol(s.as(noraUser), clash, ""); err != nil || got.Enrolment.Status != epochsv1.EnrolmentStatus_ENROLMENT_STATUS_PENDING {
		t.Fatalf("clash: %v %v", got, err)
	}
	if _, err := s.enrol(s.as(noraUser), free, ""); err != nil {
		t.Fatal(err)
	}
	ask := func(ctx context.Context, student string) []byte {
		t.Helper()
		got, err := s.svc.GetWeekPlanPdf(ctx, &epochsv1.GetWeekPlanPdfRequest{StudentId: student})
		if err != nil || got.File.ContentType != "application/pdf" || got.File.FileName != "epochenplan-epoche-2.pdf" {
			t.Fatalf("week plan: %v %v", got, err)
		}
		return got.File.Data
	}
	name := s.id(`SELECT first_name || ' ' || last_name FROM students WHERE student_id = $1::uuid`, nora)
	doc := ask(s.as(noraUser), "")
	wants(t, doc, "Epochenplan "+name, "Mathematik: Prozentrechnen", "Zeichnen", "wartet auf Entscheid", "Geschichte: Entdeckungen", "Ohne feste Zeit",
		"3 Module · 3 WS · Ziel 16–18", "Mo", "Fr")
	lacks(t, doc, "Mein Ziel")
	// UJ-15.S31: from the closing week each confirmed module shows its completion; before, none does.
	lacks(t, doc, "Abgeschlossen", "Offen")
	s.clock.Set(time.Date(2026, 12, 19, 9, 0, 0, 0, clock.Zurich))
	epoch2 := s.id(`SELECT epoch_id::text FROM epochs WHERE number = 2`)
	later := func() []byte {
		t.Helper()
		got, err := s.svc.GetWeekPlanPdf(s.as(noraUser), &epochsv1.GetWeekPlanPdfRequest{EpochId: epoch2})
		if err != nil {
			t.Fatal(err)
		}
		return got.File.Data
	}
	wants(t, later(), "Offen")
	s.exec2(`INSERT INTO module_completions (enrolment_id, status, recorded_at)
		SELECT en.enrolment_id, 'COMPLETED', $2 FROM enrolments en JOIN epoch_plans pl ON pl.plan_id = en.plan_id WHERE pl.student_id = $1::uuid AND en.offering_id = $3::uuid`,
		nora, s.clock.Now(), math)
	wants(t, later(), "Abgeschlossen", "Offen", "wartet auf Entscheid")
	// The six statuses (slice 2F.9): each reads in its words (a word of each; the cell wraps long ones); *Bitte abmelden* is between the teacher and the coach and reads as open.
	for status, word := range map[string]string{"COMPLETED_UPGRADE": "Upgrade", "ATTENDED": "Besucht", "WORK_MISSING": "Produkt", "NOT_COMPLETED": "Nicht"} {
		s.exec2(`UPDATE module_completions SET status = $1`, status)
		wants(t, later(), word, "Offen")
	}
	// A sheet of the previous binary (COMPLETED with a second attempt, upgrades NULL) reads as *Abgeschlossen mit Upgrade*.
	s.exec2(`UPDATE module_completions SET status = 'COMPLETED', upgrades = NULL, retake_on = '2026-12-17'`)
	wants(t, later(), "Upgrade", "Offen")
	s.exec2(`UPDATE module_completions SET status = 'REMOVAL_REQUESTED'`)
	lacks(t, later(), "Bitte abmelden", "Abgeschlossen", "Besucht", "Produkt", "Nicht", "Upgrade")
	wants(t, later(), "Offen")
	s.clock.Set(time.Date(2026, 10, 6, 10, 0, 0, 0, clock.Zurich))
	// The coach, a teacher who is none, the school admin and the secretary read the same plan; so does a guardian of a child.
	for who, ctx := range map[string]context.Context{
		"coach":     s.as(s.id(`SELECT user_id::text FROM users WHERE first_name = 'Lukas' AND last_name = 'Meier'`)),
		"teacher":   s.as(s.id(`SELECT user_id::text FROM users WHERE first_name = 'Petra' AND last_name = 'Lang'`)),
		"admin":     s.as(s.id(`SELECT user_id::text FROM users WHERE roles & $1 <> 0 ORDER BY user_id LIMIT 1`, int32(authz.RoleSchoolAdmin))),
		"secretary": s.as(s.id(`SELECT user_id::text FROM users WHERE roles & $1 <> 0 ORDER BY user_id LIMIT 1`, int32(authz.RoleSecretary))),
	} {
		wants(t, ask(ctx, nora), "Epochenplan "+name, "wartet auf Entscheid")
		_ = who
	}
	leo := s.id(`SELECT student_id::text FROM students WHERE first_name = 'Leo' AND last_name = 'Keller'`)
	wants(t, ask(s.as(s.user("mirjam@example.ch")), leo), "Epochenplan Leo Keller", "0 Module")
	// Refused: another student, a guardian of another child, a bad ID, an unknown epoch, a student who is not there.
	for who, c := range map[string]struct {
		ctx context.Context
		req *epochsv1.GetWeekPlanPdfRequest
		w   codes.Code
	}{
		"another student": {other, &epochsv1.GetWeekPlanPdfRequest{StudentId: nora}, codes.PermissionDenied},
		"nobody":          {other, &epochsv1.GetWeekPlanPdfRequest{StudentId: key()}, codes.PermissionDenied},
		"bad student":     {other, &epochsv1.GetWeekPlanPdfRequest{StudentId: "x"}, codes.InvalidArgument},
		"unknown epoch":   {s.as(noraUser), &epochsv1.GetWeekPlanPdfRequest{EpochId: key()}, codes.NotFound},
		"no session":      {context.Background(), &epochsv1.GetWeekPlanPdfRequest{}, codes.Unauthenticated},
	} {
		if _, err := s.svc.GetWeekPlanPdf(c.ctx, c.req); code(err) != c.w {
			t.Errorf("%s: %v", who, err)
		}
	}
	// A teacher reads a student who is no longer enrolled no more.
	s.exec2(`UPDATE student_enrollments SET active_period = daterange('2020-01-01', '2021-01-01') WHERE student_id = $1::uuid`, nora)
	if _, err := s.svc.GetWeekPlanPdf(s.as(s.id(`SELECT user_id::text FROM users WHERE first_name = 'Petra' AND last_name = 'Lang'`)), &epochsv1.GetWeekPlanPdfRequest{StudentId: nora}); code(err) != codes.PermissionDenied {
		t.Errorf("not enrolled: %v", err)
	}
	defer plans.LimitPDF(10)()
	if _, err := s.svc.GetWeekPlanPdf(s.as(noraUser), &epochsv1.GetWeekPlanPdfRequest{}); code(err) != codes.FailedPrecondition {
		t.Errorf("too large: %v", err)
	}
}

// UJ-16.S29
func TestWeekOverviewPdf(t *testing.T) {
	// Serial: it lowers the package-wide PDF limit (LimitPDF).
	s := newSite(t)
	coach := plans.NewCoachService(s.svc)
	lukas := s.id(`SELECT user_id::text FROM users WHERE first_name = 'Lukas' AND last_name = 'Meier'`)
	nora := s.id(`SELECT student_id::text FROM students WHERE user_id IS NOT NULL AND last_name = 'Keller'`)
	math := s.offer("Mathematik: Prozentrechnen", 1, 4, 4, 0, true)
	if _, err := s.svc.Enrol(s.as(lukas), &epochsv1.EnrolRequest{IdempotencyKey: key(), StudentId: nora, OfferingId: math}); err != nil {
		t.Fatal(err)
	}
	ask := func(ctx context.Context, req *epochsv1.GetWeekOverviewPdfRequest) *epochsv1.ExportFile {
		t.Helper()
		got, err := coach.GetWeekOverviewPdf(ctx, req)
		if err != nil {
			t.Fatal(err)
		}
		return got.File
	}
	// Lukas without naming a coach: ten coachees, the summary and a page each; the school admin and another teacher the same.
	mine := ask(s.as(lukas), &epochsv1.GetWeekOverviewPdfRequest{})
	if mine.Rows != 10 || mine.FileName != "wochenuebersicht-epoche-2.pdf" || bytes.Count(mine.Data, []byte("/Type /Page ")) != 11 {
		t.Fatalf("overview: %v", mine.Rows)
	}
	wants(t, mine.Data, "Wochenübersicht Lukas Meier", "Coachees", "10", "Entwurf · 1,5 WS · Ziel 16–18", "Kein Plan · 0 WS · Ziel 16–18", "Mathematik: Prozentrechnen", "Seite 11 von 11")
	for _, ctx := range []context.Context{s.as(s.id(`SELECT user_id::text FROM users WHERE first_name = 'Petra' AND last_name = 'Lang'`)),
		s.as(s.id(`SELECT user_id::text FROM users WHERE roles & $1 <> 0 ORDER BY user_id LIMIT 1`, int32(authz.RoleSchoolAdmin)))} {
		if f := ask(ctx, &epochsv1.GetWeekOverviewPdfRequest{CoachUserId: lukas}); f.Rows != 10 {
			t.Errorf("another reader: %d rows", f.Rows)
		}
	}
	// Whom a search left, with their number and the word; whoever is no coachee of hers is not in it.
	found := ask(s.as(lukas), &epochsv1.GetWeekOverviewPdfRequest{Search: &commonv1.ListSearch{Text: "keller", Ids: []string{nora, key()}}})
	if found.Rows != 1 || bytes.Count(found.Data, []byte("/Type /Page ")) != 2 {
		t.Errorf("a search: %d rows", found.Rows)
	}
	wants(t, found.Data, "1 · Suche: «keller»")
	if _, err := coach.GetWeekOverviewPdf(s.as(lukas), &epochsv1.GetWeekOverviewPdfRequest{Search: &commonv1.ListSearch{Text: strings.Repeat("a", 101)}}); code(err) != codes.InvalidArgument {
		t.Errorf("a long search: %v", err)
	}
	// Nobody found is nobody, never everybody.
	if _, err := coach.GetWeekOverviewPdf(s.as(lukas), &epochsv1.GetWeekOverviewPdfRequest{Search: &commonv1.ListSearch{Text: "niemand"}}); code(err) != codes.FailedPrecondition {
		t.Errorf("nobody found: %v", err)
	}
	// The school admin coaches nobody: a summary page only.
	if f := ask(s.as(s.id(`SELECT user_id::text FROM users WHERE roles & $1 <> 0 ORDER BY user_id LIMIT 1`, int32(authz.RoleSchoolAdmin))), &epochsv1.GetWeekOverviewPdfRequest{}); f.Rows != 0 || bytes.Count(f.Data, []byte("/Type /Page ")) != 1 {
		t.Errorf("no coachees: %d", f.Rows)
	}
	for name, c := range map[string]struct {
		req *epochsv1.GetWeekOverviewPdfRequest
		w   codes.Code
	}{
		"bad coach":     {&epochsv1.GetWeekOverviewPdfRequest{CoachUserId: "x"}, codes.InvalidArgument},
		"unknown coach": {&epochsv1.GetWeekOverviewPdfRequest{CoachUserId: key()}, codes.NotFound},
		"unknown epoch": {&epochsv1.GetWeekOverviewPdfRequest{EpochId: key()}, codes.NotFound},
	} {
		if _, err := coach.GetWeekOverviewPdf(s.as(lukas), c.req); code(err) != c.w {
			t.Errorf("%s: %v", name, err)
		}
	}
	if _, err := coach.GetWeekOverviewPdf(context.Background(), &epochsv1.GetWeekOverviewPdfRequest{}); code(err) != codes.Unauthenticated {
		t.Errorf("no session: %v", err)
	}
	defer plans.LimitPDF(10)()
	if _, err := coach.GetWeekOverviewPdf(s.as(lukas), &epochsv1.GetWeekOverviewPdfRequest{}); code(err) != codes.FailedPrecondition {
		t.Errorf("too large: %v", err)
	}
}

// A database that fails answers INTERNAL, never a half-written file.
func TestPrintouts_failures(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	coach := plans.NewCoachService(s.svc)
	lukas := s.as(s.id(`SELECT user_id::text FROM users WHERE first_name = 'Lukas' AND last_name = 'Meier'`))
	nora := s.as(s.id(`SELECT user_id::text FROM students WHERE user_id IS NOT NULL ORDER BY user_id LIMIT 1`))
	s.offer("Mathematik: Prozentrechnen", 1, 4, 4, 0, true)
	calls := map[string]func() error{
		"week plan": func() error { return second(s.svc.GetWeekPlanPdf(nora, &epochsv1.GetWeekPlanPdfRequest{})) },
		"catalogue": func() error { return second(s.svc.GetCataloguePdf(nora, &epochsv1.GetCataloguePdfRequest{})) },
		"overview":  func() error { return second(coach.GetWeekOverviewPdf(lukas, &epochsv1.GetWeekOverviewPdfRequest{})) },
	}
	for _, table := range []string{"school_settings", "epoch_plans", "modules", "student_enrollments", "epochs", "users"} {
		s.exec2(`ALTER TABLE ` + table + ` RENAME TO ` + table + `_x`)
		for name, call := range calls {
			if err := call(); err == nil || code(err) == codes.OK {
				t.Errorf("%s without %s: no error", name, table)
			}
		}
		s.exec2(`ALTER TABLE ` + table + `_x RENAME TO ` + table)
	}
}

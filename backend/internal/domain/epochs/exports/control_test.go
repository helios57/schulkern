package exports_test

import (
	"bytes"
	"context"
	"regexp"
	"strings"
	"testing"

	"google.golang.org/grpc/codes"

	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/exports"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/plans"
	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
	"github.com/helios57/schulkern/backend/internal/pdf/pdftest"
)

// The control sheet of slice 2E.5 (REQ-CUST-ACAD-023; UJ-16.S26) and the printouts of a plan (UJ-16.E13, S29, UJ-15.S34, E23)
// against a clone of the fixtures.

var tj = regexp.MustCompile(`\(((?:\\.|[^\\)])*)\) Tj`)

// text is the lines a PDF sets, as one string with a line feed after each.
func text(doc []byte) string {
	var b strings.Builder
	for _, m := range tj.FindAllSubmatch(pdftest.Plain(doc), -1) {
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

func controlFile(r *epochsv1.ExportControlSheetResponse, err error) (*epochsv1.ExportFile, error) {
	return r.GetFile(), err
}

// UJ-16.S26
func TestExportControlSheet(t *testing.T) {
	s := newSite(t)
	offering, _ := s.offering(3)
	office := s.staff(authz.RoleSecretary)
	teacher := s.staff(authz.RoleTeacher)
	s.exec(`UPDATE users SET preferred_locale = 'en' WHERE roles & $1 <> 0`, int32(authz.RoleSecretary))
	history := func() int {
		var n int
		if err := s.pool.QueryRow(context.Background(), `SELECT count(*)::integer FROM export_runs`).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}

	// The secretary's sheet is in her language (English), the teacher's in German; both have the offering, the group, the epoch and
	// the eight weeks of Epoch 2, and neither leaves a row of the history.
	en, err := controlFile(s.svc.ExportControlSheet(office, &epochsv1.ExportControlSheetRequest{OfferingId: offering}))
	if err != nil || en.Rows != 3 || en.ContentType != "application/pdf" || !strings.HasPrefix(en.FileName, "kontrollblatt-") || !strings.HasSuffix(en.FileName, "-G1.pdf") {
		t.Fatalf("english: %v %v", en, err)
	}
	de, err := controlFile(s.svc.ExportControlSheet(teacher, &epochsv1.ExportControlSheetRequest{OfferingId: offering}))
	if err != nil || de.Rows != 3 {
		t.Fatalf("german: %v %v", de, err)
	}
	for file, wants := range map[*epochsv1.ExportFile][]string{
		en: {"Control sheet Töpfern · G1", "Present", "On time", "Tasks done", "Effort", "Epoch 2 (26.10.2026 – 18.12.2026)", "Page 1 of 2", "Page 2 of 2"},
		de: {"Kontrollblatt Töpfern · G1", "Anwesend", "Rechtzeitig", "Aufträge erledigt", "Einsatz", "Epoche 2 (26.10.2026 – 18.12.2026)", "Seite 1 von 2", "Seite 2 von 2"},
	} {
		got := text(file.Data)
		for _, w := range append(wants, "26.–30.10.", "14.–18.12.") {
			if !strings.Contains(got, w+"\n") {
				t.Errorf("the sheet lacks %q", w)
			}
		}
		if strings.Contains(got, "…") {
			t.Error("a line is cut")
		}
	}
	if history() != 0 {
		t.Fatal("a control sheet wrote a row of the history")
	}

	// Students, guardians and the rest are refused, and bad input too.
	student := s.as(s.id(`SELECT user_id::text FROM students WHERE user_id IS NOT NULL ORDER BY user_id LIMIT 1`))
	for name, c := range map[string]struct {
		ctx context.Context
		id  string
		w   codes.Code
	}{
		"student":    {student, offering, codes.PermissionDenied},
		"bad id":     {teacher, "x", codes.InvalidArgument},
		"unknown":    {teacher, key(), codes.NotFound},
		"no session": {context.Background(), offering, codes.Unauthenticated},
	} {
		if _, err := s.svc.ExportControlSheet(c.ctx, &epochsv1.ExportControlSheetRequest{OfferingId: c.id}); code(err) != c.w {
			t.Errorf("%s: %v", name, err)
		}
	}
	// A draft is not released: it has no sheet.
	draft, err := s.off.CreateOffering(s.staff(authz.RoleSchoolAdmin), &epochsv1.CreateOfferingRequest{IdempotencyKey: key(),
		TeacherId: s.id(`SELECT owner_user_id::text FROM modules WHERE title = 'Töpfern'`), ModuleId: s.id(`SELECT module_id::text FROM modules WHERE title = 'Töpfern'`),
		Fields: &epochsv1.OfferingFields{EpochId: s.id(`SELECT epoch_id::text FROM epochs WHERE number = 2`), Weekday: 2, FirstWindow: 4, LastWindow: 4, GroupLabel: "G9"}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.svc.ExportControlSheet(teacher, &epochsv1.ExportControlSheetRequest{OfferingId: draft.Offering.Id}); code(err) != codes.NotFound {
		t.Errorf("draft: %v", err)
	}

	// An offering without a group, a time or a room, and a sheet over the size of one answer.
	s.exec(`UPDATE module_offerings SET group_label = NULL, weekday = NULL, first_window = NULL, last_window = NULL, starts_at = NULL, ends_at = NULL, room_id = NULL WHERE offering_id = $1::uuid`, offering)
	plain, err := controlFile(s.svc.ExportControlSheet(teacher, &epochsv1.ExportControlSheetRequest{OfferingId: offering}))
	if err != nil || strings.HasSuffix(plain.FileName, "-G1.pdf") || !strings.Contains(text(plain.Data), "Ohne Raum\n") || !strings.Contains(text(plain.Data), "Ohne feste Zeit\n") {
		t.Fatalf("plain: %v %v", plain, err)
	}
	defer exports.LimitFile(10)()
	if _, err := s.svc.ExportControlSheet(teacher, &epochsv1.ExportControlSheetRequest{OfferingId: offering}); code(err) != codes.FailedPrecondition {
		t.Errorf("too large: %v", err)
	}
}

func TestExportControlSheet_failures(t *testing.T) {
	s := newSite(t)
	offering, _ := s.offering(2)
	teacher := s.staff(authz.RoleTeacher)
	req := &epochsv1.ExportControlSheetRequest{OfferingId: offering}
	for _, c := range []struct{ rename, from, to string }{
		{"offering", "module_offerings", "module_offerings_x"},
		{"participants", "classes", "classes_x"},
		{"weeks", "epochs", "epochs_x"},
		{"school", "school_settings", "school_settings_x"},
	} {
		s.exec(`ALTER TABLE ` + c.from + ` RENAME TO ` + c.to)
		if _, err := s.svc.ExportControlSheet(teacher, req); code(err) != codes.Internal {
			t.Errorf("%s: %v", c.rename, err)
		}
		s.exec(`ALTER TABLE ` + c.to + ` RENAME TO ` + c.from)
	}
	s.pool.Close()
	if _, err := s.svc.ExportControlSheet(teacher, req); code(err) != codes.Internal {
		t.Errorf("database gone: %v", err)
	}
}

func asUser(s *site, first, last string) context.Context {
	return s.as(s.id(`SELECT user_id::text FROM users WHERE first_name = $1 AND last_name = $2`, first, last))
}

// @UJ-16.E13
func TestPrintouts_rights(t *testing.T) {
	s := newSite(t)
	offering, _ := s.offering(3)
	coach := plans.NewCoachService(s.plans)
	petra, lukas := asUser(s, "Petra", "Lang"), asUser(s, "Lukas", "Meier")
	nora := s.id(`SELECT student_id::text FROM students WHERE user_id IS NOT NULL AND last_name = 'Keller'`)
	jonas := asUser(s, "Jonas", "Flury")
	epoch := s.id(`SELECT epoch_id::text FROM epochs WHERE number = 2`)
	lukasID := s.id(`SELECT user_id::text FROM users WHERE first_name = 'Lukas' AND last_name = 'Meier'`)

	// Petra Lang, who does not teach it, gets the control sheet of the offering, Nora's week plan and Lukas' week overview.
	if f, err := controlFile(s.svc.ExportControlSheet(petra, &epochsv1.ExportControlSheetRequest{OfferingId: offering})); err != nil || !bytes.HasPrefix(f.Data, []byte("%PDF-1.4")) {
		t.Fatalf("control sheet: %v", err)
	}
	week, err := s.plans.GetWeekPlanPdf(petra, &epochsv1.GetWeekPlanPdfRequest{StudentId: nora, EpochId: epoch})
	if err != nil || !bytes.HasPrefix(week.File.Data, []byte("%PDF-1.4")) || !strings.Contains(text(week.File.Data), "Epochenplan "+s.id(`SELECT first_name || ' ' || last_name FROM students WHERE student_id = $1::uuid`, nora)+"\n") {
		t.Fatalf("week plan: %v", err)
	}
	over, err := coach.GetWeekOverviewPdf(petra, &epochsv1.GetWeekOverviewPdfRequest{CoachUserId: lukasID, EpochId: epoch})
	if err != nil || over.File.Rows != 10 || bytes.Count(over.File.Data, []byte("/Type /Page ")) != 11 {
		t.Fatalf("week overview: %v", over)
	}
	// Jonas Flury, another student, gets PERMISSION_DENIED and no PDF for Nora's plan or her catalogue; Nora gets her own.
	for name, err := range map[string]error{
		"week plan": second(s.plans.GetWeekPlanPdf(jonas, &epochsv1.GetWeekPlanPdfRequest{StudentId: nora, EpochId: epoch})),
		"catalogue": second(s.plans.GetCataloguePdf(jonas, &epochsv1.GetCataloguePdfRequest{StudentId: nora, EpochId: epoch})),
		"nobody":    second(s.plans.GetWeekPlanPdf(jonas, &epochsv1.GetWeekPlanPdfRequest{StudentId: key(), EpochId: epoch})),
	} {
		if code(err) != codes.PermissionDenied {
			t.Errorf("%s: %v", name, err)
		}
	}
	if _, err := s.plans.GetWeekPlanPdf(lukas, &epochsv1.GetWeekPlanPdfRequest{StudentId: nora, EpochId: epoch}); err != nil {
		t.Errorf("the coach: %v", err)
	}
	if _, err := s.plans.GetWeekPlanPdf(s.staff(authz.RoleSecretary), &epochsv1.GetWeekPlanPdfRequest{StudentId: nora, EpochId: epoch}); err != nil {
		t.Errorf("the secretary: %v", err)
	}
}

func second[T any](_ T, err error) error { return err }

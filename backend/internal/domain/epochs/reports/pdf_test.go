package reports_test

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/helios57/schulkern/backend/internal/core/authz"
	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
	"github.com/helios57/schulkern/backend/internal/pdf/pdftest"
)

var (
	setText = regexp.MustCompile(`\(((?:\\.|[^\\)])*)\) Tj`)
	winAnsi = map[byte]string{0x91: "‘", 0x92: "’", 0x93: "“", 0x94: "”", 0x95: "•", 0x96: "–", 0x97: "—", 0x85: "…"}
)

// linesOf are the lines of text of a PDF of the in-house writer, in the order they are set.
func linesOf(doc []byte) []string {
	var out []string
	for _, m := range setText.FindAllSubmatch(pdftest.Plain(doc), -1) {
		var b strings.Builder
		for _, c := range regexp.MustCompile(`\\(.)`).ReplaceAll(m[1], []byte("$1")) {
			if s, ok := winAnsi[c]; ok {
				b.WriteString(s)
			} else {
				b.WriteRune(rune(c))
			}
		}
		out = append(out, b.String())
	}
	return out
}

func pagesOf(doc []byte) int { return bytes.Count(doc, []byte("/Type /Page ")) }

// has fails unless every text stands on a line of its own.
func has(t *testing.T, lines []string, want ...string) {
	t.Helper()
	for _, w := range want {
		if !slices.Contains(lines, w) {
			t.Errorf("no line %q in %q", w, lines)
		}
	}
}

// keep writes the PDF to SCHULKERN_PDF_DIR when it is set, to look at it.
func keep(t *testing.T, name string, doc []byte) {
	t.Helper()
	if dir := os.Getenv("SCHULKERN_PDF_DIR"); dir != "" {
		if err := os.WriteFile(filepath.Join(dir, name), doc, 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

func (s *site) epochPDF(ctx context.Context, student string, epoch int) (*epochsv1.ExportFile, error) {
	r, err := s.svc.GetEpochReportPdf(ctx, &epochsv1.GetEpochReportPdfRequest{StudentId: student, EpochId: s.epoch(epoch)})
	return r.GetFile(), err
}

func (s *site) yearPDF(ctx context.Context, student string) (*epochsv1.ExportFile, error) {
	r, err := s.svc.GetYearReportPdf(ctx, &epochsv1.GetYearReportPdfRequest{StudentId: student})
	return r.GetFile(), err
}

// UJ-02.S11: the PDF of Epoch 2 is one A4 page in portrait with the figures and the modules of the screen, in the reader's language.
func TestTheEpochPDF(t *testing.T) {
	s := newSite(t)
	nora := s.student("Norah Keller")
	s.norasEpoch2(nora)
	files := s.n(`SELECT count(*) FROM admin_audit_log`)
	f, err := s.epochPDF(s.account(nora), "", 2)
	if err != nil {
		t.Fatal(err)
	}
	keep(t, "epoch-de.pdf", f.Data)
	if f.FileName != "auswertung-epoche-2.pdf" || f.ContentType != "application/pdf" || f.Rows != 14 || pagesOf(f.Data) != 1 ||
		!bytes.Contains(f.Data, []byte("/MediaBox [0 0 595.28 841.89]")) {
		t.Errorf("%s, %d rows, %d pages", f.FileName, f.Rows, pagesOf(f.Data))
	}
	lines := linesOf(f.Data)
	has(t, lines, "Epochenauswertung Epoche 2", "Norah Keller", "Lukas Meier", "22–24 WS", "20,5 WS", "19 WS", "1,5 WS nicht abgeschlossen", "13 von 14", "93 %",
		"3 WS unter dem Ziel", "Holzwerkstatt II", "85 %", "90 %", "Nicht abgeschlossen", "«Solar-Wetterstation»", "Lernkontrollen", "Lernzeit · ohne WS.", "Drei Aufträge fehlen.", "1,5 von 3", "Seite 1 von 1")
	if slices.ContainsFunc(lines, func(l string) bool { return strings.Contains(l, "Vorläufig") }) {
		t.Error("the epoch is over: nothing is preliminary")
	}
	mother := s.guardian(nora, false)
	s.exec(`UPDATE users SET preferred_locale = 'fr-CH' WHERE user_id = $1::uuid`, s.user("Mirjam Keller"))
	if f, err = s.epochPDF(mother, nora, 2); err != nil {
		t.Fatal(err)
	}
	keep(t, "epoch-fr.pdf", f.Data)
	has(t, linesOf(f.Data), "Bilan de l’époque 2", "20,5 HS", "13 sur 14", "Non terminé", "Page 1 sur 1")
	// The parents never read the target (wish #472).
	if text := strings.Join(linesOf(f.Data), " "); strings.Contains(text, "bjectif") {
		t.Errorf("the target in the parents' PDF: %s", text)
	}
	if n := s.n(`SELECT count(*) FROM admin_audit_log`); n != files {
		t.Errorf("a download by the family writes no audit row: %d", n-files)
	}
}

// UJ-02.E13: in the closing week the PDF is marked as preliminary and names the open completion; an epoch that has not started has none.
func TestPreliminaryAndPlannedPDF(t *testing.T) {
	s := newSite(t)
	nora := s.student("Norah Keller")
	recht := s.norasEpoch2(nora)
	s.exec(`DELETE FROM module_completions WHERE enrolment_id = $1::uuid`, recht)
	s.take(nora, 3, mod{"A3", "", "", 200}, open)
	s.at(2026, 12, 16)
	f, err := s.epochPDF(s.account(nora), "", 2)
	if err != nil {
		t.Fatal(err)
	}
	keep(t, "epoch-preliminary.pdf", f.Data)
	has(t, linesOf(f.Data), "Vorläufig · Stand 16.12.2026", "Offene Abschlüsse", "Deutsch: Rechtschreibung. Die Zahlen können sich noch ändern.", "1,5 WS offen", "Offen", "nach dem Ende der Epoche")
	for _, epoch := range []int{3, 5} {
		if _, err := s.epochPDF(s.account(nora), "", epoch); says(err) != "FailedPrecondition not_started" {
			t.Errorf("Epoch %d: %v", epoch, err)
		}
	}
	s.at(2026, 8, 1)
	if _, err := s.yearPDF(s.account(nora), ""); says(err) != "FailedPrecondition not_started" {
		t.Errorf("before the first epoch: %v", err)
	}
}

// UJ-02.S12, S118: the PDF of the year has the figures of the screen: every module once, its hours in the column of its status, the epochs below each
// other and none of them on two pages.
func TestTheYearPDF(t *testing.T) {
	s := newSite(t)
	nora := s.student("Norah Keller")
	s.norasEpoch2(nora)
	for _, epoch := range []int{1, 3, 4, 5} {
		for i, title := range []string{"Holzwerkstatt", "Mathematik: Gleichungen", "Deutsch: Lesen", "Englisch: Sprechen", "Französisch: Lektüre", "Geschichte: Mittelalter",
			"Geografie: Karten lesen", "Naturlehre: Elektrizität", "Geometrie: Kreis", "Bildnerisches Gestalten: Druck und Farbe", "Musik", "Theater", "Klassenrat"} {
			s.take(nora, epoch, mod{title, "Deutsch", "", 20}, []string{done, done, upgraded, attended, done}[i%5])
		}
	}
	s.at(2027, 7, 5)
	f, err := s.yearPDF(s.account(nora), "")
	if err != nil {
		t.Fatal(err)
	}
	keep(t, "year-de.pdf", f.Data)
	if f.FileName != "jahresauswertung-2026-27.pdf" || pagesOf(f.Data) != 4 || f.Rows != 66 {
		t.Errorf("%s with %d pages, %d rows", f.FileName, pagesOf(f.Data), f.Rows)
	}
	// 4 × 26 + 20.5 = 124.5 WS, 1.5 of them not completed: 123, 98.8 %; the average is 123 / 5 = 24.6.
	lines := linesOf(f.Data)
	has(t, lines, "Jahresauswertung 2026/27", "124,5 WS", "123 WS", "65 von 66", "24,6 WS", "Ganzes Schuljahr", "99 % der WS abgeschlossen (123 von 124,5 WS)", "93 % der WS abgeschlossen (19 von 20,5 WS)",
		"Nicht gezählt: Lernzeit · ohne WS.", "Seite 4 von 4", "Nicht abgeschlossene Module")
	// On every page each list that begins ends too.
	begun := 0
	for _, l := range lines {
		switch {
		case l == "Modul · Fach":
			begun++
		case l == "Summe":
			begun--
		case strings.HasPrefix(l, "Gedruckt am") && begun != 0:
			t.Errorf("a page ends within an epoch: %q", lines)
		}
	}
	if n := len(slices.DeleteFunc(slices.Clone(lines), func(l string) bool { return !strings.HasPrefix(l, "Holzwerkstatt · ") })); n != 4 {
		t.Errorf("Holzwerkstatt stands in %d epochs", n)
	}
	s.at(2026, 12, 19)
	if f, err = s.yearPDF(s.account(nora), ""); err != nil {
		t.Fatal(err)
	}
	keep(t, "year-preliminary.pdf", f.Data)
	has(t, linesOf(f.Data), "Vorläufig · Stand 19.12.2026", "Schuljahr bisher", "geplant")
}

// A report without weekly hours prints modules and no target, on both PDFs; many modules go on further pages, none is lost.
func TestPDFWithoutHoursAndLongOnes(t *testing.T) {
	s := newSite(t)
	mael := s.student("Mael Wyss")
	for title, st := range map[string]string{"Kochen": done, "Tanzen": done, "Wald": done, "Malen": attended, "Werken": missing} {
		s.take(mael, 2, mod{title, "", "", 0}, st)
	}
	father := s.guardian(mael, false)
	f, err := s.epochPDF(father, mael, 2)
	if err != nil {
		t.Fatal(err)
	}
	keep(t, "epoch-modules.pdf", f.Data)
	lines := linesOf(f.Data)
	has(t, lines, "5 Module", "ohne Wochenstunden", "4 von 5", "80 %")
	if slices.Contains(lines, "WS") || slices.Contains(lines, "Ziel") {
		t.Errorf("without hours there is no column WS and no target: %q", lines)
	}
	if f, err = s.yearPDF(father, mael); err != nil {
		t.Fatal(err)
	}
	keep(t, "year-modules.pdf", f.Data)
	has(t, linesOf(f.Data), "80 % der Module abgeschlossen (4 von 5)", "ohne WS")

	nora := s.student("Norah Keller")
	for i := range 70 {
		id := s.take(nora, 2, mod{"Modul mit einem langen Namen " + string(rune('A'+i%26)) + strings.Repeat("x", i/26), "Mathematik", "", 10}, notDone)
		s.exec(`UPDATE module_completions SET comment = $2 WHERE enrolment_id = $1::uuid`, id, strings.Repeat("Ein Satz der Lehrperson. ", 8))
	}
	if f, err = s.epochPDF(s.account(nora), "", 2); err != nil {
		t.Fatal(err)
	}
	keep(t, "epoch-long.pdf", f.Data)
	if n := pagesOf(f.Data); n < 4 {
		t.Errorf("%d pages for 70 modules with comments", n)
	}
	rows := slices.DeleteFunc(linesOf(f.Data), func(l string) bool { return l != "Nicht abgeschlossen" })
	if len(rows) != 70 {
		t.Errorf("%d of 70 modules are in the table", len(rows))
	}
	if f, err = s.yearPDF(s.account(nora), ""); err != nil {
		t.Fatal(err)
	}
	keep(t, "year-long.pdf", f.Data)
	if n := pagesOf(f.Data); n < 3 {
		t.Errorf("%d pages for the year", n)
	}
}

// @UJ-02.E10
// UJ-02.E10, E12: a teacher who is not the coach reads the PDFs, another student and an information-only guardian do not; the school admin's
// download is one audit row, which a refused one is not.
func TestWhoDownloadsThePDF(t *testing.T) {
	s := newSite(t)
	nora := s.student("Norah Keller")
	s.norasEpoch2(nora)
	s.exec(`UPDATE student_guardians SET info_only = true, custody = false, academic_view = false, consent_authority = false WHERE student_id = $1::uuid`, nora)
	rows := func() int { return s.n(`SELECT count(*) FROM admin_audit_log WHERE action = 'REPORT_EXPORTED'`) }
	simon, jonas := s.as(s.user("Simon Hunziker")), s.account(s.student("Jonas Flury"))
	for name, get := range map[string]func(context.Context) error{
		"screen": func(ctx context.Context) error { _, err := s.report(ctx, nora, s.epoch(2)); return err },
		"epoch":  func(ctx context.Context) error { _, err := s.epochPDF(ctx, nora, 2); return err },
		"year":   func(ctx context.Context) error { _, err := s.yearPDF(ctx, nora); return err },
	} {
		if err := get(simon); err != nil {
			t.Errorf("%s: a teacher: %v", name, err)
		}
		for who, ctx := range map[string]context.Context{"another student": jonas, "an informed guardian": s.guardian(nora, true)} {
			if err := get(ctx); says(err) != "PermissionDenied student" {
				t.Errorf("%s: %s: %v", name, who, err)
			}
		}
		if err := get(s.staff(authz.RoleSecretary)); says(err) != "PermissionDenied permission denied" {
			t.Errorf("%s: the secretary: %v", name, err)
		}
	}
	if rows() != 0 {
		t.Fatalf("%d audit rows before the school admin's download", rows())
	}
	admin := s.staff(authz.RoleSchoolAdmin)
	if _, err := s.epochPDF(admin, nora, 2); err != nil {
		t.Fatal(err)
	}
	if n := s.n(`SELECT count(*) FROM admin_audit_log WHERE action = 'REPORT_EXPORTED' AND subject_id = $1::uuid AND after_value = 'epoch=2' AND related_id = $2::uuid`, nora, s.epoch(2)); n != 1 {
		t.Errorf("%d rows for the epoch", n)
	}
	if _, err := s.yearPDF(admin, nora); err != nil || rows() != 2 {
		t.Errorf("the year: %v, %d rows", err, rows())
	}
	if _, err := s.svc.GetEpochReportPdf(admin, &epochsv1.GetEpochReportPdfRequest{StudentId: nora}); says(err) != "InvalidArgument epoch_id" {
		t.Error(err)
	}
}

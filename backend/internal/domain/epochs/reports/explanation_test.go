package reports_test

import (
	"context"
	"strings"
	"testing"

	"github.com/helios57/schulkern/backend/internal/core/authz"
	commonv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/common/v1"
	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
)

func said(t *commonv1.FormattedText) string {
	out := t.GetTitle()
	for _, b := range t.GetBlocks() {
		out += "\n"
		for _, r := range b.Runs {
			out += r.Text
		}
	}
	return out
}

// UJ-17.S215, E217, UJ-02.S127: the school admin alone reads and writes the settings; everybody who reads an evaluation reads the text, in it the name of
// the school and its percentage; an unknown placeholder is refused, an empty text hides the box, the text of the program is read in every language.
//
// @UJ-17.E217
func TestOverviewSettings(t *testing.T) {
	s := newSite(t)
	nora := s.student("Norah Keller")
	s.norasEpoch2(nora)
	s.at(2027, 7, 5)
	admin, lukas := s.staff(authz.RoleSchoolAdmin), s.staff(authz.RoleTeacher)
	get := func() *epochsv1.GetOverviewSettingsResponse {
		t.Helper()
		out, err := s.svc.GetOverviewSettings(admin, &epochsv1.GetOverviewSettingsRequest{})
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	save := func(ctx context.Context, title, body string, percent int32, version int64) error {
		_, err := s.svc.SaveOverviewSettings(ctx, &epochsv1.SaveOverviewSettingsRequest{IdempotencyKey: newKey(),
			Settings: &epochsv1.OverviewSettings{Title: title, Body: body, PassPercent: percent, RowVersion: version}})
		return err
	}
	read := func(ctx context.Context) string {
		t.Helper()
		r, err := s.svc.GetYearReport(ctx, &epochsv1.GetYearReportRequest{StudentId: nora})
		if err != nil {
			t.Fatal(err)
		}
		return said(r.Report.Explanation)
	}
	first := get()
	if first.Settings.PassPercent != 60 || first.Settings.RowVersion != 0 || first.Settings.Title != "Erklärungen zur Modulabschluss-Übersicht" || first.Settings.Body != first.StandardBody || len(first.Placeholders) != 2 {
		t.Errorf("%v", first)
	}
	if got := read(lukas); !strings.Contains(got, "an der Spiel-Schule wird") || !strings.Contains(got, "mindestens 60 %") || strings.Contains(got, "{") {
		t.Errorf("a teacher reads %q", got)
	}
	for _, ctx := range []context.Context{lukas, s.staff(authz.RoleSecretary)} {
		if err := save(ctx, "x", "x", 60, 0); says(err) != "PermissionDenied permission denied" {
			t.Error(err)
		}
		if _, err := s.svc.GetOverviewSettings(ctx, nil); says(err) != "PermissionDenied permission denied" {
			t.Error(err)
		}
		if _, err := s.svc.PreviewOverviewSettings(ctx, nil); says(err) != "PermissionDenied permission denied" {
			t.Error(err)
		}
	}
	if err := save(context.Background(), "x", "x", 60, 0); says(err) != "Unauthenticated no session" {
		t.Error(err)
	}
	for want, in := range map[string]*epochsv1.OverviewSettings{
		"InvalidArgument title":              {Title: strings.Repeat("x", 121), PassPercent: 60},
		"InvalidArgument body":               {Body: strings.Repeat("x", 4001), PassPercent: 60},
		"InvalidArgument pass_percent":       {PassPercent: 101},
		"InvalidArgument placeholder:Kanton": {Body: "im {Kanton}", PassPercent: 60},
	} {
		if _, err := s.svc.PreviewOverviewSettings(admin, &epochsv1.PreviewOverviewSettingsRequest{Settings: in}); says(err) != want {
			t.Errorf("%v, want %s", err, want)
		}
		if err := save(admin, in.Title, in.Body, in.PassPercent, 0); says(err) != want {
			t.Errorf("%v, want %s", err, want)
		}
	}
	changed := strings.Replace(first.Settings.Body, "sieben bis acht Wochen", "sechs bis sieben Wochen", 1)
	seen, err := s.svc.PreviewOverviewSettings(admin, &epochsv1.PreviewOverviewSettingsRequest{Settings: &epochsv1.OverviewSettings{Title: "Titel", Body: changed, PassPercent: 70}})
	if err != nil || !strings.Contains(said(seen.Shown), "sechs bis sieben Wochen") || !strings.Contains(said(seen.Shown), "mindestens 70 %") || strings.Contains(read(admin), "sechs") {
		t.Errorf("the preview: %v %v", seen, err)
	}
	if err := save(admin, "Titel", changed, 70, 0); err != nil {
		t.Fatal(err)
	}
	if err := save(admin, "Titel", changed, 70, 0); err != nil {
		t.Errorf("the same once more: %v", err)
	}
	if err := save(admin, "Anders", changed, 70, 0); says(err) != "Aborted stale" {
		t.Error(err)
	}
	if got := read(lukas); !strings.HasPrefix(got, "Titel\n") || !strings.Contains(got, "sechs bis sieben Wochen") || !strings.Contains(got, "mindestens 70 %") {
		t.Errorf("after the change: %q", got)
	}
	file, err := s.svc.GetYearReportPdf(lukas, &epochsv1.GetYearReportPdfRequest{StudentId: nora})
	if err != nil {
		t.Fatal(err)
	}
	if len(file.File.Data) == 0 {
		t.Error("no PDF")
	}
	if s.n(`SELECT count(*) FROM admin_audit_log WHERE field = 'overview_explanation'`) != 1 || s.n(`SELECT count(*) FROM domain_events WHERE type LIKE '%OverviewSettingsChanged'`) != 1 {
		t.Error("the audit row or the live event")
	}
	if err := save(admin, "Titel", " \n", 70, 1); err != nil || read(lukas) != "" || get().Shown != nil {
		t.Errorf("an empty text: %v %q", err, read(lukas))
	}
	// Back to the text of the program: whoever reads French reads it in French.
	if err := save(admin, first.StandardTitle, first.StandardBody, 70, 2); err != nil {
		t.Fatal(err)
	}
	s.exec(`UPDATE users SET preferred_locale = 'fr-CH'`)
	if got := read(lukas); !strings.Contains(got, "l’année scolaire") || !strings.Contains(got, "70 %") {
		t.Errorf("in French: %q", got)
	}
}

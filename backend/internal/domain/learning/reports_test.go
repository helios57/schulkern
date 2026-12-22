package learning_test

import (
	"context"
	"strings"
	"testing"
	"time"
	"uuid"

	"github.com/jackc/pgx/v5"
	"google.golang.org/grpc"

	"github.com/helios57/schulkern/backend/internal/clock/clocktest"
	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/blob"
	"github.com/helios57/schulkern/backend/internal/core/feature"
	"github.com/helios57/schulkern/backend/internal/core/halfdays"
	"github.com/helios57/schulkern/backend/internal/core/jobs"
	"github.com/helios57/schulkern/backend/internal/core/notify"
	"github.com/helios57/schulkern/backend/internal/core/people"
	"github.com/helios57/schulkern/backend/internal/core/session"
	"github.com/helios57/schulkern/backend/internal/domain/learning"
	learningv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/learning/v1"
	"github.com/helios57/schulkern/backend/internal/i18n"
	"github.com/helios57/schulkern/backend/internal/testfx"
)

// implementations keeps what the feature registers, by the name of the service.
type implementations map[string]any

func (i implementations) RegisterService(sd *grpc.ServiceDesc, impl any) { i[sd.ServiceName] = impl }

// What core gives the feature when it is switched on reaches the people: the mother reads in her own list that the report is there, under a topic
// she can choose a way for; the print of the office stands in the history of the exports; and a changed name asks the writer of an open report to
// look at it again, while a finished report keeps the name it was finished with.
func TestFeature_inTheSchool(t *testing.T) {
	t.Parallel()
	pool, ctx := testfx.NewPool(t), context.Background()
	clk := clocktest.NewFakeClock(time.Date(2027, time.June, 7, 9, 0, 0, 0, time.UTC))
	files, err := blob.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { files.Close() })
	text := func(sql string, args ...any) (v string) {
		t.Helper()
		if err := pool.QueryRow(ctx, sql, args...).Scan(&v); err != nil {
			t.Fatalf("%s: %v", sql, err)
		}
		return v
	}
	reg, err := feature.New([]feature.Feature{learning.Feature()}, []string{learning.Name})
	if err != nil {
		t.Fatal(err)
	}
	impls, topics, notices, hooks, runner := implementations{}, &notify.Topics{}, notify.NewRegistry(), &people.Hooks{}, jobs.NewRunner(pool, clk, nil)
	if err := reg.Start(feature.Deps{Pool: pool, Clock: clk, HalfDays: &halfdays.Hooks{}, People: hooks, Blobs: files, Topics: topics, Notices: notices}, impls, runner); err != nil {
		t.Fatal(err)
	}
	templates := impls["schulkern.learning.v1.YearReportTemplateService"].(learningv1.YearReportTemplateServiceServer)
	reports := impls["schulkern.learning.v1.YearReportService"].(learningv1.YearReportServiceServer)
	karin, mother := text(`SELECT user_id::text FROM users WHERE first_name = 'Karin' AND last_name = 'Tobler'`), text(`SELECT user_id::text FROM users WHERE first_name = 'Katrin' AND last_name = 'Widmer'`)
	julia, levin := text(`SELECT student_id::text FROM students WHERE first_name = 'Julia' AND last_name = 'Widmer'`), text(`SELECT student_id::text FROM students WHERE first_name = 'Levin' AND last_name = 'Kaufmann'`)
	year := text(`SELECT academic_year_id::text FROM academic_years WHERE name = '2026/27'`)
	as := func(user string, roles authz.Role) context.Context {
		return session.WithPrincipal(ctx, session.Principal{UserID: user, SessionID: "s", Roles: roles})
	}
	admin, key := as(karin, authz.RoleSchoolAdmin), func() string { return uuid.New().String() }

	// A template for the level of both, open since May.
	made, err := templates.CreateYearReportTemplate(admin, &learningv1.CreateYearReportTemplateRequest{IdempotencyKey: key(), Language: "de-CH",
		LevelId: text(`SELECT l.level_id::text FROM school_levels l JOIN student_enrollments e ON e.grade BETWEEN l.grade_from AND l.grade_to WHERE e.student_id = $1::uuid`, julia),
		Start:   learningv1.YearReportStart_YEAR_REPORT_START_SENTENCES})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `UPDATE year_report_templates SET opens_on = '2027-05-03' WHERE template_id = $1::uuid`, made.TemplateId); err != nil {
		t.Fatal(err)
	}
	report := func(student string) *learningv1.YearReport {
		t.Helper()
		r, err := reports.GetYearReport(admin, &learningv1.GetYearReportRequest{StudentId: student})
		if err != nil {
			t.Fatal(err)
		}
		return r.Report
	}
	// One text by hand in each; Julia's is finished, with a reason for what is empty.
	for _, student := range []string{julia, levin} {
		var field *learningv1.YearReportField
		for _, sec := range report(student).Sections {
			for _, f := range sec.Fields {
				if field == nil && f.Name == "Interesse" {
					field = f
				}
			}
		}
		if field == nil {
			t.Fatal("no field Interesse")
		}
		if _, err := reports.SaveYearReportField(admin, &learningv1.SaveYearReportFieldRequest{IdempotencyKey: key(), StudentId: student, Key: field.Key, RowVersion: field.RowVersion,
			Change: &learningv1.SaveYearReportFieldRequest_Text{Text: "Baut gern."}}); err != nil {
			t.Fatal(err)
		}
	}
	seen, err := reports.PreviewYearReport(admin, &learningv1.PreviewYearReportRequest{StudentId: julia, AcademicYearId: year})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := reports.FinishYearReport(admin, &learningv1.FinishYearReportRequest{IdempotencyKey: key(), StudentId: julia, AcademicYearId: year, ContentSha256: seen.ContentSha256,
		OverrideReason: "Zieht um."}); err != nil {
		t.Fatal(err)
	}

	// The notice, in her list and under its topic.
	entries, unread, err := notify.NewReader(notices).List(ctx, pool, authz.Subject{UserID: mother, Roles: authz.RoleGuardian}, clk.Now(), i18n.DeCH, 0)
	if err != nil || unread != 1 || len(entries) != 1 || !strings.Contains(entries[0].What, "Der Jahresbericht von Julia ist da.") || entries[0].Link != "/documents/year-reports/"+julia+"/"+year {
		t.Fatalf("her list: %+v, %d, %v", entries, unread, err)
	}
	if topic, ok := topics.Find(notify.CategoryOf(entries[0].Kind)); !ok || topic.Label != i18n.NoticeCategoryReports {
		t.Errorf("the topic of %s: %+v %t", entries[0].Kind, topic, ok)
	}

	// The print, made by the job, in the history of the exports.
	if _, err := reports.RequestYearReportPrint(admin, &learningv1.RequestYearReportPrintRequest{IdempotencyKey: key(), AcademicYearId: year}); err != nil {
		t.Fatal(err)
	}
	if _, err := runner.RunDue(ctx); err != nil {
		t.Fatal(err)
	}
	if got := text(`SELECT coalesce(string_agg(kind || ' ' || subject_label || ' ' || row_count || ' ' || (exported_by = $1::uuid), ','), 'none') FROM export_runs`, karin); got != "YEAR_REPORTS_PDF 2026/27 1 true" {
		t.Errorf("the history of the exports: %s", got)
	}

	// Other names for both.
	clk.Advance(time.Hour)
	if n := report(levin).Form.GetToCheck(); n != 0 {
		t.Errorf("before the change: %d texts to check", n)
	}
	if err := pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
		before, err := people.ReportTexts(ctx, tx, julia, levin)
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE students SET first_name = CASE first_name WHEN 'Julia' THEN 'Juliane' ELSE 'Levi' END WHERE student_id IN ($1::uuid, $2::uuid)`, julia, levin); err != nil {
			return err
		}
		return hooks.ReportTextsChanged(ctx, tx, clk.Now(), before)
	}); err != nil {
		t.Fatal(err)
	}
	if n := report(levin).Form.GetToCheck(); n == 0 {
		t.Error("nobody is asked to look at the open report again")
	}
	read, err := reports.GetFinishedYearReport(as(mother, authz.RoleGuardian), &learningv1.GetFinishedYearReportRequest{StudentId: julia, AcademicYearId: year, Version: 1})
	if err != nil || !strings.Contains(read.Title, "Julia Widmer") {
		t.Errorf("what the family reads: %q, %v", read.GetTitle(), err)
	}
}

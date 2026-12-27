package yearreport_test

import (
	"context"
	"io"
	"log/slog"
	"testing"
	"time"
	"uuid"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/helios57/schulkern/backend/internal/clock"
	"github.com/helios57/schulkern/backend/internal/clock/clocktest"
	"github.com/helios57/schulkern/backend/internal/core/adapters"
	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/blob"
	"github.com/helios57/schulkern/backend/internal/core/childdata"
	"github.com/helios57/schulkern/backend/internal/core/letters"
	"github.com/helios57/schulkern/backend/internal/core/people"
	"github.com/helios57/schulkern/backend/internal/core/session"
	"github.com/helios57/schulkern/backend/internal/crypto"
	"github.com/helios57/schulkern/backend/internal/domain/learning/yearreport"
	learningv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/learning/v1"
	"github.com/helios57/schulkern/backend/internal/testfx"
)

// The year report against a clone of the fixtures (milestone 6B; UJ-02, preconditions 6): the sites Lernwil and Spielhausen, the levels
// Mittelstufe (grades 5 to 8) and Oberstufe, on the day the reports are written, 2027-06-07. Julia, Levin and Emma are in the 5./6. Klasse
// in Lernwil; the coach of Julia and Levin is Daniel Ryser, that of Emma Petra Lang.
type site struct {
	t         *testing.T
	pool      *pgxpool.Pool
	clock     *clocktest.FakeClock
	hooks     *people.Hooks
	templates *yearreport.Templates
	reports   *yearreport.Reports
	blobs     *blob.Store
	letters   *letters.Service
	keys      *crypto.Keys
	spec      string

	level, lernwil, spielhausen string
	julia, levin, emma, leo     string
}

var bg = context.Background()

func at(y int, m time.Month, d int) time.Time { return time.Date(y, m, d, 9, 0, 0, 0, clock.Zurich) }

func newSite(t *testing.T) *site {
	t.Helper()
	pool := testfx.NewPool(t)
	clk := clocktest.NewFakeClock(at(2027, time.June, 7))
	s := &site{t: t, pool: pool, clock: clk, hooks: &people.Hooks{}}
	s.hooks.AddReportFollower(yearreport.FactsChanged)
	var err error
	if s.blobs, err = blob.Open(t.TempDir()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.blobs.Close() })
	s.spec = crypto.NewKeySpec()
	if s.keys, err = crypto.ParseKeys(s.spec); err != nil {
		t.Fatal(err)
	}
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	s.letters = letters.NewService(pool, clk, log, s.keys, &childdata.Directory{}, func() {})
	d := yearreport.Deps{Pool: pool, Clock: clk, Log: log, People: s.hooks, Blobs: s.blobs, Signers: s.letters, Keys: s.keys,
		Exported: func(ctx context.Context, tx pgx.Tx, now time.Time, yearID, label string, reports int, by string) error {
			return adapters.RecordExport(ctx, tx, now, adapters.ExportRun{Kind: adapters.ExportYearReportsPDF, Subject: yearID, Label: label, Rows: reports, By: by})
		}}
	s.templates, s.reports = yearreport.NewTemplates(d), yearreport.NewReports(d)
	s.exec(`DELETE FROM school_levels WHERE name IN ('Primarschule', 'Orientierungsschule')`)
	s.exec(`INSERT INTO school_levels (name, grade_from, grade_to) VALUES ('Unterstufe', 3, 4), ('Mittelstufe', 5, 8), ('Oberstufe', 9, 12)`)
	s.exec(`INSERT INTO sites (name) VALUES ('Lernwil')`)
	s.exec(`INSERT INTO sites (name) VALUES ('Spielhausen')`)
	s.level = s.text(`SELECT level_id::text FROM school_levels WHERE name = 'Mittelstufe'`)
	s.lernwil, s.spielhausen = s.text(`SELECT site_id::text FROM sites WHERE name = 'Lernwil'`), s.text(`SELECT site_id::text FROM sites WHERE name = 'Spielhausen'`)
	s.exec(`UPDATE classes SET site_id = $1::uuid WHERE name IN ('Basisstufe', '3./4. Klasse')`, s.spielhausen)
	s.julia, s.levin, s.emma, s.leo = s.student("Julia", "Widmer"), s.student("Levin", "Kaufmann"), s.student("Emma", "Vogel"), s.student("Leo", "Keller")
	s.exec(`UPDATE students SET sex = 'F', entered_on = '2022-08-15' WHERE student_id = $1::uuid`, s.julia)
	s.exec(`UPDATE students SET sex = 'M' WHERE student_id = $1::uuid`, s.levin)
	return s
}

func (s *site) text(sql string, args ...any) string {
	s.t.Helper()
	var v string
	if err := s.pool.QueryRow(bg, sql, args...).Scan(&v); err != nil {
		s.t.Fatalf("%s: %v", sql, err)
	}
	return v
}

func (s *site) number(sql string, args ...any) int {
	s.t.Helper()
	var v int
	if err := s.pool.QueryRow(bg, sql, args...).Scan(&v); err != nil {
		s.t.Fatalf("%s: %v", sql, err)
	}
	return v
}

func (s *site) exec(sql string, args ...any) {
	s.t.Helper()
	if _, err := s.pool.Exec(bg, sql, args...); err != nil {
		s.t.Fatalf("%s: %v", sql, err)
	}
}

func (s *site) student(first, last string) string {
	s.t.Helper()
	return s.text(`SELECT student_id::text FROM students WHERE first_name = $1 AND last_name = $2`, first, last)
}

func (s *site) user(name string) string {
	s.t.Helper()
	return s.text(`SELECT user_id::text FROM users WHERE first_name || ' ' || last_name = $1`, name)
}

// as is a context with the session of a person of the fixtures.
func (s *site) as(name string) context.Context {
	s.t.Helper()
	id := s.user(name)
	return session.WithPrincipal(bg, session.Principal{UserID: id, SessionID: "s", Roles: authz.Role(s.number(`SELECT roles FROM users WHERE user_id = $1::uuid`, id))})
}

func key() string { return uuid.New().String() }

func want(t *testing.T, err error, code codes.Code, message string) {
	t.Helper()
	if status.Code(err) != code || (message != "" && status.Convert(err).Message() != message) {
		t.Errorf("%v, want %s %q", err, code, message)
	}
}

func must[T any](v T, err error) func(*testing.T) T {
	return func(t *testing.T) T {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
}

const (
	sentences = learningv1.YearReportStart_YEAR_REPORT_START_SENTENCES
	subjects  = learningv1.YearReportStart_YEAR_REPORT_START_SUBJECTS
)

func (s *site) create(level, site string, start learningv1.YearReportStart, language string) string {
	s.t.Helper()
	return must(s.templates.CreateYearReportTemplate(s.as("Karin Tobler"), &learningv1.CreateYearReportTemplateRequest{IdempotencyKey: key(), LevelId: level, SiteId: site, Start: start,
		Language: language}))(s.t).TemplateId
}

// template makes Mittelstufe · Lernwil from the sentence lists with Daniel Ryser, Petra Lang and Ruth Ammann as its team and opens it.
func (s *site) template() string {
	s.t.Helper()
	id := s.create(s.level, s.lernwil, sentences, "de-CH")
	s.exec(`UPDATE year_report_templates SET opens_on = '2027-05-03' WHERE template_id = $1::uuid`, id)
	must(s.templates.SaveYearReportTeam(s.as("Karin Tobler"), &learningv1.SaveYearReportTeamRequest{IdempotencyKey: key(), TemplateId: id, RowVersion: s.get(id).RowVersion, Teachers: true,
		UserIds: []string{s.user("Daniel Ryser"), s.user("Petra Lang"), s.user("Ruth Ammann")}}))(s.t)
	return id
}

func (s *site) get(id string) *learningv1.YearReportTemplate {
	s.t.Helper()
	return must(s.templates.GetYearReportTemplate(s.as("Karin Tobler"), &learningv1.GetYearReportTemplateRequest{TemplateId: id}))(s.t).Template
}

func (s *site) block(id, name string) *learningv1.YearReportBlock {
	s.t.Helper()
	for _, sec := range s.get(id).Sections {
		for _, b := range sec.Blocks {
			if b.Name == name || (name == "Besondere Wochen und Anlässe" && sec.Title == name) {
				return b
			}
		}
	}
	s.t.Fatalf("no block %s", name)
	return nil
}

func (s *site) report(who, student string) (*learningv1.YearReport, error) {
	out, err := s.reports.GetYearReport(s.as(who), &learningv1.GetYearReportRequest{StudentId: student})
	return out.GetReport(), err
}

func (s *site) mustReport(who, student string) *learningv1.YearReport {
	s.t.Helper()
	r, err := s.report(who, student)
	if err != nil {
		s.t.Fatal(err)
	}
	return r
}

func find(t *testing.T, r *learningv1.YearReport, name string) *learningv1.YearReportField {
	t.Helper()
	for _, sec := range r.Sections {
		for _, f := range sec.Fields {
			if f.Name == name {
				return f
			}
		}
	}
	t.Fatalf("no field %s in the report", name)
	return nil
}

func words(f *learningv1.YearReportField) string {
	out := ""
	for _, x := range f.Spans {
		out += x.Text
	}
	return out
}

func (s *site) save(who, student string, f *learningv1.YearReportField, change func(*learningv1.SaveYearReportFieldRequest)) error {
	s.t.Helper()
	req := &learningv1.SaveYearReportFieldRequest{IdempotencyKey: key(), StudentId: student, Key: f.Key, RowVersion: f.RowVersion}
	change(req)
	_, err := s.reports.SaveYearReportField(s.as(who), req)
	return err
}

func write(text string) func(*learningv1.SaveYearReportFieldRequest) {
	return func(r *learningv1.SaveYearReportFieldRequest) {
		r.Change = &learningv1.SaveYearReportFieldRequest_Text{Text: text}
	}
}

func pick(f *learningv1.YearReportField, i int) func(*learningv1.SaveYearReportFieldRequest) {
	return func(r *learningv1.SaveYearReportFieldRequest) {
		r.Change = &learningv1.SaveYearReportFieldRequest_SentenceId{SentenceId: f.Choices[i].SentenceId}
	}
}

func leaveOut(on bool) func(*learningv1.SaveYearReportFieldRequest) {
	return func(r *learningv1.SaveYearReportFieldRequest) {
		r.Change = &learningv1.SaveYearReportFieldRequest_Omit{Omit: on}
	}
}

func reset(r *learningv1.SaveYearReportFieldRequest) {
	r.Change = &learningv1.SaveYearReportFieldRequest_Reset_{Reset_: true}
}

// saved saves a field of a report as it stands now.
func (s *site) saved(who, student, name string, change func(*learningv1.YearReportField) func(*learningv1.SaveYearReportFieldRequest)) {
	s.t.Helper()
	f := find(s.t, s.mustReport(who, student), name)
	if err := s.save(who, student, f, change(f)); err != nil {
		s.t.Fatal(err)
	}
}

func always(c func(*learningv1.SaveYearReportFieldRequest)) func(*learningv1.YearReportField) func(*learningv1.SaveYearReportFieldRequest) {
	return func(*learningv1.YearReportField) func(*learningv1.SaveYearReportFieldRequest) { return c }
}

// events are the types of the live events written so far.
func (s *site) events() []string {
	s.t.Helper()
	rows, err := s.pool.Query(bg, `SELECT type FROM domain_events ORDER BY event_id`)
	if err != nil {
		s.t.Fatal(err)
	}
	out, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		s.t.Fatal(err)
	}
	return out
}

func count(xs []string, x string) (n int) {
	for _, y := range xs {
		if y == x {
			n++
		}
	}
	return n
}

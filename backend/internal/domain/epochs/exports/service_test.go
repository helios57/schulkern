package exports_test

import (
	"bytes"
	"context"
	"encoding/csv"
	"io"
	"log/slog"
	"strings"
	"testing"
	"time"
	"uuid"

	"github.com/jackc/pgx/v5/pgxpool"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/helios57/schulkern/backend/internal/clock"
	"github.com/helios57/schulkern/backend/internal/clock/clocktest"
	"github.com/helios57/schulkern/backend/internal/core/adapters"
	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/session"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/exports"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/offerings"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/plans"
	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
	"github.com/helios57/schulkern/backend/internal/pdf/pdftest"
	"github.com/helios57/schulkern/backend/internal/testfx"
)

// The exports of slice 2E.1 against a clone of the fixtures (UJ-16.S9, S10, UJ-17.S34, S42, E19, UJ-13.S3).

type site struct {
	t     *testing.T
	pool  *pgxpool.Pool
	clock *clocktest.FakeClock
	svc   *exports.Service
	plans *plans.Service
	off   *offerings.Service
}

func newSite(t *testing.T) *site {
	t.Helper()
	pool := testfx.NewPool(t)
	clk := clocktest.NewFakeClock(time.Date(2026, 10, 6, 10, 0, 0, 0, clock.Zurich))
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	p, off := plans.NewService(pool, clk, log), offerings.NewService(pool, clk, log)
	off.Places = p
	off.UseOverrides(p.Overrides())
	return &site{t: t, pool: pool, clock: clk, svc: exports.NewService(pool, clk, log), plans: p, off: off}
}

func (s *site) id(sql string, args ...any) string {
	s.t.Helper()
	var id string
	if err := s.pool.QueryRow(context.Background(), sql, args...).Scan(&id); err != nil {
		s.t.Fatalf("%s: %v", sql, err)
	}
	return id
}

func (s *site) exec(sql string, args ...any) {
	s.t.Helper()
	if _, err := s.pool.Exec(context.Background(), sql, args...); err != nil {
		s.t.Fatalf("%s: %v", sql, err)
	}
}

func (s *site) as(userID string) context.Context {
	s.t.Helper()
	var roles int32
	if err := s.pool.QueryRow(context.Background(), `SELECT roles FROM users WHERE user_id = $1::uuid`, userID).Scan(&roles); err != nil {
		s.t.Fatal(err)
	}
	return session.WithPrincipal(context.Background(), session.Principal{UserID: userID, SessionID: "s", Roles: authz.Role(roles)})
}

func (s *site) staff(role authz.Role) context.Context {
	s.t.Helper()
	return s.as(s.id(`SELECT user_id::text FROM users WHERE roles & $1 <> 0 ORDER BY user_id LIMIT 1`, int32(role)))
}

func key() string { return uuid.New().String() }

func code(err error) codes.Code { return status.Code(err) }

// offering releases "Töpfern" in epoch 2 on Tuesday windows 4 to 4 and confirms n students in it.
func (s *site) offering(n int) (string, []string) {
	s.t.Helper()
	admin := s.staff(authz.RoleSchoolAdmin)
	module := "Töpfern"
	made, err := s.off.CreateOffering(admin, &epochsv1.CreateOfferingRequest{IdempotencyKey: key(),
		TeacherId: s.id(`SELECT owner_user_id::text FROM modules WHERE title = $1`, module),
		ModuleId:  s.id(`SELECT module_id::text FROM modules WHERE title = $1`, module),
		Fields:    &epochsv1.OfferingFields{EpochId: s.id(`SELECT epoch_id::text FROM epochs WHERE number = 2`), Weekday: 2, FirstWindow: 4, LastWindow: 4, GroupLabel: "G1"}})
	if err != nil {
		s.t.Fatal(err)
	}
	if _, err := s.off.ReleaseOffering(admin, &epochsv1.ReleaseOfferingRequest{IdempotencyKey: key(), OfferingId: made.Offering.Id, OverrideReason: "test"}); err != nil {
		s.t.Fatal(err)
	}
	rows, err := s.pool.Query(context.Background(), `SELECT user_id::text FROM students WHERE user_id IS NOT NULL ORDER BY user_id LIMIT $1`, n)
	if err != nil {
		s.t.Fatal(err)
	}
	var people []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			s.t.Fatal(err)
		}
		people = append(people, id)
	}
	rows.Close()
	for _, p := range people {
		if _, err := s.plans.Enrol(s.as(p), &epochsv1.EnrolRequest{IdempotencyKey: key(), OfferingId: made.Offering.Id}); err != nil {
			s.t.Fatal(err)
		}
	}
	return made.Offering.Id, people
}

func records(t *testing.T, data []byte) [][]string {
	t.Helper()
	if !bytes.HasPrefix(data, []byte(utf8BOM)) {
		t.Fatal("a CSV opens with a byte order mark")
	}
	r, err := csv.NewReader(bytes.NewReader(bytes.TrimPrefix(data, []byte(utf8BOM)))).ReadAll()
	if err != nil {
		t.Fatal(err)
	}
	return r
}

// UJ-16.S9 UJ-17.S42
func TestExportParticipants(t *testing.T) {
	s := newSite(t)
	offering, people := s.offering(3)
	teacher := s.staff(authz.RoleTeacher)

	f, err := file(s.svc.ExportParticipants(teacher, &epochsv1.ExportParticipantsRequest{OfferingId: offering, Format: epochsv1.ExportFormat_EXPORT_FORMAT_CSV}))
	if err != nil || f.Rows != 3 || f.FileName != "teilnehmende-"+s.id(`SELECT code FROM modules WHERE title = 'Töpfern'`)+"-G1.csv" {
		t.Fatalf("csv: %v %v", f, err)
	}
	rec := records(t, f.Data)
	if len(rec) != 4 || strings.Join(rec[0], ",") != "external_id,name,class,coach,module_code,status,trial" || rec[1][5] != "CONFIRMED" || rec[1][6] != "false" || rec[1][0] == "" || rec[1][1] == "" {
		t.Fatalf("rows: %v", rec)
	}
	// A name that a spreadsheet would run as a formula is written as text.
	s.exec(`UPDATE students SET first_name = '=cmd' WHERE user_id = $1::uuid`, people[0])
	f, _ = file(s.svc.ExportParticipants(teacher, &epochsv1.ExportParticipantsRequest{OfferingId: offering, Format: epochsv1.ExportFormat_EXPORT_FORMAT_CSV}))
	if !bytes.Contains(f.Data, []byte("'=cmd")) {
		t.Fatal("a formula is not defused")
	}

	// The PDF is in the language of the reader and holds the facts.
	s.exec(`UPDATE users SET preferred_locale = 'fr-CH' WHERE roles & $1 <> 0`, int32(authz.RoleSecretary))
	pdf, err := file(s.svc.ExportParticipants(s.staff(authz.RoleSecretary), &epochsv1.ExportParticipantsRequest{OfferingId: offering, Format: epochsv1.ExportFormat_EXPORT_FORMAT_PDF}))
	if err != nil || !bytes.HasPrefix(pdf.Data, []byte("%PDF-1.4")) || pdf.ContentType != "application/pdf" || !strings.HasSuffix(pdf.FileName, ".pdf") {
		t.Fatalf("pdf: %v", err)
	}
	for _, want := range []string{"(Participants T\xf6pfern \xb7 G1)", "(Ma 1", "(Confirm\xe9)", "Imprim\xe9 le 06.10.2026 \xe0 10:00", "Page 1 sur 1"} {
		if !bytes.Contains(pdftest.Plain(pdf.Data), []byte(want)) {
			t.Errorf("the PDF lacks %q", want)
		}
	}

	// The history holds each download, newest first, with who and how many.
	got, err := s.svc.GetExports(s.staff(authz.RoleSecretary), &epochsv1.GetExportsRequest{})
	if err != nil || len(got.History) != 3 || got.History[0].Kind != epochsv1.ExportKind_EXPORT_KIND_PARTICIPANTS_PDF || got.History[0].Rows != 3 ||
		got.History[0].Subject != "Töpfern · G1" || got.History[0].ByName == "" || got.History[0].Override {
		t.Fatalf("history: %v %v", got, err)
	}
	var listed *epochsv1.ExportOffering
	for _, o := range got.Offerings {
		if o.Offering.Id == offering {
			listed = o
		}
	}
	if listed == nil || listed.Participants != 3 || got.Epoch.Number != 2 || len(got.Epochs) < 2 {
		t.Fatalf("exports: %v", got)
	}

	// Denied and refused.
	student := &epochsv1.ExportParticipantsRequest{OfferingId: offering, Format: epochsv1.ExportFormat_EXPORT_FORMAT_CSV}
	if _, err := s.svc.ExportParticipants(s.as(people[0]), student); code(err) != codes.PermissionDenied {
		t.Fatalf("a student: %v", err)
	}
	if _, err := s.svc.ExportParticipants(context.Background(), student); code(err) != codes.Unauthenticated {
		t.Fatal("no session")
	}
	for _, bad := range []*epochsv1.ExportParticipantsRequest{
		{OfferingId: "x", Format: epochsv1.ExportFormat_EXPORT_FORMAT_CSV},
		{OfferingId: offering},
	} {
		if _, err := s.svc.ExportParticipants(teacher, bad); code(err) != codes.InvalidArgument {
			t.Fatalf("%v: %v", bad, err)
		}
	}
	if _, err := s.svc.ExportParticipants(teacher, &epochsv1.ExportParticipantsRequest{OfferingId: key(), Format: epochsv1.ExportFormat_EXPORT_FORMAT_CSV}); code(err) != codes.NotFound {
		t.Fatal("an unknown offering")
	}
	s.exec(`UPDATE module_offerings SET status = 'CANCELLED' WHERE offering_id = $1::uuid`, offering)
	if _, err := s.svc.ExportParticipants(teacher, student); code(err) != codes.NotFound {
		t.Fatalf("a cancelled offering: %v", err)
	}
}

// UJ-13.S3 UJ-17.E19
func TestExportEnrolments(t *testing.T) {
	s := newSite(t)
	_, people := s.offering(3)
	epoch := s.id(`SELECT epoch_id::text FROM epochs WHERE number = 2`)
	admin, secretary := s.staff(authz.RoleSchoolAdmin), s.staff(authz.RoleSecretary)
	req := func(reason string) *epochsv1.ExportEnrolmentsRequest {
		return &epochsv1.ExportEnrolmentsRequest{EpochId: epoch, OverrideReason: reason}
	}

	f, err := enrol(s.svc.ExportEnrolments(secretary, req("")))
	if err != nil || f.FileName != "einschreibungen-epoche-2.csv" || f.Rows != 3 {
		t.Fatalf("export: %v %v", f, err)
	}
	rec := records(t, f.Data)
	if strings.Join(rec[0], ",") != "external_id,module_code,group,weekday,time_window,status,trial" || len(rec) != 4 ||
		rec[1][2] != "G1" || rec[1][3] != "Tue" || !strings.Contains(rec[1][4], ":") || rec[1][5] != "CONFIRMED" || rec[1][6] != "false" {
		t.Fatalf("rows: %v", rec)
	}
	// The same rows as the enrolment overview's plans: one per active enrolment, a trial one flagged.
	s.exec(`UPDATE enrolments SET trial = true WHERE enrolment_id = (SELECT enrolment_id FROM enrolments ORDER BY enrolment_id LIMIT 1)`)
	f, _ = enrol(s.svc.ExportEnrolments(secretary, req("")))
	if !bytes.Contains(f.Data, []byte("CONFIRMED,true")) {
		t.Fatalf("trial: %s", f.Data)
	}
	if h, _ := s.svc.GetExports(admin, &epochsv1.GetExportsRequest{EpochId: epoch}); h.EnrolmentRows != 3 || h.MissingExternalIds != 0 {
		t.Fatalf("counts: %v", h)
	}

	// Two students without an external ID: a warning, a reason, the office, an audit row.
	s.exec(`UPDATE students SET external_source = NULL, external_id = NULL WHERE user_id = ANY($1::uuid[])`, people[:2])
	if h, _ := s.svc.GetExports(admin, &epochsv1.GetExportsRequest{EpochId: epoch}); h.MissingExternalIds != 2 {
		t.Fatalf("missing: %v", h)
	}
	if _, err := s.svc.ExportEnrolments(admin, req("  ")); code(err) != codes.FailedPrecondition || status.Convert(err).Message() != "missing_external_id" {
		t.Fatalf("no reason: %v", err)
	}
	// The office owns the rule: the secretary exports with a reason too.
	if _, err := s.svc.ExportEnrolments(secretary, req("Das Sekretariat erfasst sie nach")); err != nil {
		t.Fatalf("the secretary: %v", err)
	}
	if _, err := s.svc.ExportEnrolments(admin, req(strings.Repeat("x", 501))); code(err) != codes.InvalidArgument {
		t.Fatal("a long reason")
	}
	f, err = enrol(s.svc.ExportEnrolments(admin, req("Import in der Schulverwaltung folgt")))
	if err != nil || f.Rows != 3 || !bytes.Contains(f.Data, []byte("\n,")) {
		t.Fatalf("override: %v %v", f, err)
	}
	var audits int
	if err := s.pool.QueryRow(context.Background(), `SELECT count(*)::integer FROM admin_audit_log WHERE action = 'ENROLMENTS_EXPORTED' AND override AND reason = 'Das Sekretariat erfasst sie nach' AND actor_roles = $1`, int32(authz.RoleSecretary)).Scan(&audits); err != nil || audits != 1 {
		t.Fatalf("the secretary's audit row: %d %v", audits, err)
	}
	if err := s.pool.QueryRow(context.Background(), `SELECT count(*)::integer FROM admin_audit_log WHERE action = 'ENROLMENTS_EXPORTED' AND override AND reason = 'Import in der Schulverwaltung folgt' AND after_value = 'epoch=2; rows=3; missing=2'`).Scan(&audits); err != nil || audits != 1 {
		t.Fatalf("audit rows: %d %v", audits, err)
	}
	h, _ := s.svc.GetExports(admin, &epochsv1.GetExportsRequest{EpochId: epoch})
	if len(h.History) != 4 || !h.History[0].Override || h.History[0].Kind != epochsv1.ExportKind_EXPORT_KIND_ENROLMENTS_CSV || h.History[0].Subject != "2" || !h.History[1].Override || h.History[2].Override {
		t.Fatalf("history: %v", h.History)
	}

	// Denied and refused.
	if _, err := s.svc.ExportEnrolments(s.staff(authz.RoleTeacher), req("")); code(err) != codes.PermissionDenied {
		t.Fatal("a teacher")
	}
	if _, err := s.svc.GetExports(s.staff(authz.RoleTeacher), &epochsv1.GetExportsRequest{}); code(err) != codes.PermissionDenied {
		t.Fatal("a teacher reads no history")
	}
	if _, err := s.svc.ExportEnrolments(s.as(people[0]), req("")); code(err) != codes.PermissionDenied {
		t.Fatal("a student")
	}
	if _, err := s.svc.ExportEnrolments(admin, &epochsv1.ExportEnrolmentsRequest{EpochId: "x"}); code(err) != codes.InvalidArgument {
		t.Fatal("a bad epoch")
	}
	if _, err := s.svc.ExportEnrolments(admin, &epochsv1.ExportEnrolmentsRequest{EpochId: key()}); code(err) != codes.NotFound {
		t.Fatal("an unknown epoch")
	}
	if _, err := s.svc.GetExports(admin, &epochsv1.GetExportsRequest{EpochId: key()}); code(err) != codes.NotFound {
		t.Fatal("an unknown epoch on the screen")
	}
	if _, err := s.svc.GetExports(admin, &epochsv1.GetExportsRequest{EpochId: "x"}); code(err) != codes.InvalidArgument {
		t.Fatal("a bad epoch on the screen")
	}
	if _, err := s.svc.GetExports(context.Background(), &epochsv1.GetExportsRequest{}); code(err) != codes.Unauthenticated {
		t.Fatal("no session")
	}
}

// A school without a school year has no epochs to export: the screen answers an empty list and the history.
func TestGetExports_noYear(t *testing.T) {
	s := newSite(t)
	s.clock.Set(time.Date(2040, 1, 1, 10, 0, 0, 0, clock.Zurich))
	got, err := s.svc.GetExports(s.staff(authz.RoleSecretary), &epochsv1.GetExportsRequest{})
	if err != nil || got.Epoch != nil || len(got.Epochs) != 0 {
		t.Fatalf("%v %v", got, err)
	}
}

// plant makes every op on table fail until the returned func runs.
func (s *site) plant(table, op string) func() {
	s.t.Helper()
	s.exec(`CREATE OR REPLACE FUNCTION planted_failure() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN RAISE EXCEPTION 'planted'; END $$`)
	s.exec(`CREATE TRIGGER planted BEFORE ` + op + ` ON ` + table + ` FOR EACH ROW EXECUTE FUNCTION planted_failure()`)
	return func() { s.exec(`DROP TRIGGER planted ON ` + table) }
}

// A failing write is INTERNAL and leaves no row of the history or the audit trail; a database that is gone answers
// INTERNAL on every call.
func TestExports_failures(t *testing.T) {
	s := newSite(t)
	offering, people := s.offering(2)
	s.exec(`UPDATE students SET external_source = NULL, external_id = NULL WHERE user_id = $1::uuid`, people[0])
	epoch := s.id(`SELECT epoch_id::text FROM epochs WHERE number = 2`)
	admin, teacher := s.staff(authz.RoleSchoolAdmin), s.staff(authz.RoleTeacher)
	csv := &epochsv1.ExportParticipantsRequest{OfferingId: offering, Format: epochsv1.ExportFormat_EXPORT_FORMAT_CSV}

	undo := s.plant("export_runs", "INSERT")
	if _, err := s.svc.ExportParticipants(teacher, csv); code(err) != codes.Internal {
		t.Errorf("history failing: %v", err)
	}
	if _, err := s.svc.ExportEnrolments(admin, &epochsv1.ExportEnrolmentsRequest{EpochId: epoch, OverrideReason: "r"}); code(err) != codes.Internal {
		t.Errorf("history failing for the enrolments: %v", err)
	}
	undo()
	undo = s.plant("admin_audit_log", "INSERT")
	if _, err := s.svc.ExportEnrolments(admin, &epochsv1.ExportEnrolmentsRequest{EpochId: epoch, OverrideReason: "r"}); code(err) != codes.Internal {
		t.Errorf("audit failing: %v", err)
	}
	undo()
	var n int
	if err := s.pool.QueryRow(context.Background(), `SELECT count(*)::integer FROM export_runs`).Scan(&n); err != nil || n != 0 {
		t.Fatalf("a failed export left %d history rows (%v)", n, err)
	}

	s.pool.Close()
	if _, err := s.svc.GetExports(admin, &epochsv1.GetExportsRequest{}); code(err) != codes.Internal {
		t.Errorf("screen: %v", err)
	}
	if _, err := s.svc.GetExports(admin, &epochsv1.GetExportsRequest{EpochId: epoch}); code(err) != codes.Internal {
		t.Errorf("screen with an epoch: %v", err)
	}
	if _, err := s.svc.ExportEnrolments(admin, &epochsv1.ExportEnrolmentsRequest{EpochId: epoch}); code(err) != codes.Internal {
		t.Errorf("enrolments: %v", err)
	}
	if _, err := s.svc.ExportParticipants(teacher, csv); code(err) != codes.Internal {
		t.Errorf("participants: %v", err)
	}
}

// Without a fixed time or a room, with a trial participant and a school whose short name has no letters to take, the PDF
// still prints every fact; a list over the size of one answer is refused.
func TestExportParticipants_edges(t *testing.T) {
	s := newSite(t)
	offering, _ := s.offering(2)
	teacher := s.staff(authz.RoleTeacher)
	s.exec(`UPDATE module_offerings SET weekday = NULL, first_window = NULL, last_window = NULL, starts_at = NULL, ends_at = NULL, room_id = NULL WHERE offering_id = $1::uuid`, offering)
	s.exec(`UPDATE enrolments SET trial = true WHERE enrolment_id = (SELECT enrolment_id FROM enrolments WHERE offering_id = $1::uuid ORDER BY enrolment_id LIMIT 1)`, offering)
	s.exec(`UPDATE module_offerings SET max_participants = 5 WHERE offering_id = $1::uuid`, offering)
	s.exec(`UPDATE school_settings SET short_name = '!'`)
	pdf, err := file(s.svc.ExportParticipants(teacher, &epochsv1.ExportParticipantsRequest{OfferingId: offering, Format: epochsv1.ExportFormat_EXPORT_FORMAT_PDF}))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"(Ohne feste Zeit)", "(Ohne Raum)", "(Schnuppern)", "(2 von 5)", "(!)"} {
		if !bytes.Contains(pdftest.Plain(pdf.Data), []byte(want)) {
			t.Errorf("the PDF lacks %q", want)
		}
	}
	// A file over the size of one answer is refused (the transport carries 256 KiB).
	defer exports.LimitFile(10)()
	if _, err := s.svc.ExportParticipants(teacher, &epochsv1.ExportParticipantsRequest{OfferingId: offering, Format: epochsv1.ExportFormat_EXPORT_FORMAT_CSV}); code(err) != codes.FailedPrecondition {
		t.Fatalf("too large: %v", err)
	}
	if _, err := s.svc.ExportEnrolments(s.staff(authz.RoleSchoolAdmin), &epochsv1.ExportEnrolmentsRequest{EpochId: s.id(`SELECT epoch_id::text FROM epochs WHERE number = 2`)}); code(err) != codes.FailedPrecondition {
		t.Fatalf("enrolments too large: %v", err)
	}
}

// A read that fails half way through is INTERNAL, whichever part of the file it was for.
func TestExports_readFailures(t *testing.T) {
	s := newSite(t)
	offering, _ := s.offering(2)
	epoch := s.id(`SELECT epoch_id::text FROM epochs WHERE number = 2`)
	admin, teacher := s.staff(authz.RoleSchoolAdmin), s.staff(authz.RoleTeacher)
	csv := &epochsv1.ExportParticipantsRequest{OfferingId: offering, Format: epochsv1.ExportFormat_EXPORT_FORMAT_CSV}
	pdf := &epochsv1.ExportParticipantsRequest{OfferingId: offering, Format: epochsv1.ExportFormat_EXPORT_FORMAT_PDF}

	s.exec(`ALTER TABLE users RENAME COLUMN preferred_locale TO preferred_locale_x`)
	if _, err := s.svc.ExportParticipants(teacher, pdf); code(err) != codes.Internal {
		t.Errorf("locale: %v", err)
	}
	s.exec(`ALTER TABLE users RENAME COLUMN preferred_locale_x TO preferred_locale`)
	s.exec(`ALTER TABLE school_settings RENAME TO school_settings_x`)
	if _, err := s.svc.ExportParticipants(teacher, pdf); code(err) != codes.Internal {
		t.Errorf("school: %v", err)
	}
	s.exec(`ALTER TABLE school_settings_x RENAME TO school_settings`)
	s.exec(`ALTER TABLE classes RENAME TO classes_x`)
	if _, err := s.svc.ExportParticipants(teacher, csv); code(err) != codes.Internal {
		t.Errorf("participants: %v", err)
	}
	s.exec(`ALTER TABLE classes_x RENAME TO classes`)
	s.exec(`ALTER TABLE enrolments RENAME TO enrolments_x`)
	if _, err := s.svc.GetExports(admin, &epochsv1.GetExportsRequest{}); code(err) != codes.Internal {
		t.Errorf("counts: %v", err)
	}
	if _, err := s.svc.ExportEnrolments(admin, &epochsv1.ExportEnrolmentsRequest{EpochId: epoch}); code(err) != codes.Internal {
		t.Errorf("enrolments: %v", err)
	}
	s.exec(`ALTER TABLE enrolments_x RENAME TO enrolments`)
	s.exec(`ALTER TABLE export_runs RENAME TO export_runs_x`)
	if _, err := s.svc.GetExports(admin, &epochsv1.GetExportsRequest{}); code(err) != codes.Internal {
		t.Errorf("history: %v", err)
	}
}

// file and enrol unwrap the answers of the two exports.
func file(r *epochsv1.ExportParticipantsResponse, err error) (*epochsv1.ExportFile, error) {
	return r.GetFile(), err
}

func enrol(r *epochsv1.ExportEnrolmentsResponse, err error) (*epochsv1.ExportFile, error) {
	return r.GetFile(), err
}

// Class and coach are those of the epoch's first day while the epoch lies ahead, not of today (UJ-16.S9).
func TestExportParticipants_atTheEpochStart(t *testing.T) {
	s := newSite(t)
	offering, people := s.offering(2)
	teacher := s.staff(authz.RoleTeacher)
	req := &epochsv1.ExportParticipantsRequest{OfferingId: offering, Format: epochsv1.ExportFormat_EXPORT_FORMAT_CSV}
	f, err := file(s.svc.ExportParticipants(teacher, req))
	if err != nil {
		t.Fatal(err)
	}
	name := s.id(`SELECT first_name || ' ' || last_name FROM students WHERE user_id = $1::uuid`, people[0])
	classOf := func(data []byte) string {
		for _, r := range records(t, data)[1:] {
			if r[1] == name {
				return r[2]
			}
		}
		t.Fatalf("%s is not in the list", name)
		return ""
	}
	if classOf(f.Data) == "" {
		t.Fatal("the student has a class today")
	}
	// Her enrolment in the class ends before Epoch 2 (starting 26.10.2026) begins: on its first day she has none.
	s.exec(`UPDATE student_enrollments SET active_period = daterange(lower(active_period), '2026-10-20') WHERE student_id = (SELECT student_id FROM students WHERE user_id = $1::uuid)`, people[0])
	f, _ = file(s.svc.ExportParticipants(teacher, req))
	if got := classOf(f.Data); got != "" {
		t.Fatalf("the class on the epoch's first day is %q, want none", got)
	}
}

// utf8BOM opens every CSV.
const utf8BOM = "\xef\xbb\xbf"

// UJ-16.S27: the list of a teacher stands in the history with the school year and the name she has now, never one that was stored.
func TestGetExports_theListOfATeacher(t *testing.T) {
	s := newSite(t)
	teacher := s.id(`SELECT user_id::text FROM users WHERE first_name = 'Petra' AND last_name = 'Lang'`)
	if err := adapters.RecordExport(context.Background(), s.pool, s.clock.Now(), adapters.ExportRun{Kind: adapters.ExportTeacherYearCSV, Subject: teacher, Label: "2026/27, E2", Rows: 12, By: teacher}); err != nil {
		t.Fatal(err)
	}
	s.exec(`UPDATE users SET last_name = 'Lang-Muster' WHERE user_id = $1::uuid`, teacher)
	got, err := s.svc.GetExports(s.staff(authz.RoleSchoolAdmin), &epochsv1.GetExportsRequest{})
	if err != nil || len(got.History) != 1 {
		t.Fatalf("%v %v", got.GetHistory(), err)
	}
	if h := got.History[0]; h.Kind != epochsv1.ExportKind_EXPORT_KIND_TEACHER_YEAR_CSV || h.Subject != "2026/27, E2" || h.TeacherName != "Petra Lang-Muster" || h.Rows != 12 {
		t.Errorf("the row: %v", h)
	}
}

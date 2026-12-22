package adapters_test

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"strings"
	"testing"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"

	"github.com/helios57/schulkern/backend/internal/core/adapters"
	"github.com/helios57/schulkern/backend/internal/core/people"
	"github.com/helios57/schulkern/backend/internal/crypto"
	corev1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/core/v1"
	"github.com/helios57/schulkern/backend/internal/seed"
	"github.com/helios57/schulkern/backend/internal/testfx"
	"github.com/helios57/schulkern/backend/migrations"
)

// The optional columns of students.csv (slice 1A.10; DATA-MODEL, Roster files): the statistics and
// each guardian's phone numbers and address fill only what is empty, a bad value is a problem of its
// column, two guardians of a row with the same address share one household, and the AHV number is
// sealed and never in the report.
func TestRoster_optionalColumns(t *testing.T) {
	s := newSite(t)
	keys := s.keys
	ctx := s.as("UP-09")
	bg := context.Background()
	// Nora's nationality was entered by the office: the file does not change it.
	if _, err := s.pool.Exec(bg, `UPDATE students SET nationality = 'CH' WHERE external_id = 'S-1042'`); err != nil {
		t.Fatal(err)
	}
	cols := append(append([]string{}, adapters.StudentColumns...), adapters.StudentOptionalColumns...)
	value := func(values map[string]string) string {
		out := make([]string, len(cols))
		for i, c := range cols {
			out[i] = values[c]
		}
		return strings.Join(out, ";")
	}
	contact := map[string]string{"guardian1_street": "Seefeldstrasse", "guardian1_building_number": "42", "guardian1_postal_code": "8008",
		"guardian1_town": "Zürich", "guardian1_country": "CH", "guardian1_mobile": "079 000 11 22",
		"guardian2_street": "Seefeldstrasse", "guardian2_building_number": "42", "guardian2_postal_code": "8008",
		"guardian2_town": "Zürich", "guardian2_country": "CH", "guardian2_phone_work": "044 000 33 44"}
	row := func(base, extra map[string]string) string {
		all := map[string]string{}
		for k, v := range base {
			all[k] = v
		}
		for k, v := range extra {
			all[k] = v
		}
		return value(all)
	}
	nora := row(map[string]string{"external_id": "S-1042", "first_name": "Norah", "last_name": "Keller", "birth_date": "2012-03-14",
		"grade": "10", "class": "OS 7/8", "student_email": "nora.keller@example.ch", "guardian1_email": "mirjam@example.ch",
		"sex": "F", "nationality": "IT", "first_language": "de", "curriculum_status": "REGULAR", "ahv_number": "756.1234.5678.97",
		"report_first_name": "1", "entered_on": "2024-08-19"}, nil)
	lou := row(map[string]string{"external_id": "S-3001", "first_name": "Lou", "last_name": "Sommer", "birth_date": "2016-01-01",
		"grade": "5", "class": "3./4. Klasse", "guardian1_first_name": "Eva", "guardian1_last_name": "Sommer", "guardian1_email": "eva.sommer@example.ch",
		"guardian2_first_name": "Jan", "guardian2_last_name": "Sommer", "guardian2_email": "jan.sommer@example.ch", "sex": "M"}, contact)
	bad := row(map[string]string{"external_id": "S-3002", "first_name": "Mo", "last_name": "Sommer", "grade": "5", "class": "3./4. Klasse",
		"sex": "X", "ahv_number": "756.1234.5678.90", "guardian1_first_name": "Eva", "guardian1_last_name": "Sommer",
		"guardian1_email": "eva.sommer@example.ch", "guardian1_mobile": "044 abc", "guardian1_town": "Zürich", "guardian1_country": "CH",
		"report_first_name": "ja", "entered_on": "19.08.2024"}, nil)
	students := []byte(strings.Join(cols, ";") + "\n" + nora + "\n" + lou + "\n" + bad + "\n")
	staff := []byte(strings.Join(adapters.StaffColumns, ";") + "\n")

	dry := s.dryRun(ctx, students, staff)
	issues := map[string]string{}
	for _, i := range dry.GetIssues() {
		issues[i.GetColumn()] = i.GetCode()
	}
	if issues["entered_on"] != "date_invalid" {
		t.Errorf("entered_on: %v", dry.GetIssues())
	}
	for _, c := range []string{"sex", "ahv_number", "guardian1_mobile", "guardian1_postal_code", "report_first_name"} {
		if issues[c] != "value_invalid" {
			t.Errorf("%s: %q (%v)", c, issues[c], dry.GetIssues())
		}
	}
	// Nora: what is empty is filled and listed; her nationality stays; the AHV number has no value.
	for field, after := range map[string]string{"sex": "F", "first_language": "de", "curriculum_status": "REGULAR", "ahv_number": "",
		// The tick is listed like the AHV number, without its value (REQ-CUST-GOV-046).
		"report_first_name": "", "entered_on": "2024-08-19"} {
		c := change(dry, "Norah Keller", field)
		if c == nil || c.GetAfter() != after || c.GetResult() != corev1.RosterResult_ROSTER_RESULT_APPLY {
			t.Errorf("%s: %v", field, c)
		}
	}
	if change(dry, "Norah Keller", "nationality") != nil {
		t.Error("the nationality the office entered would change")
	}
	if c := change(dry, "Norah Keller", "guardian1_contact"); c != nil {
		t.Errorf("Mirjam has nothing in the file: %v", c)
	}
	report := dry.String()
	if strings.Contains(report, "7561234567897") || strings.Contains(report, "5678.97") {
		t.Fatal("the report holds the AHV number")
	}
	if n := s.num(`SELECT count(*) FROM students WHERE sex IS NOT NULL OR ahv_number_sealed IS NOT NULL`); n != 0 {
		t.Fatalf("the dry run wrote %d students", n)
	}

	run := s.apply(ctx, dry.GetId())
	if run.GetNewCount() != 2 {
		t.Fatalf("%+v %v", countsOf(run), run.GetIssues())
	}
	var sex, nationality, sealed string
	noraID := s.str(`SELECT student_id::text FROM students WHERE external_id = 'S-1042'`)
	if err := s.pool.QueryRow(bg, `SELECT sex, nationality, encode(ahv_number_sealed, 'hex') FROM students WHERE student_id = $1::uuid`, noraID).
		Scan(&sex, &nationality, &sealed); err != nil {
		t.Fatal(err)
	}
	if sex != "F" || nationality != "CH" || strings.Contains(sealed, "37353631") {
		t.Fatalf("Nora: %s %s", sex, nationality)
	}
	var raw []byte
	if err := s.pool.QueryRow(bg, `SELECT ahv_number_sealed FROM students WHERE student_id = $1::uuid`, noraID).Scan(&raw); err != nil {
		t.Fatal(err)
	}
	if got, err := people.OpenAHV(keys, noraID, raw); err != nil || got != "7561234567897" {
		t.Fatalf("Nora's AHV number: %q, %v", got, err)
	}
	if n := s.num(`SELECT count(*) FROM students WHERE external_id = 'S-1042' AND report_first_name AND entered_on = '2024-08-19'`); n != 1 {
		t.Error("Nora has no tick or no day of entry")
	}
	// Lou's parents share one household; each has the number of the file.
	if n := s.num(`SELECT count(DISTINCT g.household_id) FROM guardians g JOIN users u USING (user_id) WHERE u.email IN ('eva.sommer@example.ch', 'jan.sommer@example.ch')`); n != 1 {
		t.Fatalf("%d households for Lou's parents", n)
	}
	if got := s.str(`SELECT string_agg(kind || ' ' || number, ',' ORDER BY kind) FROM guardian_phones p JOIN guardians g USING (guardian_id)
		JOIN users u USING (user_id) WHERE u.email LIKE '%.sommer@example.ch'`); got != "MOBILE +41790001122,WORK +41440003344" {
		t.Fatalf("phones: %s", got)
	}
	// Mo's row applies without its bad fields: no sex, no AHV number; Eva keeps the number and the
	// address of Lou's row, the bad ones of Mo's row are left out.
	if n := s.num(`SELECT count(*) FROM students WHERE external_id = 'S-3002' AND sex IS NULL AND ahv_number_sealed IS NULL`); n != 1 {
		t.Fatal("Mo was not imported without the bad fields")
	}
	if n := s.num(`SELECT count(*) FROM student_guardians sg JOIN students st USING (student_id) JOIN guardians g USING (guardian_id)
		JOIN users u ON u.user_id = g.user_id WHERE st.external_id = 'S-3002' AND u.email = 'eva.sommer@example.ch'`); n != 1 {
		t.Fatal("Eva is not linked to Mo")
	}
	// A sync writes no audit rows (DATA-MODEL, Roster files).
	if n := s.num(`SELECT count(*) FROM admin_audit_log`); n != 0 {
		t.Fatalf("%d audit rows", n)
	}
}

// The stored files of a dry run never rest in clear text (slice 1A.10): they are sealed to their
// run, hold no AHV number, a file copied to another run does not open, and a day after an
// uncommitted dry run the files are gone and the run can no longer be committed.
func TestRoster_storedFilesSealedAndExpired(t *testing.T) {
	s := newSite(t)
	ctx, bg := s.as("UP-09"), context.Background()
	students, staff := seed.RosterFiles()
	cols := strings.Join(append(append([]string{}, adapters.StudentColumns...), adapters.StudentOptionalColumns...), ";")
	values := make([]string, len(adapters.StudentColumns)+len(adapters.StudentOptionalColumns))
	copy(values, strings.Split("S-1042;Norah;Keller;2012-03-14;10;OS 7/8;nora.keller@example.ch;;;mirjam@example.ch;;;", ";"))
	values[len(adapters.StudentColumns)+4] = "756.1234.5678.97"
	values[len(adapters.StudentColumns)+5+2] = "044 000 33 44" // guardian1_phone_work
	file := []byte(cols + "\n" + strings.Join(values, ";") + "\n")

	first := s.dryRun(ctx, file, staff)
	var stored []byte
	if err := s.pool.QueryRow(bg, `SELECT files FROM sync_runs WHERE run_id = $1::uuid`, first.GetId()).Scan(&stored); err != nil {
		t.Fatal(err)
	}
	for _, plain := range []string{"7561234567897", "756.1234.5678.97", "1234", "Seefeld", "S-1042", "mirjam", "044 000"} {
		if strings.Contains(string(stored), plain) {
			t.Fatalf("the stored files hold %q in clear text", plain)
		}
	}
	if _, err := s.keys.Open(stored, crypto.AAD(first.GetId(), "roster_file")); err != nil {
		t.Fatalf("the files do not open for their run: %v", err)
	}
	// Another person's dry run (the secretary's, so the admin's stays): its sealed files copied onto
	// the admin's run do not open, and the commit fails instead of applying them.
	second := s.dryRun(s.as("UP-12"), students, staff)
	if _, err := s.pool.Exec(bg, `UPDATE sync_runs SET files = (SELECT files FROM sync_runs WHERE run_id = $2::uuid) WHERE run_id = $1::uuid`,
		first.GetId(), second.GetId()); err != nil {
		t.Fatal(err)
	}
	if _, err := s.svc.ApplyRoster(ctx, &corev1.ApplyRosterRequest{RunId: first.GetId()}); status.Code(err) != codes.FailedPrecondition {
		t.Fatalf("a transplanted file: %v", err)
	}
	// After a day the uncommitted run has no files and cannot be committed; nothing was applied.
	s.clock.Set(testfx.FixtureStart().Add(adapters.FilesKept - time.Minute))
	if _, err := s.runner.RunDue(bg); err != nil {
		t.Fatal(err)
	}
	if n := s.num(`SELECT count(*) FROM sync_runs WHERE files IS NOT NULL`); n != 2 {
		t.Fatalf("%d runs with files before a day passed", n)
	}
	s.clock.Set(testfx.FixtureStart().Add(adapters.FilesKept))
	if n, err := s.runner.RunDue(bg); err != nil || n != 2 {
		t.Fatalf("ran %d jobs: %v", n, err)
	}
	if n := s.num(`SELECT count(*) FROM sync_runs WHERE files IS NOT NULL OR committable`); n != 0 {
		t.Fatalf("%d runs still hold files", n)
	}
	if _, err := s.svc.ApplyRoster(s.as("UP-12"), &corev1.ApplyRosterRequest{RunId: second.GetId()}); status.Code(err) != codes.FailedPrecondition {
		t.Fatalf("an expired run: %v", err)
	}
	if n := s.num(`SELECT count(*) FROM students WHERE ahv_number_sealed IS NOT NULL`); n != 0 {
		t.Fatal("an AHV number was applied")
	}
	// A committed run keeps no files; its expiry job changes nothing.
	run := s.apply(ctx, s.dryRun(ctx, students, staff).GetId())
	if n := s.num(`SELECT count(*) FROM sync_runs WHERE run_id = $1::uuid AND files IS NULL AND status = 'APPLIED'`, run.GetId()); n != 1 {
		t.Fatal("the committed run kept its files")
	}
	s.clock.Set(testfx.FixtureStart().Add(2 * adapters.FilesKept))
	if _, err := s.runner.RunDue(bg); err != nil {
		t.Fatal(err)
	}
	if n := s.num(`SELECT count(*) FROM sync_runs WHERE run_id = $1::uuid AND committable`, run.GetId()); n != 1 {
		t.Fatal("the expiry touched a committed run")
	}
	// Without field keys no dry run is stored.
	bare := adapters.NewService(s.pool, s.clock, slog.New(slog.NewTextHandler(io.Discard, nil)), "", nil)
	if _, err := bare.DryRunRoster(ctx, &corev1.DryRunRosterRequest{StudentsCsv: students, StaffCsv: staff}); status.Code(err) != codes.FailedPrecondition {
		t.Fatalf("without field keys: %v", err)
	}
}

// A dry run the previous binary stored holds its files in clear text: migration 0024 removes them,
// and such files are never committed (FAILED_PRECONDITION "not_committable": upload again).
func TestRoster_dryRunOfThePreviousBinary(t *testing.T) {
	s := newSite(t)
	ctx, bg := s.as("UP-09"), context.Background()
	students, staff := seed.RosterFiles()
	plain, err := proto.Marshal(&corev1.DryRunRosterRequest{StudentsCsv: students, StaffCsv: staff})
	if err != nil {
		t.Fatal(err)
	}
	run := s.dryRun(ctx, students, staff)
	if _, err := s.pool.Exec(bg, `UPDATE sync_runs SET files = $2 WHERE run_id = $1::uuid`, run.GetId(), plain); err != nil {
		t.Fatal(err)
	}
	if _, err := s.svc.ApplyRoster(ctx, &corev1.ApplyRosterRequest{RunId: run.GetId()}); status.Code(err) != codes.FailedPrecondition ||
		!strings.Contains(err.Error(), "not_committable") {
		t.Fatalf("clear-text files: %v", err)
	}
	// The statement of migration 0024 for such runs.
	sql, err := migrations.FS.ReadFile("0024_people_contact_statistics.sql")
	if err != nil {
		t.Fatal(err)
	}
	var statement string
	for _, line := range strings.Split(string(sql), "\n") {
		if strings.HasPrefix(line, "UPDATE sync_runs") {
			statement = line
		}
	}
	if statement == "" {
		t.Fatal("0024 has no statement for the stored dry runs")
	}
	if _, err := s.pool.Exec(bg, statement); err != nil {
		t.Fatal(err)
	}
	if n := s.num(`SELECT count(*) FROM sync_runs WHERE status = 'DRY_RUN' AND (files IS NOT NULL OR committable)`); n != 0 {
		t.Fatalf("%d dry runs keep files", n)
	}
	if _, err := s.svc.ApplyRoster(ctx, &corev1.ApplyRosterRequest{RunId: run.GetId()}); status.Code(err) != codes.FailedPrecondition {
		t.Fatalf("after the migration: %v", err)
	}
	if n := s.num(`SELECT count(*) FROM sync_runs WHERE status = 'APPLIED'`); n != 0 {
		t.Fatal("a run was committed")
	}
}

// ReadTable is the reader the features' import kinds share: the same rules as the roster files, the rows exported, and a
// file with more than MaxRows rows is refused as a whole.
func TestReadTableForFeatures(t *testing.T) {
	columns := []string{"external_id", "title", "note"}
	optional := map[string]bool{"note": true}
	tbl := adapters.ReadTable("x.csv", []byte("external_id;title;extra\nA-1;Eins;z\nA-2;Zwei\n"), columns, optional)
	if tbl.Fatal || tbl.Count != 2 || len(tbl.Rows) != 1 || tbl.Rows[0].Line != 2 || tbl.Rows[0].Get("title") != "Eins" {
		t.Fatalf("table = %+v", tbl)
	}
	if len(tbl.Problems) != 1 || tbl.Problems[0].Code != "columns" || tbl.Problems[0].Line != 3 || tbl.Problems[0].ExternalID != "A-2" {
		t.Fatalf("problems = %+v", tbl.Problems)
	}
	if len(tbl.Ignored) != 1 || tbl.Ignored[0] != "x.csv:extra" {
		t.Fatalf("ignored = %v", tbl.Ignored)
	}
	if bad := adapters.ReadTable("x.csv", []byte("external_id;note\nA-1;n\n"), columns, optional); !bad.Fatal || bad.Problems[0].Column != "title" || bad.Problems[0].Code != "missing_column" {
		t.Fatalf("missing column = %+v", bad)
	}
	nul := adapters.ReadTable("x.csv", []byte("external_id;title\nA-1;a\x00b\n"), columns, optional)
	if !nul.Fatal || nul.Problems[0].Code != "encoding" {
		t.Fatalf("a NUL byte = %+v", nul)
	}
	var many strings.Builder
	many.WriteString("external_id;title\n")
	for i := 0; i <= adapters.MaxRows; i++ {
		fmt.Fprintf(&many, "A-%d;T\n", i)
	}
	if big := adapters.ReadTable("x.csv", []byte(many.String()), columns, optional); !big.Fatal || len(big.Rows) != 0 || big.Problems[0].Code != "too_many_rows" {
		t.Fatalf("too many rows = %+v", big.Problems)
	}
}

package adapters_test

import (
	"context"
	"strings"
	"testing"

	"github.com/helios57/schulkern/backend/internal/core/adapters"
	"github.com/helios57/schulkern/backend/internal/core/people"
	"github.com/helios57/schulkern/backend/internal/crypto"
	corev1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/core/v1"
)

// The optional columns of students.csv (slice 1A.10; DATA-MODEL, Roster files): the statistics and
// each guardian's phone numbers and address fill only what is empty, a bad value is a problem of its
// column, two guardians of a row with the same address share one household, and the AHV number is
// sealed and never in the report.
func TestRoster_optionalColumns(t *testing.T) {
	s := newSite(t)
	keys, err := crypto.ParseKeys(crypto.NewKeySpec())
	if err != nil {
		t.Fatal(err)
	}
	s.svc.WithFieldKeys(keys)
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
		"sex": "F", "nationality": "IT", "first_language": "de", "curriculum_status": "REGULAR", "ahv_number": "756.1234.5678.97"}, nil)
	lou := row(map[string]string{"external_id": "S-3001", "first_name": "Lou", "last_name": "Sommer", "birth_date": "2016-01-01",
		"grade": "5", "class": "3./4. Klasse", "guardian1_first_name": "Eva", "guardian1_last_name": "Sommer", "guardian1_email": "eva.sommer@example.ch",
		"guardian2_first_name": "Jan", "guardian2_last_name": "Sommer", "guardian2_email": "jan.sommer@example.ch", "sex": "M"}, contact)
	bad := row(map[string]string{"external_id": "S-3002", "first_name": "Mo", "last_name": "Sommer", "grade": "5", "class": "3./4. Klasse",
		"sex": "X", "ahv_number": "756.1234.5678.90", "guardian1_first_name": "Eva", "guardian1_last_name": "Sommer",
		"guardian1_email": "eva.sommer@example.ch", "guardian1_mobile": "044 abc", "guardian1_town": "Zürich", "guardian1_country": "CH"}, nil)
	students := []byte(strings.Join(cols, ";") + "\n" + nora + "\n" + lou + "\n" + bad + "\n")
	staff := []byte(strings.Join(adapters.StaffColumns, ";") + "\n")

	dry := s.dryRun(ctx, students, staff)
	issues := map[string]string{}
	for _, i := range dry.GetIssues() {
		issues[i.GetColumn()] = i.GetCode()
	}
	for _, c := range []string{"sex", "ahv_number", "guardian1_mobile", "guardian1_postal_code"} {
		if issues[c] != "value_invalid" {
			t.Errorf("%s: %q (%v)", c, issues[c], dry.GetIssues())
		}
	}
	// Nora: what is empty is filled and listed; her nationality stays; the AHV number has no value.
	for field, after := range map[string]string{"sex": "F", "first_language": "de", "curriculum_status": "REGULAR", "ahv_number": ""} {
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
	if run.GetNewCount() != 1 {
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
	// Lou's parents share one household; each has the number of the file.
	if n := s.num(`SELECT count(DISTINCT g.household_id) FROM guardians g JOIN users u USING (user_id) WHERE u.email IN ('eva.sommer@example.ch', 'jan.sommer@example.ch')`); n != 1 {
		t.Fatalf("%d households for Lou's parents", n)
	}
	if got := s.str(`SELECT string_agg(kind || ' ' || number, ',' ORDER BY kind) FROM guardian_phones p JOIN guardians g USING (guardian_id)
		JOIN users u USING (user_id) WHERE u.email LIKE '%.sommer@example.ch'`); got != "MOBILE +41790001122,WORK +41440003344" {
		t.Fatalf("phones: %s", got)
	}
	if n := s.num(`SELECT count(*) FROM students WHERE external_id = 'S-3002'`); n != 0 {
		t.Fatal("the row with errors was imported")
	}
	// A sync writes no audit rows (DATA-MODEL, Roster files).
	if n := s.num(`SELECT count(*) FROM admin_audit_log`); n != 0 {
		t.Fatalf("%d audit rows", n)
	}
}

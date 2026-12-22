package seed_test

import (
	"bytes"
	"context"
	"os"
	"strings"
	"testing"

	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/seed"
	"github.com/helios57/schulkern/backend/internal/testfx"
)

// The fixture template holds the seed: the school and the personas.
func TestFill_theTemplateHoldsTheSeed(t *testing.T) {
	t.Parallel()
	pool := testfx.NewPool(t)
	ctx := context.Background()
	var school string
	if err := pool.QueryRow(ctx, `SELECT name FROM school_settings`).Scan(&school); err != nil || school != seed.SchoolName {
		t.Fatalf("school %q, %v", school, err)
	}
	for _, p := range seed.People() {
		var first, last, status, locale string
		var roles int32
		var created, fixture bool
		// The address is found whatever its case (citext).
		err := pool.QueryRow(ctx, `
			SELECT first_name, last_name, status, preferred_locale, roles, created_at = $2, created_at = updated_at
			FROM users WHERE email = $1`, strings.ToUpper(p.Email), testfx.FixtureStart()).
			Scan(&first, &last, &status, &locale, &roles, &created, &fixture)
		if err != nil {
			t.Fatalf("%s: %v", p.Persona, err)
		}
		if first+" "+last != p.Name() || status != string(p.Status) || locale != string(p.Locale) || roles != int32(p.Roles) || !created || !fixture {
			t.Errorf("%s: %s %s, %s, %s, roles %d, created at the fixture instant: %t", p.Persona, first, last, status, locale, roles, created)
		}
	}
	// Seed v2 (slice 1A.1): the personas, the five teachers without a persona, the OS students'
	// accounts but Nora's (a persona) and every guardian but Mirjam (a persona); 88 links, since
	// Mirjam and the Kaufmanns have two children each.
	var users, students, guardians, links, staff int
	if err := pool.QueryRow(ctx, `
		SELECT (SELECT count(*) FROM users), (SELECT count(*) FROM students), (SELECT count(*) FROM guardians),
		       (SELECT count(*) FROM student_guardians), (SELECT count(*) FROM users WHERE roles & ~3 <> 0)`).
		Scan(&users, &students, &guardians, &links, &staff); err != nil {
		t.Fatal(err)
	}
	if users != len(seed.People())+5+26+84 || students != 55 || guardians != 85 || links != 88 || staff != 13 {
		t.Fatalf("%d users, %d students (want 55), %d guardians (85), %d links (88), %d staff (13)", users, students, guardians, links, staff)
	}
	// An allergy tag stands for a consent to the health data by a guardian of the pupil, and nobody else has one.
	var tagged, consented int
	if err := pool.QueryRow(ctx, `
		SELECT (SELECT count(DISTINCT student_id) FROM student_diet_tags),
		       (SELECT count(*) FROM consents c WHERE c.purpose = 'HEALTH' AND c.revoked_at IS NULL
		        AND EXISTS (SELECT 1 FROM student_diet_tags d WHERE d.student_id = c.student_id AND d.consented_at = c.given_at AND d.revoked_at IS NULL)
		        AND EXISTS (SELECT 1 FROM student_guardians sg JOIN guardians g USING (guardian_id) WHERE sg.student_id = c.student_id AND g.user_id = c.given_by AND sg.custody))`).
		Scan(&tagged, &consented); err != nil || tagged != 2 || consented != 2 {
		t.Fatalf("%d pupils with a tag and %d of them with a consent, want 2 and 2 (%v)", tagged, consented, err)
	}
	var unknown int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM users WHERE email = $1`, seed.UnknownEmail).Scan(&unknown); err != nil || unknown != 0 {
		t.Fatalf("the unknown address has %d accounts (%v)", unknown, err)
	}
}

// Only invented people under the reserved domain, and no name twice.
func TestPeople_areThePersonas(t *testing.T) {
	t.Parallel()
	seen := map[string]bool{}
	for _, p := range seed.People() {
		if !strings.HasSuffix(p.Email, "@example.ch") || !strings.HasPrefix(p.Persona, "UP-") || seen[p.Email] || seen[p.Persona] {
			t.Errorf("%+v: a persona has an ID, and an address of its own under example.ch", p)
		}
		seen[p.Email], seen[p.Persona] = true, true
	}
	if !strings.HasSuffix(seed.UnknownEmail, "@example.ch") || seen[seed.UnknownEmail] {
		t.Errorf("the unknown address %q must be a reserved address that no persona has", seed.UnknownEmail)
	}
}

// e2e/fixtures/seed.json is the export of this package: the journey tests read the personas from it.
func TestExport_theCommittedFileIsCurrent(t *testing.T) {
	t.Parallel()
	const path = "../../../e2e/fixtures/seed.json"
	committed, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("%v (write it: ci/dev.sh sh -c 'cd backend && go run ./tools/seedexport')", err)
	}
	committed = bytes.ReplaceAll(committed, []byte("\r\n"), []byte("\n"))
	if !bytes.Equal(committed, seed.Export()) {
		t.Fatalf("%s differs from the seed (write it: ci/dev.sh sh -c 'cd backend && go run ./tools/seedexport'):\n%s", path, seed.Export())
	}
}

// e2e/fixtures/roster/ holds the roster files of UJ-17 (RosterFiles), written by seedexport too.
func TestRosterFiles_theCommittedFilesAreCurrent(t *testing.T) {
	t.Parallel()
	students, staff := seed.RosterFiles()
	for path, want := range map[string][]byte{"../../../e2e/fixtures/roster/students.csv": students, "../../../e2e/fixtures/roster/staff.csv": staff} {
		committed, err := os.ReadFile(path)
		if err != nil {
			t.Fatalf("%v (write it: ci/dev.sh sh -c 'cd backend && go run ./tools/seedexport')", err)
		}
		if !bytes.Equal(bytes.ReplaceAll(committed, []byte("\r\n"), []byte("\n")), want) {
			t.Errorf("%s differs from the seed (write it: ci/dev.sh sh -c 'cd backend && go run ./tools/seedexport')", path)
		}
	}
	// 55 rows (54 pupils of the roster without Levin, and the new pupil without a grade); 6 teachers.
	if n := bytes.Count(students, []byte("\n")) - 1; n != 55 {
		t.Errorf("students.csv has %d rows", n)
	}
	if n := bytes.Count(staff, []byte("\n")) - 1; n != 6 {
		t.Errorf("staff.csv has %d rows", n)
	}
	if lines := strings.Split(string(students), "\n"); !strings.HasPrefix(lines[37], "S-1056;") {
		t.Errorf("line 38 is %q", lines[37])
	}
}

// e2e/fixtures/roster/first-students.csv is the first export of UJ-13.S1 (FirstRosterFiles): every
// pupil of the roster and, on line 38, the new pupil without a grade; staff.csv is shared.
func TestFirstRosterFiles_theCommittedFileIsCurrent(t *testing.T) {
	t.Parallel()
	students, staff := seed.FirstRosterFiles()
	_, second := seed.RosterFiles()
	if !bytes.Equal(staff, second) {
		t.Error("the first export's staff.csv differs from the second's")
	}
	committed, err := os.ReadFile("../../../e2e/fixtures/roster/first-students.csv")
	if err != nil {
		t.Fatalf("%v (write it: ci/dev.sh sh -c 'cd backend && go run ./tools/seedexport')", err)
	}
	if !bytes.Equal(bytes.ReplaceAll(committed, []byte("\r\n"), []byte("\n")), students) {
		t.Error("first-students.csv differs from the seed (write it: ci/dev.sh sh -c 'cd backend && go run ./tools/seedexport')")
	}
	if n := bytes.Count(students, []byte("\n")) - 1; n != len(seed.Pupils)+1 || n != 56 {
		t.Errorf("first-students.csv has %d rows", n)
	}
	if lines := strings.Split(string(students), "\n"); !strings.HasPrefix(lines[37], "S-1056;") {
		t.Errorf("line 38 is %q", lines[37])
	}
}

func TestHash_followsTheData(t *testing.T) {
	t.Parallel()
	if len(seed.Hash()) != 64 || seed.Hash() != seed.Hash() {
		t.Fatalf("the hash must be a stable SHA-256: %q", seed.Hash())
	}
}

// SCHULKERN_TESTERS: address:persona, one address per persona; errors never name the address.
func TestParseTesters(t *testing.T) {
	t.Parallel()
	got, err := seed.ParseTesters(" Owner+Admin@Example.org:UP-09 , owner+parent@example.org:UP-01 ")
	if err != nil || len(got) != 2 || got["UP-09"] != "owner+admin@example.org" || got["UP-01"] != "owner+parent@example.org" {
		t.Fatalf("%v, %v", got, err)
	}
	if got, err := seed.ParseTesters(""); err != nil || len(got) != 0 {
		t.Fatalf("empty: %v, %v", got, err)
	}
	for raw, want := range map[string]string{
		"owner@example.org":                       "entry 1 is not address:persona",
		"owner@example.org:":                      "entry 1 is not address:persona",
		"kein-mail:UP-09":                         "entry 1 has no email address",
		"owner@example.org:UP-99":                 "entry 1 names no persona",
		"a@example.org:UP-09,a@example.org:UP-01": "entry 2 binds a persona or an address a second time",
		"a@example.org:UP-09,b@example.org:UP-09": "entry 2 binds a persona or an address a second time",
	} {
		if _, err := seed.ParseTesters(raw); err == nil || !strings.Contains(err.Error(), want) || strings.Contains(err.Error(), "example.org") {
			t.Errorf("%q: %v", raw, err)
		}
	}
}

// The demo profiles are the seed's personas, one per role.
func TestDemoPeople_onePerRole(t *testing.T) {
	t.Parallel()
	var roles authz.Role
	for _, p := range seed.DemoPeople() {
		if got, ok := seed.ByPersona(p.Persona); !ok || got != p || roles&p.Roles != 0 {
			t.Fatalf("%s", p.Persona)
		}
		roles |= p.Roles
	}
	if !roles.Valid() || len(roles.Each()) != len(seed.DemoPeople()) || len(seed.DemoPeople()) != len(seed.People()) {
		t.Fatalf("the demo profiles cover %v", roles.Names())
	}
}

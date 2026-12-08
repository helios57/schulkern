package seed_test

import (
	"bytes"
	"context"
	"os"
	"strings"
	"testing"

	"github.com/helios57/schulkern/backend/internal/seed"
	"github.com/helios57/schulkern/backend/internal/testfx"
)

// The fixture template holds the seed: the school and the four personas.
func TestFill_theTemplateHoldsTheSeed(t *testing.T) {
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
	var users int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM users`).Scan(&users); err != nil || users != len(seed.People()) {
		t.Fatalf("%d users, want %d (%v)", users, len(seed.People()), err)
	}
	var unknown int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM users WHERE email = $1`, seed.UnknownEmail).Scan(&unknown); err != nil || unknown != 0 {
		t.Fatalf("the unknown address has %d accounts (%v)", unknown, err)
	}
}

// Only invented people under the reserved domain, and no name twice.
func TestPeople_areThePersonas(t *testing.T) {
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

func TestHash_followsTheData(t *testing.T) {
	if len(seed.Hash()) != 64 || seed.Hash() != seed.Hash() {
		t.Fatalf("the hash must be a stable SHA-256: %q", seed.Hash())
	}
}

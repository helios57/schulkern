// Package seed is the one source of the fixture data (AGENTS.md §6.8): the
// school Spiel-Schule and the personas of docs/user-profiles/PROFILES.md. It
// writes through the packages that own the tables, internal/testfx fills the
// fixture template with it, and the same values are exported to
// e2e/fixtures/seed.json (Export), so no test repeats a name or an address.
//
// Only invented people: the personas, with addresses under example.ch
// (AGENTS.md §0.8).
package seed

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/helios57/schulkern/backend/internal/core/auth"
	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/settings"
	"github.com/helios57/schulkern/backend/internal/i18n"
)

// The school of every fixture.
const (
	SchoolName      = "Spiel-Schule"
	SchoolShortName = "Spiel-Schule"
)

// Person is a seeded persona.
type Person struct {
	Persona   string // the ID in PROFILES.md
	Email     string
	FirstName string
	LastName  string
	Roles     authz.Role
	Status    auth.Status
	Locale    i18n.Locale
}

// Name is the person's name as pages show it.
func (p Person) Name() string { return p.FirstName + " " + p.LastName }

// The personas of seed v1 (slice K2). Mirjam has an active account (UJ-01.S6);
// Nora is invited and accepts her invitation in a later slice (UJ-01.S7); Karin is the school
// admin who invited the others. Lukas is active from slice K5 on: in Phase 0 he signs in with a
// sign-in link and sets up his second factor (UJ-01.S3, S8); invitations arrive in slice 1A.6.
var (
	Mirjam = Person{Persona: "UP-01", Email: "mirjam@example.ch", FirstName: "Mirjam", LastName: "Keller", Roles: authz.RoleGuardian, Status: auth.StatusActive, Locale: i18n.DeCH}
	Nora   = Person{Persona: "UP-03", Email: "nora.keller@example.ch", FirstName: "Nora", LastName: "Keller", Roles: authz.RoleStudentOS, Status: auth.StatusInvited, Locale: i18n.DeCH}
	Lukas  = Person{Persona: "UP-04", Email: "lukas.meier@example.ch", FirstName: "Lukas", LastName: "Meier", Roles: authz.RoleTeacher, Status: auth.StatusActive, Locale: i18n.DeCH}
	Karin  = Person{Persona: "UP-09", Email: "karin.tobler@example.ch", FirstName: "Karin", LastName: "Tobler", Roles: authz.RoleSchoolAdmin, Status: auth.StatusActive, Locale: i18n.DeCH}
)

// People lists every seeded person, in the order of their persona IDs.
func People() []Person { return []Person{Mirjam, Nora, Lukas, Karin} }

// UnknownEmail is an address no seeded account has; tests of the anti-enumeration use it.
const UnknownEmail = "niemand@example.ch"

// Fill writes the seed into a migrated database. now is the instant the fixtures begin at.
func Fill(ctx context.Context, conn *pgx.Conn, now time.Time) error {
	tx, err := conn.Begin(ctx)
	if err != nil {
		return fmt.Errorf("seed: %w", err)
	}
	defer func() { _ = tx.Rollback(context.WithoutCancel(ctx)) }()
	if err := settings.SetSchool(ctx, tx, now, settings.School{Name: SchoolName, ShortName: SchoolShortName}); err != nil {
		return fmt.Errorf("seed: %w", err)
	}
	for _, p := range People() {
		if _, err := auth.AddUser(ctx, tx, now, auth.NewUser{
			Email: p.Email, FirstName: p.FirstName, LastName: p.LastName, Roles: p.Roles, Status: p.Status, Locale: p.Locale,
		}); err != nil {
			return fmt.Errorf("seed: %s: %w", p.Persona, err)
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("seed: %w", err)
	}
	return nil
}

type exportedPerson struct {
	Persona   string `json:"persona"`
	Email     string `json:"email"`
	FirstName string `json:"firstName"`
	LastName  string `json:"lastName"`
	Name      string `json:"name"`
	Status    string `json:"status"`
	Locale    string `json:"locale"`
}

func exported(p Person) exportedPerson {
	return exportedPerson{Persona: p.Persona, Email: p.Email, FirstName: p.FirstName, LastName: p.LastName, Name: p.Name(), Status: string(p.Status), Locale: string(p.Locale)}
}

// Export returns the seed's values as the JSON file e2e/fixtures/seed.json
// (two spaces, a final newline: the form Prettier keeps). A Go test fails when
// the committed file differs; `go run ./tools/seedexport` writes it.
func Export() []byte {
	type school struct {
		Name      string `json:"name"`
		ShortName string `json:"shortName"`
	}
	type people struct {
		Mirjam exportedPerson `json:"mirjam"`
		Nora   exportedPerson `json:"nora"`
		Lukas  exportedPerson `json:"lukas"`
		Karin  exportedPerson `json:"karin"`
	}
	out, err := json.MarshalIndent(struct {
		School       school `json:"school"`
		People       people `json:"people"`
		UnknownEmail string `json:"unknownEmail"`
	}{
		School:       school{Name: SchoolName, ShortName: SchoolShortName},
		People:       people{Mirjam: exported(Mirjam), Nora: exported(Nora), Lukas: exported(Lukas), Karin: exported(Karin)},
		UnknownEmail: UnknownEmail,
	}, "", "  ")
	if err != nil {
		panic("seed: " + err.Error()) // plain structs of strings always marshal
	}
	return append(out, '\n')
}

// Hash identifies the seed's data; it is part of the fixture template's name
// (internal/testfx), so a changed seed builds a new template. Roles are not in
// the export, so they are hashed on top.
func Hash() string {
	h := sha256.New()
	h.Write(Export())
	for _, p := range People() {
		fmt.Fprintf(h, "%s=%d;", p.Persona, p.Roles)
	}
	return hex.EncodeToString(h.Sum(nil))
}

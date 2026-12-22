package seed

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/people"
	"github.com/helios57/schulkern/backend/internal/i18n"
)

// TwoRoles is the persona of the demo with two views (slice 5C.4; UJ-11.S5): UP-04 teaches, and his daughter is in the first class
// of the roster. The fixtures of the tests do not have her: a journey that needs her enters her itself.
const (
	TwoRoles     = "UP-04"
	TwoRolesName = "Mia"
)

// DemoRoles are the roles a persona has on the demo: those of the seed, and for TwoRoles the one as a guardian.
func DemoRoles(p Person) authz.Role {
	if p.Persona == TwoRoles {
		return p.Roles | authz.RoleGuardian
	}
	return p.Roles
}

// writeTwoRoles enters the daughter with him as her guardian.
func writeTwoRoles(ctx context.Context, tx pgx.Tx, now time.Time, accounts map[string]string) error {
	father, _ := ByPersona(TwoRoles)
	var class string
	var from, to time.Time
	if err := tx.QueryRow(ctx, `
		SELECT c.class_id::text, lower(y.period), upper(y.period) FROM classes c JOIN academic_years y USING (academic_year_id)
		WHERE c.name = $1 ORDER BY lower(y.period) DESC LIMIT 1`, Classes[0].Name).Scan(&class, &from, &to); err != nil {
		return err
	}
	birth := from.AddDate(-5, -2, 0)
	child, err := people.AddStudent(ctx, tx, now, people.NewStudent{FirstName: TwoRolesName, LastName: father.LastName, BirthDate: &birth, Locale: i18n.DeCH,
		Enrolment: people.Enrolment{From: from, To: to, Grade: 1, ClassID: class}})
	if err != nil {
		return err
	}
	_, _, _, err = people.LinkGuardian(ctx, tx, now, from, child, people.NewGuardian{UserID: accounts[TwoRoles], Flags: people.DefaultFlags})
	return err
}

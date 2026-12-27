// Package households has the one rule about who gets a letter about which children (REQ-CUST-COMM-024, REQ-CUST-COMM-032), for the letter with the
// dates and the letters of the school alike.
package households

import (
	"context"
	"fmt"
	"maps"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/helios57/schulkern/backend/internal/core/people"
)

// Querier is a pool, a connection or a transaction.
type Querier interface {
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
}

// Guardian is somebody who gets a letter. Active: she has an account she signs in with, so she can open it in Schulkern.
type Guardian struct {
	ID, UserID, First, Last, Locale string
	Active                          bool
}

// Name is her first and last name.
func (g Guardian) Name() string { return g.First + " " + g.Last }

// Household is the recipients of one letter: the guardians of a household who may read about the same children, or one alone.
type Household struct {
	Guardians []Guardian
	// Address is empty when the school has none.
	Address people.Address
	reads   map[string]bool
}

// Reads reports whether the letter may name the child.
func (h Household) Reads(studentID string) bool { return h.reads[studentID] }

// Of returns the households of the children, by the names of the guardians: with each, the children about whom each of its guardians may read (custody or the
// academic view, and no pickup restriction that names her, REQ-CUST-SAFE-012). Whoever of a household reads about other children gets a letter of her own, and so
// does a guardian without a household: no letter names a child to somebody who may not read about her, whoever connects the families. A child about whom no
// guardian may read is in none.
func Of(ctx context.Context, db Querier, today time.Time, students ...string) ([]Household, error) {
	rows, err := db.Query(ctx, `
		SELECT sg.student_id::text, g.guardian_id::text, u.user_id::text, u.first_name, u.last_name, u.preferred_locale, u.status = 'ACTIVE', coalesce(g.household_id, g.guardian_id)::text,
		       coalesce(h.street, ''), coalesce(h.building_number, ''), coalesce(h.postal_code, ''), coalesce(h.town, ''), coalesce(h.country_code, '')
		FROM student_guardians sg JOIN guardians g USING (guardian_id) JOIN users u ON u.user_id = g.user_id LEFT JOIN households h ON h.household_id = g.household_id
		WHERE sg.student_id = ANY($1::uuid[]) AND sg.valid_period @> $2::date AND NOT sg.info_only AND (sg.custody OR sg.academic_view)
		  AND NOT pickup_restricted(sg.student_id, g.user_id, daterange($2::date, NULL))
		ORDER BY u.first_name, u.last_name, g.guardian_id`, students, today.Format(time.DateOnly))
	if err != nil {
		return nil, fmt.Errorf("households: reading the families: %w", err)
	}
	type reader struct {
		Guardian
		home    string
		address people.Address
		reads   map[string]bool
	}
	var all []*reader
	of := map[string]*reader{}
	var student string
	var x reader
	a := &x.address
	if _, err := pgx.ForEachRow(rows, []any{&student, &x.ID, &x.UserID, &x.First, &x.Last, &x.Locale, &x.Active, &x.home,
		&a.Street, &a.BuildingNumber, &a.PostalCode, &a.Town, &a.CountryCode}, func() error {
		r := of[x.ID]
		if r == nil {
			next := x
			next.reads, r = map[string]bool{}, &next
			all, of[x.ID] = append(all, r), r
		}
		r.reads[student] = true
		return nil
	}); err != nil {
		return nil, fmt.Errorf("households: reading the families: %w", err)
	}
	var out []Household
	taken := map[string]bool{}
	for i, r := range all {
		if taken[r.ID] {
			continue
		}
		h := Household{Guardians: []Guardian{r.Guardian}, Address: r.address, reads: r.reads}
		for _, o := range all[i+1:] {
			if o.home == r.home && maps.Equal(o.reads, r.reads) {
				h.Guardians, taken[o.ID] = append(h.Guardians, o.Guardian), true
			}
		}
		out = append(out, h)
	}
	return out, nil
}

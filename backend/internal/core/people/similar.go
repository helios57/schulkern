package people

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/session"
	corev1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/core/v1"
)

// A pickup restriction is about a person, and a person may have an account the school admin does not think of, or get one later
// (REQ-CUST-SAFE-012). Nobody is taken for her by her name alone: the school admin is asked, and says who it is.

// errSimilar: an account has the name of the person a restriction names, and nobody said yet whether it is she.
var errSimilar = errors.New("people: an account with a similar name")

// errRestrictedPerson: the person to add may be one whom a restriction names, and nobody confirmed it yet.
var errRestrictedPerson = errors.New("people: may be a person a restriction names")

// namesakes returns the accounts whose name may be that of one of the persons, by the name asked for; never the caller's own.
func namesakes(ctx context.Context, db Querier, today time.Time, caller string, names []string) (map[string][]*corev1.PickupPersonMatch, error) {
	out := map[string][]*corev1.PickupPersonMatch{}
	if len(names) == 0 {
		return out, nil
	}
	rows, err := db.Query(ctx, `
		SELECT u.user_id::text, u.first_name || ' ' || u.last_name, u.roles & $3,
		       ARRAY(SELECT s.first_name || ' ' || s.last_name FROM guardians g JOIN student_guardians sg USING (guardian_id) JOIN students s USING (student_id)
		             WHERE g.user_id = u.user_id AND (upper(sg.valid_period) IS NULL OR upper(sg.valid_period) > $2::date)
		             GROUP BY s.student_id, 1 ORDER BY 1)
		FROM users u WHERE u.user_id <> $1::uuid AND NOT EXISTS (SELECT 1 FROM students s WHERE s.user_id = u.user_id)
		ORDER BY u.last_name COLLATE "und-x-icu", u.first_name COLLATE "und-x-icu", u.user_id`, caller, today.Format(time.DateOnly), int32(staffMask))
	if err != nil {
		return nil, fmt.Errorf("people: reading the accounts: %w", err)
	}
	var id, name string
	var roles int32
	var children []string
	if _, err := pgx.ForEachRow(rows, []any{&id, &name, &roles, &children}, func() error {
		for _, asked := range names {
			if SameName(name, asked) {
				out[asked] = append(out[asked], &corev1.PickupPersonMatch{UserId: id, Name: name, Roles: session.Roles(authz.Role(roles)), Children: slices.Clone(children)})
			}
		}
		return nil
	}); err != nil {
		return nil, fmt.Errorf("people: reading the accounts: %w", err)
	}
	return out, nil
}

// openNamesakes adds to the restrictions the accounts that may be the person they name and about whom nobody has decided yet: those of a
// restriction that is not over and names no account.
func openNamesakes(ctx context.Context, db Querier, today time.Time, caller string, list []*corev1.PickupRestriction) error {
	var names []string
	open := func(r *corev1.PickupRestriction) bool {
		return r.GuardianId == "" && r.UserId == "" && r.State != corev1.PickupRestrictionState_PICKUP_RESTRICTION_STATE_OVER
	}
	for _, r := range list {
		if open(r) && !slices.Contains(names, r.PersonName) {
			names = append(names, r.PersonName)
		}
	}
	found, err := namesakes(ctx, db, today, caller, names)
	if err != nil {
		return err
	}
	for _, r := range list {
		if open(r) {
			for _, m := range found[r.PersonName] {
				if !slices.Contains(r.OtherUserIds, m.UserId) {
					r.Matches = append(r.Matches, m)
				}
			}
		}
	}
	return nil
}

// mayBeRestricted reports whether somebody who is to be added may be a person a restriction names that is not over: the same account, a similar
// name, or, for an account the school knows by the email, the address or a number of the person. What names the caller is left out.
func mayBeRestricted(ctx context.Context, db Querier, today time.Time, caller, firstName, lastName, email string) (bool, error) {
	list, err := restrictions(ctx, db, today, caller, "", false)
	if err != nil {
		return false, err
	}
	list = slices.DeleteFunc(list, func(r *corev1.PickupRestriction) bool {
		return r.State == corev1.PickupRestrictionState_PICKUP_RESTRICTION_STATE_OVER
	})
	if len(list) == 0 {
		return false, nil
	}
	name := strings.TrimSpace(firstName) + " " + strings.TrimSpace(lastName)
	var user, guardian string
	err = db.QueryRow(ctx, `SELECT u.user_id::text, coalesce(g.guardian_id::text, '') FROM users u LEFT JOIN guardians g USING (user_id) WHERE u.email = $1`,
		strings.TrimSpace(email)).Scan(&user, &guardian)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return false, fmt.Errorf("people: reading an account: %w", err)
	}
	var guardians []string
	for _, r := range list {
		if SameName(name, r.PersonName) || user != "" && user == r.UserId || guardian != "" && guardian == r.GuardianId {
			return true, nil
		}
		if r.GuardianId != "" {
			guardians = append(guardians, r.GuardianId)
		}
	}
	if guardian == "" || len(guardians) == 0 {
		return false, nil
	}
	contacts, err := contactOf(ctx, db, append(guardians, guardian))
	if err != nil {
		return false, err
	}
	own := contacts[guardian]
	return slices.ContainsFunc(guardians, func(id string) bool {
		c := contacts[id]
		if !own.Address.Empty() && c.Address == own.Address {
			return true
		}
		return slices.ContainsFunc(c.Phones, func(p Phone) bool {
			return slices.ContainsFunc(own.Phones, func(q Phone) bool { return p.Number == q.Number })
		})
	}), nil
}

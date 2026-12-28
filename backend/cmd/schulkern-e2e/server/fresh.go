//go:build e2e

package server

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5"

	"github.com/helios57/schulkern/backend/internal/core/authz"
)

// freshRoster turns the clone into a school before its first roster sync (UJ-13.S1, a fresh
// installation of core alone; SCHULKERN_E2E_FRESH=1): the school with its settings and school year,
// and the staff with their accounts and the sessions of the session template, stay; the students,
// the guardians and the students' and guardians' accounts, the classes and the households go, with
// their links, enrolments and corrections. The roster files then bring them in again.
func freshRoster(ctx context.Context, db *pgx.ConnConfig) error {
	conn, err := pgx.ConnectConfig(ctx, db)
	if err != nil {
		return err
	}
	defer conn.Close(context.WithoutCancel(ctx))
	return pgx.BeginFunc(ctx, conn, func(tx pgx.Tx) error {
		for _, table := range []string{"field_overrides", "guardian_link_history", "student_enrollments", "student_guardians",
			"students", "guardians", "classes", "households"} {
			if _, err := tx.Exec(ctx, `DELETE FROM `+table); err != nil {
				return fmt.Errorf("fresh roster: %s: %w", table, err)
			}
		}
		// Accounts that hold no role but a guardian's or a student's (their sessions and second
		// factors go with them, ON DELETE CASCADE).
		family := int(authz.RoleGuardian | authz.RoleStudentOS)
		if _, err := tx.Exec(ctx, `DELETE FROM users WHERE roles & ~$1::integer = 0`, family); err != nil {
			return fmt.Errorf("fresh roster: accounts: %w", err)
		}
		return nil
	})
}

// withoutLastEpoch removes the last epoch of the school year with the highest number from the clone
// (SCHULKERN_E2E_WITHOUT_LAST_EPOCH=1): the year before the school admin adds it (UJ-17.S28, "with
// four epochs present"). The seed gives that epoch no offerings.
func withoutLastEpoch(ctx context.Context, db *pgx.ConnConfig) error {
	conn, err := pgx.ConnectConfig(ctx, db)
	if err != nil {
		return err
	}
	defer conn.Close(context.WithoutCancel(ctx))
	tag, err := conn.Exec(ctx, `
		DELETE FROM epochs WHERE epoch_id = (
		    SELECT e.epoch_id FROM epochs e JOIN academic_years y ON y.academic_year_id = e.academic_year_id
		    ORDER BY upper(y.period) DESC, e.number DESC LIMIT 1)`)
	if err != nil {
		return fmt.Errorf("without the last epoch: %w", err)
	}
	if tag.RowsAffected() != 1 {
		return fmt.Errorf("without the last epoch: %d removed", tag.RowsAffected())
	}
	return nil
}

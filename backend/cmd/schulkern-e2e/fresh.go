//go:build e2e

package main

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

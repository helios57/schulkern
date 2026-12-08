package seed

import (
	"context"
	"fmt"
	"time"

	"github.com/helios57/schulkern/backend/internal/clock"
	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/people"
)

// The two invitation waves of the UJ-17 preconditions (slice 1A.7): wave 1 invited the OS students,
// the guardians and the teachers on 15 September (two guardians' addresses were refused, Parent.Bounced),
// wave 2 the secretary on 1 October. Both were sent by the school admin. Who is active accepted two
// days after the wave; the others are open.

// waveAt is a day of the school year starting at from, at hour:minute in Zurich, never after now.
func waveAt(from time.Time, days, hour, minute int, now time.Time) time.Time {
	t := time.Date(from.Year(), from.Month(), from.Day()+days, hour, minute, 0, 0, clock.Zurich)
	if t.After(now) {
		return now
	}
	return t
}

func writeWaves(ctx context.Context, db people.DB, now time.Time, accounts map[string]string) error {
	from, _, _ := SchoolYear(now)
	first, second := waveAt(from, 29, 10, 30, now), waveAt(from, 45, 9, 5, now)
	var invited []string
	err := db.QueryRow(ctx, `
		SELECT coalesce(array_agg(u.user_id::text ORDER BY u.user_id), '{}') FROM users u
		WHERE u.status <> 'NOT_INVITED' AND (
		      EXISTS (SELECT 1 FROM students s WHERE s.user_id = u.user_id)
		   OR EXISTS (SELECT 1 FROM guardians g WHERE g.user_id = u.user_id)
		   OR u.roles & $1 <> 0)`, int32(authz.RoleTeacher)).Scan(&invited)
	if err != nil {
		return fmt.Errorf("wave 1: %w", err)
	}
	admin := accounts[Karin.Persona]
	if _, err := people.SeedWave(ctx, db, first, accepted(first, now), admin,
		[]people.Group{people.GroupStudents, people.GroupGuardians, people.GroupTeachers}, invited); err != nil {
		return fmt.Errorf("wave 1: %w", err)
	}
	if _, err := people.SeedWave(ctx, db, second, accepted(second, now), admin,
		[]people.Group{people.GroupStaff}, []string{accounts[Andrea.Persona]}); err != nil {
		return fmt.Errorf("wave 2: %w", err)
	}
	return nil
}

// accepted is when the active accounts of a wave sent at sent accepted it: two days later, never
// after now.
func accepted(sent, now time.Time) time.Time {
	if t := sent.Add(48 * time.Hour); !t.After(now) {
		return t
	}
	return now
}

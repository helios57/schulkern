package absences

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/helios57/schulkern/backend/internal/core/command"
	"github.com/helios57/schulkern/backend/internal/core/people"
	"github.com/helios57/schulkern/backend/internal/core/session"
)

var _ people.FamilyObserver = (*Service)(nil)

// RightsChanged is the people.FamilyObserver of the absences: what was reported stays, whoever reported it.
func (s *Service) RightsChanged(context.Context, pgx.Tx, time.Time, people.RightsChange) error {
	return nil
}

// PickupRestricted turns what the person reported for today and later into requests, when a pickup restriction names her on these days: the child
// is expected again until the office has called the other guardian and confirms it (REQ-CUST-SAFE-012). What the office confirmed on such a call
// before stays, and she reads her report as she sent it.
func (s *Service) PickupRestricted(ctx context.Context, tx pgx.Tx, now time.Time, actor people.Actor, studentID, userID string, days people.Days) error {
	if err := lockStudent(ctx, tx, studentID); err != nil {
		return err
	}
	today := command.Today(now)
	first := today
	if days.From.After(first) {
		first = days.From
	}
	var end any
	if !days.To.IsZero() {
		end = command.ISO(days.To)
	}
	list, err := readAbsences(ctx, tx, today, counts+`a.student_id = $2::uuid AND a.reported_by = $3::uuid AND a.last_day >= $4::date AND ($5::date IS NULL OR a.first_day < $5::date)
		AND NOT EXISTS (SELECT 1 FROM override_requests q WHERE q.request_id = a.request_id AND q.kind = $6) ORDER BY a.first_day, a.absence_id`,
		studentID, userID, command.ISO(first), end, KindRestricted)
	if err != nil {
		return fmt.Errorf("absences: reading what a person named reported: %w", err)
	}
	for _, a := range list {
		past, rest := a.split(today)
		var left []span
		if past != nil {
			left = append(left, *past)
		}
		// Withdrawn first: the request is about days on which the child is expected.
		e := edit{absence: a, by: reporter{Principal: session.Principal{UserID: actor.UserID, Roles: actor.Roles}, office: true}}
		if _, err := s.apply(ctx, tx, now, e, left, a.CategoryID, a.Note, ""); err != nil {
			return err
		}
		r := report{student: studentID, span: *rest, category: a.CategoryID, note: a.Note, was: a.ID}
		if _, err := s.ask(ctx, tx, now, KindRestricted, session.Principal{UserID: userID}, r); err != nil {
			return err
		}
	}
	return nil
}

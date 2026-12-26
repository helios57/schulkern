package familyform

import (
	"context"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/helios57/schulkern/backend/internal/core/childdata"
	"github.com/helios57/schulkern/backend/internal/core/command"
	"github.com/helios57/schulkern/backend/internal/core/people"
	corev1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/core/v1"
)

// What is the same for brothers and sisters is entered once (REQ-CUST-GOV-082): a field that says the same at several children of a guardian (childdata.Field.Shared)
// takes one answer for all of them. Each child keeps an answer and a change of her own, which the office decides about one by one.

// others are the other children whose form the same person fills in for the guardian: the office none of its own.
func (s *Service) others(ctx context.Context, tx pgx.Tx, now time.Time, w filler, student string) ([]string, error) {
	of, err := custodyOf(ctx, tx, now, w.user)
	if err != nil {
		return nil, err
	}
	delete(of, student)
	if w.by != "" {
		own, err := people.OwnChildren(ctx, tx, command.Today(now), w.by)
		if err != nil {
			return nil, err
		}
		for id := range own {
			delete(of, id)
		}
	}
	return staying(ctx, tx, now, of)
}

// siblings returns those children by first name, and for each shared field of the form at whom of them it says the same now.
func (s *Service) siblings(ctx context.Context, tx pgx.Tx, now time.Time, w filler, student string, f form) ([]*corev1.FamilyFormSibling, map[string][]string, error) {
	ids, err := s.others(ctx, tx, now, w, student)
	if err != nil || len(ids) == 0 {
		return nil, nil, err
	}
	rows, err := tx.Query(ctx, `SELECT student_id::text, first_name FROM students WHERE student_id = ANY($1::uuid[]) ORDER BY first_name COLLATE "und-x-icu", student_id`, ids)
	if err != nil {
		return nil, nil, err
	}
	list, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (*corev1.FamilyFormSibling, error) {
		x := &corev1.FamilyFormSibling{}
		return x, r.Scan(&x.StudentId, &x.FirstName)
	})
	if err != nil {
		return nil, nil, err
	}
	same := map[string][]string{}
	for _, x := range list {
		theirs, err := s.shared(ctx, tx, now, w, x.StudentId)
		if err != nil {
			return nil, nil, err
		}
		for _, it := range slices.Concat(f.items...) {
			if y, ok := theirs[it.field.Key]; ok && !it.unreadable && !y.unreadable && childdata.Equal(it.mine(), y.mine()) {
				same[it.field.Key] = append(same[it.field.Key], x.StudentId)
			}
		}
	}
	return list, same, nil
}

// shared are the shared fields of the form of a child.
func (s *Service) shared(ctx context.Context, tx pgx.Tx, now time.Time, w filler, student string) (map[string]item, error) {
	list, err := s.readable(ctx, tx, now, w, student)
	if err != nil {
		return nil, err
	}
	wait, err := s.waiting(ctx, tx, student)
	if err != nil {
		return nil, err
	}
	answers, err := s.answers(ctx, tx, student, w)
	if err != nil {
		return nil, err
	}
	out := map[string]item{}
	for _, sec := range list {
		for _, f := range sec.fields {
			if !f.Shared {
				continue
			}
			if out[f.Key], err = s.read(ctx, tx, now, f, w.user, student, wait, answers); err != nil {
				return nil, err
			}
		}
	}
	return out, nil
}

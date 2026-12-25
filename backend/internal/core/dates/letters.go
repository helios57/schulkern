package dates

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/command"
	"github.com/helios57/schulkern/backend/internal/core/events"
	corev1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/core/v1"
)

// maxFamily is how many children one tick may be for.
const maxFamily = 50

// letterDay is the day from which on a child of the year counts for its letter: today in the running year, the first day of a coming one, the last one of a
// year that is over. Whoever left before it needs no letter.
func letterDay(y Year, today time.Time) time.Time {
	switch {
	case today.Before(y.First):
		return y.First
	case today.After(y.Last):
		return y.Last
	}
	return today
}

type letterChild struct {
	ID, First, Last, Class string
	On                     *time.Time
}

// ListDateLetters lists the families of a school year with the day each received the letter.
func (s *Service) ListDateLetters(ctx context.Context, req *corev1.ListDateLettersRequest) (*corev1.ListDateLettersResponse, error) {
	out := &corev1.ListDateLettersResponse{}
	return out, s.run.Read(ctx, "listing the letters", func(tx pgx.Tx, now time.Time) error {
		today := command.Today(now)
		list, err := years(ctx, tx, authz.Office) // only the office comes here
		if err != nil {
			return err
		}
		y, err := yearOf(list, req.GetYearId(), today)
		if err != nil || y.ID == "" {
			return err
		}
		for _, x := range list {
			out.Years = append(out.Years, yearProto(x, today))
		}
		out.YearId = y.ID
		children, err := letterChildren(ctx, tx, y, today)
		if err != nil {
			return err
		}
		out.Families, err = families(ctx, tx, today, children)
		return err
	})
}

// letterChildren are the children of the year for whom a letter counts, with the day each was ticked.
func letterChildren(ctx context.Context, tx pgx.Tx, y Year, today time.Time) ([]letterChild, error) {
	rows, err := tx.Query(ctx, `
		SELECT DISTINCT ON (s.student_id) s.student_id::text, s.first_name, s.last_name, c.name, l.received_on
		FROM students s JOIN student_enrollments e USING (student_id) JOIN classes c USING (class_id)
		LEFT JOIN date_letters l ON l.student_id = s.student_id AND l.academic_year_id = c.academic_year_id
		WHERE c.academic_year_id = $1::uuid AND upper(e.active_period) > $2::date
		ORDER BY s.student_id, lower(e.active_period)`, y.ID, command.ISO(letterDay(y, today)))
	if err != nil {
		return nil, fmt.Errorf("dates: reading the children: %w", err)
	}
	children, err := pgx.CollectRows(rows, pgx.RowToStructByPos[letterChild])
	if err != nil {
		return nil, fmt.Errorf("dates: reading the children: %w", err)
	}
	return children, nil
}

// families puts the children who share a guardian with custody or the academic view together; a child without one is a family alone. A
// guardian whom a pickup restriction names is none here: her letter would name the child, and the day and place of its dates (REQ-CUST-SAFE-012).
func families(ctx context.Context, tx pgx.Tx, today time.Time, children []letterChild) ([]*corev1.LetterFamily, error) {
	ids := make([]string, 0, len(children))
	of := map[string]int{} // the family of a child or a guardian
	names := map[int][]string{}
	members := map[int][]letterChild{}
	for i, c := range children {
		ids, of[c.ID], members[i] = append(ids, c.ID), i, []letterChild{c}
	}
	rows, err := tx.Query(ctx, `
		SELECT sg.student_id::text, g.guardian_id::text, u.first_name || ' ' || u.last_name
		FROM student_guardians sg JOIN guardians g USING (guardian_id) JOIN users u ON u.user_id = g.user_id
		WHERE sg.student_id = ANY($1::uuid[]) AND sg.valid_period @> $2::date AND NOT sg.info_only AND (sg.custody OR sg.academic_view)
		  AND NOT pickup_restricted(sg.student_id, g.user_id, daterange($2::date, NULL))
		ORDER BY u.first_name, u.last_name, g.guardian_id`, ids, command.ISO(today))
	if err != nil {
		return nil, fmt.Errorf("dates: reading the families: %w", err)
	}
	var student, guardian, name string
	if _, err := pgx.ForEachRow(rows, []any{&student, &guardian, &name}, func() error {
		mine := of[student]
		other, known := of[guardian]
		switch {
		case !known:
			of[guardian], names[mine] = mine, append(names[mine], name)
		case other != mine: // she is the guardian of a child of another family: the two are one
			members[other], names[other] = append(members[other], members[mine]...), append(names[other], names[mine]...)
			delete(members, mine)
			for id, f := range of {
				if f == mine {
					of[id] = other
				}
			}
		}
		return nil
	}); err != nil {
		return nil, fmt.Errorf("dates: reading the families: %w", err)
	}
	out := make([]*corev1.LetterFamily, 0, len(members))
	last := map[*corev1.LetterFamily]string{}
	for i, m := range members {
		slices.SortFunc(m, func(a, b letterChild) int { return cmp.Or(cmp.Compare(a.First, b.First), cmp.Compare(a.ID, b.ID)) })
		f := family(m, names[i])
		out, last[f] = append(out, f), m[0].Last
	}
	slices.SortFunc(out, func(a, b *corev1.LetterFamily) int {
		return cmp.Or(cmp.Compare(last[a], last[b]), cmp.Compare(a.Children[0].Name, b.Children[0].Name), cmp.Compare(a.Children[0].Id, b.Children[0].Id))
	})
	return out, nil
}

// family has received the letter when every child of it is ticked: a sister who joins later brings it back to the list.
func family(children []letterChild, guardians []string) *corev1.LetterFamily {
	f := &corev1.LetterFamily{Guardians: guardians}
	var last time.Time
	all := true
	for _, c := range children {
		x := &corev1.LetterChild{Id: c.ID, Name: c.First + " " + c.Last, ClassName: c.Class}
		if c.On == nil {
			all = false
		} else if x.ReceivedOn = command.WireDay(*c.On); c.On.After(last) {
			last = *c.On
		}
		f.Children = append(f.Children, x)
	}
	if all {
		f.ReceivedOn = command.WireDay(last)
	}
	return f
}

// SetDateLetter notes the day a family received the letter, or takes it back.
func (s *Service) SetDateLetter(ctx context.Context, req *corev1.SetDateLetterRequest) (*corev1.SetDateLetterResponse, error) {
	p, err := command.Principal(ctx)
	if err != nil {
		return nil, err
	}
	ids := slices.Compact(slices.Sorted(slices.Values(req.GetStudentIds())))
	if len(ids) == 0 || len(ids) > maxFamily || slices.ContainsFunc(ids, func(id string) bool { return !command.IsUUID(id) }) {
		return nil, command.Invalid("student_ids")
	}
	on, given := command.Day(req.GetReceivedOn())
	if req.GetReceivedOn() != nil && !given {
		return nil, command.Invalid("received_on")
	}
	if req.GetYearId() == "" {
		return nil, command.Invalid("year_id")
	}
	out := &corev1.SetDateLetterResponse{}
	return out, s.run.Change(ctx, p, req.GetIdempotencyKey(), "SetDateLetter", out, func(tx pgx.Tx, now time.Time) error {
		today := command.Today(now)
		if given && on.After(today) {
			return command.Invalid("received_on")
		}
		list, err := years(ctx, tx, authz.Office) // only the office comes here
		if err != nil {
			return err
		}
		y, err := yearOf(list, req.GetYearId(), today)
		if err != nil {
			return err
		}
		var known int
		if err := tx.QueryRow(ctx, `
			SELECT count(DISTINCT e.student_id) FROM student_enrollments e JOIN classes c USING (class_id) WHERE c.academic_year_id = $1::uuid AND e.student_id = ANY($2::uuid[])`,
			y.ID, ids).Scan(&known); err != nil {
			return err
		}
		if known != len(ids) {
			return command.Missing("student")
		}
		if given {
			_, err = tx.Exec(ctx, `
				INSERT INTO date_letters (student_id, academic_year_id, received_on) SELECT unnest($2::uuid[]), $1::uuid, $3::date
				ON CONFLICT (student_id, academic_year_id) DO UPDATE SET received_on = EXCLUDED.received_on`, y.ID, ids, command.ISO(on))
		} else {
			_, err = tx.Exec(ctx, `DELETE FROM date_letters WHERE academic_year_id = $1::uuid AND student_id = ANY($2::uuid[])`, y.ID, ids)
		}
		if err != nil {
			return err
		}
		return changed(ctx, tx, now, events.ScopeOffice)
	})
}

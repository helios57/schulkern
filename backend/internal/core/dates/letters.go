package dates

import (
	"cmp"
	"context"
	"fmt"
	"maps"
	"slices"
	"strings"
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

type letterChild struct{ ID, First, Last, Class string }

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
		out.Families, err = letters(ctx, tx, y, today)
		return err
	})
}

// letterChildren are the children of the year for whom a letter counts.
func letterChildren(ctx context.Context, tx pgx.Tx, y Year, today time.Time) ([]letterChild, error) {
	rows, err := tx.Query(ctx, `
		SELECT DISTINCT ON (s.student_id) s.student_id::text, s.first_name, s.last_name, c.name
		FROM students s JOIN student_enrollments e USING (student_id) JOIN classes c USING (class_id)
		WHERE c.academic_year_id = $1::uuid AND upper(e.active_period) > $2::date
		ORDER BY s.student_id, lower(e.active_period)`, y.ID, command.ISO(letterDay(y, today)))
	if err != nil {
		return nil, fmt.Errorf("dates: reading the children: %w", err)
	}
	children, err := pgx.CollectRows(rows, pgx.RowToStructByPos[letterChild])
	if err != nil {
		return nil, fmt.Errorf("dates: reading the children: %w", err)
	}
	slices.SortFunc(children, func(a, b letterChild) int { return cmp.Or(cmp.Compare(a.First, b.First), cmp.Compare(a.ID, b.ID)) })
	return children, nil
}

// recipient is a guardian who gets a letter, with the children about whom she may read.
type recipient struct {
	id, name, home string
	reads          map[string]bool
}

// letters returns the letters of the year: one for a household, with the children about whom each of its guardians may read (custody or the academic view, and
// no pickup restriction that names her, REQ-CUST-SAFE-012). Whoever of the household reads about other children gets one of her own, and so does a guardian
// without a household: no letter names a child to somebody who may not read about her, whoever connects the families. A child about whom no guardian may
// read has a letter without a recipient.
func letters(ctx context.Context, tx pgx.Tx, y Year, today time.Time) ([]*corev1.LetterFamily, error) {
	children, err := letterChildren(ctx, tx, y, today)
	if err != nil {
		return nil, err
	}
	ids := make([]string, 0, len(children))
	for _, c := range children {
		ids = append(ids, c.ID)
	}
	rows, err := tx.Query(ctx, `
		SELECT sg.student_id::text, g.guardian_id::text, coalesce(g.household_id, g.guardian_id)::text, u.first_name || ' ' || u.last_name
		FROM student_guardians sg JOIN guardians g USING (guardian_id) JOIN users u ON u.user_id = g.user_id
		WHERE sg.student_id = ANY($1::uuid[]) AND sg.valid_period @> $2::date AND NOT sg.info_only AND (sg.custody OR sg.academic_view)
		  AND NOT pickup_restricted(sg.student_id, g.user_id, daterange($2::date, NULL))
		ORDER BY u.first_name, u.last_name, g.guardian_id`, ids, command.ISO(today))
	if err != nil {
		return nil, fmt.Errorf("dates: reading the families: %w", err)
	}
	var who []*recipient
	of, read := map[string]*recipient{}, map[string]bool{}
	var student, guardian, home, name string
	if _, err := pgx.ForEachRow(rows, []any{&student, &guardian, &home, &name}, func() error {
		r := of[guardian]
		if r == nil {
			r = &recipient{id: guardian, name: name, home: home, reads: map[string]bool{}}
			who, of[guardian] = append(who, r), r
		}
		r.reads[student], read[student] = true, true
		return nil
	}); err != nil {
		return nil, fmt.Errorf("dates: reading the families: %w", err)
	}
	received, err := receipts(ctx, tx, y.ID)
	if err != nil {
		return nil, err
	}
	var out []*corev1.LetterFamily
	last := map[*corev1.LetterFamily]string{}
	add := func(to []*recipient, reads func(id string) bool) {
		f, name := family(children, to, reads, received)
		out, last[f] = append(out, f), name
	}
	taken := map[string]bool{}
	for i, r := range who {
		if taken[r.id] {
			continue
		}
		to := []*recipient{r}
		for _, o := range who[i+1:] {
			if o.home == r.home && maps.Equal(o.reads, r.reads) {
				to, taken[o.id] = append(to, o), true
			}
		}
		add(to, func(id string) bool { return r.reads[id] })
	}
	for _, c := range children {
		if !read[c.ID] {
			add(nil, func(id string) bool { return id == c.ID })
		}
	}
	slices.SortStableFunc(out, func(a, b *corev1.LetterFamily) int {
		return cmp.Or(cmp.Compare(last[a], last[b]), cmp.Compare(a.Children[0].Name, b.Children[0].Name), cmp.Compare(a.Children[0].Id, b.Children[0].Id))
	})
	return out, nil
}

// receipt names a child and who got the letter about her; no guardian for a letter without a recipient.
type receipt struct{ student, guardian string }

func receipts(ctx context.Context, tx pgx.Tx, yearID string) (map[receipt]time.Time, error) {
	rows, err := tx.Query(ctx, `SELECT student_id::text, coalesce(guardian_id::text, ''), received_on FROM date_letter_receipts WHERE academic_year_id = $1::uuid`, yearID)
	if err != nil {
		return nil, fmt.Errorf("dates: reading who has the letter: %w", err)
	}
	out := map[receipt]time.Time{}
	var r receipt
	var on time.Time
	if _, err := pgx.ForEachRow(rows, []any{&r.student, &r.guardian, &on}, func() error { out[r] = on; return nil }); err != nil {
		return nil, fmt.Errorf("dates: reading who has the letter: %w", err)
	}
	return out, nil
}

// family is a letter, with the last name it is sorted by. It is received when it is noted for each of its children and recipients: a sister who joins later
// brings it back to the list.
func family(children []letterChild, to []*recipient, reads func(id string) bool, received map[receipt]time.Time) (*corev1.LetterFamily, string) {
	f := &corev1.LetterFamily{}
	for _, r := range to {
		f.Guardians, f.GuardianIds = append(f.Guardians, r.name), append(f.GuardianIds, r.id)
	}
	ids := f.GuardianIds
	if len(ids) == 0 {
		ids = []string{""}
	}
	var last time.Time
	var name string
	all := true
	for _, c := range children {
		if !reads(c.ID) {
			continue
		}
		name = cmp.Or(name, c.Last)
		x := &corev1.LetterChild{Id: c.ID, Name: c.First + " " + c.Last, ClassName: c.Class}
		var on time.Time
		for _, id := range ids {
			day, ok := received[receipt{c.ID, id}]
			if !ok {
				on, all = time.Time{}, false
				break
			}
			if day.After(on) {
				on = day
			}
		}
		if !on.IsZero() {
			if x.ReceivedOn = command.WireDay(on); on.After(last) {
				last = on
			}
		}
		f.Children = append(f.Children, x)
	}
	if all {
		f.ReceivedOn = command.WireDay(last)
	}
	return f, name
}

// findLetter returns the letter of these recipients (none: the one without a recipient) that has all of the children; ok is false without one.
func findLetter(list []*corev1.LetterFamily, guardians, students []string) (*corev1.LetterFamily, bool) {
	i := slices.IndexFunc(list, func(f *corev1.LetterFamily) bool {
		return slices.Equal(slices.Sorted(slices.Values(f.GuardianIds)), guardians) && !slices.ContainsFunc(students, func(id string) bool {
			return !slices.ContainsFunc(f.Children, func(c *corev1.LetterChild) bool { return c.Id == id })
		})
	})
	if i < 0 {
		return nil, false
	}
	return list[i], true
}

// idsOf reads a list of IDs, each once and in one order.
func idsOf(field string, list []string) ([]string, error) {
	out := []string{}
	for _, id := range list {
		if !command.IsUUID(id) {
			return nil, command.Invalid(field)
		}
		out = append(out, strings.ToLower(id))
	}
	slices.Sort(out)
	if out = slices.Compact(out); len(out) > maxFamily {
		return nil, command.Invalid(field)
	}
	return out, nil
}

// SetDateLetter notes the day the recipients of a letter received it, or takes it back.
func (s *Service) SetDateLetter(ctx context.Context, req *corev1.SetDateLetterRequest) (*corev1.SetDateLetterResponse, error) {
	p, err := command.Principal(ctx)
	if err != nil {
		return nil, err
	}
	ids, err := idsOf("student_ids", req.GetStudentIds())
	if err == nil && len(ids) == 0 {
		err = command.Invalid("student_ids")
	}
	if err != nil {
		return nil, err
	}
	to, err := idsOf("guardian_ids", req.GetGuardianIds())
	if err != nil {
		return nil, err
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
		all, err := letters(ctx, tx, y, today)
		if err != nil {
			return err
		}
		if _, ok := findLetter(all, to, ids); !ok {
			return command.Stale() // who gets which letter is another one since the page was opened
		}
		if len(to) == 0 {
			to = []string{""}
		}
		if given {
			_, err = tx.Exec(ctx, `
				INSERT INTO date_letter_receipts (academic_year_id, student_id, guardian_id, received_on)
				SELECT $1::uuid, s, NULLIF(g, '')::uuid, $4::date FROM unnest($2::uuid[]) AS s, unnest($3::text[]) AS g
				ON CONFLICT (academic_year_id, student_id, guardian_id) DO UPDATE SET received_on = EXCLUDED.received_on`, y.ID, ids, to, command.ISO(on))
		} else {
			_, err = tx.Exec(ctx, `
				DELETE FROM date_letter_receipts WHERE academic_year_id = $1::uuid AND student_id = ANY($2::uuid[]) AND coalesce(guardian_id::text, '') = ANY($3::text[])`, y.ID, ids, to)
		}
		if err != nil {
			return err
		}
		return changed(ctx, tx, now, events.ScopeOffice)
	})
}

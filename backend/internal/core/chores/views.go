package chores

import (
	"context"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/helios57/schulkern/backend/internal/core/command"
	"github.com/helios57/schulkern/backend/internal/core/people"
	corev1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/core/v1"
)

// GetClassChores returns a list by the school weeks: the chores that are in use and the students with their assignments.
func (s *Service) GetClassChores(ctx context.Context, req *corev1.GetClassChoresRequest) (*corev1.GetClassChoresResponse, error) {
	p, err := command.Principal(ctx)
	if err != nil {
		return nil, err
	}
	out := &corev1.GetClassChoresResponse{}
	return out, s.run.Read(ctx, "reading a list", func(tx pgx.Tx, now time.Time) error {
		g, err := s.open(ctx, tx, now, p, asked{req.GetClassId(), req.GetSiteId(), req.GetLevelId()}, false)
		if err != nil {
			return err
		}
		out.ClassId, out.ClassName, out.Editable, out.Rules, out.OwnLeftOut = g.classID, g.className, g.edit, g.rules, g.leftOut()
		all, err := readChores(ctx, tx, g)
		if err != nil {
			return err
		}
		for _, c := range all {
			if !c.archived {
				out.Chores = append(out.Chores, c.wire())
			}
		}
		weeks, err := schoolWeeks(ctx, tx, g.from, g.to.AddDate(0, 0, -1))
		if err != nil {
			return err
		}
		for _, w := range weeks {
			out.Weeks = append(out.Weeks, date(w))
		}
		out.Students, err = byWeeks(ctx, tx, g, weeks)
		return err
	})
}

// byWeeks are the children of a list with their assignments for school weeks.
func byWeeks(ctx context.Context, db command.Querier, g group, weeks []time.Time) ([]*corev1.ChoreStudent, error) {
	students := []*corev1.ChoreStudent{}
	for _, x := range g.shown() {
		students = append(students, &corev1.ChoreStudent{StudentId: x.ID, FirstName: x.FirstName, LastName: x.LastName, Parents: g.of(x.ID).Parents})
	}
	return students, assignments(ctx, db, students, weeks, g.from, g.args()...)
}

// assignments fills the students' assignments for school weeks from the day since on, of the chores of one list (where), with their checks, the count of nicht
// erledigt and how many of the weeks are school weeks.
func assignments(ctx context.Context, db command.Querier, students []*corev1.ChoreStudent, open []time.Time, since time.Time, list ...any) error {
	if len(students) == 0 {
		return nil
	}
	ids := make([]string, len(students))
	byID := map[string]*corev1.ChoreStudent{}
	for i, st := range students {
		ids[i] = st.StudentId
		byID[st.StudentId] = st
	}
	rows, err := db.Query(ctx, `
		SELECT a.assignment_id::text, a.student_id::text, ch.chore_id::text, ch.name, ch.note, ch.archived_at IS NOT NULL,
		       a.first_week, a.last_week,
		       coalesce(array_agg(k.week_start ORDER BY k.week_start) FILTER (WHERE k.week_start IS NOT NULL), '{}'),
		       coalesce(array_agg(k.done ORDER BY k.week_start) FILTER (WHERE k.week_start IS NOT NULL), '{}')
		FROM chore_assignments a JOIN chores ch USING (chore_id)
		LEFT JOIN chore_checks k USING (assignment_id)
		WHERE a.last_week >= $6::date - 6 AND a.student_id = ANY($5::uuid[]) AND `+where+`
		GROUP BY a.assignment_id, a.student_id, a.first_week, a.last_week, ch.chore_id, ch.name, ch.note, ch.archived_at
		ORDER BY a.first_week, ch.name, a.assignment_id`, append(slices.Clone(list), ids, since)...)
	if err != nil {
		return err
	}
	var a corev1.ChoreAssignment
	var student string
	var first, last time.Time
	var checked []time.Time
	var dones []bool
	_, err = pgx.ForEachRow(rows, []any{&a.Id, &student, &a.ChoreId, &a.ChoreName, &a.Note, &a.ChoreArchived, &first, &last, &checked, &dones}, func() error {
		out := &corev1.ChoreAssignment{Id: a.Id, ChoreId: a.ChoreId, ChoreName: a.ChoreName, Note: a.Note, ChoreArchived: a.ChoreArchived,
			FirstWeek: date(first), LastWeek: date(last)}
		for _, w := range open {
			if !w.Before(first) && !w.After(last) {
				out.Weeks++
			}
		}
		st := byID[student]
		for i, w := range checked {
			out.Checks = append(out.Checks, &corev1.ChoreCheck{WeekStart: date(w), Done: dones[i]})
			if !dones[i] {
				st.NotDone++
			}
		}
		st.Assignments = append(st.Assignments, out)
		return nil
	})
	return err
}

// ListFamilyChores returns the caller's own chores and those of her children (custody or academic view, not information only) where the level shows them to the
// guardians: in a list by the weeks those of the school year, by the epoch those of the epochs that are not over, and what is given for a day from today on.
// How often somebody had a chore and that one was skipped is in none of it.
func (s *Service) ListFamilyChores(ctx context.Context, _ *corev1.ListFamilyChoresRequest) (*corev1.ListFamilyChoresResponse, error) {
	p, err := command.Principal(ctx)
	if err != nil {
		return nil, err
	}
	out := &corev1.ListFamilyChoresResponse{}
	return out, s.run.Read(ctx, "reading the family's chores", func(tx pgx.Tx, now time.Time) error {
		today := command.ISO(command.Today(now))
		rows, err := tx.Query(ctx, `
			SELECT s.student_id::text, s.first_name, s.last_name, coalesce(s.user_id = $1::uuid, false),
			       pickup_restricted(s.student_id, $1::uuid, daterange($2::date, NULL)) FROM students s
			WHERE s.user_id = $1::uuid OR EXISTS (
				SELECT 1 FROM student_guardians sg JOIN guardians g USING (guardian_id)
				WHERE sg.student_id = s.student_id AND g.user_id = $1::uuid AND sg.valid_period @> $2::date
				  AND NOT sg.info_only AND (sg.custody OR sg.academic_view))
			ORDER BY s.first_name, s.last_name, s.student_id`, p.UserID, today)
		if err != nil {
			return err
		}
		type child struct {
			corev1.ChoreStudent
			own, kept bool
		}
		children, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (*child, error) {
			x := &child{}
			return x, r.Scan(&x.StudentId, &x.FirstName, &x.LastName, &x.own, &x.kept)
		})
		if err != nil || len(children) == 0 {
			return err
		}
		at, err := readSchool(ctx, tx, now)
		if err != nil {
			return err
		}
		for _, x := range children {
			i := slices.IndexFunc(at.here, func(y people.Pupil) bool { return y.ID == x.StudentId })
			if i < 0 {
				continue
			}
			g, ok, err := s.listOf(ctx, tx, at, at.here[i])
			if err != nil {
				return err
			}
			if !ok || !x.own && !g.of(x.StudentId).Parents {
				continue
			}
			st := &corev1.ChoreStudent{StudentId: x.StudentId, FirstName: x.FirstName, LastName: x.LastName}
			if g.rules.Period == weeks {
				open, err := schoolWeeks(ctx, tx, g.from, g.to.AddDate(0, 0, -1))
				if err != nil {
					return err
				}
				if err := assignments(ctx, tx, []*corev1.ChoreStudent{st}, open, g.from, g.args()...); err != nil {
					return err
				}
			} else if err := s.ahead(ctx, tx, at.today, g, st, !x.kept); err != nil {
				return err
			}
			out.Students = append(out.Students, st)
		}
		return nil
	})
}

// listOf is the list on which a child stands; ok is false between two school years.
func (s *Service) listOf(ctx context.Context, tx pgx.Tx, at school, x people.Pupil) (group, bool, error) {
	g := group{byLevel: at.rules, levels: map[string]string{x.ID: x.LevelID}}
	rows, err := tx.Query(ctx, `SELECT academic_year_id::text, lower(period), upper(period) FROM released_years WHERE period @> $1::date`, command.ISO(at.today))
	if err != nil {
		return g, false, err
	}
	var year string
	if _, err := pgx.ForEachRow(rows, []any{&year, &g.from, &g.to}, func() error { return nil }); err != nil || year == "" {
		return g, false, err
	}
	if g.rules = at.rules.of(x.LevelID).ChoreRules; g.rules.ByLevel {
		g.level, g.site = x.LevelID, x.SiteID
	} else {
		g.classID, g.yearID = x.ClassID, year
		g.rules, _ = at.ofClass(x.ClassID)
	}
	return g, true, nil
}

// ahead fills what a child has in the epochs that are not over and, with days, on the days from today on.
func (s *Service) ahead(ctx context.Context, tx pgx.Tx, today time.Time, g group, st *corev1.ChoreStudent, days bool) error {
	terms, err := s.epochs(ctx, tx, g)
	if err != nil {
		return err
	}
	wire := map[string]*corev1.ChoreTerm{}
	ids := []string{}
	for _, t := range terms {
		if g.rules.Period == epoch && !t.Last.Before(today) {
			ids = append(ids, t.ID)
			wire[t.ID] = wireTerm(t)
		}
	}
	rows, err := tx.Query(ctx, `
		SELECT a.assignment_id::text, ch.chore_id::text, ch.name, ch.note, ch.archived_at IS NOT NULL, coalesce(a.term_id::text, ''), a.day
		FROM chore_assignments a JOIN chores ch USING (chore_id)
		WHERE a.student_id = $5::uuid AND (a.term_id = ANY($6::uuid[]) OR $7 AND a.day >= $8::date) AND `+where+`
		ORDER BY a.day NULLS FIRST, ch.name, a.assignment_id`, g.args(st.StudentId, ids, days, today)...)
	if err != nil {
		return err
	}
	var a corev1.ChoreAssignment
	var term string
	var day *time.Time
	if _, err := pgx.ForEachRow(rows, []any{&a.Id, &a.ChoreId, &a.ChoreName, &a.Note, &a.ChoreArchived, &term, &day}, func() error {
		x := &corev1.ChoreAssignment{Id: a.Id, ChoreId: a.ChoreId, ChoreName: a.ChoreName, Note: a.Note, ChoreArchived: a.ChoreArchived, Term: wire[term]}
		if day != nil {
			x.Day = date(*day)
		}
		st.Assignments = append(st.Assignments, x)
		return nil
	}); err != nil {
		return err
	}
	slices.SortStableFunc(st.Assignments, func(a, b *corev1.ChoreAssignment) int {
		return local(a.GetTerm().GetFirstDay()).Compare(local(b.GetTerm().GetFirstDay()))
	})
	return nil
}

// InMenu reports whether somebody of a family has the chores in her menu: she, or a child of hers whose level shows them, has or had one this school year. What
// is given for a day says that the child is there, so whoever a pickup restriction keeps from her does not learn of it here either.
func InMenu(ctx context.Context, db people.Querier, now time.Time, userID string) (bool, error) {
	var has bool
	err := db.QueryRow(ctx, `
		WITH mine AS (
			SELECT s.student_id, coalesce(s.user_id = $1::uuid, false) AS own FROM students s
			WHERE s.user_id = $1::uuid OR EXISTS (
				SELECT 1 FROM student_guardians sg JOIN guardians g USING (guardian_id)
				WHERE sg.student_id = s.student_id AND g.user_id = $1::uuid AND sg.valid_period @> $2::date
				  AND NOT sg.info_only AND (sg.custody OR sg.academic_view)))
		SELECT EXISTS (
			SELECT 1 FROM mine m JOIN chore_assignments a USING (student_id) JOIN released_years y ON y.period @> $2::date AND a.created_at >= lower(y.period)
			WHERE a.chore_id IS NOT NULL
			  AND (m.own OR coalesce((SELECT parents FROM chore_rules WHERE level_id = student_level_id(m.student_id, $2::date, $2::date)), true))
			  AND (m.own OR a.day IS NULL OR NOT pickup_restricted(m.student_id, $1::uuid, daterange($2::date, NULL))))`, userID, command.ISO(command.Today(now))).Scan(&has)
	return has, err
}

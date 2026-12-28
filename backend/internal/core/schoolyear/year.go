package schoolyear

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
)

// The states of a child in a school year, as the SQL function year_enrolments names them.
const (
	Stays    = "STAYS"
	Finishes = "FINISHES"
	Enters   = "ENTERS"
	Goes     = "GOES" // by hand
)

// Year is a school year.
type Year struct {
	ID, Name    string
	First, Last time.Time
}

// InPreparation is the school year the school prepares; ok is false without one. It is for the readers of the preparation alone
// (REQ-CUST-GOV-062): whoever asks has checked that. Every other question about years reads the view released_years.
func InPreparation(ctx context.Context, db Querier) (y Year, ok bool, err error) {
	err = db.QueryRow(ctx, `
		SELECT academic_year_id::text, name, lower(period), upper(period) - 1 FROM academic_years
		WHERE NOT year_released(academic_year_id) ORDER BY lower(period) LIMIT 1`).Scan(&y.ID, &y.Name, &y.First, &y.Last)
	if errors.Is(err, pgx.ErrNoRows) {
		return Year{}, false, nil
	}
	if err != nil {
		return Year{}, false, fmt.Errorf("schoolyear: reading the year in preparation: %w", err)
	}
	return y, true, nil
}

// ByID is a school year by its ID and whether it is released; ok is false for none. It is for those who may know of a year in preparation: whoever asks
// has checked that.
func ByID(ctx context.Context, db Querier, id string) (y Year, released, ok bool, err error) {
	err = db.QueryRow(ctx, `SELECT academic_year_id::text, name, lower(period), upper(period) - 1, year_released(academic_year_id) FROM academic_years WHERE academic_year_id = $1::uuid`,
		id).Scan(&y.ID, &y.Name, &y.First, &y.Last, &released)
	if errors.Is(err, pgx.ErrNoRows) {
		return Year{}, false, false, nil
	}
	if err != nil {
		return Year{}, false, false, fmt.Errorf("schoolyear: reading a year: %w", err)
	}
	return y, released, true, nil
}

// Child is a child in a school year (year_enrolments): with the proposal while the year is in preparation, as she is enrolled afterwards.
type Child struct {
	StudentID, State string
	// FromClassID, FromGrade and FromLevelID are hers on the last day of the year before; "" and -1 for a child who enters.
	FromClassID, FromLevelID string
	FromGrade                int
	Grade                    int
	// ClassID is "" while the class is open, and for a child who finishes.
	ClassID, LevelID string
	LevelByHand      bool
	// OwnCoachID is a coach of her own; CoachID the one she has with it, else the class teacher; "" for none.
	OwnCoachID, CoachID string
	// CoachLost says why the coach of her own is gone: "EXIT", "ROLE", "LEVEL", or "".
	CoachLost string
	FirstDay  time.Time
	// NewGroup: nobody else of her class reached her grade when the year was created.
	NewGroup bool
	// ByHand says which of her fields stand by hand (HandGoes …); the Rule fields are what the proposal says for each.
	ByHand                                int
	RuleGoes                              bool
	RuleGrade                             int
	RuleClassID, RuleLevelID, RuleCoachID string
	// Version is that of her choice, 0 without one. Changed: the current year changed since the choice was made.
	Version int64
	Changed bool
}

// The fields that stand by hand (Child.ByHand).
const (
	HandGoes = 1 << iota
	HandGrade
	HandClass
	HandLevel
	HandCoach
)

// Present reports whether the child is in the year.
func (c Child) Present() bool { return c.State == Stays || c.State == Enters }

// Children are the children of a school year on a day, by student ID. In a year in preparation the day does not matter.
func Children(ctx context.Context, db Querier, yearID string, day time.Time) ([]Child, error) {
	rows, err := db.Query(ctx, `
		SELECT student_id::text, state, coalesce(from_class_id::text, ''), coalesce(from_level_id::text, ''), coalesce(from_grade, -1), grade,
		       coalesce(class_id::text, ''), coalesce(level_id::text, ''), level_by_hand, coalesce(own_coach::text, ''), coalesce(coach::text, ''),
		       coalesce(coach_lost, ''), first_day, new_group, by_hand, rule_goes, rule_grade, coalesce(rule_class_id::text, ''), coalesce(rule_level_id::text, ''),
		       coalesce(rule_coach::text, ''), version, changed
		FROM year_enrolments($1::uuid, $2::date) ORDER BY student_id`, yearID, day.Format(time.DateOnly))
	if err != nil {
		return nil, fmt.Errorf("schoolyear: reading the children of a year: %w", err)
	}
	out, err := pgx.CollectRows(rows, pgx.RowToStructByPos[Child])
	if err != nil {
		return nil, fmt.Errorf("schoolyear: reading the children of a year: %w", err)
	}
	return out, nil
}

// InGroup reports whether the child goes where the group of her class and grade goes; a grade by hand (she repeats or skips) makes no group.
func (c Child) InGroup() bool {
	return c.State == Stays && c.FromClassID != "" && (c.ByHand&HandGrade == 0 || c.Grade == c.RuleGrade)
}

// Student is a child of a year in preparation with the names a page shows.
type Student struct {
	Child
	FirstName, LastName string
	BirthDate           *time.Time
	// Today, at the end of the year before.
	FromClassName, FromLevelName, FromCoachID, FromCoachName string
	ClassName, LevelName, CoachName                          string
	RuleClassName, RuleLevelName, RuleCoachName              string
	Guardians                                                int
	// Who will be her guardian once she is enrolled (Entry.Guardian), "" for nobody named yet.
	GuardianName, GuardianEmail string
	// Hand is what stands by hand, also while she goes.
	Hand      Choice
	SetByName string
	SetAt     *time.Time
}

// Students are the children of a year in preparation with their names, by name; studentID "" for all of them.
func Students(ctx context.Context, db Querier, yearID, studentID string) ([]Student, error) {
	rows, err := db.Query(ctx, `
		SELECT y.student_id::text, y.state, coalesce(y.from_class_id::text, ''), coalesce(y.from_level_id::text, ''), coalesce(y.from_grade, -1), y.grade,
		       coalesce(y.class_id::text, ''), coalesce(y.level_id::text, ''), y.level_by_hand, coalesce(y.own_coach::text, ''), coalesce(y.coach::text, ''),
		       coalesce(y.coach_lost, ''), y.first_day, y.new_group, y.by_hand, y.rule_goes, y.rule_grade, coalesce(y.rule_class_id::text, ''),
		       coalesce(y.rule_level_id::text, ''), coalesce(y.rule_coach::text, ''), y.version, y.changed,
		       s.first_name, s.last_name, s.birth_date, coalesce(fc.name, ''), coalesce(fl.name, ''),
		       coalesce(fo.user_id::text, ''), coalesce(fo.first_name || ' ' || fo.last_name, ''),
		       coalesce(c.name, ''), coalesce(l.name, ''), coalesce(co.first_name || ' ' || co.last_name, ''),
		       coalesce(rc.name, ''), coalesce(rl.name, ''), coalesce(ru.first_name || ' ' || ru.last_name, ''),
		       (SELECT count(*) FROM student_guardians g WHERE g.student_id = y.student_id AND g.valid_period @> y.first_day)::int,
		       coalesce(en.guardian_first_name || ' ' || en.guardian_last_name, ''), coalesce(en.guardian_email, ''),
		       coalesce(sb.first_name || ' ' || sb.last_name, ''), h.set_at,
		       h.grade::integer, CASE WHEN h.class_set THEN coalesce(h.class_id::text, '') END, h.level_id::text, CASE WHEN h.coach_set THEN coalesce(h.coach_user_id::text, '') END
		FROM year_enrolments($1::uuid, year_base_day($1::uuid)) y JOIN students s USING (student_id)
		LEFT JOIN classes fc ON fc.class_id = y.from_class_id LEFT JOIN school_levels fl ON fl.level_id = y.from_level_id
		LEFT JOIN users fo ON fo.user_id = (SELECT coalesce(e.coach_user_id, fc.class_teacher_user_id) FROM student_enrollments e
		                                    WHERE e.student_id = y.student_id AND e.active_period @> year_base_day($1::uuid))
		LEFT JOIN classes c ON c.class_id = y.class_id LEFT JOIN school_levels l ON l.level_id = y.level_id LEFT JOIN users co ON co.user_id = y.coach
		LEFT JOIN classes rc ON rc.class_id = y.rule_class_id LEFT JOIN school_levels rl ON rl.level_id = y.rule_level_id LEFT JOIN users ru ON ru.user_id = y.rule_coach
		LEFT JOIN year_student_choices h ON h.academic_year_id = $1::uuid AND h.student_id = y.student_id LEFT JOIN users sb ON sb.user_id = h.set_by
		LEFT JOIN student_entries en ON en.student_id = y.student_id
		WHERE nullif($2, '')::uuid IS NULL OR y.student_id = nullif($2, '')::uuid
		ORDER BY s.last_name COLLATE "und-x-icu", s.first_name COLLATE "und-x-icu", y.student_id`, yearID, studentID)
	if err != nil {
		return nil, fmt.Errorf("schoolyear: reading the children: %w", err)
	}
	out, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (s Student, err error) {
		c := &s.Child
		err = r.Scan(&c.StudentID, &c.State, &c.FromClassID, &c.FromLevelID, &c.FromGrade, &c.Grade, &c.ClassID, &c.LevelID, &c.LevelByHand, &c.OwnCoachID, &c.CoachID,
			&c.CoachLost, &c.FirstDay, &c.NewGroup, &c.ByHand, &c.RuleGoes, &c.RuleGrade, &c.RuleClassID, &c.RuleLevelID, &c.RuleCoachID, &c.Version, &c.Changed,
			&s.FirstName, &s.LastName, &s.BirthDate, &s.FromClassName, &s.FromLevelName, &s.FromCoachID, &s.FromCoachName, &s.ClassName, &s.LevelName, &s.CoachName,
			&s.RuleClassName, &s.RuleLevelName, &s.RuleCoachName, &s.Guardians, &s.GuardianName, &s.GuardianEmail, &s.SetByName, &s.SetAt,
			&s.Hand.Grade, &s.Hand.ClassID, &s.Hand.LevelID, &s.Hand.CoachID)
		return s, err
	})
	if err != nil {
		return nil, fmt.Errorf("schoolyear: reading the children: %w", err)
	}
	return out, nil
}

// Class is a class of a school year.
type Class struct {
	ID, Name, SiteID, TeacherID, TeacherName string
	// Places is how many children it should have at most, 0 when nobody said.
	Places int
}

// Classes are the active classes of a school year, by name.
func Classes(ctx context.Context, db Querier, yearID string) ([]Class, error) {
	rows, err := db.Query(ctx, `
		SELECT c.class_id::text, c.name, coalesce(c.site_id::text, ''), coalesce(c.class_teacher_user_id::text, ''), coalesce(t.first_name || ' ' || t.last_name, ''), coalesce(c.places, 0)::int
		FROM classes c LEFT JOIN users t ON t.user_id = c.class_teacher_user_id
		WHERE c.academic_year_id = $1::uuid AND c.archived_at IS NULL ORDER BY c.name COLLATE "und-x-icu", c.class_id`, yearID)
	if err != nil {
		return nil, fmt.Errorf("schoolyear: reading the classes of a year: %w", err)
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[Class])
}

// Group is the children of one class who reach the same grade.
type Group struct {
	FromClassID, FromClassName string
	Grade                      int
	// ToClassID is where they go, "" while that is open.
	ToClassID, ToClassName string
	// New: the group came up after the year was created, and nobody has confirmed where it goes.
	New bool
	// RuleDiffers: the rule would send them to RuleClassName now ("" for open), not where it did then.
	RuleDiffers   bool
	RuleClassName string
	// Version is that of the answer, 0 for a new group.
	Version int64
}

// Groups are the groups of the children given, in the order of their classes' names and their grades.
func Groups(ctx context.Context, db Querier, yearID string, children []Child) ([]Group, error) {
	var classes []string
	var grades []int32
	seen := map[string]bool{}
	for _, c := range children {
		if group := fmt.Sprint(c.FromClassID, c.Grade); c.InGroup() && !seen[group] {
			seen[group] = true
			classes, grades = append(classes, c.FromClassID), append(grades, int32(c.Grade))
		}
	}
	rows, err := db.Query(ctx, `
		-- Where the rule sends a group is worked out once for each.
		WITH g AS MATERIALIZED (SELECT x.class_id, x.grade, proposed_class($1::uuid, x.class_id, x.grade) AS now FROM unnest($2::uuid[], $3::int[]) x (class_id, grade))
		SELECT f.class_id::text, f.name, g.grade, coalesce(t.class_id::text, ''), coalesce(t.name, ''), m.from_class_id IS NULL OR m.arose AND m.set_at IS NULL,
		       m.from_class_id IS NOT NULL AND g.now IS DISTINCT FROM m.proposed_class_id, coalesce(n.name, ''), coalesce(m.row_version, 0)
		FROM g JOIN classes f ON f.class_id = g.class_id
		LEFT JOIN year_class_moves m ON m.academic_year_id = $1::uuid AND m.from_class_id = g.class_id AND m.new_grade = g.grade
		LEFT JOIN classes t ON t.class_id = CASE WHEN m.from_class_id IS NULL THEN g.now ELSE m.to_class_id END
		LEFT JOIN classes n ON n.class_id = g.now
		ORDER BY f.name COLLATE "und-x-icu", f.class_id, g.grade`, yearID, classes, grades)
	if err != nil {
		return nil, fmt.Errorf("schoolyear: reading the groups of a year: %w", err)
	}
	out, err := pgx.CollectRows(rows, pgx.RowToStructByPos[Group])
	if err != nil {
		return nil, fmt.Errorf("schoolyear: reading the groups of a year: %w", err)
	}
	return out, nil
}

// Known is a school year and whether it is released.
type Known struct {
	Year
	Released bool
}

// All are the school years, the latest first, also one in preparation: for the office alone, whoever asks has checked that.
func All(ctx context.Context, db Querier) ([]Known, error) {
	rows, err := db.Query(ctx, `SELECT academic_year_id::text, name, lower(period), upper(period) - 1, year_released(academic_year_id) FROM academic_years ORDER BY lower(period) DESC`)
	if err != nil {
		return nil, fmt.Errorf("schoolyear: listing the years: %w", err)
	}
	years, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (y Known, err error) {
		return y, r.Scan(&y.ID, &y.Name, &y.First, &y.Last, &y.Released)
	})
	if err != nil {
		return nil, fmt.Errorf("schoolyear: listing the years: %w", err)
	}
	return years, nil
}

package offerings

import (
	"context"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/helios57/schulkern/backend/internal/core/settings"
	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
	"github.com/helios57/schulkern/backend/internal/i18n"
)

// The priority of grades at a limited offering (*Vortritt*, wish #441; REQ-CUST-ACAD-090; UJ-02.S116, S117, E108; ADR-27): an offering has
// a rule of its own or follows the school's default, and the SQL function offering_priority_grades is the one answer to who has priority.
// A draw keeps the grades it ran with (draw_runs.priority_grades), so no later change touches it or its waitlist.

var errPriority = status.Error(codes.InvalidArgument, "priority")

// PriorityGrades are the grades of a rule as they are stored, ascending and without doubles; INVALID_ARGUMENT "priority" for a rule that is
// not one of allowed, grades it does not take or none where it needs some.
func PriorityGrades(in *epochsv1.PlacePriority, allowed ...epochsv1.PriorityRule) ([]int32, error) {
	grades := slices.Compact(slices.Sorted(slices.Values(in.GetGrades())))
	chosen := in.GetRule() == epochsv1.PriorityRule_PRIORITY_RULE_GRADES
	if !slices.Contains(allowed, in.GetRule()) || chosen != (len(grades) > 0) ||
		slices.ContainsFunc(grades, func(g int32) bool { return g < 0 || g > 12 }) {
		return nil, errPriority
	}
	return grades, nil
}

// ownPriority is the rule a form sends as module_offerings.priority_grades holds it: nil for the school's default, empty for nobody.
func ownPriority(in *epochsv1.PlacePriority) ([]int32, error) {
	grades, err := PriorityGrades(in, epochsv1.PriorityRule_PRIORITY_RULE_SCHOOL, epochsv1.PriorityRule_PRIORITY_RULE_NONE, epochsv1.PriorityRule_PRIORITY_RULE_GRADES)
	switch {
	case err != nil || in.GetRule() == epochsv1.PriorityRule_PRIORITY_RULE_SCHOOL:
		return nil, err
	case grades == nil:
		return []int32{}, nil
	}
	return grades, nil
}

// setPriority writes the rule the form sends when it is another one, on every offering of a whole-year series, which has one draw. It
// returns the other offerings it wrote. FAILED_PRECONDITION "drawn" once the draw ran.
func setPriority(ctx context.Context, tx pgx.Tx, now time.Time, o *epochsv1.Offering, in *epochsv1.PlacePriority) ([]string, error) {
	grades, err := ownPriority(in)
	if err != nil {
		return nil, err
	}
	was := o.Fields.Priority
	if was.GetRule() == in.GetRule() && slices.Equal(was.GetGrades(), grades) {
		return nil, nil
	}
	if o.PriorityFixed {
		return nil, status.Error(codes.FailedPrecondition, "drawn")
	}
	series := ""
	if o.Series.GetWholeYear() {
		series = o.Series.Id
	}
	rows, err := tx.Query(ctx, `
		UPDATE module_offerings SET priority_grades = $2::smallint[], updated_at = $3, row_version = row_version + 1
		WHERE offering_id = $1::uuid OR series_id = $4::uuid RETURNING offering_id::text`, o.Id, grades, now, nullUUID(series))
	if err != nil {
		return nil, err
	}
	ids, err := pgx.CollectRows(rows, pgx.RowTo[string])
	return slices.DeleteFunc(ids, func(id string) bool { return id == o.Id }), err
}

// gradesText is the list of grades as the audit trail and the notices keep it: "10,11".
func gradesText(grades []int32) string {
	out := make([]string, len(grades))
	for i, g := range grades {
		out[i] = strconv.Itoa(int(g))
	}
	return strings.Join(out, ",")
}

// GradeSubjects is the list of grades as a notice keeps it, with the school's own labels of today: "10,11:Abschlussklasse" (a comma in a
// label is written as a blank).
func GradeSubjects(ctx context.Context, db querier, grades []int32) (string, error) {
	labels, err := settings.ReadGradeLabels(ctx, db)
	if err != nil {
		return "", err
	}
	out := make([]string, len(grades))
	for i, g := range grades {
		out[i] = strconv.Itoa(int(g))
		for _, l := range labels {
			if l.Grade == int(g) {
				out[i] += ":" + strings.ReplaceAll(l.Label, ",", " ")
			}
		}
	}
	return strings.Join(out, ","), nil
}

// GradeNames is a list of GradeSubjects in the reader's language: "10H, 11H".
func GradeNames(l i18n.Locale, subjects string) string {
	list := strings.Split(subjects, ",")
	for i, s := range list {
		list[i] = gradeName(l, s)
	}
	return strings.Join(list, ", ")
}

// gradeName is one grade of GradeSubjects: the school's own label, else the built-in name.
func gradeName(l i18n.Locale, subject string) string {
	num, own, _ := strings.Cut(subject, ":")
	if own != "" {
		return own
	}
	g, _ := strconv.Atoi(num)
	n := map[string]string{"n": strconv.Itoa(g - 2)}
	switch {
	case g == 0:
		return i18n.T(l, i18n.GradeNamePlaygroup, nil)
	case g <= 2:
		return i18n.T(l, i18n.GradeNameKindergarten, nil)
	case g <= 8:
		return i18n.T(l, i18n.GradeNamePrimary, n)
	case g <= 11:
		return i18n.T(l, i18n.GradeNameOS, n)
	}
	return i18n.T(l, i18n.GradeNameTenth, nil)
}

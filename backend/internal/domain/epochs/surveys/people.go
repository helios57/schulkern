package surveys

import (
	"context"
	"errors"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/helios57/schulkern/backend/internal/core/people"
	"github.com/helios57/schulkern/backend/internal/core/session"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/catalog"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/modules"
	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
)

// Who is asked and who answers for whom (UJ-19.S14, S15, E13).

// ratedSQL is the condition that an enrolment en in an offering o of a module m is rated in the survey of the epoch: confirmed, no
// trial, released, and neither study time nor a self module.
const ratedSQL = `(en.status = 'CONFIRMED' AND NOT en.trial AND o.status = 'RELEASED' AND ` + modules.LivedKind + ` NOT IN ('STUDY_TIME', 'SELF'))`

// askedStudent is a student the survey asks, or who has answered it.
type askedStudent struct {
	id string
	// login is her own account when she can sign in, else empty.
	login    string
	answered bool
	// coach is, in a survey about the coaches, the one she answers or answered about.
	coach string
}

// day is the day that decides who is at the school: today, but never after the survey or the epoch: a child who leaves in the summer is
// still asked about the epoch she was in.
func (v survey) day(today time.Time) time.Time { return earliest(today, v.closes, v.epochLast) }

// asked are the students of a survey, by ID: those it asks today and those who have answered. A student without a login is asked only
// when guardians answer, one with a login when students or guardians do.
func asked(ctx context.Context, db catalog.DB, v survey, set *epochsv1.SurveySettings, today time.Time) ([]askedStudent, error) {
	who := `
		    SELECT DISTINCT pl.student_id, NULL::uuid AS coach FROM enrolments en JOIN epoch_plans pl ON pl.plan_id = en.plan_id
		    JOIN module_offerings o ON o.offering_id = en.offering_id JOIN modules m ON m.module_id = o.module_id
		    WHERE o.epoch_id = $2::uuid AND ` + ratedSQL + `
		      AND EXISTS (SELECT 1 FROM student_enrollments se WHERE se.student_id = pl.student_id AND se.active_period @> $3::date)`
	if v.kind == kindCoach {
		who = `SELECT x.student_id, x.coach FROM (
		        SELECT st.student_id, ` + catalog.CoachSQL("st.student_id", "$3::date") + ` AS coach FROM students st WHERE $2::uuid IS NOT NULL) x
		    WHERE x.coach IS NOT NULL`
	}
	rows, err := db.Query(ctx, `
		WITH who AS (`+who+`)
		SELECT st.student_id::text, coalesce(u.user_id::text, ''), p.student_id IS NOT NULL, coalesce(p.coach_user_id::text, who.coach::text, '')
		FROM students st LEFT JOIN users u ON u.user_id = st.user_id AND u.status = 'ACTIVE'
		LEFT JOIN who ON who.student_id = st.student_id
		LEFT JOIN survey_participation p ON p.survey_id = $1::uuid AND p.student_id = st.student_id
		WHERE p.student_id IS NOT NULL OR (who.student_id IS NOT NULL AND ($4::boolean OR ($5::boolean AND u.user_id IS NOT NULL)))
		ORDER BY st.student_id`, v.id, v.epochID, dateText(v.day(today)), set.GetGuardians(), set.GetStudents())
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (x askedStudent, err error) {
		err = r.Scan(&x.id, &x.login, &x.answered, &x.coach)
		return x, err
	})
}

func countAnswered(list []askedStudent) (n int) {
	for _, x := range list {
		if x.answered {
			n++
		}
	}
	return n
}

// guardiansOf are the accounts of the guardians who answer for each student: custody or the academic view, not information only.
func guardiansOf(ctx context.Context, db catalog.DB, today time.Time, students []string) (map[string][]string, error) {
	rows, err := db.Query(ctx, `
		SELECT sg.student_id::text, g.user_id::text FROM student_guardians sg JOIN guardians g ON g.guardian_id = sg.guardian_id
		WHERE sg.student_id = ANY($1::uuid[]) AND sg.valid_period @> $2::date AND (sg.custody OR sg.academic_view) AND NOT sg.info_only
		  AND g.user_id IS NOT NULL
		ORDER BY 1, 2`, students, dateText(today))
	if err != nil {
		return nil, err
	}
	out := map[string][]string{}
	var student, user string
	_, err = pgx.ForEachRow(rows, []any{&student, &user}, func() error {
		out[student] = append(out[student], user)
		return nil
	})
	return out, err
}

// accountsOf are the accounts that answer for the students, each once, in a fixed order: a student who answers herself, else her guardians.
func accountsOf(ctx context.Context, db catalog.DB, set *epochsv1.SurveySettings, today time.Time, list []askedStudent) ([]string, error) {
	var out, children []string
	for _, x := range list {
		if set.GetStudents() && x.login != "" {
			out = append(out, x.login)
		} else {
			children = append(children, x.id)
		}
	}
	guardians, err := guardiansOf(ctx, db, today, children)
	if err != nil {
		return nil, err
	}
	for _, users := range guardians {
		out = append(out, users...)
	}
	slices.Sort(out)
	return slices.Compact(out), nil
}

// able are those of the asked students for whom somebody can answer: the student herself, or a guardian with an active account. How many they are
// is what says whether an answer can be recognised.
func able(ctx context.Context, db catalog.DB, set *epochsv1.SurveySettings, today time.Time, list []askedStudent) ([]askedStudent, error) {
	accounts, err := db.Query(ctx, `
		SELECT DISTINCT sg.student_id::text FROM student_guardians sg JOIN guardians g ON g.guardian_id = sg.guardian_id JOIN users u ON u.user_id = g.user_id
		WHERE sg.valid_period @> $1::date AND (sg.custody OR sg.academic_view) AND NOT sg.info_only AND u.status = 'ACTIVE'`, dateText(today))
	if err != nil {
		return nil, err
	}
	guarded, err := pgx.CollectRows(accounts, pgx.RowTo[string])
	if err != nil {
		return nil, err
	}
	var out []askedStudent
	for _, x := range list {
		if x.answered || set.GetStudents() && x.login != "" || slices.Contains(guarded, x.id) {
			out = append(out, x)
		}
	}
	return out, nil
}

// person is a student the caller may answer for.
type person struct {
	id string
	// name is the first name of a child, empty for the caller herself.
	name string
}

// answersFor are the students the caller answers for: herself with a login of her own, and as a guardian the children who do not answer
// themselves.
func answersFor(ctx context.Context, db catalog.DB, p session.Principal, set *epochsv1.SurveySettings, today time.Time) ([]person, error) {
	var out []person
	if set.GetStudents() {
		var own string
		err := db.QueryRow(ctx, `SELECT student_id::text FROM students WHERE user_id = $1::uuid`, p.UserID).Scan(&own)
		if err == nil {
			out = append(out, person{id: own})
		} else if !errors.Is(err, pgx.ErrNoRows) {
			return nil, err
		}
	}
	if !set.GetGuardians() {
		return out, nil
	}
	rel, err := people.GuardianRelations(ctx, db, today, p.UserID)
	if err != nil {
		return nil, err
	}
	var children []string
	for id := range rel.Guardian {
		if rel.ActsFor(id) {
			children = append(children, id)
		}
	}
	rows, err := db.Query(ctx, `
		SELECT st.student_id::text, st.first_name FROM students st LEFT JOIN users u ON u.user_id = st.user_id AND u.status = 'ACTIVE'
		WHERE st.student_id = ANY($1::uuid[]) AND NOT ($2::boolean AND u.user_id IS NOT NULL)
		ORDER BY st.first_name COLLATE "und-x-icu", st.student_id`, children, set.GetStudents())
	if err != nil {
		return nil, err
	}
	kids, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (x person, err error) { err = r.Scan(&x.id, &x.name); return x, err })
	return append(out, kids...), err
}

// answerer is the student of a request when the caller answers for her: the named one, or the caller herself for "".
func answerer(ctx context.Context, db catalog.DB, p session.Principal, set *epochsv1.SurveySettings, today time.Time, student string) (person, error) {
	list, err := answersFor(ctx, db, p, set, today)
	if err != nil {
		return person{}, err
	}
	for _, x := range list {
		if x.id == student || student == "" && x.name == "" {
			return x, nil
		}
	}
	return person{}, status.Error(codes.PermissionDenied, "student")
}

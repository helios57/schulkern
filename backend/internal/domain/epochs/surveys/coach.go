package surveys

import (
	"context"

	"github.com/jackc/pgx/v5"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/helios57/schulkern/backend/internal/domain/epochs/catalog"
	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
)

// The survey about the coaches (slice 2H.2; REQ-CUST-ACAD-033; UJ-19.S17, S18, E18, E35): every student who has a coach answers the
// statements of the school about her coach of the day; the coach reads her own result after closing, the school admin every one.

// kindCoach is the stored kind; its answers are the ratings of the statements in their order.
const kindCoach = "COACH"

// MaxStatements is the most statements a survey has.
const MaxStatements = 8

// coachName is the first and last name of an account.
func coachName(ctx context.Context, db catalog.DB, id string) (name string, err error) {
	err = db.QueryRow(ctx, `SELECT first_name || ' ' || last_name FROM users WHERE user_id = $1::uuid`, id).Scan(&name)
	return name, err
}

// coachForm fills the form of a student with her coach, and with how few can answer about the coach when they are fewer than five.
func coachForm(ctx context.Context, db catalog.DB, can []askedStudent, x askedStudent, out *epochsv1.GetSurveyFormResponse) (err error) {
	group := 0
	for _, a := range can {
		if a.coach == x.coach {
			group++
		}
	}
	if group < smallGroup {
		out.SmallGroup = int32(group)
	}
	out.CoachUserId = x.coach
	out.CoachName, err = coachName(ctx, db, x.coach)
	return err
}

// checkStatements refuses ratings that do not fit the survey's statements or another coach than the one the student has today: the form was
// opened before her coach changed.
func checkStatements(v survey, coach string, given []answer) error {
	if len(given) != 1 || given[0].coach != coach {
		return failed("coach")
	}
	if len(given[0].ratings) != len(v.form.GetQuestions().GetStatements()) {
		return invalid("rating")
	}
	return nil
}

// coachResults are the results per coach the caller may read, by name: every coach for the school admin, her own for a teacher. A named coach
// who is somebody else is PERMISSION_DENIED for a teacher.
func coachResults(ctx context.Context, db catalog.DB, v survey, user string, admin bool, only string) ([]*epochsv1.CoachResult, error) {
	if only != "" && only != user && !admin {
		return nil, status.Error(codes.PermissionDenied, "coach")
	}
	rows, err := db.Query(ctx, `
		SELECT u.user_id::text, u.first_name || ' ' || u.last_name, n.asked, n.answered
		FROM survey_counts n JOIN users u ON u.user_id = n.coach_user_id
		WHERE n.survey_id = $1::uuid AND ($2::boolean OR u.user_id = $3::uuid) AND ($4 = '' OR u.user_id::text = $4)
		ORDER BY u.last_name COLLATE "und-x-icu", u.first_name COLLATE "und-x-icu", u.user_id`, v.id, admin, user, only)
	if err != nil {
		return nil, err
	}
	out, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (*epochsv1.CoachResult, error) {
		x := &epochsv1.CoachResult{}
		return x, r.Scan(&x.CoachUserId, &x.CoachName, &x.Asked, &x.Answered)
	})
	if err != nil {
		return nil, err
	}
	if only != "" && len(out) == 0 {
		return nil, status.Error(codes.NotFound, "coach")
	}
	byID, ids := map[string]*epochsv1.CoachResult{}, make([]string, len(out))
	for i, r := range out {
		byID[r.CoachUserId], ids[i] = r, r.CoachUserId
	}
	var id string
	// The ratings of a statement are summed; which of them came from one form is not told.
	counts := map[string][][]int32{}
	for _, r := range out {
		counts[r.CoachUserId] = make([][]int32, len(v.form.GetQuestions().GetStatements()))
		for i := range counts[r.CoachUserId] {
			counts[r.CoachUserId][i] = make([]int32, 5)
		}
	}
	if rows, err = db.Query(ctx, `SELECT coach_user_id::text, ratings, comment <> '' FROM survey_answers WHERE survey_id = $1::uuid AND coach_user_id = ANY($2::uuid[])`,
		v.id, ids); err != nil {
		return nil, err
	}
	var ratings []int16
	var commented bool
	if _, err := pgx.ForEachRow(rows, []any{&id, &ratings, &commented}, func() error {
		for i, n := range ratings {
			if i < len(counts[id]) {
				counts[id][i][n-1]++
			}
		}
		if commented {
			byID[id].Comments++
		}
		return nil
	}); err != nil {
		return nil, err
	}
	for _, r := range out {
		for _, c := range counts[r.CoachUserId] {
			r.Scores = append(r.Scores, scoreOf(c))
		}
	}
	return out, nil
}

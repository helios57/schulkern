package surveys

import (
	"context"
	"slices"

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

// coachForm fills the form of a student with her coach, and with how few are asked about the coach when they are fewer than five.
func coachForm(ctx context.Context, db catalog.DB, list []askedStudent, x askedStudent, out *epochsv1.GetSurveyFormResponse) (err error) {
	group := 0
	for _, a := range list {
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
func coachResults(ctx context.Context, db catalog.DB, v survey, list []askedStudent, user string, admin bool, only string) ([]*epochsv1.CoachResult, error) {
	if only != "" && only != user && !admin {
		return nil, status.Error(codes.PermissionDenied, "coach")
	}
	byID := map[string]*epochsv1.CoachResult{}
	var ids []string
	for _, a := range list {
		if a.coach == "" || !admin && a.coach != user || only != "" && a.coach != only {
			continue
		}
		r := byID[a.coach]
		if r == nil {
			r = &epochsv1.CoachResult{CoachUserId: a.coach}
			byID[a.coach], ids = r, append(ids, a.coach)
		}
		r.Asked++
		if a.answered {
			r.Answered++
		}
	}
	if only != "" && len(ids) == 0 {
		return nil, status.Error(codes.NotFound, "coach")
	}
	rows, err := db.Query(ctx, `SELECT user_id::text, first_name || ' ' || last_name FROM users WHERE user_id = ANY($1::uuid[])
		ORDER BY last_name COLLATE "und-x-icu", first_name COLLATE "und-x-icu", user_id`, ids)
	if err != nil {
		return nil, err
	}
	out := make([]*epochsv1.CoachResult, 0, len(ids))
	var id, text string
	if _, err := pgx.ForEachRow(rows, []any{&id, &text}, func() error {
		byID[id].CoachName = text
		out = append(out, byID[id])
		return nil
	}); err != nil {
		return nil, err
	}
	// The ratings of a statement are summed; which of them came from one form is not told.
	counts := map[string][][]int32{}
	for _, r := range out {
		counts[r.CoachUserId] = make([][]int32, len(v.form.GetQuestions().GetStatements()))
		for i := range counts[r.CoachUserId] {
			counts[r.CoachUserId][i] = make([]int32, 5)
		}
	}
	if rows, err = db.Query(ctx, `SELECT coach_user_id::text, ratings, comment FROM survey_answers WHERE survey_id = $1::uuid AND coach_user_id = ANY($2::uuid[]) ORDER BY random()`,
		v.id, ids); err != nil {
		return nil, err
	}
	var ratings []int16
	if _, err := pgx.ForEachRow(rows, []any{&id, &ratings, &text}, func() error {
		for i, n := range ratings {
			if i < len(counts[id]) {
				counts[id][i][n-1]++
			}
		}
		if text != "" {
			byID[id].Comments = append(byID[id].Comments, text)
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
	return slices.Clip(out), nil
}

package surveys

import (
	"context"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"

	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/events"
	"github.com/helios57/schulkern/backend/internal/core/session"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/catalog"
	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
)

// MaxComment is the longest comment, in characters.
const MaxComment = 500

// smallGroup is the number of students from which on an answer about an offering says little about who gave it; below it the form
// says how few they are.
const smallGroup = 5

// ListMySurveys lists the open surveys of the caller. See the contract in surveys.proto.
func (s *Service) ListMySurveys(ctx context.Context, _ *epochsv1.ListMySurveysRequest) (*epochsv1.ListMySurveysResponse, error) {
	p, err := caller(ctx, authz.ActionSurveyAnswer)
	if err != nil {
		return nil, err
	}
	out, err := s.mine(ctx, p)
	if err != nil {
		return nil, s.done("listing the surveys of a person", err)
	}
	return out, nil
}

func (s *Service) mine(ctx context.Context, p session.Principal) (*epochsv1.ListMySurveysResponse, error) {
	today := catalog.Day(s.clock.Now())
	found, err := querySurveys(ctx, s.pool, `WHERE s.opened_at IS NOT NULL AND s.closed_at IS NULL AND s.closes_on >= $1 ORDER BY s.closes_on, s.kind DESC, s.survey_id`, dateText(today))
	if err != nil {
		return nil, err
	}
	out := &epochsv1.ListMySurveysResponse{}
	for _, v := range found {
		who, err := answersFor(ctx, s.pool, p, v.form, today)
		if err != nil {
			return nil, err
		}
		if len(who) == 0 {
			continue
		}
		list, err := asked(ctx, s.pool, v, v.form, today)
		if err != nil {
			return nil, err
		}
		for _, x := range who {
			if i := slices.IndexFunc(list, func(a askedStudent) bool { return a.id == x.id }); i >= 0 {
				out.Surveys = append(out.Surveys, mySurvey(v, x, list[i].answered))
			}
		}
	}
	return out, nil
}

func mySurvey(v survey, x person, answered bool) *epochsv1.MySurvey {
	return &epochsv1.MySurvey{SurveyId: v.id, Kind: v.kindProto(), EpochNumber: int32(v.number), ClosesOn: localDate(v.closes),
		StudentId: x.id, StudentName: x.name, Answered: answered}
}

// opened checks that the survey takes answers on the day and that the caller answers for the student.
func opened(ctx context.Context, db catalog.DB, p session.Principal, v survey, student string, today time.Time) (person, error) {
	if !v.opened {
		return person{}, failed(map[bool]string{true: "closed", false: "not_open"}[v.closed])
	}
	x, err := answerer(ctx, db, p, v.form, today, student)
	if err == nil && !v.open(today) {
		err = failed("closed")
	}
	return x, err
}

// rated are the offerings a student rates, by title, each with how few of `can` (the students somebody can answer for) rate it when they are
// fewer than five.
func rated(ctx context.Context, db catalog.DB, v survey, student string, can []askedStudent) ([]*epochsv1.SurveyFormOffering, error) {
	ids := make([]string, len(can))
	for i, x := range can {
		ids[i] = x.id
	}
	rows, err := db.Query(ctx, `
		SELECT o.offering_id::text, `+titleSQL+`, `+teachersSQL+`,
		       (SELECT count(DISTINCT pl2.student_id)::integer FROM enrolments en2 JOIN epoch_plans pl2 ON pl2.plan_id = en2.plan_id
		        WHERE en2.offering_id = o.offering_id AND en2.status = 'CONFIRMED' AND NOT en2.trial
		          AND pl2.student_id = ANY($3::uuid[]))
		FROM enrolments en JOIN epoch_plans pl ON pl.plan_id = en.plan_id
		JOIN module_offerings o ON o.offering_id = en.offering_id JOIN modules m ON m.module_id = o.module_id
		WHERE o.epoch_id = $1::uuid AND pl.student_id = $2::uuid AND `+ratedSQL+`
		ORDER BY `+titleSQL+` COLLATE "und-x-icu", o.offering_id`, v.epochID, student, ids)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (*epochsv1.SurveyFormOffering, error) {
		x := &epochsv1.SurveyFormOffering{}
		if err := r.Scan(&x.OfferingId, &x.Title, &x.TeacherNames, &x.SmallGroup); err != nil {
			return nil, err
		}
		if x.SmallGroup >= smallGroup {
			x.SmallGroup = 0
		}
		return x, nil
	})
}

// titleSQL and teachersSQL are the title of an offering o of a module m with its group, and the names of its teachers.
const (
	titleSQL    = `(m.title || coalesce(' · ' || o.group_label, ''))`
	teachersSQL = `ARRAY(SELECT u.first_name || ' ' || u.last_name FROM module_offering_teachers t JOIN users u ON u.user_id = t.user_id
		WHERE t.offering_id = o.offering_id ORDER BY u.last_name COLLATE "und-x-icu", u.first_name, u.user_id)`
)

// GetSurveyForm reads the form of one student. See the contract in surveys.proto.
func (s *Service) GetSurveyForm(ctx context.Context, req *epochsv1.GetSurveyFormRequest) (*epochsv1.GetSurveyFormResponse, error) {
	p, err := caller(ctx, authz.ActionSurveyAnswer)
	if err != nil {
		return nil, err
	}
	if req.GetStudentId() != "" && !isUUID(req.GetStudentId()) {
		return nil, invalid("student_id")
	}
	out, err := s.form(ctx, p, req)
	if err != nil {
		return nil, s.done("reading the form of a survey", err)
	}
	return out, nil
}

func (s *Service) form(ctx context.Context, p session.Principal, req *epochsv1.GetSurveyFormRequest) (*epochsv1.GetSurveyFormResponse, error) {
	v, err := find(ctx, s.pool, req.GetSurveyId(), false)
	if err != nil {
		return nil, err
	}
	today := catalog.Day(s.clock.Now())
	x, err := opened(ctx, s.pool, p, v, req.GetStudentId(), today)
	if err != nil {
		return nil, err
	}
	var answered bool
	if err := s.pool.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM survey_participation WHERE survey_id = $1::uuid AND student_id = $2::uuid)`, v.id, x.id).Scan(&answered); err != nil {
		return nil, err
	}
	out := &epochsv1.GetSurveyFormResponse{Survey: mySurvey(v, x, answered), Questions: v.form.GetQuestions(), SchoolSeesWho: v.form.GetShowMissing()}
	if answered {
		return out, nil // there is nothing more to show: the answers cannot be read back
	}
	list, err := asked(ctx, s.pool, v, v.form, today)
	if err != nil {
		return nil, err
	}
	can, err := able(ctx, s.pool, v.form, today, list)
	if err != nil {
		return nil, err
	}
	if v.kind == kindCoach {
		i := slices.IndexFunc(list, func(a askedStudent) bool { return a.id == x.id })
		if i < 0 {
			return nil, failed("not_asked")
		}
		return out, coachForm(ctx, s.pool, can, list[i], out)
	}
	if out.Offerings, err = rated(ctx, s.pool, v, x.id, can); err == nil && len(out.Offerings) == 0 {
		err = failed("not_asked")
	}
	return out, err
}

// answer is one row of survey_answers to be written.
type answer struct {
	subject  string
	offering any // an ID or nil
	coach    string
	ratings  []int16
	comment  string
}

// clean is a comment as it is stored; INVALID_ARGUMENT "comment" for one that is too long.
func clean(text string) (string, error) {
	text = strings.TrimSpace(strings.ReplaceAll(text, "\r\n", "\n"))
	if utf8.RuneCountInString(text) > MaxComment {
		return "", invalid("comment")
	}
	return text, nil
}

// answersIn checks the answers of a request without the database.
func answersIn(req *epochsv1.AnswerSurveyRequest) ([]answer, error) {
	var out []answer
	seen := map[string]bool{}
	for _, a := range req.GetOfferings() {
		if a.GetRating() < 1 || a.GetRating() > 5 || seen[a.GetOfferingId()] {
			return nil, invalid("rating")
		}
		seen[a.GetOfferingId()] = true
		text, err := clean(a.GetComment())
		if err != nil {
			return nil, err
		}
		out = append(out, answer{subject: kindOffering, offering: a.GetOfferingId(), ratings: []int16{int16(a.GetRating())}, comment: text})
	}
	text, err := clean(req.GetSurroundings())
	if err != nil {
		return nil, err
	}
	if text != "" {
		out = append(out, answer{subject: "ENVIRONMENT", ratings: []int16{}, comment: text})
	}
	if text, err = clean(req.GetComment()); err != nil {
		return nil, err
	}
	if req.GetCoachUserId() != "" || len(req.GetStatementRatings()) > 0 || text != "" {
		a := answer{subject: kindCoach, coach: req.GetCoachUserId(), comment: text}
		for _, r := range req.GetStatementRatings() {
			if r < 1 || r > 5 {
				return nil, invalid("rating")
			}
			a.ratings = append(a.ratings, int16(r))
		}
		if len(a.ratings) == 0 {
			return nil, invalid("rating")
		}
		out = append(out, a)
	}
	if len(out) == 0 {
		return nil, invalid("empty")
	}
	return out, nil
}

// AnswerSurvey stores the answers of one student. See the contract in surveys.proto.
func (s *Service) AnswerSurvey(ctx context.Context, req *epochsv1.AnswerSurveyRequest) (*epochsv1.AnswerSurveyResponse, error) {
	p, err := caller(ctx, authz.ActionSurveyAnswer)
	if err != nil {
		return nil, err
	}
	if req.GetStudentId() != "" && !isUUID(req.GetStudentId()) {
		return nil, invalid("student_id")
	}
	given, err := answersIn(req)
	if err != nil {
		return nil, err
	}
	out := &epochsv1.AnswerSurveyResponse{}
	err = s.command(ctx, p, req.GetIdempotencyKey(), "AnswerSurvey", out, func(tx pgx.Tx) error {
		// The row of the survey is held: two sends for one student and the closing run one after the other, and the clock is read after
		// the wait.
		v, err := find(ctx, tx, req.GetSurveyId(), true)
		if err != nil {
			return err
		}
		now := s.clock.Now()
		today := catalog.Day(now)
		x, err := opened(ctx, tx, p, v, req.GetStudentId(), today)
		if err != nil {
			return err
		}
		coach, err := s.coachOf(ctx, tx, v, x, today)
		if err != nil {
			return err
		}
		tag, err := tx.Exec(ctx, `INSERT INTO survey_participation (survey_id, student_id, coach_user_id) VALUES ($1::uuid, $2::uuid, nullif($3, '')::uuid) ON CONFLICT DO NOTHING`,
			v.id, x.id, coach)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return status.Error(codes.AlreadyExists, "answered")
		}
		if err := checkGiven(ctx, tx, v, x.id, coach, given); err != nil {
			return err
		}
		for _, a := range given {
			if _, err := tx.Exec(ctx, `INSERT INTO survey_answers (survey_id, subject_kind, offering_id, coach_user_id, ratings, comment)
				VALUES ($1::uuid, $2, $3::uuid, nullif($4, '')::uuid, $5, $6)`, v.id, a.subject, a.offering, a.coach, a.ratings, a.comment); err != nil {
				return err
			}
		}
		if err := mix(ctx, tx, v.id); err != nil {
			return err
		}
		return s.answered(ctx, tx, now, v, x, today)
	})
	if err != nil {
		return nil, s.done("storing an answer", err)
	}
	return out, nil
}

// coachOf is, in a survey about the coaches, the coach the student is asked about; "" in the other survey and for a student without one.
func (s *Service) coachOf(ctx context.Context, tx pgx.Tx, v survey, x person, today time.Time) (string, error) {
	if v.kind != kindCoach {
		return "", nil
	}
	list, err := asked(ctx, tx, v, v.form, today)
	if err != nil {
		return "", err
	}
	if i := slices.IndexFunc(list, func(a askedStudent) bool { return a.id == x.id }); i >= 0 {
		return list[i].coach, nil
	}
	return "", nil
}

// checkGiven refuses an answer to something the student is not asked about.
func checkGiven(ctx context.Context, tx pgx.Tx, v survey, student, coach string, given []answer) error {
	if v.kind == kindCoach {
		if coach == "" {
			return failed("not_asked")
		}
		return checkStatements(v, coach, given)
	}
	offerings, err := rated(ctx, tx, v, student, nil)
	if err != nil {
		return err
	}
	if len(offerings) == 0 {
		return failed("not_asked")
	}
	for _, a := range given {
		if a.subject == "ENVIRONMENT" && !asksSurroundings(v.form.GetQuestions()) {
			return failed("surroundings")
		}
		if a.subject == kindCoach {
			return failed("coach")
		}
		if a.offering != nil && !slices.ContainsFunc(offerings, func(o *epochsv1.SurveyFormOffering) bool { return o.OfferingId == a.offering }) {
			return failed("offering")
		}
	}
	return nil
}

// mix rewrites every answer of the survey under a new random key in a random order. Afterwards all of them belong to one transaction and
// lie in no order that says which came together or when, so the rows that came last cannot be matched with the participation that came
// last. The rows of a survey of a small school are few (a student gives about a dozen).
func mix(ctx context.Context, tx pgx.Tx, surveyID string) error {
	_, err := tx.Exec(ctx, `
		WITH was AS (DELETE FROM survey_answers WHERE survey_id = $1::uuid RETURNING survey_id, subject_kind, offering_id, coach_user_id, ratings, comment)
		INSERT INTO survey_answers (survey_id, subject_kind, offering_id, coach_user_id, ratings, comment)
		SELECT survey_id, subject_kind, offering_id, coach_user_id, ratings, comment FROM was ORDER BY random()`, surveyID)
	return err
}

// answered appends the two live events of an answer: the new count for the school admins, and to the accounts that answer for the student
// that the survey changed (the other parent's form, her other devices). Neither says more than participation.
func (s *Service) answered(ctx context.Context, tx pgx.Tx, now time.Time, v survey, x person, today time.Time) error {
	var n int32
	if err := tx.QueryRow(ctx, `SELECT count(*)::integer FROM survey_participation WHERE survey_id = $1::uuid`, v.id).Scan(&n); err != nil {
		return err
	}
	rows, err := tx.Query(ctx, `SELECT 'user:' || user_id::text FROM users WHERE roles_at(user_id, roles, $2) & $1 <> 0 AND status = 'ACTIVE' ORDER BY user_id`, int32(authz.RoleSchoolAdmin), now)
	if err != nil {
		return err
	}
	admins, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return err
	}
	if len(admins) > 0 {
		// A message of a string and a number always marshals.
		payload, _ := proto.Marshal(&epochsv1.SurveyAnswered{SurveyId: v.id, Answered: n})
		if err := events.Append(ctx, tx, now, events.New{Scopes: admins, Type: EventAnswered, EntityID: v.id, RowVersion: now.UnixMicro(), Payload: payload}); err != nil {
			return err
		}
	}
	var login string
	if err := tx.QueryRow(ctx, `SELECT coalesce(max(u.user_id::text), '') FROM students st JOIN users u ON u.user_id = st.user_id AND u.status = 'ACTIVE' WHERE st.student_id = $1::uuid`, x.id).Scan(&login); err != nil {
		return err
	}
	family, err := accountsOf(ctx, tx, v.form, today, []askedStudent{{id: x.id, login: login}})
	if err != nil || len(family) == 0 {
		return err
	}
	for i, u := range family {
		family[i] = events.UserScope(u)
	}
	return changed(ctx, tx, now, v.id, family...)
}

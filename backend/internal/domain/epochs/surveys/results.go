package surveys

import (
	"context"
	"fmt"
	"strings"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/jackc/pgx/v5"

	"github.com/helios57/schulkern/backend/internal/core/adapters"
	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/session"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/catalog"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/printouts"
	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
)

// The results of a survey after it closed (UJ-19.S16, E15, E17): sums and comments, whatever the number of answers (owner, 2026-12-08), and
// never an ID, a time or an order of an answer.

// ListSurveyResults lists the surveys with results. See the contract in surveys.proto.
func (s *Service) ListSurveyResults(ctx context.Context, _ *epochsv1.ListSurveyResultsRequest) (*epochsv1.ListSurveyResultsResponse, error) {
	if _, err := caller(ctx, authz.ActionSurveyResults); err != nil {
		return nil, err
	}
	found, err := querySurveys(ctx, s.pool, `WHERE s.opened_at IS NOT NULL ORDER BY s.closes_on DESC, s.kind DESC, s.survey_id`)
	if err != nil {
		return nil, s.done("listing the results", err)
	}
	out := &epochsv1.ListSurveyResultsResponse{}
	for _, v := range found {
		out.Surveys = append(out.Surveys, entryOf(v))
	}
	return out, nil
}

func entryOf(v survey) *epochsv1.SurveyResultsEntry {
	return &epochsv1.SurveyResultsEntry{SurveyId: v.id, Kind: v.kindProto(), EpochNumber: int32(v.number), YearName: v.year, ClosesOn: localDate(v.closes), State: v.state()}
}

// GetSurveyResults reads the results. See the contract in surveys.proto.
func (s *Service) GetSurveyResults(ctx context.Context, req *epochsv1.GetSurveyResultsRequest) (*epochsv1.GetSurveyResultsResponse, error) {
	p, err := caller(ctx, authz.ActionSurveyResults)
	if err != nil {
		return nil, err
	}
	if req.GetOfferingId() != "" && !isUUID(req.GetOfferingId()) {
		return nil, invalid("offering_id")
	}
	if req.GetCoachUserId() != "" && !isUUID(req.GetCoachUserId()) {
		return nil, invalid("coach_user_id")
	}
	out, err := s.results(ctx, p, req)
	if err != nil {
		return nil, s.done("reading the results", err)
	}
	return out, nil
}

func (s *Service) results(ctx context.Context, p session.Principal, req *epochsv1.GetSurveyResultsRequest) (*epochsv1.GetSurveyResultsResponse, error) {
	v, err := find(ctx, s.pool, req.GetSurveyId(), false)
	if err != nil {
		return nil, err
	}
	if !v.closed {
		return nil, failed("not_closed")
	}
	admin := p.Roles.Has(authz.RoleSchoolAdmin)
	out := &epochsv1.GetSurveyResultsResponse{Survey: entryOf(v), Questions: v.form.GetQuestions()}
	if v.kind == kindCoach {
		set, err := settingsOf(ctx, s.pool, v)
		if err != nil {
			return nil, err
		}
		list, err := asked(ctx, s.pool, v, set, v.closes)
		if err != nil {
			return nil, err
		}
		if admin {
			out.Asked, out.Answered = int32(len(list)), int32(countAnswered(list))
		}
		out.Coaches, err = coachResults(ctx, s.pool, v, list, p.UserID, admin, req.GetCoachUserId())
		return out, err
	}
	if out.Offerings, err = offeringResults(ctx, s.pool, v, p.UserID, admin, req.GetOfferingId()); err != nil || !admin {
		return out, err
	}
	if req.GetOfferingId() != "" {
		return out, nil
	}
	rows, err := s.pool.Query(ctx, `SELECT comment FROM survey_answers WHERE survey_id = $1::uuid AND subject_kind = 'ENVIRONMENT' ORDER BY random()`, v.id)
	if err != nil {
		return nil, err
	}
	if out.Surroundings, err = pgx.CollectRows(rows, pgx.RowTo[string]); err != nil {
		return nil, err
	}
	set, err := settingsOf(ctx, s.pool, v)
	if err != nil {
		return nil, err
	}
	list, err := asked(ctx, s.pool, v, set, v.closes)
	out.Asked, out.Answered = int32(len(list)), int32(countAnswered(list))
	return out, err
}

// offeringResults are the results of the offerings the caller may read, by title: every offering of the survey for the school admin, her own
// ones with an answer for a teacher. A named offering of another teacher is PERMISSION_DENIED.
func offeringResults(ctx context.Context, db catalog.DB, v survey, user string, admin bool, only string) ([]*epochsv1.OfferingResult, error) {
	rows, err := db.Query(ctx, `
		SELECT o.offering_id::text, `+titleSQL+`, `+teachersSQL+`,
		       EXISTS (SELECT 1 FROM module_offering_teachers t WHERE t.offering_id = o.offering_id AND t.user_id = $2::uuid),
		       ARRAY(SELECT count(a.answer_id)::integer FROM generate_series(1, 5) r LEFT JOIN survey_answers a
		             ON a.survey_id = $1::uuid AND a.offering_id = o.offering_id AND a.ratings[1] = r GROUP BY r ORDER BY r)
		FROM module_offerings o JOIN modules m ON m.module_id = o.module_id
		WHERE o.epoch_id = $3::uuid AND ($4 = '' OR o.offering_id::text = $4)
		  AND (EXISTS (SELECT 1 FROM survey_answers a WHERE a.survey_id = $1::uuid AND a.offering_id = o.offering_id)
		       OR EXISTS (SELECT 1 FROM enrolments en WHERE en.offering_id = o.offering_id AND `+ratedSQL+`))
		ORDER BY `+titleSQL+` COLLATE "und-x-icu", o.offering_id`, v.id, user, v.epochID, only)
	if err != nil {
		return nil, err
	}
	var out []*epochsv1.OfferingResult
	byID := map[string]*epochsv1.OfferingResult{}
	x, own, counts, found := &epochsv1.OfferingResult{}, false, []int32{}, 0
	if _, err := pgx.ForEachRow(rows, []any{&x.OfferingId, &x.Title, &x.TeacherNames, &own, &counts}, func() error {
		found++
		score := scoreOf(counts)
		if !admin && (!own || score.Answers == 0 && only == "") {
			return nil
		}
		r := &epochsv1.OfferingResult{OfferingId: x.OfferingId, Title: x.Title, TeacherNames: append([]string(nil), x.TeacherNames...), Score: score}
		out, byID[r.OfferingId] = append(out, r), r
		return nil
	}); err != nil {
		return nil, err
	}
	if only != "" && len(out) == 0 {
		if found > 0 {
			return nil, status.Error(codes.PermissionDenied, "offering")
		}
		return nil, status.Error(codes.NotFound, "offering")
	}
	rows, err = db.Query(ctx, `SELECT offering_id::text, comment FROM survey_answers WHERE survey_id = $1::uuid AND offering_id IS NOT NULL AND comment <> '' ORDER BY random()`, v.id)
	if err != nil {
		return nil, err
	}
	var id, text string
	_, err = pgx.ForEachRow(rows, []any{&id, &text}, func() error {
		if r := byID[id]; r != nil {
			r.Comments = append(r.Comments, text)
		}
		return nil
	})
	return out, err
}

// scoreOf sums the counts of the ratings 1 to 5; the average is rounded to a hundredth.
func scoreOf(counts []int32) *epochsv1.SurveyScore {
	out := &epochsv1.SurveyScore{Distribution: append([]int32(nil), counts...)}
	var sum int32
	for i, n := range counts {
		out.Answers += n
		sum += n * int32(i+1)
	}
	if out.Answers > 0 {
		out.AverageHundredths = (sum*100 + out.Answers/2) / out.Answers
	}
	return out
}

// maxFile is the largest file one answer carries (the transport's payload limit is 256 KiB).
var maxFile = 240 << 10

// ExportSurveyResults writes the results as a file. See the contract in surveys.proto.
func (s *Service) ExportSurveyResults(ctx context.Context, req *epochsv1.ExportSurveyResultsRequest) (*epochsv1.ExportSurveyResultsResponse, error) {
	p, err := caller(ctx, authz.ActionSurveys)
	if err != nil {
		return nil, err
	}
	pdf := req.GetFormat() == epochsv1.SurveyFileFormat_SURVEY_FILE_FORMAT_PDF
	if !pdf && req.GetFormat() != epochsv1.SurveyFileFormat_SURVEY_FILE_FORMAT_CSV {
		return nil, invalid("format")
	}
	out, err := s.export(ctx, p, req.GetSurveyId(), pdf)
	if err != nil {
		return nil, s.done("exporting the results", err)
	}
	return out, nil
}

func (s *Service) export(ctx context.Context, p session.Principal, id string, pdf bool) (*epochsv1.ExportSurveyResultsResponse, error) {
	r, err := s.results(ctx, p, &epochsv1.GetSurveyResultsRequest{SurveyId: id})
	if err != nil {
		return nil, err
	}
	file := &epochsv1.ExportFile{FileName: fmt.Sprintf("%s-epoche-%d", fileNames[r.Survey.Kind], r.Survey.EpochNumber)}
	if pdf {
		v, err := find(ctx, s.pool, id, false)
		if err != nil {
			return nil, err
		}
		c, err := printouts.LoadContext(ctx, s.pool, p.UserID, s.clock.Now())
		if err != nil {
			return nil, err
		}
		file.FileName, file.ContentType, file.Rows = file.FileName+".pdf", "application/pdf", int32(len(r.Offerings)+len(r.Coaches))
		file.Data = printouts.SurveyResults(c, r, v.opens, v.closes)
	} else {
		header, lines := csvOf(r)
		data, err := adapters.WriteCSV(header, lines)
		if err != nil {
			return nil, err
		}
		file.FileName, file.ContentType, file.Data, file.Rows = file.FileName+".csv", "text/csv; charset=utf-8", data, int32(len(lines))
	}
	if len(file.Data) > maxFile {
		return nil, failed("too_large")
	}
	return &epochsv1.ExportSurveyResultsResponse{File: file}, nil
}

var fileNames = map[epochsv1.SurveyKind]string{epochsv1.SurveyKind_SURVEY_KIND_OFFERING: "befragung-angebote",
	epochsv1.SurveyKind_SURVEY_KIND_COACH: "umfrage-coaching"}

// csvOf are the lines of the file: one per offering with its sums, then one per comment.
func csvOf(r *epochsv1.GetSurveyResultsResponse) (header []string, lines [][]string) {
	if r.Survey.Kind == epochsv1.SurveyKind_SURVEY_KIND_COACH {
		return coachCSV(r)
	}
	header = []string{"type", "subject", "teachers", "answers", "average", "rated_1", "rated_2", "rated_3", "rated_4", "rated_5", "comment"}
	for _, o := range r.Offerings {
		lines = append(lines, append([]string{"offering", o.Title, joined(o.TeacherNames)}, sums(o.Score)...))
		for _, c := range o.Comments {
			lines = append(lines, []string{"comment", o.Title, joined(o.TeacherNames), "", "", "", "", "", "", "", c})
		}
	}
	for _, c := range r.Surroundings {
		lines = append(lines, []string{"surroundings", "", "", "", "", "", "", "", "", "", c})
	}
	return header, lines
}

// sums are the columns answers to comment of a line with ratings; the average of none is empty.
func sums(s *epochsv1.SurveyScore) []string {
	average := ""
	if s.Answers > 0 {
		average = fmt.Sprintf("%d.%02d", s.AverageHundredths/100, s.AverageHundredths%100)
	}
	out := []string{fmt.Sprint(s.Answers), average}
	for _, n := range s.Distribution {
		out = append(out, fmt.Sprint(n))
	}
	return append(out, "")
}

func joined(names []string) string { return strings.Join(names, ", ") }

// coachCSV are the lines of a survey about the coaches: one per coach with how many were asked and answered, one per statement with its sums,
// then one per comment.
func coachCSV(r *epochsv1.GetSurveyResultsResponse) (header []string, lines [][]string) {
	header = []string{"type", "coach", "statement", "asked", "answers", "average", "rated_1", "rated_2", "rated_3", "rated_4", "rated_5", "comment"}
	for _, c := range r.Coaches {
		lines = append(lines, []string{"coach", c.CoachName, "", fmt.Sprint(c.Asked), fmt.Sprint(c.Answered), "", "", "", "", "", "", ""})
		for i, s := range c.Scores {
			lines = append(lines, append([]string{"statement", c.CoachName, printouts.Context{}.Text(r.Questions.GetStatements()[i]), ""}, sums(s)...))
		}
		for _, text := range c.Comments {
			lines = append(lines, []string{"comment", c.CoachName, "", "", "", "", "", "", "", "", "", text})
		}
	}
	return header, lines
}

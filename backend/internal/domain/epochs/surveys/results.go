package surveys

import (
	"context"
	"fmt"
	"strings"

	"google.golang.org/grpc"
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
	// A survey has results about offerings or about coaches, never both.
	if v.kind == kindCoach && req.GetOfferingId() != "" {
		return nil, status.Error(codes.NotFound, "offering")
	}
	if v.kind != kindCoach && req.GetCoachUserId() != "" {
		return nil, status.Error(codes.NotFound, "coach")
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
	if err := s.pool.QueryRow(ctx, `SELECT count(*)::integer FROM survey_answers WHERE survey_id = $1::uuid AND subject_kind = 'ENVIRONMENT'`, v.id).Scan(&out.Surroundings); err != nil {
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
		             ON a.survey_id = $1::uuid AND a.offering_id = o.offering_id AND a.ratings[1] = r GROUP BY r ORDER BY r),
		       (SELECT count(*)::integer FROM survey_answers a WHERE a.survey_id = $1::uuid AND a.offering_id = o.offering_id AND a.comment <> '')
		FROM module_offerings o JOIN modules m ON m.module_id = o.module_id
		WHERE o.epoch_id = $3::uuid AND ($4 = '' OR o.offering_id::text = $4)
		  AND (EXISTS (SELECT 1 FROM survey_answers a WHERE a.survey_id = $1::uuid AND a.offering_id = o.offering_id)
		       OR EXISTS (SELECT 1 FROM enrolments en WHERE en.offering_id = o.offering_id AND `+ratedSQL+`))
		ORDER BY `+titleSQL+` COLLATE "und-x-icu", o.offering_id`, v.id, user, v.epochID, only)
	if err != nil {
		return nil, err
	}
	var out []*epochsv1.OfferingResult
	x, own, counts, found := &epochsv1.OfferingResult{}, false, []int32{}, 0
	if _, err := pgx.ForEachRow(rows, []any{&x.OfferingId, &x.Title, &x.TeacherNames, &own, &counts, &x.Comments}, func() error {
		found++
		score := scoreOf(counts)
		if !admin && (!own || score.Answers == 0 && only == "") {
			return nil
		}
		r := &epochsv1.OfferingResult{OfferingId: x.OfferingId, Title: x.Title, TeacherNames: append([]string(nil), x.TeacherNames...), Score: score, Comments: x.Comments}
		out = append(out, r)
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
	return out, nil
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

// commentsPage is the most comments of one page: a hundred of 500 characters stay below the largest payload (256 KiB).
const commentsPage = 100

// ListSurveyComments reads one page of comments. See the contract in surveys.proto.
func (s *Service) ListSurveyComments(ctx context.Context, req *epochsv1.ListSurveyCommentsRequest) (*epochsv1.ListSurveyCommentsResponse, error) {
	p, err := caller(ctx, authz.ActionSurveyResults)
	if err != nil {
		return nil, err
	}
	switch {
	case req.GetOfferingId() != "" && !isUUID(req.GetOfferingId()):
		return nil, invalid("offering_id")
	case req.GetCoachUserId() != "" && (!isUUID(req.GetCoachUserId()) || req.GetOfferingId() != ""):
		return nil, invalid("coach_user_id")
	case req.GetOffset() < 0:
		return nil, invalid("offset")
	}
	out, err := s.comments(ctx, p, req)
	if err != nil {
		return nil, s.done("reading the comments", err)
	}
	return out, nil
}

func (s *Service) comments(ctx context.Context, p session.Principal, req *epochsv1.ListSurveyCommentsRequest) (*epochsv1.ListSurveyCommentsResponse, error) {
	about := req.GetOfferingId() + req.GetCoachUserId()
	if about == "" && !p.Roles.Has(authz.RoleSchoolAdmin) {
		return nil, status.Error(codes.PermissionDenied, "surroundings")
	}
	// Who may read the result may read its comments.
	_, err := s.results(ctx, p, &epochsv1.GetSurveyResultsRequest{SurveyId: req.GetSurveyId(), OfferingId: req.GetOfferingId(), CoachUserId: req.GetCoachUserId()})
	if err != nil {
		return nil, err
	}
	list, err := commentsAbout(ctx, s.pool, req.GetSurveyId(), about, req.GetShuffle())
	if err != nil {
		return nil, err
	}
	out := &epochsv1.ListSurveyCommentsResponse{Total: int32(len(list))}
	from := min(int(req.GetOffset()), len(list))
	out.Comments = list[from:min(from+commentsPage, len(list))]
	return out, nil
}

// commentsAbout are the comments about an offering or a coach, or for "" those on the surroundings. Their order follows from the random key of the
// answer and the number, never from when or with what they came.
func commentsAbout(ctx context.Context, db catalog.DB, survey, about string, shuffle int64) ([]string, error) {
	rows, err := db.Query(ctx, `
		SELECT comment FROM survey_answers WHERE survey_id = $1::uuid AND comment <> '' AND coalesce(offering_id::text, coach_user_id::text, '') = $2
		ORDER BY hashtextextended(answer_id::text, $3), answer_id`, survey, about, shuffle)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[string])
}

// piece is how much of a file one message carries.
const piece = 128 << 10

// ExportSurveyResults sends the results as a file. See the contract in surveys.proto.
func (s *Service) ExportSurveyResults(req *epochsv1.ExportSurveyResultsRequest, stream grpc.ServerStreamingServer[epochsv1.ExportSurveyResultsResponse]) error {
	ctx := stream.Context()
	p, err := caller(ctx, authz.ActionSurveys)
	if err != nil {
		return err
	}
	asPDF := req.GetFormat() == epochsv1.SurveyFileFormat_SURVEY_FILE_FORMAT_PDF
	if !asPDF && req.GetFormat() != epochsv1.SurveyFileFormat_SURVEY_FILE_FORMAT_CSV {
		return invalid("format")
	}
	file, err := s.export(ctx, p, req.GetSurveyId(), asPDF)
	if err != nil {
		return s.done("exporting the results", err)
	}
	data := file.Data
	for {
		n := min(piece, len(data))
		if err := stream.Send(&epochsv1.ExportSurveyResultsResponse{File: &epochsv1.ExportFile{FileName: file.FileName, ContentType: file.ContentType, Rows: file.Rows, Data: data[:n]}}); err != nil {
			return err
		}
		if data = data[n:]; len(data) == 0 {
			return nil
		}
	}
}

func (s *Service) export(ctx context.Context, p session.Principal, id string, asPDF bool) (*epochsv1.ExportFile, error) {
	r, err := s.results(ctx, p, &epochsv1.GetSurveyResultsRequest{SurveyId: id})
	if err != nil {
		return nil, err
	}
	comments := map[string][]string{}
	abouts := []string{""}
	for _, o := range r.Offerings {
		abouts = append(abouts, o.OfferingId)
	}
	for _, c := range r.Coaches {
		abouts = append(abouts, c.CoachUserId)
	}
	for _, about := range abouts {
		// A file has an order of its own each time.
		if comments[about], err = commentsAbout(ctx, s.pool, id, about, catalog.RandomSeed()); err != nil {
			return nil, err
		}
	}
	file := &epochsv1.ExportFile{FileName: fmt.Sprintf("%s-epoche-%d", fileNames[r.Survey.Kind], r.Survey.EpochNumber)}
	if asPDF {
		v, err := find(ctx, s.pool, id, false)
		if err != nil {
			return nil, err
		}
		c, err := printouts.LoadContext(ctx, s.pool, p.UserID, s.clock.Now())
		if err != nil {
			return nil, err
		}
		file.FileName, file.ContentType, file.Rows = file.FileName+".pdf", "application/pdf", int32(len(r.Offerings)+len(r.Coaches))
		file.Data = printouts.SurveyResults(c, r, comments, v.opens, v.closes)
		return file, nil
	}
	header, lines := csvOf(r, comments)
	data, err := adapters.WriteCSV(header, lines)
	file.FileName, file.ContentType, file.Data, file.Rows = file.FileName+".csv", "text/csv; charset=utf-8", data, int32(len(lines))
	return file, err
}

var fileNames = map[epochsv1.SurveyKind]string{epochsv1.SurveyKind_SURVEY_KIND_OFFERING: "befragung-angebote",
	epochsv1.SurveyKind_SURVEY_KIND_COACH: "umfrage-coaching"}

// csvOf are the lines of the file: one per offering with its sums, then one per comment.
func csvOf(r *epochsv1.GetSurveyResultsResponse, comments map[string][]string) (header []string, lines [][]string) {
	if r.Survey.Kind == epochsv1.SurveyKind_SURVEY_KIND_COACH {
		return coachCSV(r, comments)
	}
	header = []string{"type", "subject", "teachers", "answers", "average", "rated_1", "rated_2", "rated_3", "rated_4", "rated_5", "comment"}
	for _, o := range r.Offerings {
		lines = append(lines, append([]string{"offering", o.Title, joined(o.TeacherNames)}, sums(o.Score)...))
		for _, c := range comments[o.OfferingId] {
			lines = append(lines, []string{"comment", o.Title, joined(o.TeacherNames), "", "", "", "", "", "", "", c})
		}
	}
	for _, c := range comments[""] {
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
func coachCSV(r *epochsv1.GetSurveyResultsResponse, comments map[string][]string) (header []string, lines [][]string) {
	header = []string{"type", "coach", "statement", "asked", "answers", "average", "rated_1", "rated_2", "rated_3", "rated_4", "rated_5", "comment"}
	for _, c := range r.Coaches {
		lines = append(lines, []string{"coach", c.CoachName, "", fmt.Sprint(c.Asked), fmt.Sprint(c.Answered), "", "", "", "", "", "", ""})
		for i, s := range c.Scores {
			lines = append(lines, append([]string{"statement", c.CoachName, printouts.Context{}.Text(r.Questions.GetStatements()[i]), ""}, sums(s)...))
		}
		for _, text := range comments[c.CoachUserId] {
			lines = append(lines, []string{"comment", c.CoachName, "", "", "", "", "", "", "", "", "", text})
		}
	}
	return header, lines
}

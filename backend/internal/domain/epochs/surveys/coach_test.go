package surveys_test

import (
	"bytes"
	"context"
	"slices"
	"strings"
	"testing"

	"google.golang.org/grpc/codes"
	"google.golang.org/protobuf/proto"

	"github.com/helios57/schulkern/backend/internal/core/notify"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/surveys"
	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
	"github.com/helios57/schulkern/backend/internal/i18n"
	"github.com/helios57/schulkern/backend/internal/pdf"
	"github.com/helios57/schulkern/backend/internal/pdf/pdftest"
)

// The survey about the coaches (slice 2H.2; REQ-CUST-ACAD-033; UJ-19.S17, S18, E18, E35).

func (s *site) openCoach() *epochsv1.Survey {
	s.t.Helper()
	r, err := s.svc.SaveSurvey(s.admin(), &epochsv1.SaveSurveyRequest{IdempotencyKey: key(), Kind: epochsv1.SurveyKind_SURVEY_KIND_COACH, EpochId: s.epoch,
		OpensOn: date(2026, 12, 14), ClosesOn: date(2026, 12, 18)})
	ok(s.t, err)
	return r.Survey
}

func (s *site) agree(ctx context.Context, survey, student, coach, comment string, ratings ...int32) error {
	_, err := s.svc.AnswerSurvey(ctx, &epochsv1.AnswerSurveyRequest{IdempotencyKey: key(), SurveyId: survey, StudentId: student, CoachUserId: coach, StatementRatings: ratings, Comment: comment})
	return err
}

func (s *site) coachOf(ctx context.Context, survey, coach string) (*epochsv1.GetSurveyResultsResponse, error) {
	return s.svc.GetSurveyResults(ctx, &epochsv1.GetSurveyResultsRequest{SurveyId: survey, CoachUserId: coach})
}

// UJ-19.S17: all 55 students have a coach and are asked through 69 accounts; the form names the coach, and one answer per student counts.
func TestCoachSurvey(t *testing.T) {
	w := newWorld(t)
	v := w.openCoach()
	if v.Asked != 55 || v.Answered != 0 || v.Kind != epochsv1.SurveyKind_SURVEY_KIND_COACH {
		t.Fatalf("the survey: %v", v)
	}
	if n := w.id(`SELECT count(*) || ' ' || count(DISTINCT user_id) FROM notifications WHERE kind = $1`, surveys.KindOpen); n != "69 69" {
		t.Fatalf("notices and accounts: %s", n)
	}
	// The survey about the offerings of the same epoch is another one.
	w.open()
	nora, lukas := w.user("Nora Keller"), w.userID("Lukas Meier")
	f, err := w.svc.GetSurveyForm(nora, &epochsv1.GetSurveyFormRequest{SurveyId: v.Id})
	ok(t, err)
	if f.CoachUserId != lukas || f.CoachName != "Lukas Meier" || f.SmallGroup != 0 || len(f.Offerings) != 0 || len(f.Questions.Statements) != 5 {
		t.Fatalf("the form: %v", f)
	}
	want(t, w.agree(nora, v.Id, "", w.userID("Petra Lang"), "", 4, 5, 5, 4, 5), codes.FailedPrecondition, "coach")
	want(t, w.agree(nora, v.Id, "", lukas, "", 4, 5, 5, 4), codes.InvalidArgument, "rating")
	want(t, w.agree(nora, v.Id, "", lukas, "", 4, 5, 5, 4, 0), codes.InvalidArgument, "rating")
	want(t, w.agree(nora, v.Id, "", lukas, "Nur Text"), codes.InvalidArgument, "rating")
	want(t, w.agree(nora, v.Id, "", lukas, strings.Repeat("ä", 501), 4, 5, 5, 4, 5), codes.InvalidArgument, "comment")
	want(t, w.answer(nora, v.Id, "", "", rate(w.holz, 5, "")), codes.FailedPrecondition, "coach")
	want(t, w.agree(nora, w.surveyOf("OFFERING"), "", lukas, "", 4, 5, 5, 4, 5), codes.FailedPrecondition, "coach")
	w.nothing("0", "0")
	ok(t, w.agree(nora, v.Id, "", lukas, "Gute Gespräche.", 4, 5, 5, 4, 5))
	want(t, w.agree(nora, v.Id, "", lukas, "", 1, 1, 1, 1, 1), codes.AlreadyExists, "answered")
	want(t, w.agree(w.user("Mirjam Keller"), v.Id, w.nora, lukas, "", 1, 1, 1, 1, 1), codes.PermissionDenied, "student")
	w.nothing("1", "1")
	// Nora changes her coach: her answer stays with the one she rated, and so does the count.
	w.exec(`UPDATE student_enrollments SET coach_user_id = $1::uuid WHERE student_id = $2::uuid`, w.userID("Petra Lang"), w.nora)
	w.day(2026, 12, 19)
	r, err := w.coachOf(w.user("Lukas Meier"), v.Id, "")
	ok(t, err)
	if len(r.Coaches) != 1 || r.Coaches[0].Asked != 10 || r.Coaches[0].Answered != 1 {
		t.Fatalf("after the change: %v", r)
	}
}

func (s *site) surveyOf(kind string) string {
	s.t.Helper()
	return s.id(`SELECT survey_id::text FROM surveys WHERE kind = $1`, kind)
}

// A student without a coach is not asked, and the form says how few are asked about a coach with fewer than five coachees.
func TestCoachOfFew(t *testing.T) {
	w := newWorld(t)
	w.exec(`UPDATE student_enrollments SET coach_user_id = $1::uuid WHERE student_id IN ($2::uuid, $3::uuid)`, w.userID("Simon Hunziker"), w.nora, w.mael)
	w.exec(`UPDATE student_enrollments SET coach_user_id = $1::uuid WHERE coach_user_id = $2::uuid AND student_id NOT IN ($3::uuid, $4::uuid)`,
		w.userID("Petra Lang"), w.userID("Simon Hunziker"), w.nora, w.mael)
	w.exec(`UPDATE student_enrollments SET coach_user_id = $1::uuid WHERE coach_user_id IS NULL`, w.userID("Petra Lang"))
	leo := w.student("Leo Keller")
	w.exec(`UPDATE student_enrollments SET coach_user_id = NULL WHERE student_id = $1::uuid`, leo)
	w.exec(`UPDATE classes SET class_teacher_user_id = NULL WHERE class_id = (SELECT class_id FROM student_enrollments WHERE student_id = $1::uuid)`, leo)
	v := w.openCoach()
	if v.Asked != 54 {
		t.Fatalf("asked: %v", v)
	}
	f, err := w.svc.GetSurveyForm(w.user("Nora Keller"), &epochsv1.GetSurveyFormRequest{SurveyId: v.Id})
	ok(t, err)
	if f.SmallGroup != 2 || f.CoachName != "Simon Hunziker" {
		t.Fatalf("the form: %v", f)
	}
	mirjam := w.user("Mirjam Keller")
	_, err = w.svc.GetSurveyForm(mirjam, &epochsv1.GetSurveyFormRequest{SurveyId: v.Id, StudentId: leo})
	want(t, err, codes.FailedPrecondition, "not_asked")
	want(t, w.agree(mirjam, v.Id, leo, w.userID("Lukas Meier"), "", 1, 1, 1, 1, 1), codes.FailedPrecondition, "not_asked")
}

// UJ-19.E35: no result before closing; afterwards a coach reads her own (8 of 10 and 4 of 11 answered), the school admin all, nobody else.
//
// @UJ-19.E35
func TestCoachResults(t *testing.T) {
	w := newWorld(t)
	v := w.openCoach()
	lukas, petra := w.userID("Lukas Meier"), w.userID("Petra Lang")
	send := func(coach string, ratings ...int32) {
		t.Helper()
		ids := w.ids(`SELECT se.student_id::text FROM student_enrollments se JOIN classes c USING (class_id)
			WHERE coalesce(se.coach_user_id, c.class_teacher_user_id) = $1::uuid ORDER BY se.student_id`, coach)
		for i, first := range ratings {
			comment := ""
			if i == 0 {
				comment = "Gute Gespräche."
			}
			who := w.id(`SELECT coalesce((SELECT user_id::text FROM students WHERE student_id = $1::uuid),
				(SELECT min(g.user_id::text) FROM student_guardians sg JOIN guardians g USING (guardian_id) WHERE sg.student_id = $1::uuid))`, ids[i])
			ok(t, w.agree(w.as(who), v.Id, ids[i], coach, comment, first, 5, 4, 3, 2))
		}
	}
	send(lukas, 5, 5, 5, 5, 5, 4, 4, 4)
	send(petra, 5, 4, 4, 4)
	w.day(2026, 12, 16)
	for _, ctx := range []context.Context{w.as(lukas), w.admin()} {
		_, err := w.coachOf(ctx, v.Id, "")
		want(t, err, codes.FailedPrecondition, "not_closed")
	}
	w.day(2026, 12, 19)
	if told := w.told(surveys.KindResults); told != "Petra Lang, Lukas Meier" {
		t.Fatalf("told: %s", told)
	}
	r, err := w.coachOf(w.as(petra), v.Id, "")
	ok(t, err)
	if len(r.Coaches) != 1 || r.Asked != 0 || r.Answered != 0 || len(r.Offerings) != 0 {
		t.Fatalf("what Petra reads: %v", r)
	}
	c := r.Coaches[0]
	if c.CoachName != "Petra Lang" || c.Asked != 11 || c.Answered != 4 || len(c.Scores) != 5 || c.Scores[0].AverageHundredths != 425 ||
		!slices.Equal(c.Scores[0].Distribution, []int32{0, 0, 0, 3, 1}) || c.Scores[4].AverageHundredths != 200 || c.Comments != 1 {
		t.Fatalf("her result: %v", c)
	}
	read, err := w.comments(w.as(petra), v.Id, "", petra, 1)
	ok(t, err)
	if !slices.Equal(read, []string{"Gute Gespräche."}) {
		t.Fatalf("her comments: %v", read)
	}
	_, err = w.comments(w.as(petra), v.Id, "", lukas, 1)
	want(t, err, codes.PermissionDenied, "coach")
	// A teacher who coaches nobody reads nothing, and no teacher the result of another coach.
	r, err = w.coachOf(w.user("Lukas Meier"), v.Id, lukas)
	ok(t, err)
	if c := r.Coaches[0]; c.Asked != 10 || c.Answered != 8 || c.Scores[0].AverageHundredths != 463 {
		t.Fatalf("Lukas: %v", c)
	}
	for _, name := range []string{"Simon Hunziker", "Petra Lang"} {
		_, err = w.coachOf(w.user(name), v.Id, lukas)
		want(t, err, codes.PermissionDenied, "coach")
	}
	for _, name := range []string{"Nora Keller", "Mirjam Keller", "Andrea Brunner"} {
		_, err = w.coachOf(w.user(name), v.Id, "")
		want(t, err, codes.PermissionDenied, "permission denied")
	}
	_, err = w.coachOf(w.admin(), v.Id, "x")
	want(t, err, codes.InvalidArgument, "coach_user_id")
	_, err = w.coachOf(w.admin(), v.Id, w.userID("Andrea Brunner"))
	want(t, err, codes.NotFound, "coach")
	r, err = w.coachOf(w.admin(), v.Id, "")
	ok(t, err)
	if r.Asked != 55 || r.Answered != 12 || len(r.Coaches) < 4 {
		t.Fatalf("what the school admin reads: %v", r)
	}
	for _, format := range []epochsv1.SurveyFileFormat{epochsv1.SurveyFileFormat_SURVEY_FILE_FORMAT_CSV, epochsv1.SurveyFileFormat_SURVEY_FILE_FORMAT_PDF} {
		f, err := w.export(w.admin(), v.Id, format)
		ok(t, err)
		texts := []string{"coach,Petra Lang,,11,4,,,,,,,\n", "statement,Petra Lang,Mein Coach hört mir zu.,,4,4.25,0,0,0,3,1,\n", "comment,Petra Lang,,,,,,,,,,Gute Gespräche.\n"}
		if format == epochsv1.SurveyFileFormat_SURVEY_FILE_FORMAT_PDF {
			texts, f.file.Data = nil, pdftest.Plain(f.file.Data)
			for _, s := range []string{"Umfrage zum Coaching · Epoche 2", "Petra Lang", "4 von 11 haben geantwortet", "1. Mein Coach hört mir zu.",
				"4 Antworten · Durchschnitt 4,25 (5: 1 · 4: 3 · 3: 0 · 2: 0 · 1: 0)", "1 = stimmt gar nicht · 5 = stimmt genau"} {
				texts = append(texts, string(bytes.Trim(pdf.Literal(s), "()")))
			}
			// The parentheses of a line are escaped in the file.
			texts[4] = strings.NewReplacer("(5:", `\(5:`, "1: 0", `1: 0\`).Replace(strings.ReplaceAll(texts[4], `\`, ""))
		}
		for _, text := range texts {
			if !bytes.Contains(f.file.Data, []byte(text)) {
				t.Errorf("%s lacks %q", f.file.FileName, text)
			}
		}
	}
}

// UJ-19.E18: one to eight statements, each with a text.
//
// @UJ-19.E18
func TestStatements(t *testing.T) {
	w := newSite(t)
	got, err := w.svc.GetSurveySettings(w.admin(), &epochsv1.GetSurveySettingsRequest{})
	ok(t, err)
	version := int64(0)
	save := func(texts ...string) error {
		set := proto.CloneOf(got.Settings)
		set.Questions.Statements = nil
		for _, x := range texts {
			set.Questions.Statements = append(set.Questions.Statements, &epochsv1.SurveyText{De: x})
		}
		r, err := w.svc.SaveSurveySettings(w.admin(), &epochsv1.SaveSurveySettingsRequest{IdempotencyKey: key(), Settings: set, RowVersion: version})
		if err == nil {
			version = r.RowVersion
		}
		return err
	}
	eight := []string{"A", "B", "C", "D", "E", "F", "G", "H"}
	ok(t, save(eight...))
	want(t, save(append(eight, "I")...), codes.InvalidArgument, "statements")
	want(t, save(), codes.InvalidArgument, "statements")
	want(t, save("A", " "), codes.InvalidArgument, "statement_empty")
	want(t, save(strings.Repeat("x", 201)), codes.InvalidArgument, "text_long")
	got, err = w.svc.GetSurveySettings(w.admin(), &epochsv1.GetSurveySettingsRequest{})
	ok(t, err)
	if len(got.Settings.Questions.Statements) != 8 || got.Settings.Questions.Statements[7].De != "H" {
		t.Fatalf("the statements: %v", got.Settings.Questions.Statements)
	}
	if after := w.id(`SELECT l::text FROM admin_audit_log l WHERE field = $1`, surveys.SettingsAuditField); !strings.Contains(after, "H") {
		t.Fatalf("the audit row: %s", after)
	}
}

// The notices of the survey about the coaches have their own words.
func TestCoachNoticeTexts(t *testing.T) {
	view := notify.View{Params: notify.Params{Before: "2", After: "18.12.2026", Subject: "x", From: "COACH"}}
	for _, l := range i18n.Locales {
		for kind, r := range surveys.Renderers() {
			mine := r.Render(l, view).What
			view.Params.From = "OFFERING"
			if other := r.Render(l, view).What; other == mine || strings.Contains(mine, "{") {
				t.Errorf("%s %s: %s", l, kind, mine)
			}
			view.Params.From = "COACH"
		}
	}
	if x := surveys.Renderers()[surveys.KindResults].Render(i18n.DeCH, view); x.What != "Umfrage zum Coaching: Ergebnisse liegen vor" {
		t.Errorf("the results: %+v", x)
	}
}

package surveys_test

import (
	"bytes"
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protoreflect"

	"github.com/helios57/schulkern/backend/internal/domain/epochs/surveys"
	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
	"github.com/helios57/schulkern/backend/internal/pdf"
	"github.com/helios57/schulkern/backend/internal/pdf/pdftest"
)

func (s *site) results(ctx context.Context, survey, offering string) (*epochsv1.GetSurveyResultsResponse, error) {
	return s.svc.GetSurveyResults(ctx, &epochsv1.GetSurveyResultsRequest{SurveyId: survey, OfferingId: offering})
}

// comments reads every page of the comments about an offering, a coach or, for "", the surroundings.
func (s *site) comments(ctx context.Context, survey, offering, coach string, shuffle int64) ([]string, error) {
	var out []string
	for {
		r, err := s.svc.ListSurveyComments(ctx, &epochsv1.ListSurveyCommentsRequest{SurveyId: survey, OfferingId: offering, CoachUserId: coach, Shuffle: shuffle, Offset: int32(len(out))})
		if err != nil {
			return nil, err
		}
		if out = append(out, r.Comments...); len(out) >= int(r.Total) {
			return out, nil
		}
	}
}

// pieces collects what a stream sends.
type pieces struct {
	grpc.ServerStream
	ctx  context.Context
	file *epochsv1.ExportFile
	sent int
}

func (p *pieces) Context() context.Context { return p.ctx }

func (p *pieces) Send(r *epochsv1.ExportSurveyResultsResponse) error {
	p.sent++
	if p.file == nil {
		p.file = proto.CloneOf(r.File)
		return nil
	}
	p.file.Data = append(p.file.Data, r.File.Data...)
	return nil
}

func (s *site) export(ctx context.Context, survey string, format epochsv1.SurveyFileFormat) (*pieces, error) {
	p := &pieces{ctx: ctx}
	return p, s.svc.ExportSurveyResults(&epochsv1.ExportSurveyResultsRequest{SurveyId: survey, Format: format}, p)
}

// answersFor sends the answer of a student by whoever answers for her.
func (w world) answersFor(survey, student, surroundings string, given ...*epochsv1.OfferingAnswer) {
	w.t.Helper()
	who := w.id(`SELECT coalesce((SELECT u.user_id::text FROM students s JOIN users u USING (user_id) WHERE s.student_id = $1::uuid),
		(SELECT min(g.user_id::text) FROM student_guardians sg JOIN guardians g USING (guardian_id) WHERE sg.student_id = $1::uuid AND NOT sg.info_only))`, student)
	ok(w.t, w.answer(w.as(who), survey, student, surroundings, given...))
}

func (w world) participants(offering string) []string {
	w.t.Helper()
	return w.ids(`SELECT p.student_id::text FROM enrolments e JOIN epoch_plans p USING (plan_id) WHERE e.offering_id = $1::uuid AND e.status = 'CONFIRMED' AND NOT e.trial
		ORDER BY p.student_id`, offering)
}

// answered is the survey of UJ-19.S16: 44 of 52 have answered, ten of the eleven of Holzwerkstatt II (6 × 5, 3 × 4, 1 × 3), two of the three
// of Töpfern (5 and 3), nobody Chor or Schulband; Nora's comment on the surroundings is the only one.
func (w world) answered() string {
	w.t.Helper()
	v := w.open()
	w.answersFor(v.Id, w.nora, "Die Zimmer sind im Winter zu kalt.", rate(w.holz, 5, "Mehr Zeit an der Drechselbank wäre gut."), rate(w.theater, 4, ""), rate(w.geo, 3, ""))
	done := map[string]bool{w.nora: true}
	send := func(student string, a *epochsv1.OfferingAnswer) {
		if !done[student] && len(done) < 44 {
			w.answersFor(v.Id, student, "", a)
			done[student] = true
		}
	}
	holz := slices.DeleteFunc(w.participants(w.holz), func(id string) bool { return id == w.nora })
	for i, st := range holz[:9] {
		send(st, rate(w.holz, []int32{5, 5, 5, 5, 5, 4, 4, 4, 3}[i], fmt.Sprintf("Kommentar %d", i)))
	}
	pots := w.participants(w.toepfern)
	send(pots[0], rate(w.toepfern, 5, "Ton"))
	send(pots[1], rate(w.toepfern, 3, "Ton"))
	for _, st := range w.participants(w.geo) {
		if st != holz[9] && st != pots[2] {
			send(st, rate(w.geo, 4, ""))
		}
	}
	return v.Id
}

// UJ-19.S16, E15: the results after closing.
//
// @UJ-19.E15
func TestResults(t *testing.T) {
	w := newWorld(t)
	id := w.answered()
	lukas, ruth, admin := w.user("Lukas Meier"), w.user("Ruth Ammann"), w.admin()
	w.day(2026, 12, 16)
	for _, ctx := range []context.Context{lukas, ruth, admin} {
		_, err := w.results(ctx, id, "")
		want(t, err, codes.FailedPrecondition, "not_closed")
		_, err = w.results(ctx, id, w.holz)
		want(t, err, codes.FailedPrecondition, "not_closed")
	}
	csvOf := epochsv1.SurveyFileFormat_SURVEY_FILE_FORMAT_CSV
	_, err := w.export(admin, id, csvOf)
	want(t, err, codes.FailedPrecondition, "not_closed")
	_, err = w.comments(lukas, id, w.holz, "", 1)
	want(t, err, codes.FailedPrecondition, "not_closed")
	list, err := w.svc.ListSurveyResults(lukas, &epochsv1.ListSurveyResultsRequest{})
	ok(t, err)
	if len(list.Surveys) != 1 || list.Surveys[0].State != epochsv1.SurveyState_SURVEY_STATE_OPEN {
		t.Fatalf("the open survey: %v", list)
	}

	w.day(2026, 12, 19)
	if got := w.survey(id); got.State != epochsv1.SurveyState_SURVEY_STATE_CLOSED || got.Asked != 52 || got.Answered != 44 {
		t.Fatalf("the closed survey: %v", got)
	}
	// Every teacher of an offering with an answer is told once, nobody else.
	if told := w.told(surveys.KindResults); told != "Ruth Ammann, Petra Lang, Lukas Meier, Daniel Ryser" {
		t.Fatalf("told: %s", told)
	}
	r, err := w.results(lukas, id, "")
	ok(t, err)
	if len(r.Offerings) != 1 || r.Surroundings != 0 || r.Asked != 0 || r.Answered != 0 {
		t.Fatalf("what Lukas reads: %v", r)
	}
	o := r.Offerings[0]
	if o.Title != "Holzwerkstatt II*" || o.Score.Answers != 10 || o.Score.AverageHundredths != 450 || !slices.Equal(o.Score.Distribution, []int32{0, 0, 1, 3, 6}) || o.Comments != 10 {
		t.Fatalf("Holzwerkstatt II: %v", o)
	}
	read, err := w.comments(lukas, id, w.holz, "", 1)
	ok(t, err)
	if len(read) != 10 || !slices.Contains(read, "Mehr Zeit an der Drechselbank wäre gut.") {
		t.Fatalf("the comments of Holzwerkstatt II: %v", read)
	}
	_, err = w.comments(ruth, id, w.holz, "", 1)
	want(t, err, codes.PermissionDenied, "offering")
	_, err = w.comments(lukas, id, "", "", 1)
	want(t, err, codes.PermissionDenied, "surroundings")
	_, err = w.comments(w.user("Nora Keller"), id, w.holz, "", 1)
	want(t, err, codes.PermissionDenied, "permission denied")
	r, err = w.results(ruth, id, w.toepfern)
	ok(t, err)
	if o := r.Offerings[0]; o.Score.Answers != 2 || o.Score.AverageHundredths != 400 || !slices.Equal(o.Score.Distribution, []int32{0, 0, 1, 0, 1}) {
		t.Fatalf("Töpfern: %v", o)
	}
	// Miriam Hofer: nobody rated Chor or Schulband.
	r, err = w.results(w.user("Miriam Hofer"), id, "")
	ok(t, err)
	if len(r.Offerings) != 0 {
		t.Fatalf("Miriam reads %v", r.Offerings)
	}
	r, err = w.results(w.user("Miriam Hofer"), id, w.chor)
	ok(t, err)
	if len(r.Offerings) != 1 || r.Offerings[0].Score.Answers != 0 || r.Offerings[0].Score.AverageHundredths != 0 {
		t.Fatalf("Chor: %v", r)
	}
	for _, name := range []string{"Simon Hunziker", "Ruth Ammann"} {
		_, err = w.results(w.user(name), id, w.holz)
		want(t, err, codes.PermissionDenied, "offering")
	}
	for _, name := range []string{"Nora Keller", "Mirjam Keller", "Andrea Brunner", "Marc Bühler"} {
		_, err = w.results(w.user(name), id, w.holz)
		want(t, err, codes.PermissionDenied, "permission denied")
		_, err = w.svc.ListSurveyResults(w.user(name), &epochsv1.ListSurveyResultsRequest{})
		want(t, err, codes.PermissionDenied, "permission denied")
	}
	_, err = w.results(admin, id, w.lernzeit)
	want(t, err, codes.NotFound, "offering")
	_, err = w.results(admin, id, "x")
	want(t, err, codes.InvalidArgument, "offering_id")

	r, err = w.results(admin, id, "")
	ok(t, err)
	if r.Asked != 52 || r.Answered != 44 || r.Surroundings != 1 || len(r.Offerings) != 14 {
		t.Fatalf("what the school admin reads: %v", r)
	}
	read, err = w.comments(admin, id, "", "", 1)
	ok(t, err)
	if !slices.Equal(read, []string{"Die Zimmer sind im Winter zu kalt."}) {
		t.Fatalf("the surroundings: %v", read)
	}
	for message, req := range map[string]*epochsv1.ListSurveyCommentsRequest{"offering_id": {OfferingId: "x"}, "coach_user_id": {CoachUserId: "x"}, "offset": {Offset: -1}, "survey_id": {}} {
		_, err = w.svc.ListSurveyComments(admin, req)
		want(t, err, codes.InvalidArgument, message)
	}
	_, err = w.comments(admin, id, "", w.userID("Lukas Meier"), 1)
	want(t, err, codes.NotFound, "coach")
	csv, err := w.export(admin, id, csvOf)
	ok(t, err)
	for _, line := range []string{"offering,Holzwerkstatt II*,Lukas Meier,10,4.50,0,0,1,3,6,\n", "offering,Chor*,Miriam Hofer,0,,0,0,0,0,0,\n",
		"surroundings,,,,,,,,,,Die Zimmer sind im Winter zu kalt.\n", "comment,Holzwerkstatt II*,Lukas Meier,,,,,,,,Mehr Zeit an der Drechselbank wäre gut.\n"} {
		if !strings.Contains(string(csv.file.Data), line) {
			t.Errorf("the CSV lacks %q", line)
		}
	}
	if csv.file.FileName != "befragung-angebote-epoche-2.csv" {
		t.Errorf("the file name: %s", csv.file.FileName)
	}
	sheet, err := w.export(admin, id, epochsv1.SurveyFileFormat_SURVEY_FILE_FORMAT_PDF)
	ok(t, err)
	for _, text := range []string{"Holzwerkstatt II*", "10 Antworten · Durchschnitt 4,5", "5: 6 · 4: 3 · 3: 1 · 2: 0 · 1: 0", "44 von 52 haben geantwortet", "Die Zimmer sind im Winter zu kalt."} {
		if !bytes.Contains(pdftest.Plain(sheet.file.Data), bytes.Trim(pdf.Literal(text), "()")) {
			t.Errorf("the PDF lacks %q", text)
		}
	}
	for _, name := range []string{"Lukas Meier", "Nora Keller"} {
		_, err = w.export(w.user(name), id, csvOf)
		want(t, err, codes.PermissionDenied, "permission denied")
	}
	_, err = w.export(admin, id, 0)
	want(t, err, codes.InvalidArgument, "format")
	// Many long comments: they come in pages of a hundred without a gap or a repetition, and the file in pieces that make one whole.
	w.exec(`INSERT INTO survey_answers (survey_id, subject_kind, comment) SELECT $1::uuid, 'ENVIRONMENT', 'Nr. ' || lpad(n::text, 4, '0') || repeat('ä', 480) FROM generate_series(1, 700) n`, id)
	read, err = w.comments(admin, id, "", "", 7)
	ok(t, err)
	slices.Sort(read)
	if len(read) != 701 || len(slices.Compact(read)) != 701 {
		t.Fatalf("%d comments in all pages", len(read))
	}
	csv, err = w.export(admin, id, csvOf)
	ok(t, err)
	if csv.sent < 5 || strings.Count(string(csv.file.Data), "surroundings,") != 701 || csv.file.FileName != "befragung-angebote-epoche-2.csv" {
		t.Fatalf("%d pieces with %d comments", csv.sent, strings.Count(string(csv.file.Data), "surroundings,"))
	}
}

// UJ-19.S40, E40: the settings of the school.
func TestSettings(t *testing.T) {
	w := newWorld(t)
	admin := w.admin()
	got, err := w.svc.GetSurveySettings(admin, &epochsv1.GetSurveySettingsRequest{})
	ok(t, err)
	if got.RowVersion != 0 || !proto.Equal(got.Settings, got.Defaults) || !got.Settings.Students || !got.Settings.Guardians || got.Settings.Weeks != 1 {
		t.Fatalf("the built-in settings: %v", got)
	}
	save := func(ctx context.Context, set *epochsv1.SurveySettings, version int64) (*epochsv1.SaveSurveySettingsResponse, error) {
		return w.svc.SaveSurveySettings(ctx, &epochsv1.SaveSurveySettingsRequest{IdempotencyKey: key(), Settings: set, RowVersion: version})
	}
	running := w.open()
	next := proto.CloneOf(got.Settings)
	next.Questions.Offering = &epochsv1.SurveyText{De: "  Was  hast du gelernt? "}
	next.Questions.Surroundings = nil
	next.Students, next.Weeks, next.ReminderDays = false, 2, 2
	saved, err := save(admin, next, 0)
	ok(t, err)
	if saved.RowVersion != 1 || saved.Settings.Questions.Offering.De != "Was hast du gelernt?" {
		t.Fatalf("saved: %v", saved)
	}
	// Another admin, or another tab, still has version 0.
	_, err = save(admin, got.Settings, 0)
	want(t, err, codes.Aborted, "stale")
	// Saving the same again writes nothing, whatever the version.
	saved, err = save(admin, next, 0)
	ok(t, err)
	if n := w.id(`SELECT count(*)::text FROM admin_audit_log WHERE field = $1`, surveys.SettingsAuditField); n != "1" || saved.RowVersion != 1 {
		t.Fatalf("%s audit rows, version %d", n, saved.RowVersion)
	}
	for message, change := range map[string]func(*epochsv1.SurveySettings){
		"offering":      func(s *epochsv1.SurveySettings) { s.Questions.Offering = nil },
		"scale":         func(s *epochsv1.SurveySettings) { s.Questions.ScaleHigh = &epochsv1.SurveyText{De: " "} },
		"text_long":     func(s *epochsv1.SurveySettings) { s.Questions.ScaleLow.It = strings.Repeat("x", 41) },
		"audience":      func(s *epochsv1.SurveySettings) { s.Guardians = false },
		"weeks":         func(s *epochsv1.SurveySettings) { s.Weeks = 9 },
		"reminder_days": func(s *epochsv1.SurveySettings) { s.ReminderDays = -1 },
	} {
		bad := proto.CloneOf(next)
		change(bad)
		_, err := save(admin, bad, 1)
		want(t, err, codes.InvalidArgument, message)
	}
	for _, name := range []string{"Lukas Meier", "Andrea Brunner", "Nora Keller"} {
		_, err := save(w.user(name), next, 1)
		want(t, err, codes.PermissionDenied, "permission denied")
		_, err = w.svc.GetSurveySettings(w.user(name), &epochsv1.GetSurveySettingsRequest{})
		want(t, err, codes.PermissionDenied, "permission denied")
	}

	// The open survey keeps the questions and the answerers it opened with.
	f, err := w.svc.GetSurveyForm(w.user("Nora Keller"), &epochsv1.GetSurveyFormRequest{SurveyId: running.Id})
	ok(t, err)
	if f.Questions.Offering.De != "Wie hat dir dieses Angebot gefallen?" {
		t.Fatalf("the open form: %v", f.Questions)
	}
	// The next one opens with the new ones: guardians answer for every child, the surroundings are not asked, the reminder comes by itself
	// two days before the last day.
	w.exec(`DELETE FROM surveys`)
	w.exec(`DELETE FROM notifications`)
	v := w.open()
	if v.Asked != 52 {
		t.Fatalf("asked: %v", v)
	}
	if told := w.told(surveys.KindOpen); strings.Contains(told, "Tim Aebi") || !strings.Contains(told, "Mirjam Keller") {
		t.Fatalf("told: %s", told)
	}
	want(t, w.answer(w.user("Nora Keller"), v.Id, "", "", rate(w.holz, 5, "")), codes.PermissionDenied, "student")
	mirjam := w.user("Mirjam Keller")
	want(t, w.answer(mirjam, v.Id, w.nora, "Kalt", rate(w.holz, 5, "")), codes.FailedPrecondition, "surroundings")
	ok(t, w.answer(mirjam, v.Id, w.nora, "", rate(w.holz, 5, "")))
	w.day(2026, 12, 15)
	if told := w.told(surveys.KindReminder); told != "" {
		t.Fatalf("reminded on the 15th: %s", told)
	}
	w.day(2026, 12, 16)
	if told := w.told(surveys.KindReminder); !strings.Contains(told, "Reto Wyss") {
		t.Fatalf("reminded on the 16th: %s", told)
	}
	_, err = w.svc.SendSurveyReminder(admin, &epochsv1.SendSurveyReminderRequest{IdempotencyKey: key(), SurveyId: v.Id})
	want(t, err, codes.FailedPrecondition, "reminded_today")
	// Two weeks: the proposal begins one week before the closing week.
	list, err := w.svc.ListSurveys(admin, &epochsv1.ListSurveysRequest{})
	ok(t, err)
	for _, e := range list.Epochs {
		c := e.Epoch.Dates.ClosingFirstDay
		if e.Epoch.Number == 3 && !proto.Equal(e.OpensOn, date(c.Year, c.Month, c.Day-7)) {
			t.Fatalf("Epoch 3 is proposed from %v", e.OpensOn)
		}
	}
}

// Only students with a login answer: a child without one is not asked, and her guardians are not told.
func TestStudentsOnly(t *testing.T) {
	w := newWorld(t)
	got, err := w.svc.GetSurveySettings(w.admin(), &epochsv1.GetSurveySettingsRequest{})
	ok(t, err)
	got.Settings.Guardians = false
	_, err = w.svc.SaveSurveySettings(w.admin(), &epochsv1.SaveSurveySettingsRequest{IdempotencyKey: key(), Settings: got.Settings})
	ok(t, err)
	v := w.open()
	if v.Asked != 26 || w.id(`SELECT count(*)::text FROM notifications WHERE kind = $1`, surveys.KindOpen) != "26" {
		t.Fatalf("asked: %v", v)
	}
	want(t, w.answer(w.user("Reto Wyss"), v.Id, w.mael, "", rate(w.geo, 5, "")), codes.PermissionDenied, "student")
	mine, err := w.svc.ListMySurveys(w.user("Reto Wyss"), &epochsv1.ListMySurveysRequest{})
	ok(t, err)
	if len(mine.Surveys) != 0 {
		t.Fatalf("Reto's surveys: %v", mine)
	}
}

// UJ-19.S14, S40: the school admin sees by name who has not answered an open survey, nobody else does, and only while the survey is open and
// opened with the setting; the form says which of the two holds. The names stand in no event, stored command or job.
func TestMissing(t *testing.T) {
	w := newWorld(t)
	v := w.open()
	missing := func(ctx context.Context, survey string) ([]string, error) {
		r, err := w.svc.ListSurveyMissing(ctx, &epochsv1.ListSurveyMissingRequest{SurveyId: survey})
		var out []string
		for _, x := range r.GetStudents() {
			out = append(out, x.ClassName+": "+x.Name)
		}
		return out, err
	}
	names, err := missing(w.admin(), v.Id)
	ok(t, err)
	if len(names) != 52 || !v.ShowsMissing || !slices.Contains(names, "OS 7/8: Norah Keller") {
		t.Fatalf("missing: %v", names)
	}
	nora := w.user("Nora Keller")
	f, err := w.svc.GetSurveyForm(nora, &epochsv1.GetSurveyFormRequest{SurveyId: v.Id})
	ok(t, err)
	if !f.SchoolSeesWho {
		t.Fatal("the form hides that the school sees who has not answered")
	}
	ok(t, w.answer(nora, v.Id, "", "", rate(w.holz, 5, "")))
	names, err = missing(w.admin(), v.Id)
	ok(t, err)
	if len(names) != 51 || slices.Contains(names, "OS 7/8: Norah Keller") {
		t.Fatalf("missing after Nora's answer: %v", names)
	}
	for _, name := range []string{"Lukas Meier", "Andrea Brunner", "Nora Keller", "Mirjam Keller"} {
		_, err = missing(w.user(name), v.Id)
		want(t, err, codes.PermissionDenied, "permission denied")
	}
	_, err = missing(w.admin(), "x")
	want(t, err, codes.InvalidArgument, "survey_id")
	ok(t, w.remind(w.admin(), v.Id))
	for _, table := range []string{"domain_events", "processed_commands", "background_jobs"} {
		if n := w.id(`SELECT count(*)::text FROM ` + table + ` x WHERE x::text LIKE '%Mael%' OR x::text LIKE '%' || encode('Mael', 'hex') || '%'`); n != "0" {
			t.Errorf("%s names Mael %s times", table, n)
		}
	}
	w.day(2026, 12, 19)
	_, err = missing(w.admin(), v.Id)
	want(t, err, codes.FailedPrecondition, "not_open")

	// Off: only the count, and the form says so. The open survey keeps what it opened with.
	w.exec(`DELETE FROM surveys`)
	w.clock.Set(at(2026, 12, 14))
	got, err := w.svc.GetSurveySettings(w.admin(), &epochsv1.GetSurveySettingsRequest{})
	ok(t, err)
	save := func(show bool, version int64) {
		t.Helper()
		got.Settings.ShowMissing = show
		_, err := w.svc.SaveSurveySettings(w.admin(), &epochsv1.SaveSurveySettingsRequest{IdempotencyKey: key(), Settings: got.Settings, RowVersion: version})
		ok(t, err)
	}
	save(false, 0)
	v = w.open()
	save(true, 1)
	_, err = missing(w.admin(), v.Id)
	want(t, err, codes.FailedPrecondition, "count_only")
	f, err = w.svc.GetSurveyForm(nora, &epochsv1.GetSurveyFormRequest{SurveyId: v.Id})
	ok(t, err)
	if f.SchoolSeesWho || w.survey(v.Id).ShowsMissing {
		t.Fatal("a survey that opened with the count alone shows names")
	}
	// Neither a child who has answered nor one who has not moves the count when she leaves; the total comes after the end. A reminder still goes.
	ok(t, w.answer(nora, v.Id, "", "", rate(w.holz, 5, "")))
	for _, leaver := range []string{"", w.nora, w.student("Tim Aebi")} {
		if leaver != "" {
			w.exec(`DELETE FROM student_enrollments WHERE student_id = $1::uuid`, leaver)
		}
		if got := w.survey(v.Id); got.Answered != 1 || got.Asked != 0 {
			t.Fatalf("while it is open: %d of %d", got.Answered, got.Asked)
		}
	}
	ok(t, w.remind(w.admin(), v.Id))
	w.day(2026, 12, 19)
	if got := w.survey(v.Id); got.Answered != 1 || got.Asked != 51 {
		t.Fatalf("after the end: %d of %d", got.Answered, got.Asked)
	}
}

// UJ-19.E17: nothing that is stored or sent connects a person with an answer.
//
// @UJ-19.E17
func TestAnonymity(t *testing.T) {
	w := newWorld(t)
	id := w.answered()

	// The schema: the columns of the answers are exactly these; a new one has to be judged here. The key is random, not a uuidv7.
	columns := w.ids(`SELECT column_name || ':' || udt_name || ':' || coalesce(column_default, '') FROM information_schema.columns WHERE table_name = 'survey_answers' ORDER BY ordinal_position`)
	if got := strings.Join(columns, " "); got != "answer_id:uuid:gen_random_uuid() survey_id:uuid: subject_kind:text: offering_id:uuid: coach_user_id:uuid: ratings:_int2:'{}'::smallint[] comment:text:''::text" {
		t.Fatalf("the columns of the answers: %s", got)
	}
	columns = w.ids(`SELECT column_name || ':' || udt_name FROM information_schema.columns WHERE table_name = 'survey_participation' ORDER BY ordinal_position`)
	if got := strings.Join(columns, " "); got != "survey_id:uuid student_id:uuid coach_user_id:uuid" {
		t.Fatalf("the columns of the participation: %s", got)
	}
	columns = w.ids(`SELECT column_name || ':' || udt_name FROM information_schema.columns WHERE table_name = 'survey_counts' ORDER BY ordinal_position`)
	if got := strings.Join(columns, " "); got != "survey_id:uuid coach_user_id:uuid asked:int4 answered:int4" {
		t.Fatalf("the columns of the counts: %s", got)
	}
	// No table refers to an answer, and neither table has a trigger that could copy it.
	if n := w.id(`SELECT (SELECT count(*) FROM pg_constraint WHERE confrelid IN ('survey_answers'::regclass, 'survey_participation'::regclass)) || ' ' ||
		(SELECT count(*) FROM pg_trigger WHERE tgrelid IN ('survey_answers'::regclass, 'survey_participation'::regclass) AND NOT tgisinternal)`); n != "0 0" {
		t.Fatalf("references to the answers and triggers: %s", n)
	}

	// The rows: all answers were written by the last transaction, so the transaction of a participation row matches none or all of them, and
	// the rows change places and keys with every answer.
	one := func() {
		t.Helper()
		if n := w.id(`SELECT count(DISTINCT xmin::text)::text FROM survey_answers`); n != "1" {
			t.Fatalf("the answers were written by %s transactions", n)
		}
	}
	one()
	inOrder := func() string {
		return strings.Join(w.ids(`SELECT coalesce(nullif(comment, ''), ratings::text) FROM survey_answers ORDER BY ctid`), "|")
	}
	order, keys := inOrder(), w.ids(`SELECT answer_id::text FROM survey_answers`)
	w.answersFor(id, w.participants(w.toepfern)[2], "", rate(w.toepfern, 4, "Die letzte Antwort"))
	one()
	if strings.Contains(inOrder(), order) {
		t.Fatal("the rows keep their order when an answer comes")
	}
	for _, k := range w.ids(`SELECT answer_id::text FROM survey_answers`) {
		if slices.Contains(keys, k) {
			t.Fatal("an answer kept its key when another one came")
		}
	}

	// The same holds in the survey about the coaches.
	coaching, lukas := w.openCoach().Id, w.userID("Lukas Meier")
	ok(t, w.agree(w.user("Nora Keller"), coaching, "", lukas, "Mehr Geduld bitte", 1, 2, 3, 4, 5))
	ok(t, w.agree(w.user("Tim Aebi"), coaching, "", lukas, "Alles bestens", 5, 5, 5, 5, 5))
	if n := w.id(`SELECT count(DISTINCT xmin::text) || ' ' || count(*) FROM survey_answers WHERE survey_id = $1::uuid`, coaching); n != "1 2" {
		t.Fatalf("transactions and answers of the survey about the coaches: %s", n)
	}

	// Every other table: neither a comment nor the key of an answer is anywhere else, whatever the type of the column.
	secrets := append(w.ids(`SELECT answer_id::text FROM survey_answers`), "Drechselbank", "im Winter zu kalt", "Die letzte Antwort", "Kommentar 3", "Mehr Geduld", "Alles bestens")
	for _, table := range w.ids(`SELECT format('%I.%I', table_schema, table_name) FROM information_schema.tables
		WHERE table_type = 'BASE TABLE' AND table_schema NOT IN ('pg_catalog', 'information_schema') AND table_name <> 'survey_answers' ORDER BY 1`) {
		all := strings.Join(w.ids(`SELECT t::text FROM `+table+` t`), "\n")
		for _, secret := range secrets {
			if strings.Contains(all, secret) || strings.Contains(all, fmt.Sprintf("%x", secret)) {
				t.Errorf("%s holds a part of an answer: %s", table, secret)
			}
		}
	}
	// The stored commands of the answers are empty, and the events carry the survey and at most a number.
	if n := w.id(`SELECT max(octet_length(response))::text FROM processed_commands WHERE method = 'AnswerSurvey'`); n != "0" {
		t.Fatalf("a stored answer has %s bytes", n)
	}
	events := w.ids(`SELECT encode(payload, 'hex') FROM domain_events WHERE type IN ($1, $2)`, surveys.EventAnswered, surveys.EventChanged)
	if len(events) < 2*45 {
		t.Fatalf("%d events", len(events))
	}
	for _, raw := range events {
		if !strings.Contains(raw, fmt.Sprintf("%x", id)) && !strings.Contains(raw, fmt.Sprintf("%x", coaching)) || len(raw) > 2*(len(id)+2+2) {
			t.Fatalf("the event of a survey carries more than its ID and a count: %s", raw)
		}
	}

	// The messages: the results have no field for a person who answered, a time or an ID of an answer.
	w.day(2026, 12, 19)
	r, err := w.results(w.admin(), id, "")
	ok(t, err)
	text := protojson.Format(r)
	for _, st := range w.ids(`SELECT unnest(ARRAY[student_id::text, first_name || ' ' || last_name]) FROM students`) {
		if strings.Contains(text, st) {
			t.Fatalf("the results name the student %s", st)
		}
	}
	seen := map[protoreflect.FullName]bool{}
	var walk func(m protoreflect.MessageDescriptor)
	walk = func(m protoreflect.MessageDescriptor) {
		if seen[m.FullName()] {
			return
		}
		seen[m.FullName()] = true
		for i := range m.Fields().Len() {
			f := m.Fields().Get(i)
			for _, banned := range []string{"student", "guardian", "answer_id", "_at", "version"} {
				if strings.Contains(string(f.Name()), banned) {
					t.Errorf("the results have the field %s", f.FullName())
				}
			}
			if f.Message() != nil {
				walk(f.Message())
			}
		}
	}
	walk(r.ProtoReflect().Descriptor())
	// The numbers were counted at closing: whoever leaves now, no number says whether she had answered (more in TestCountsStayAfterClosing).
	before := w.numbers(id)
	for _, st := range []string{w.nora, w.id(`SELECT min(st.student_id::text) FROM students st JOIN epoch_plans pl USING (student_id) JOIN enrolments en USING (plan_id)
		WHERE NOT EXISTS (SELECT 1 FROM survey_participation p WHERE p.student_id = st.student_id)`)} {
		w.exec(`DELETE FROM student_enrollments WHERE student_id = $1::uuid`, st)
		if after := w.numbers(id); after != before {
			t.Fatalf("after a student left: %s, at closing: %s", after, before)
		}
	}
	// The comments of an offering come in another order on another read.
	comments := func(shuffle int64) []string {
		list, err := w.comments(w.user("Lukas Meier"), id, w.holz, "", shuffle)
		ok(t, err)
		return list
	}
	first := comments(0)
	if !slices.Equal(first, comments(0)) {
		t.Fatal("two pages of one reading would not fit together")
	}
	for i := range int64(50) {
		if !slices.Equal(first, comments(i+1)) {
			return
		}
	}
	t.Fatal("the comments always come in the same order")
}

// numbers is what the school admin and the coaches read of a survey: the counts in total, per offering and per coach.
func (w world) numbers(id string) string {
	w.t.Helper()
	v := w.survey(id)
	r, err := w.results(w.admin(), id, "")
	ok(w.t, err)
	out := fmt.Sprintf("%d/%d %d/%d", v.Answered, v.Asked, r.Answered, r.Asked)
	for _, o := range r.Offerings {
		out += fmt.Sprintf(" %s:%d", o.Title, o.Score.Answers)
	}
	for _, c := range r.Coaches {
		out += fmt.Sprintf(" %s:%d/%d", c.CoachName, c.Answered, c.Asked)
	}
	return out
}

// Whatever happens to a student after the end, the counts stay as they were at closing: a number that moves with her would say whether she had
// answered. Nora has answered both surveys, Tim neither.
func TestCountsStayAfterClosing(t *testing.T) {
	for name, change := range map[string]string{
		"another coach": `UPDATE student_enrollments SET coach_user_id = (SELECT user_id FROM users WHERE first_name = 'Miriam' AND last_name = 'Hofer') WHERE student_id = $1::uuid`,
		"another class": `UPDATE student_enrollments se SET class_id = (SELECT class_id FROM classes c WHERE c.class_id <> se.class_id ORDER BY class_id LIMIT 1), coach_user_id = NULL WHERE student_id = $1::uuid`,
		"no module left": `UPDATE enrolments SET status = 'CANCELLED', cancel_reason = 'REMOVED', cancelled_at = created_at
			WHERE plan_id IN (SELECT plan_id FROM epoch_plans WHERE student_id = $1::uuid)`,
		"left the school": `DELETE FROM student_enrollments WHERE student_id = $1::uuid`,
		"no login":        `UPDATE students SET user_id = NULL WHERE student_id = $1::uuid`,
	} {
		t.Run(name, func(t *testing.T) {
			w := newWorld(t)
			offerings, coaching := w.open().Id, w.openCoach().Id
			nora := w.user("Nora Keller")
			ok(t, w.answer(nora, offerings, "", "", rate(w.holz, 5, "")))
			ok(t, w.agree(nora, coaching, "", w.userID("Lukas Meier"), "", 5, 5, 5, 5, 5))
			w.day(2026, 12, 19)
			before := w.numbers(offerings) + " | " + w.numbers(coaching)
			if !strings.HasPrefix(before, "1/52 1/52 ") || !strings.Contains(before, "| 1/55 1/55 ") || !strings.Contains(before, "Lukas Meier:1/10") {
				t.Fatalf("at closing: %s", before)
			}
			for _, student := range []string{w.nora, w.student("Tim Aebi")} {
				w.exec(change, student)
				if after := w.numbers(offerings) + " | " + w.numbers(coaching); after != before {
					t.Fatalf("after the change:\n%s\nat closing:\n%s", after, before)
				}
			}
		})
	}
}

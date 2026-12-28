package surveys_test

import (
	"context"
	"strings"
	"sync"
	"testing"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"

	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/jobs"
	"github.com/helios57/schulkern/backend/internal/core/notify"
	"github.com/helios57/schulkern/backend/internal/core/session"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/surveys"
	commonv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/common/v1"
	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
	"github.com/helios57/schulkern/backend/internal/i18n"
	"github.com/helios57/schulkern/backend/internal/testfx/namedfx"
)

func (s *site) save(id string, version int64, opens, closes *commonv1.LocalDate) (*epochsv1.Survey, error) {
	r, err := s.svc.SaveSurvey(s.admin(), &epochsv1.SaveSurveyRequest{IdempotencyKey: key(), SurveyId: id, Kind: epochsv1.SurveyKind_SURVEY_KIND_OFFERING,
		EpochId: s.epoch, OpensOn: opens, ClosesOn: closes, RowVersion: version})
	return r.GetSurvey(), err
}

// REQ-CUST-SAFE-012: a command tells how many a survey asks without a child kept from the caller; closing counts everybody.
func TestSurvey_countsNoKeptChild(t *testing.T) {
	s := newSite(t)
	mael := s.student("Mael Wyss")
	s.enrol(mael, s.offering("Töpfern", "GUIDED", "Lukas Meier"), "CONFIRMED", false)
	all := s.survey(s.open().Id)
	_, guard := namedfx.Named(t, s.admin(), s.pool, s.clock, mael)
	req := &epochsv1.SaveSurveyRequest{IdempotencyKey: key(), SurveyId: all.Id, Kind: all.Kind, EpochId: s.epoch, OpensOn: all.OpensOn, ClosesOn: date(2026, 12, 17), RowVersion: all.RowVersion}
	got, err := s.svc.SaveSurvey(guard(s.admin(), "/schulkern.epochs.v1.SurveyService/SaveSurvey", req), req)
	ok(t, err)
	if all.Asked == 0 || got.Survey.Asked != all.Asked-1 {
		t.Errorf("asked %d, of %d", got.Survey.Asked, all.Asked)
	}
	s.day(2026, 12, 18)
	if n := s.survey(all.Id).Asked; n != all.Asked {
		t.Errorf("closed with %d, of %d", n, all.Asked)
	}
}

func (s *site) remind(ctx context.Context, survey string) error {
	_, err := s.svc.SendSurveyReminder(ctx, &epochsv1.SendSurveyReminderRequest{IdempotencyKey: key(), SurveyId: survey})
	return err
}

// UJ-19.S41, E41: a planned survey opens and closes by itself; its days can move until it has closed, and then it never opens again.
//
// @UJ-19.E41
func TestDays(t *testing.T) {
	w := newWorld(t)
	w.day(2026, 12, 1)
	v, err := w.save("", 0, date(2026, 12, 10), date(2026, 12, 18))
	ok(t, err)
	if v.State != epochsv1.SurveyState_SURVEY_STATE_PLANNED || w.told(surveys.KindOpen) != "" {
		t.Fatalf("planned: %v", v)
	}
	_, err = w.save("", 0, date(2026, 12, 10), date(2026, 12, 18))
	want(t, err, codes.AlreadyExists, "survey")
	nora := w.user("Nora Keller")
	want(t, w.answer(nora, v.Id, "", "", rate(w.holz, 5, "")), codes.FailedPrecondition, "not_open")
	want(t, w.remind(w.admin(), v.Id), codes.FailedPrecondition, "not_open")
	// Moved to the 14th: the job of the 10th finds nothing to do.
	moved, err := w.save(v.Id, v.RowVersion, date(2026, 12, 14), date(2026, 12, 17))
	ok(t, err)
	_, err = w.save(v.Id, v.RowVersion, date(2026, 12, 15), date(2026, 12, 18))
	want(t, err, codes.Aborted, "stale")
	w.day(2026, 12, 10)
	if got := w.survey(v.Id); got.State != epochsv1.SurveyState_SURVEY_STATE_PLANNED {
		t.Fatalf("on the 10th: %v", got)
	}
	w.day(2026, 12, 14)
	if got := w.survey(v.Id); got.State != epochsv1.SurveyState_SURVEY_STATE_OPEN || strings.Count(w.told(surveys.KindOpen), ",") != 64 {
		t.Fatalf("on the 14th: %v", got)
	}
	ok(t, w.answer(nora, v.Id, "", "", rate(w.holz, 5, "")))
	// A form that was opened while the survey was planned is stale once it has opened.
	_, err = w.save(v.Id, moved.RowVersion, date(2026, 12, 14), date(2026, 12, 18))
	want(t, err, codes.Aborted, "stale")
	moved = w.survey(v.Id)
	// Open: the first day stays, a new last day is told to those who have not answered.
	_, err = w.save(v.Id, moved.RowVersion, date(2026, 12, 13), date(2026, 12, 18))
	want(t, err, codes.FailedPrecondition, "opened")
	_, err = w.save(v.Id, moved.RowVersion, date(2026, 12, 14), date(2026, 12, 18))
	ok(t, err)
	if told := w.told(surveys.KindMoved); strings.Contains(told, "Nora Keller") || strings.Count(told, ",") != 63 {
		t.Fatalf("told of the new last day: %s", told)
	}
	w.day(2026, 12, 18)
	if got := w.survey(v.Id); got.State != epochsv1.SurveyState_SURVEY_STATE_OPEN {
		t.Fatalf("on the last day: %v", got)
	}
	w.day(2026, 12, 19)
	closed := w.survey(v.Id)
	if closed.State != epochsv1.SurveyState_SURVEY_STATE_CLOSED {
		t.Fatalf("on the 19th: %v", closed)
	}
	// Reopening would let one late answer be told from the results that were read.
	_, err = w.save(v.Id, closed.RowVersion, date(2026, 12, 14), date(2026, 12, 23))
	want(t, err, codes.FailedPrecondition, "closed")
	_, err = w.save("", 0, date(2026, 12, 21), date(2026, 12, 23))
	want(t, err, codes.AlreadyExists, "survey")
}

// The refusals of the form of a survey.
func TestDaysRefused(t *testing.T) {
	w := newWorld(t)
	kind := epochsv1.SurveyKind_SURVEY_KIND_OFFERING
	for message, req := range map[string]*epochsv1.SaveSurveyRequest{
		"idempotency_key": {IdempotencyKey: "x", Kind: kind, EpochId: w.epoch, OpensOn: date(2026, 12, 14), ClosesOn: date(2026, 12, 18)},
		"survey_id":       {SurveyId: "x", OpensOn: date(2026, 12, 14), ClosesOn: date(2026, 12, 18)},
		"kind":            {EpochId: w.epoch, OpensOn: date(2026, 12, 14), ClosesOn: date(2026, 12, 18)},
		"epoch_id":        {Kind: kind, OpensOn: date(2026, 12, 14), ClosesOn: date(2026, 12, 18)},
		"opens_on":        {Kind: kind, EpochId: w.epoch, OpensOn: date(2026, 12, 13), ClosesOn: date(2026, 12, 18)},
		"closes_on":       {Kind: kind, EpochId: w.epoch, OpensOn: date(2026, 12, 15), ClosesOn: date(2026, 12, 14)},
	} {
		if req.IdempotencyKey == "" {
			req.IdempotencyKey = key()
		}
		_, err := w.svc.SaveSurvey(w.admin(), req)
		want(t, err, codes.InvalidArgument, message)
	}
	_, err := w.save("", 0, date(2026, 2, 30), date(2026, 12, 18))
	want(t, err, codes.InvalidArgument, "opens_on")
	_, err = w.save("", 0, date(2026, 12, 18), nil)
	want(t, err, codes.InvalidArgument, "closes_on")
	_, err = w.save(key(), 0, date(2026, 12, 14), date(2026, 12, 18))
	want(t, err, codes.NotFound, "survey")
	_, err = w.svc.SaveSurvey(w.admin(), &epochsv1.SaveSurveyRequest{IdempotencyKey: key(), Kind: kind, EpochId: key(), OpensOn: date(2026, 12, 14), ClosesOn: date(2026, 12, 18)})
	want(t, err, codes.NotFound, "epoch")
	v := w.open()
	w.day(2026, 12, 16)
	_, err = w.save(v.Id, v.RowVersion, date(2026, 12, 14), date(2026, 12, 15))
	want(t, err, codes.InvalidArgument, "closes_on")
	for _, name := range []string{"Lukas Meier", "Andrea Brunner", "Mirjam Keller", "Nora Keller"} {
		ctx := w.user(name)
		_, err := w.svc.ListSurveys(ctx, &epochsv1.ListSurveysRequest{})
		want(t, err, codes.PermissionDenied, "permission denied")
		_, err = w.svc.SaveSurvey(ctx, &epochsv1.SaveSurveyRequest{IdempotencyKey: key()})
		want(t, err, codes.PermissionDenied, "permission denied")
		want(t, w.remind(ctx, v.Id), codes.PermissionDenied, "permission denied")
	}
}

// Two admins create the survey of an epoch, move it or remind at the same time: one of them does.
func TestAdminsAtOnce(t *testing.T) {
	w := newWorld(t)
	twice := func(run func() error) (done int, refused error) {
		errs := make([]error, 2)
		var wg sync.WaitGroup
		for i := range errs {
			wg.Go(func() { errs[i] = run() })
		}
		wg.Wait()
		for _, err := range errs {
			if err == nil {
				done++
			} else {
				refused = err
			}
		}
		return done, refused
	}
	done, refused := twice(func() error { _, err := w.save("", 0, date(2026, 12, 14), date(2026, 12, 18)); return err })
	if done != 1 || status.Code(refused) != codes.AlreadyExists || strings.Count(w.told(surveys.KindOpen), ",") != 64 {
		t.Fatalf("created %d times: %v", done, refused)
	}
	list, err := w.svc.ListSurveys(w.admin(), &epochsv1.ListSurveysRequest{})
	ok(t, err)
	v := list.Surveys[0]
	done, refused = twice(func() error { return w.remind(w.admin(), v.Id) })
	if done != 1 || status.Convert(refused).Message() != "reminded_today" {
		t.Fatalf("reminded %d times: %v", done, refused)
	}
	done, refused = twice(func() error {
		_, err := w.save(v.Id, v.RowVersion, date(2026, 12, 14), date(2026, 12, 20))
		return err
	})
	if done != 1 || status.Code(refused) != codes.Aborted {
		t.Fatalf("moved %d times: %v", done, refused)
	}
}

// A survey everybody has answered reminds nobody.
func TestNobodyToRemind(t *testing.T) {
	w := newWorld(t)
	w.exec(`DELETE FROM enrolments WHERE plan_id NOT IN (SELECT plan_id FROM epoch_plans WHERE student_id = $1::uuid)`, w.nora)
	v := w.open()
	ok(t, w.answer(w.user("Nora Keller"), v.Id, "", "", rate(w.holz, 5, "")))
	want(t, w.remind(w.admin(), v.Id), codes.FailedPrecondition, "nobody")
}

// The end of the school year: the survey of the last epoch stays open into the holidays, when no enrolment at the school is active.
func TestSummer(t *testing.T) {
	w := newWorld(t)
	w.epoch = w.id(`SELECT epoch_id::text FROM epochs ORDER BY number DESC LIMIT 1`)
	last := w.offering("Abschluss*", "GUIDED", "Lukas Meier")
	w.enrol(w.nora, last, "CONFIRMED", false)
	w.enrol(w.mael, last, "CONFIRMED", false)
	w.day(2027, 6, 30)
	v, err := w.save("", 0, date(2027, 6, 30), date(2027, 7, 6))
	ok(t, err)
	w.day(2027, 7, 5)
	if got := w.survey(v.Id); got.Asked != 2 || got.State != epochsv1.SurveyState_SURVEY_STATE_OPEN {
		t.Fatalf("on the 5th of July: %v", got)
	}
	ok(t, w.answer(w.user("Nora Keller"), v.Id, "", "", rate(last, 5, "")))
	ok(t, w.answer(w.user("Sandra Wyss"), v.Id, w.mael, "", rate(last, 4, "")))
	w.day(2027, 7, 7)
	r, err := w.results(w.user("Lukas Meier"), v.Id, "")
	ok(t, err)
	if len(r.Offerings) != 1 || r.Offerings[0].Score.Answers != 2 {
		t.Fatalf("the results in July: %v", r)
	}
	// A survey for an epoch that has just ended is proposed from today on.
	list, err := w.svc.ListSurveys(w.admin(), &epochsv1.ListSurveysRequest{})
	ok(t, err)
	if len(list.Epochs) == 0 || !proto.Equal(list.Epochs[len(list.Epochs)-1].OpensOn, date(2027, 7, 7)) {
		t.Fatalf("the epochs: %v", list.Epochs)
	}
}

// The server was off: a survey whose whole period has passed never opened; it stays planned, gets new days or is withdrawn, and nobody was told.
func TestMissedDays(t *testing.T) {
	w := newWorld(t)
	w.day(2026, 12, 1)
	v, err := w.save("", 0, date(2026, 12, 10), date(2026, 12, 18))
	ok(t, err)
	w.day(2026, 12, 21)
	got := w.survey(v.Id)
	if got.State != epochsv1.SurveyState_SURVEY_STATE_PLANNED || !got.Missed || w.told(surveys.KindOpen) != "" {
		t.Fatalf("the missed survey: %v", got)
	}
	want(t, w.answer(w.user("Nora Keller"), v.Id, "", "", rate(w.holz, 5, "")), codes.FailedPrecondition, "not_open")
	list, err := w.svc.ListSurveyResults(w.admin(), &epochsv1.ListSurveyResultsRequest{})
	ok(t, err)
	if len(list.Surveys) != 0 {
		t.Fatalf("it has results: %v", list)
	}
	// Planned again, it opens and closes as usual.
	again, err := w.save(v.Id, got.RowVersion, date(2026, 12, 22), date(2026, 12, 23))
	ok(t, err)
	if again.Missed {
		t.Fatalf("planned again: %v", again)
	}
	w.day(2026, 12, 22)
	if got := w.survey(v.Id); got.State != epochsv1.SurveyState_SURVEY_STATE_OPEN || got.RowVersion != again.RowVersion+1 {
		t.Fatalf("opened by the job: %v, planned: %v", got, again)
	}
	// Jobs that cannot be read, belong to a survey that is gone, or come twice or too early do nothing.
	ok(t, w.svc.CloseJob(context.Background(), jobs.Job{Payload: []byte{0xff}}))
	ok(t, w.svc.CloseJob(context.Background(), jobs.Job{Payload: []byte("\x0a\x24" + key() + "\x10\x01")}))
	for _, job := range []func(context.Context, jobs.Job) error{w.svc.OpenJob, w.svc.RemindJob, w.svc.CloseJob} {
		ok(t, job(context.Background(), jobs.Job{Payload: []byte("\x0a\x24" + v.Id + "\x10\x01")}))
	}
	if got := w.survey(v.Id); got.State != epochsv1.SurveyState_SURVEY_STATE_OPEN || strings.Count(w.told(surveys.KindOpen), ",") != 64 {
		t.Fatalf("after the jobs: %v", got)
	}
}

// A planned survey can be withdrawn, an open one not; then the epoch can have another one.
func TestWithdraw(t *testing.T) {
	w := newWorld(t)
	withdraw := func(ctx context.Context, id string, version int64) error {
		_, err := w.svc.WithdrawSurvey(ctx, &epochsv1.WithdrawSurveyRequest{IdempotencyKey: key(), SurveyId: id, RowVersion: version})
		return err
	}
	v, err := w.save("", 0, date(2026, 12, 15), date(2026, 12, 18))
	ok(t, err)
	want(t, withdraw(w.user("Lukas Meier"), v.Id, v.RowVersion), codes.PermissionDenied, "permission denied")
	want(t, withdraw(w.admin(), v.Id, v.RowVersion-1), codes.Aborted, "stale")
	ok(t, withdraw(w.admin(), v.Id, v.RowVersion))
	want(t, withdraw(w.admin(), v.Id, v.RowVersion), codes.NotFound, "survey")
	w.day(2026, 12, 15)
	if told := w.told(surveys.KindOpen); told != "" {
		t.Fatalf("told of the withdrawn survey: %s", told)
	}
	v = w.open()
	want(t, withdraw(w.admin(), v.Id, v.RowVersion), codes.FailedPrecondition, "opened")
}

// A database that is gone answers INTERNAL, and a job is tried again.
func TestDatabaseGone(t *testing.T) {
	w := newWorld(t)
	v := w.open()
	admin, nora, lukas := w.admin(), w.user("Nora Keller"), w.user("Lukas Meier")
	w.pool.Close()
	for name, call := range map[string]func() error{
		"ListSurveys": func() error { _, err := w.svc.ListSurveys(admin, &epochsv1.ListSurveysRequest{}); return err },
		"GetSurveySettings": func() error {
			_, err := w.svc.GetSurveySettings(admin, &epochsv1.GetSurveySettingsRequest{})
			return err
		},
		"ListMySurveys": func() error { _, err := w.svc.ListMySurveys(nora, &epochsv1.ListMySurveysRequest{}); return err },
		"GetSurveyForm": func() error {
			_, err := w.svc.GetSurveyForm(nora, &epochsv1.GetSurveyFormRequest{SurveyId: v.Id})
			return err
		},
		"AnswerSurvey": func() error { return w.answer(nora, v.Id, "", "", rate(w.holz, 5, "")) },
		"ListSurveyResults": func() error {
			_, err := w.svc.ListSurveyResults(lukas, &epochsv1.ListSurveyResultsRequest{})
			return err
		},
		"GetSurveyResults": func() error { _, err := w.results(lukas, v.Id, ""); return err },
		"ListSurveyMissing": func() error {
			_, err := w.svc.ListSurveyMissing(admin, &epochsv1.ListSurveyMissingRequest{SurveyId: v.Id})
			return err
		},
		"ListSurveyComments": func() error { _, err := w.comments(lukas, v.Id, w.holz, "", 1); return err },
		"ExportSurveyResults": func() error {
			_, err := w.export(admin, v.Id, epochsv1.SurveyFileFormat_SURVEY_FILE_FORMAT_CSV)
			return err
		},
	} {
		if err := call(); status.Code(err) != codes.Internal {
			t.Errorf("%s: %v", name, err)
		}
	}
	if err := w.svc.OpenJob(context.Background(), jobs.Job{Payload: []byte("\x0a\x24" + v.Id + "\x10\x01")}); jobs.Class(err) != "database" {
		t.Errorf("the job: %v", err)
	}
}

// A write that fails half-way leaves nothing: no answer without its participation, no survey without its notices, no reminder that went to
// some. The table that fails is gone for the call.
func TestFailingWrites(t *testing.T) {
	w := newWorld(t)
	v := w.open()
	nora := w.user("Nora Keller")
	settings, err := w.svc.GetSurveySettings(w.admin(), &epochsv1.GetSurveySettingsRequest{})
	ok(t, err)
	settings.Settings.Weeks = 2
	other := w.id(`SELECT epoch_id::text FROM epochs WHERE number = 3`)
	state := func() string {
		return w.id(`SELECT (SELECT count(*) FROM survey_participation) || ' ' || (SELECT count(*) FROM survey_answers) || ' ' || (SELECT count(*) FROM survey_settings) || ' ' ||
			(SELECT string_agg(to_jsonb(s)::text, ',' ORDER BY survey_id) FROM surveys s) || ' ' ||
			(SELECT count(*) FROM notifications) || ' ' || (SELECT count(*) FROM domain_events)`)
	}
	answer := func() error { return w.answer(nora, v.Id, "", "Kalt", rate(w.holz, 5, "Gut")) }
	remind := func() error { return w.remind(w.admin(), v.Id) }
	move := func() error { _, err := w.save(v.Id, v.RowVersion, date(2026, 12, 14), date(2026, 12, 22)); return err }
	create := func() error {
		_, err := w.svc.SaveSurvey(w.admin(), &epochsv1.SaveSurveyRequest{IdempotencyKey: key(), Kind: epochsv1.SurveyKind_SURVEY_KIND_OFFERING, EpochId: other,
			OpensOn: date(2026, 12, 14), ClosesOn: date(2026, 12, 18)})
		return err
	}
	save := func() error {
		_, err := w.svc.SaveSurveySettings(w.admin(), &epochsv1.SaveSurveySettingsRequest{IdempotencyKey: key(), Settings: settings.Settings})
		return err
	}
	for _, c := range []struct {
		name, table string
		call        func() error
	}{
		{"answer", "survey_participation", answer}, {"answer", "survey_answers", answer}, {"answer", "domain_events", answer}, {"answer", "processed_commands", answer},
		{"answer", "student_guardians", answer}, {"answer", "epoch_plans", answer},
		{"remind", "notifications", remind}, {"remind", "background_jobs", remind}, {"remind", "domain_events", remind}, {"remind", "survey_participation", remind},
		{"move", "background_jobs", move}, {"move", "notifications", move}, {"move", "domain_events", move},
		{"create", "survey_settings", create}, {"create", "background_jobs", create}, {"create", "epochs", create},
		{"settings", "survey_settings", save}, {"settings", "admin_audit_log", save},
	} {
		before := state()
		w.exec(`ALTER TABLE ` + c.table + ` RENAME TO gone`)
		err := c.call()
		w.exec(`ALTER TABLE gone RENAME TO ` + c.table)
		if status.Code(err) != codes.Internal {
			t.Errorf("%s without %s: %v", c.name, c.table, err)
		}
		if after := state(); after != before {
			t.Errorf("%s without %s left %s, before %s", c.name, c.table, after, before)
		}
	}
	// The jobs come again, and what the first try did not finish is done once.
	ok(t, answer())
	w.exec(`ALTER TABLE module_offering_teachers RENAME TO gone`)
	w.day(2026, 12, 19)
	if got := w.survey(v.Id); got.State != epochsv1.SurveyState_SURVEY_STATE_OPEN {
		t.Fatalf("closed without its notices: %v", got)
	}
	w.exec(`ALTER TABLE gone RENAME TO module_offering_teachers`)
	w.clock.Set(w.clock.Now().Add(jobs.Backoff(1)))
	if _, err := w.runner.RunDue(context.Background()); err != nil {
		t.Fatal(err)
	}
	if told := w.told(surveys.KindResults); told != "Lukas Meier" {
		t.Fatalf("told after the second try: %s", told)
	}
	for _, table := range []string{"survey_answers", "survey_counts", "survey_offerings", "users"} {
		w.exec(`ALTER TABLE ` + table + ` RENAME TO gone`)
		_, err := w.results(session.WithPrincipal(context.Background(), session.Principal{UserID: key(), SessionID: "s", Roles: authz.RoleSchoolAdmin}), v.Id, "")
		w.exec(`ALTER TABLE gone RENAME TO ` + table)
		if status.Code(err) != codes.Internal {
			t.Errorf("results without %s: %v", table, err)
		}
	}
}

// The notices name the epoch and the last day in the four languages, link to the survey and carry no count and no name.
func TestNoticeTexts(t *testing.T) {
	r := surveys.Renderers()
	view := notify.View{Params: notify.Params{Before: "2", After: "18.12.2026", Subject: "the-survey", From: "OFFERING"}}
	for _, l := range i18n.Locales {
		for _, kind := range []string{surveys.KindOpen, surveys.KindMoved, surveys.KindReminder} {
			x := r[kind].Render(l, view)
			if !strings.Contains(x.What, "18.12.2026") || strings.Contains(x.What, "{") || x.Link != "/surveys" || x.Topic == "" {
				t.Errorf("%s %s: %+v", l, kind, x)
			}
		}
	}
	if x := r[surveys.KindResults].Render(i18n.DeCH, view); x.What != "Befragung Angebote: Ergebnisse liegen vor" || x.Link != "/surveys" {
		t.Errorf("the results: %+v", x)
	}
}

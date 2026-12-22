package surveys_test

import (
	"context"
	"strings"
	"sync"
	"testing"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/session"
	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
	"github.com/helios57/schulkern/backend/internal/testfx"
)

// nothing checks that a refused answer left no trace.
func (w world) nothing(participation, answers string) {
	w.t.Helper()
	if got := w.id(`SELECT (SELECT count(*) FROM survey_participation) || ' ' || (SELECT count(*) FROM survey_answers)`); got != participation+" "+answers {
		w.t.Fatalf("participation and answers: %s, want %s %s", got, participation, answers)
	}
}

// UJ-19.E13: one answer per student, whoever sends it, and only by who answers for her.
//
// @UJ-19.E13
func TestAnswerOnceAndForWhom(t *testing.T) {
	w := newWorld(t)
	v := w.open()
	nora := w.user("Nora Keller")
	ok(t, w.answer(nora, v.Id, "", "", rate(w.holz, 5, "")))
	want(t, w.answer(nora, v.Id, "", "", rate(w.theater, 1, "")), codes.AlreadyExists, "answered")
	want(t, w.answer(nora, v.Id, w.nora, "", rate(w.theater, 1, "")), codes.AlreadyExists, "answered")
	want(t, w.answer(w.user("Mirjam Keller"), v.Id, w.nora, "", rate(w.theater, 1, "")), codes.PermissionDenied, "student")
	ok(t, w.answer(w.user("Reto Wyss"), v.Id, w.mael, "", rate(w.geo, 4, "")))
	want(t, w.answer(w.user("Sandra Wyss"), v.Id, w.mael, "", rate(w.geo, 1, "")), codes.AlreadyExists, "answered")
	// A stranger's child, a guardian who names nobody, an information-only guardian, a student for another one.
	want(t, w.answer(w.user("Reto Wyss"), v.Id, w.student("Leo Keller"), "", rate(w.geo, 4, "")), codes.PermissionDenied, "student")
	want(t, w.answer(w.user("Reto Wyss"), v.Id, "", "", rate(w.geo, 4, "")), codes.PermissionDenied, "student")
	want(t, w.answer(nora, v.Id, w.student("Tim Aebi"), "", rate(w.geo, 4, "")), codes.PermissionDenied, "student")
	w.exec(`UPDATE student_guardians SET custody = false, academic_view = false, info_only = true WHERE student_id = $1::uuid`, w.student("Leo Keller"))
	want(t, w.answer(w.user("Mirjam Keller"), v.Id, w.student("Leo Keller"), "", rate(w.geo, 4, "")), codes.PermissionDenied, "student")
	want(t, w.answer(w.user("Lukas Meier"), v.Id, w.nora, "", rate(w.geo, 4, "")), codes.PermissionDenied, "permission denied")
	want(t, w.answer(w.admin(), v.Id, w.nora, "", rate(w.geo, 4, "")), codes.PermissionDenied, "permission denied")
	want(t, w.answer(context.Background(), v.Id, w.nora, "", rate(w.geo, 4, "")), codes.Unauthenticated, "no session")
	w.nothing("2", "2")
}

// UJ-19.E14, E31: what is not asked, comes too late or is too long is refused, and nothing is stored.
//
// @UJ-19.E14
func TestRefusedAnswers(t *testing.T) {
	w := newWorld(t)
	v := w.open()
	nora := w.user("Nora Keller")
	want(t, w.answer(nora, v.Id, "", "", rate(w.holz, 5, ""), rate(w.toepfern, 5, "")), codes.FailedPrecondition, "offering")
	want(t, w.answer(nora, v.Id, "", "", rate(w.lernzeit, 5, "")), codes.FailedPrecondition, "offering")
	want(t, w.answer(w.user("Tim Aebi"), v.Id, "", "", rate(w.toepfern, 5, "")), codes.FailedPrecondition, "offering")
	want(t, w.answer(w.user("Luca Bianchi"), v.Id, "", "Kalt", rate(w.lernzeit, 5, "")), codes.FailedPrecondition, "not_asked")
	for message, given := range map[string][]*epochsv1.OfferingAnswer{
		"rating":  {rate(w.holz, 6, "")},
		"empty":   nil,
		"comment": {rate(w.holz, 5, strings.Repeat("ä", 501))},
	} {
		want(t, w.answer(nora, v.Id, "", "", given...), codes.InvalidArgument, message)
	}
	want(t, w.answer(nora, v.Id, "", "", rate(w.holz, 0, "Nur ein Kommentar")), codes.InvalidArgument, "rating")
	want(t, w.answer(nora, v.Id, "", "", rate(w.holz, 5, ""), rate(w.holz, 1, "")), codes.InvalidArgument, "rating")
	want(t, w.answer(nora, v.Id, "", strings.Repeat("x", 501)), codes.InvalidArgument, "comment")
	want(t, w.answer(nora, "x", "", "", rate(w.holz, 5, "")), codes.InvalidArgument, "survey_id")
	want(t, w.answer(nora, v.Id, "x", "", rate(w.holz, 5, "")), codes.InvalidArgument, "student_id")
	want(t, w.answer(nora, key(), "", "", rate(w.holz, 5, "")), codes.NotFound, "survey")
	_, err := w.svc.GetSurveyForm(nora, &epochsv1.GetSurveyFormRequest{SurveyId: v.Id, StudentId: "x"})
	want(t, err, codes.InvalidArgument, "student_id")
	_, err = w.svc.GetSurveyForm(w.user("Luca Bianchi"), &epochsv1.GetSurveyFormRequest{SurveyId: v.Id})
	want(t, err, codes.FailedPrecondition, "not_asked")
	w.nothing("0", "0")
	// Exactly 500 characters are stored.
	ok(t, w.answer(w.user("Tim Aebi"), v.Id, "", strings.Repeat("ü", 500), rate(w.geo, 5, strings.Repeat("ä", 500))))
	w.nothing("1", "2")
	// The last day still counts; at midnight it is over, also before the closing has run.
	w.clock.Set(at(2026, 12, 18).Add(15*time.Hour + 59*time.Minute))
	ok(t, w.answer(w.user("Joel Stalder"), v.Id, "", "", rate(w.geo, 2, "")))
	w.clock.Set(at(2026, 12, 18).Add(16 * time.Hour))
	want(t, w.answer(nora, v.Id, "", "", rate(w.theater, 5, "")), codes.FailedPrecondition, "closed")
	w.day(2026, 12, 19)
	want(t, w.answer(nora, v.Id, "", "", rate(w.theater, 5, "")), codes.FailedPrecondition, "closed")
	w.nothing("2", "3")
}

// A repeated command gets its first answer; the stored one holds nothing but that it happened.
func TestRepeatedSend(t *testing.T) {
	w := newWorld(t)
	v := w.open()
	nora := w.user("Nora Keller")
	req := &epochsv1.AnswerSurveyRequest{IdempotencyKey: key(), SurveyId: v.Id, Offerings: []*epochsv1.OfferingAnswer{rate(w.holz, 5, "Mehr Zeit")}}
	for range 2 {
		_, err := w.svc.AnswerSurvey(nora, req)
		ok(t, err)
	}
	w.nothing("1", "1")
	_, err := w.svc.AnswerSurvey(w.user("Tim Aebi"), req)
	want(t, err, codes.InvalidArgument, "idempotency_key")
	if n := w.id(`SELECT octet_length(response)::text FROM processed_commands WHERE idempotency_key = $1::uuid`, req.IdempotencyKey); n != "0" {
		t.Fatalf("the stored answer has %s bytes", n)
	}
	req = &epochsv1.AnswerSurveyRequest{IdempotencyKey: "x", SurveyId: v.Id, Offerings: req.Offerings}
	_, err = w.svc.AnswerSurvey(nora, req)
	want(t, err, codes.InvalidArgument, "idempotency_key")
}

// Two parents, two devices and the closing at the same moment: exactly one answer per student is stored, and none after the closing.
func TestAnswersAtOnce(t *testing.T) {
	w := newWorld(t)
	v := w.open()
	reto, sandra, nora := w.user("Reto Wyss"), w.user("Sandra Wyss"), w.user("Nora Keller")
	var wg sync.WaitGroup
	results := make([]error, 12)
	for i := range results {
		wg.Go(func() {
			switch i % 3 {
			case 0:
				results[i] = w.answer(reto, v.Id, w.mael, "", rate(w.geo, 5, ""))
			case 1:
				results[i] = w.answer(sandra, v.Id, w.mael, "", rate(w.geo, 1, ""))
			default:
				results[i] = w.answer(nora, v.Id, "", "", rate(w.geo, 3, ""))
			}
		})
	}
	wg.Wait()
	stored := 0
	for _, err := range results {
		if err == nil {
			stored++
		} else {
			want(t, err, codes.AlreadyExists, "answered")
		}
	}
	if stored != 2 {
		t.Fatalf("%d sends were taken, want one for Mael and one for Nora", stored)
	}
	w.nothing("2", "2")

	// The clock passes midnight while sends and the closing wait for each other: what the closing saw is all there is.
	w.clock.Set(at(2026, 12, 19))
	students := w.ids(`SELECT s.user_id::text FROM students s JOIN enrolments e ON true JOIN epoch_plans p ON p.plan_id = e.plan_id AND p.student_id = s.student_id
		WHERE e.offering_id = $1::uuid AND s.user_id IS NOT NULL AND s.student_id <> $2::uuid LIMIT 6`, w.geo, w.nora)
	for _, u := range students {
		ctx := w.as(u)
		wg.Go(func() {
			if err := w.answer(ctx, v.Id, "", "", rate(w.geo, 3, "")); status.Code(err) != codes.FailedPrecondition {
				t.Errorf("an answer after the last day: %v", err)
			}
		})
	}
	wg.Go(func() {
		if _, err := w.runner.RunDue(context.Background()); err != nil {
			t.Error(err)
		}
	})
	wg.Wait()
	w.nothing("2", "2")
}

// An answer that waits for the survey's row across midnight is decided by the time after the wait.
func TestAnswerWaitsAcrossMidnight(t *testing.T) {
	w := newWorld(t)
	v := w.open()
	w.clock.Set(at(2026, 12, 18))
	tx, err := w.pool.Begin(context.Background())
	ok(t, err)
	defer func() { _ = tx.Rollback(context.Background()) }()
	if _, err := tx.Exec(context.Background(), `SELECT 1 FROM surveys WHERE survey_id = $1::uuid FOR UPDATE`, v.Id); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	nora := w.user("Nora Keller")
	go func() { done <- w.answer(nora, v.Id, "", "", rate(w.holz, 5, "")) }()
	testfx.Eventually(t, "the answer waits for the survey", func() bool {
		return w.id(`SELECT count(*)::text FROM pg_stat_activity WHERE wait_event_type = 'Lock' AND datname = current_database()`) != "0"
	})
	w.clock.Set(at(2026, 12, 19))
	ok(t, tx.Rollback(context.Background()))
	want(t, <-done, codes.FailedPrecondition, "closed")
	w.nothing("0", "0")
}

// Who holds two roles answers with the one that may: a teacher who is a guardian too.
func TestGuardianWhoTeaches(t *testing.T) {
	w := newWorld(t)
	v := w.open()
	id := w.userID("Reto Wyss")
	both := session.WithPrincipal(context.Background(), session.Principal{UserID: id, SessionID: "s", Roles: authz.RoleGuardian | authz.RoleTeacher})
	ok(t, w.answer(both, v.Id, w.mael, "", rate(w.geo, 4, "")))
}

// Mirjam has two children without a login: one notice for both, a form and an answer for each.
func TestGuardianOfTwo(t *testing.T) {
	w := newWorld(t)
	w.exec(`UPDATE students SET user_id = NULL WHERE student_id = $1::uuid`, w.nora)
	v := w.open()
	mirjam, leo := w.user("Mirjam Keller"), w.student("Leo Keller")
	if n := w.id(`SELECT count(*)::text FROM notifications WHERE user_id = $1::uuid AND kind = 'epochs.survey_open'`, w.userID("Mirjam Keller")); n != "1" {
		t.Fatalf("%s notices for two children", n)
	}
	mine, err := w.svc.ListMySurveys(mirjam, &epochsv1.ListMySurveysRequest{})
	ok(t, err)
	if len(mine.Surveys) != 2 || mine.Surveys[0].StudentName != "Leo" || mine.Surveys[1].StudentName != "Norah" {
		t.Fatalf("her surveys: %v", mine)
	}
	ok(t, w.answer(mirjam, v.Id, leo, "", rate(w.geo, 4, "")))
	// The reminder still reaches her for the other child.
	ok(t, w.remind(w.admin(), v.Id))
	if !strings.Contains(w.told("epochs.survey_reminder"), "Mirjam Keller") {
		t.Fatal("she is not reminded of the second child")
	}
	ok(t, w.answer(mirjam, v.Id, w.nora, "", rate(w.holz, 5, "")))
	want(t, w.answer(mirjam, v.Id, leo, "", rate(w.geo, 1, "")), codes.AlreadyExists, "answered")
	w.nothing("2", "2")
}

// Both teachers of an offering read its result and are told, each once.
func TestTwoTeachers(t *testing.T) {
	w := newWorld(t)
	w.exec(`INSERT INTO module_offering_teachers (offering_id, user_id) VALUES ($1::uuid, $2::uuid)`, w.holz, w.userID("Simon Hunziker"))
	v := w.open()
	ok(t, w.answer(w.user("Nora Keller"), v.Id, "", "", rate(w.holz, 5, "")))
	w.day(2026, 12, 19)
	if told := w.told("epochs.survey_results"); told != "Simon Hunziker, Lukas Meier" {
		t.Fatalf("told: %s", told)
	}
	for _, name := range []string{"Simon Hunziker", "Lukas Meier"} {
		r, err := w.results(w.user(name), v.Id, "")
		ok(t, err)
		if len(r.Offerings) != 1 || r.Offerings[0].Score.Answers != 1 {
			t.Errorf("%s reads %v", name, r)
		}
	}
}

// An offering that is taken from her plan while she fills in the form: the whole answer is refused, nothing is stored, and the next one counts.
func TestEnrolmentRemovedMeanwhile(t *testing.T) {
	w := newWorld(t)
	v := w.open()
	nora := w.user("Nora Keller")
	w.exec(`UPDATE enrolments SET status = 'CANCELLED', cancel_reason = 'REMOVED', cancelled_at = $2 WHERE offering_id = $1::uuid
		AND plan_id IN (SELECT plan_id FROM epoch_plans WHERE student_id = $3::uuid)`, w.theater, w.clock.Now(), w.nora)
	want(t, w.answer(nora, v.Id, "", "", rate(w.holz, 5, ""), rate(w.theater, 4, "")), codes.FailedPrecondition, "offering")
	w.nothing("0", "0")
	ok(t, w.answer(nora, v.Id, "", "", rate(w.holz, 5, "")))
	w.nothing("1", "1")
}

// A class answers at the same moment: every answer is stored once, and afterwards all of them lie in one transaction.
func TestTenAtOnce(t *testing.T) {
	w := newWorld(t)
	v := w.open()
	users := w.ids(`SELECT s.user_id::text FROM students s JOIN epoch_plans p USING (student_id) JOIN enrolments e USING (plan_id)
		WHERE e.offering_id = $1::uuid AND s.user_id IS NOT NULL ORDER BY s.student_id LIMIT 10`, w.geo)
	var wg sync.WaitGroup
	for i, u := range users {
		ctx := w.as(u)
		wg.Go(func() {
			if err := w.answer(ctx, v.Id, "", "Zimmer", rate(w.geo, int32(i%5)+1, "Ja")); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	w.nothing("10", "20")
	if n := w.id(`SELECT count(DISTINCT xmin::text) || ' ' || sum(coalesce(ratings[1], 0)) FROM survey_answers`); n != "1 30" {
		t.Fatalf("transactions and the sum of the ratings: %s", n)
	}
}

// How few can answer about an offering counts only students somebody can answer for: Chloé's mother has no account yet.
func TestSmallGroupCountsWhoCanAnswer(t *testing.T) {
	w := newWorld(t)
	small := func() int32 {
		t.Helper()
		f, err := w.svc.GetSurveyForm(w.user("Nora Keller"), &epochsv1.GetSurveyFormRequest{SurveyId: w.surveyOf("OFFERING")})
		ok(t, err)
		for _, o := range f.Offerings {
			if o.OfferingId == w.theater {
				return o.SmallGroup
			}
		}
		t.Fatal("no Theater in the form")
		return 0
	}
	for _, name := range []string{"Leo Keller", "Mael Wyss", "Chloé Favre"} {
		w.enrol(w.student(name), w.theater, "CONFIRMED", false)
	}
	w.open()
	// Nora, Leo and Mael; nobody can answer for Chloé, whose mother was never invited.
	if n := small(); n != 3 {
		t.Fatalf("%d can answer, want 3", n)
	}
	w.exec(`UPDATE users SET status = 'ACTIVE' WHERE user_id = $1::uuid`, w.userID("Hélène Favre"))
	if n := small(); n != 4 {
		t.Fatalf("%d can answer, want 4", n)
	}
}

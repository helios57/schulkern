package surveys_test

import (
	"context"
	"io"
	"log/slog"
	"strings"
	"testing"
	"time"
	"uuid"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"

	"github.com/helios57/schulkern/backend/internal/clock"
	"github.com/helios57/schulkern/backend/internal/clock/clocktest"
	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/jobs"
	"github.com/helios57/schulkern/backend/internal/core/session"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/surveys"
	commonv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/common/v1"
	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
	"github.com/helios57/schulkern/backend/internal/testfx"
)

// The surveys of slices 2H.1 to 2H.3 against a clone of the fixtures (REQ-CUST-ACAD-032, -033, -068; UJ-19.S14–S18, S40, E13–E18, E31, E35,
// E40, E41). Epoch 2 runs 2026-10-26 to 2026-12-18 with the closing week 2026-12-14 to 2026-12-18.

type site struct {
	t      *testing.T
	pool   *pgxpool.Pool
	clock  *clocktest.FakeClock
	svc    *surveys.Service
	runner *jobs.Runner
	epoch  string
}

func newSite(t *testing.T) *site {
	t.Helper()
	pool := testfx.NewPool(t)
	clk := clocktest.NewFakeClock(at(2026, 12, 14))
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	s := &site{t: t, pool: pool, clock: clk, svc: surveys.NewService(pool, clk, log), runner: jobs.NewRunner(pool, clk, log)}
	s.runner.Register(surveys.JobOpen, s.svc.OpenJob)
	s.runner.Register(surveys.JobRemind, s.svc.RemindJob)
	s.runner.Register(surveys.JobClose, s.svc.CloseJob)
	s.epoch = s.id(`SELECT epoch_id::text FROM epochs WHERE number = 2`)
	return s
}

func at(y, m, d int) time.Time { return time.Date(y, time.Month(m), d, 8, 0, 0, 0, clock.Zurich) }

func date(y, m, d int32) *commonv1.LocalDate { return &commonv1.LocalDate{Year: y, Month: m, Day: d} }

// day moves the clock and runs what is due.
func (s *site) day(y, m, d int) {
	s.t.Helper()
	s.clock.Set(at(y, m, d))
	if _, err := s.runner.RunDue(context.Background()); err != nil {
		s.t.Fatal(err)
	}
}

func (s *site) id(sql string, args ...any) string {
	s.t.Helper()
	var id string
	if err := s.pool.QueryRow(context.Background(), sql, args...).Scan(&id); err != nil {
		s.t.Fatalf("%s: %v", sql, err)
	}
	return id
}

func (s *site) ids(sql string, args ...any) []string {
	s.t.Helper()
	rows, err := s.pool.Query(context.Background(), sql, args...)
	if err != nil {
		s.t.Fatalf("%s: %v", sql, err)
	}
	out, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		s.t.Fatalf("%s: %v", sql, err)
	}
	return out
}

func (s *site) exec(sql string, args ...any) {
	s.t.Helper()
	if _, err := s.pool.Exec(context.Background(), sql, args...); err != nil {
		s.t.Fatalf("%s: %v", sql, err)
	}
}

func (s *site) as(userID string) context.Context {
	s.t.Helper()
	var roles int32
	if err := s.pool.QueryRow(context.Background(), `SELECT roles FROM users WHERE user_id = $1::uuid`, userID).Scan(&roles); err != nil {
		s.t.Fatal(err)
	}
	return session.WithPrincipal(context.Background(), session.Principal{UserID: userID, SessionID: "s", Roles: authz.Role(roles)})
}

func (s *site) userID(name string) string {
	s.t.Helper()
	return s.id(`SELECT user_id::text FROM users WHERE first_name || ' ' || last_name = $1`, name)
}

func (s *site) user(name string) context.Context { return s.as(s.userID(name)) }
func (s *site) admin() context.Context           { return s.user("Karin Tobler") }

func (s *site) student(name string) string {
	s.t.Helper()
	return s.id(`SELECT student_id::text FROM students WHERE first_name || ' ' || last_name = $1`, name)
}

// offering writes a released offering of Epoch 2 with a new module of the kind.
func (s *site) offering(title, kind string, teachers ...string) string {
	s.t.Helper()
	module := s.id(`INSERT INTO modules (title, code, kind, workload_ws, description, owner_user_id, created_at, updated_at)
		VALUES ($1, 'SUR-' || (SELECT 500 + count(*) FROM modules), $2, CASE WHEN $2 = 'STUDY_TIME' THEN NULL ELSE 1 END, 'x', $3::uuid, $4, $4) RETURNING module_id::text`, title, kind, s.userID(teachers[0]), s.clock.Now())
	id := s.id(`INSERT INTO module_offerings (module_id, epoch_id, status, released_at, created_at, updated_at, grid_id)
		VALUES ($1::uuid, $2::uuid, 'RELEASED', $3, $3, $3, (SELECT time_grid_id FROM time_grids WHERE is_default)) RETURNING offering_id::text`, module, s.epoch, s.clock.Now())
	for _, t := range teachers {
		s.exec(`INSERT INTO module_offering_teachers (offering_id, user_id) VALUES ($1::uuid, $2::uuid)`, id, s.userID(t))
	}
	return id
}

// enrol writes an enrolment of the student in the offering with her plan.
func (s *site) enrol(student, offering, state string, trial bool) {
	s.t.Helper()
	s.exec(`INSERT INTO epoch_plans (student_id, epoch_id, target_min_ws, target_max_ws, created_at, updated_at) VALUES ($1::uuid, $2::uuid, 1, 2, $3, $3)
		ON CONFLICT (student_id, epoch_id) DO NOTHING`, student, s.epoch, s.clock.Now())
	s.exec(`INSERT INTO enrolments (plan_id, offering_id, status, trial, warnings, cancelled_at, cancel_reason, created_at, updated_at)
		SELECT plan_id, $2::uuid, $3, $4, CASE WHEN $3 = 'PENDING' THEN '{CLASH}'::text[] ELSE '{}' END,
		       CASE WHEN $3 = 'CANCELLED' THEN $5::timestamptz END, CASE WHEN $3 = 'CANCELLED' THEN 'REMOVED' END, $5, $5
		FROM epoch_plans WHERE student_id = $1::uuid AND epoch_id = $6::uuid`, student, offering, state, trial, s.clock.Now(), s.epoch)
}

func key() string { return uuid.New().String() }

func want(t *testing.T, err error, code codes.Code, message string) {
	t.Helper()
	if status.Code(err) != code || status.Convert(err).Message() != message {
		t.Fatalf("%v, want %v %q", err, code, message)
	}
}

func ok(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

// open opens the survey of Epoch 2 from the day of the clock until the 18th of December.
func (s *site) open() *epochsv1.Survey {
	s.t.Helper()
	z := s.clock.Now().In(clock.Zurich)
	r, err := s.svc.SaveSurvey(s.admin(), &epochsv1.SaveSurveyRequest{IdempotencyKey: key(), Kind: epochsv1.SurveyKind_SURVEY_KIND_OFFERING, EpochId: s.epoch,
		OpensOn: date(int32(z.Year()), int32(z.Month()), int32(z.Day())), ClosesOn: date(2026, 12, 18)})
	ok(s.t, err)
	return r.Survey
}

func rate(offering string, rating int32, comment string) *epochsv1.OfferingAnswer {
	return &epochsv1.OfferingAnswer{OfferingId: offering, Rating: rating, Comment: comment}
}

func (s *site) answer(ctx context.Context, survey, student, surroundings string, offerings ...*epochsv1.OfferingAnswer) error {
	_, err := s.svc.AnswerSurvey(ctx, &epochsv1.AnswerSurveyRequest{IdempotencyKey: key(), SurveyId: survey, StudentId: student, Surroundings: surroundings, Offerings: offerings})
	return err
}

func (s *site) survey(id string) *epochsv1.Survey {
	s.t.Helper()
	r, err := s.svc.ListSurveys(s.admin(), &epochsv1.ListSurveysRequest{})
	ok(s.t, err)
	for _, v := range r.Surveys {
		if v.Id == id {
			return v
		}
	}
	s.t.Fatal("the survey is not listed")
	return nil
}

// told are the names of the accounts with a notice of the kind, in order.
func (s *site) told(kind string) string {
	s.t.Helper()
	return strings.Join(s.ids(`SELECT u.first_name || ' ' || u.last_name FROM notifications n JOIN users u USING (user_id) WHERE n.kind = $1
		ORDER BY u.last_name COLLATE "C", u.first_name COLLATE "C"`, kind), ", ")
}

// world is Epoch 2 on 2026-12-14 as the preconditions of UJ-19 describe it: the four invited OS students have activated their accounts, 52
// of the 55 students hold a confirmed enrolment (not Luca Bianchi, Ben Aeschlimann and Lia Bachmann), Nora 13 rated offerings and Lernzeit,
// Holzwerkstatt II 11 participants, Töpfern 3 and Tim Aebi's trial.
type world struct {
	*site
	holz, toepfern, theater, geo, chor, band, lernzeit string
	nora, mael                                         string
}

func newWorld(t *testing.T) world {
	t.Helper()
	w := world{site: newSite(t)}
	w.exec(`UPDATE users SET status = 'ACTIVE' WHERE user_id IN (SELECT user_id FROM students)`)
	w.holz, w.toepfern = w.offering("Holzwerkstatt II*", "GUIDED", "Lukas Meier"), w.offering("Töpfern*", "GUIDED", "Ruth Ammann")
	w.theater, w.geo = w.offering("Theater*", "GUIDED", "Daniel Ryser"), w.offering("Geografie: Alpen*", "GUIDED", "Petra Lang")
	w.chor, w.band = w.offering("Chor*", "GUIDED", "Miriam Hofer"), w.offering("Schulband*", "GUIDED", "Miriam Hofer")
	w.lernzeit = w.offering("Lernzeit*", "STUDY_TIME", "Miriam Hofer")
	w.nora, w.mael = w.student("Norah Keller"), w.student("Mael Wyss") // the roster has Norah
	for _, o := range []string{w.holz, w.theater, w.geo, w.chor, w.band} {
		w.enrol(w.nora, o, "CONFIRMED", false)
	}
	for _, title := range []string{"A", "B", "C", "D", "E", "F", "G", "H"} {
		w.enrol(w.nora, w.offering("Modul "+title, "TASKS", "Daniel Ryser"), "CONFIRMED", false)
	}
	w.enrol(w.nora, w.lernzeit, "CONFIRMED", false)
	others := w.ids(`SELECT student_id::text FROM students WHERE student_id <> $1::uuid
		AND first_name || ' ' || last_name NOT IN ('Luca Bianchi', 'Ben Aeschlimann', 'Lia Bachmann', 'Mael Wyss', 'Tim Aebi') ORDER BY external_id`, w.nora)
	for i, st := range append([]string{w.mael, w.student("Tim Aebi")}, others...) {
		w.enrol(st, w.geo, "CONFIRMED", false)
		if i < 10 {
			w.enrol(st, w.holz, "CONFIRMED", false)
		}
		if i >= 20 && i < 23 {
			w.enrol(st, w.toepfern, "CONFIRMED", false)
		}
	}
	w.enrol(w.student("Tim Aebi"), w.toepfern, "CONFIRMED", true)
	// None of these asks anybody: study time, a request, a place on the waitlist and a removed enrolment.
	luca := w.student("Luca Bianchi")
	w.enrol(luca, w.lernzeit, "CONFIRMED", false)
	w.enrol(luca, w.holz, "WAITLISTED", false)
	w.enrol(luca, w.chor, "CANCELLED", false)
	w.enrol(luca, w.theater, "PENDING", false)
	return w
}

// UJ-19.S14: the survey of the closing week asks the 52 students with a confirmed enrolment through 65 accounts, one notice each; the
// reminder reaches only those who have not answered, once a day, and its answer says nothing about them.
func TestOpenAndRemind(t *testing.T) {
	w := newWorld(t)
	list, err := w.svc.ListSurveys(w.admin(), &epochsv1.ListSurveysRequest{})
	ok(t, err)
	var proposed *epochsv1.SurveyEpoch
	for _, e := range list.Epochs {
		if e.Epoch.Number == 2 {
			proposed = e
		}
	}
	if len(list.Surveys) != 0 || proposed == nil || !proto.Equal(proposed.OpensOn, date(2026, 12, 14)) || !proto.Equal(proposed.ClosesOn, date(2026, 12, 18)) {
		t.Fatalf("the proposal: %v", list)
	}
	v := w.open()
	if v.State != epochsv1.SurveyState_SURVEY_STATE_OPEN || v.Asked != 52 || v.Answered != 0 || v.EpochNumber != 2 || v.YearName != "2026/27" {
		t.Fatalf("the survey: %v", v)
	}
	if n := w.id(`SELECT count(*) || ' ' || count(DISTINCT user_id) FROM notifications WHERE kind = $1`, surveys.KindOpen); n != "65 65" {
		t.Fatalf("notices and accounts: %s", n)
	}
	told := w.told(surveys.KindOpen)
	for name, asked := range map[string]bool{"Nora Keller": true, "Tim Aebi": true, "Reto Wyss": true, "Sandra Wyss": true, "Thomas Zaugg": true, "Joel Stalder": true,
		"Luca Bianchi": false, "Hélène Favre": false, "Lukas Meier": false, "Daniela Aeschlimann": false, "Sabine Bachmann": false} {
		if strings.Contains(told, name) != asked {
			t.Errorf("%s told: %v, want %v", name, !asked, asked)
		}
	}
	// Mirjam Keller is told for Leo, who has no login, and not for Nora, who answers herself.
	ok(t, w.answer(w.user("Mirjam Keller"), v.Id, w.student("Leo Keller"), "", rate(w.geo, 4, "")))
	ok(t, w.answer(w.user("Nora Keller"), v.Id, "", "", rate(w.holz, 5, "")))
	w.day(2026, 12, 16)
	r, err := w.svc.SendSurveyReminder(w.admin(), &epochsv1.SendSurveyReminderRequest{IdempotencyKey: key(), SurveyId: v.Id})
	ok(t, err)
	if !proto.Equal(r.Survey.RemindedOn, date(2026, 12, 16)) || r.Survey.Answered != 2 {
		t.Fatalf("after the reminder: %v", r.Survey)
	}
	reminded := w.told(surveys.KindReminder)
	if n := w.id(`SELECT count(*)::text FROM notifications WHERE kind = $1`, surveys.KindReminder); n != "63" || strings.Contains(reminded, "Keller") || !strings.Contains(reminded, "Tim Aebi") {
		t.Fatalf("%s reminded: %s", n, reminded)
	}
	_, err = w.svc.SendSurveyReminder(w.admin(), &epochsv1.SendSurveyReminderRequest{IdempotencyKey: key(), SurveyId: v.Id})
	want(t, err, codes.FailedPrecondition, "reminded_today")
	w.day(2026, 12, 19)
	_, err = w.svc.SendSurveyReminder(w.admin(), &epochsv1.SendSurveyReminderRequest{IdempotencyKey: key(), SurveyId: v.Id})
	want(t, err, codes.FailedPrecondition, "not_open")
}

// UJ-19.S15: Nora's form lists her 13 offerings without Lernzeit, says where few can answer, and is empty of questions once it is sent.
func TestForm(t *testing.T) {
	w := newWorld(t)
	v := w.open()
	nora := w.user("Nora Keller")
	mine, err := w.svc.ListMySurveys(nora, &epochsv1.ListMySurveysRequest{})
	ok(t, err)
	if len(mine.Surveys) != 1 || mine.Surveys[0].StudentId != w.nora || mine.Surveys[0].StudentName != "" || mine.Surveys[0].Answered {
		t.Fatalf("her surveys: %v", mine)
	}
	f, err := w.svc.GetSurveyForm(nora, &epochsv1.GetSurveyFormRequest{SurveyId: v.Id})
	ok(t, err)
	groups := map[string]int32{}
	for _, o := range f.Offerings {
		groups[o.OfferingId] = o.SmallGroup
	}
	if len(f.Offerings) != 13 || groups[w.lernzeit] != 0 || groups[w.holz] != 0 || groups[w.theater] != 1 || f.Questions.Offering.De != "Wie hat dir dieses Angebot gefallen?" {
		t.Fatalf("the form: %v", f)
	}
	ok(t, w.answer(nora, v.Id, "", "Die Zimmer sind im Winter zu kalt.", rate(w.holz, 5, "Mehr Zeit an der Drechselbank wäre gut."), rate(w.theater, 4, ""), rate(w.geo, 3, "")))
	if got := w.survey(v.Id); got.Answered != 1 || got.Asked != 52 {
		t.Fatalf("after her answer: %v", got)
	}
	f, err = w.svc.GetSurveyForm(nora, &epochsv1.GetSurveyFormRequest{SurveyId: v.Id})
	ok(t, err)
	if !f.Survey.Answered || len(f.Offerings) != 0 {
		t.Fatalf("the sent form: %v", f)
	}
	// Reto and Sandra answer for Mael, whose name the form of a guardian carries; staff and strangers have none.
	mine, err = w.svc.ListMySurveys(w.user("Sandra Wyss"), &epochsv1.ListMySurveysRequest{})
	ok(t, err)
	if len(mine.Surveys) != 1 || mine.Surveys[0].StudentName != "Mael" {
		t.Fatalf("Sandra's surveys: %v", mine)
	}
	// Mirjam's list holds Leo and not Nora.
	mine, err = w.svc.ListMySurveys(w.user("Mirjam Keller"), &epochsv1.ListMySurveysRequest{})
	ok(t, err)
	if len(mine.Surveys) != 1 || mine.Surveys[0].StudentName != "Leo" {
		t.Fatalf("Mirjam's surveys: %v", mine)
	}
	_, err = w.svc.ListMySurveys(w.user("Lukas Meier"), &epochsv1.ListMySurveysRequest{})
	want(t, err, codes.PermissionDenied, "permission denied")
}

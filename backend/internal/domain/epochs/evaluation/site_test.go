package evaluation_test

import (
	"context"
	"io"
	"log/slog"
	"testing"
	"time"
	"uuid"

	"github.com/jackc/pgx/v5/pgxpool"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/helios57/schulkern/backend/internal/clock"
	"github.com/helios57/schulkern/backend/internal/clock/clocktest"
	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/jobs"
	"github.com/helios57/schulkern/backend/internal/core/notify"
	"github.com/helios57/schulkern/backend/internal/core/session"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/catalog"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/completions"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/evaluation"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/offerings"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/plans"
	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
	"github.com/helios57/schulkern/backend/internal/testfx"
)

// A clone of the fixtures on 2026-10-06. Epoch 2 runs 2026-10-26 to 2026-12-18 with the closing week 2026-12-14 to 2026-12-18, and Epoch
// 3 starts on 2027-01-04.
type site struct {
	t      *testing.T
	pool   *pgxpool.Pool
	clock  *clocktest.FakeClock
	svc    *evaluation.Service
	sheets *completions.Service
	plans  *plans.Service
	off    *offerings.Service
	runner *jobs.Runner
}

func newSite(t *testing.T) *site {
	t.Helper()
	pool := testfx.NewPool(t)
	clk := clocktest.NewFakeClock(time.Date(2026, 10, 6, 10, 0, 0, 0, clock.Zurich))
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	p, off := plans.NewService(pool, clk, log), offerings.NewService(pool, clk, log)
	off.Places = p
	off.UseOverrides(p.Overrides())
	s := &site{t: t, pool: pool, clock: clk, svc: evaluation.NewService(pool, clk, log, plans.PlanFor, nil), sheets: completions.NewService(pool, clk, log), plans: p, off: off}
	s.exec(`DELETE FROM background_jobs`)
	s.runner = s.newRunner()
	return s
}

// newRunner is the job runner of a server: a second one stands for a restart.
func (s *site) newRunner() *jobs.Runner {
	r := jobs.NewRunner(s.pool, s.clock, slog.New(slog.NewTextHandler(io.Discard, nil)))
	for kind, h := range s.svc.Jobs() {
		r.Register(kind, h)
	}
	return r
}

func (s *site) exec(sql string, args ...any) {
	s.t.Helper()
	if _, err := s.pool.Exec(context.Background(), sql, args...); err != nil {
		s.t.Fatalf("%s: %v", sql, err)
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

func (s *site) n(sql string, args ...any) int {
	s.t.Helper()
	var n int
	if err := s.pool.QueryRow(context.Background(), sql, args...).Scan(&n); err != nil {
		s.t.Fatalf("%s: %v", sql, err)
	}
	return n
}

func (s *site) as(userID string) context.Context {
	s.t.Helper()
	var roles int32
	if err := s.pool.QueryRow(context.Background(), `SELECT roles FROM users WHERE user_id = $1::uuid`, userID).Scan(&roles); err != nil {
		s.t.Fatal(err)
	}
	return session.WithPrincipal(context.Background(), session.Principal{UserID: userID, SessionID: "s", Roles: authz.Role(roles)})
}

func (s *site) staff(role authz.Role) context.Context {
	s.t.Helper()
	return s.as(s.id(`SELECT user_id::text FROM users WHERE roles & $1 <> 0 ORDER BY user_id LIMIT 1`, int32(role)))
}

func (s *site) userID(first, last string) string {
	s.t.Helper()
	return s.id(`SELECT user_id::text FROM users WHERE first_name = $1 AND last_name = $2`, first, last)
}

func (s *site) student(first, last string) string {
	s.t.Helper()
	return s.id(`SELECT student_id::text FROM students WHERE first_name = $1 AND last_name = $2`, first, last)
}

func (s *site) coachOf(student string) string {
	s.t.Helper()
	return s.id(`SELECT coalesce(se.coach_user_id, c.class_teacher_user_id)::text FROM student_enrollments se JOIN classes c ON c.class_id = se.class_id
		WHERE se.student_id = $1::uuid AND se.active_period @> '2026-10-06'::date`, student)
}

func (s *site) accountOf(student string) string {
	s.t.Helper()
	return s.id(`SELECT coalesce(user_id::text, '') FROM students WHERE student_id = $1::uuid`, student)
}

// parents are the guardians of the student with custody or academic view who have an account.
func (s *site) parents(student string) []string {
	s.t.Helper()
	var out []string
	if err := s.pool.QueryRow(context.Background(), `SELECT coalesce(array_agg(g.user_id::text), '{}') FROM student_guardians sg JOIN guardians g USING (guardian_id)
		JOIN users u ON u.user_id = g.user_id WHERE sg.student_id = $1::uuid AND (sg.custody OR sg.academic_view) AND NOT sg.info_only
		AND u.status <> 'NOT_INVITED'`, student).Scan(&out); err != nil {
		s.t.Fatal(err)
	}
	return out
}

func (s *site) epoch(number int) string {
	s.t.Helper()
	return s.id(`SELECT e.epoch_id::text FROM epochs e JOIN academic_years y USING (academic_year_id) WHERE e.number = $1 AND y.period @> '2026-10-06'::date`, number)
}

func (s *site) at(y, m, d, hour int) {
	s.clock.Set(time.Date(y, time.Month(m), d, hour, 0, 0, 0, clock.Zurich))
}

// run lets the due jobs run.
func (s *site) run() {
	s.t.Helper()
	if _, err := s.runner.RunDue(context.Background()); err != nil {
		s.t.Fatal(err)
	}
	if n := s.n(`SELECT count(*) FROM background_jobs WHERE status NOT IN ('QUEUED', 'DONE') OR attempts > 1`); n != 0 {
		s.t.Fatalf("%d jobs failed", n)
	}
}

// saveEpoch saves the epoch as the school admin does, moved by some days, which queues its jobs.
func (s *site) saveEpoch(number, moveFirst int) {
	s.t.Helper()
	ctx := context.Background()
	e, err := catalog.Find(ctx, s.pool, s.epoch(number))
	if err != nil {
		s.t.Fatal(err)
	}
	d := &epochsv1.EpochDates{FirstDay: catalog.DateProto(e.First.AddDate(0, 0, moveFirst)), LastDay: catalog.DateProto(e.Last),
		EnrolmentFirstDay: catalog.DateProto(e.EnrolFirst), EnrolmentLastDay: catalog.DateProto(e.EnrolLast), EnrolmentClosesAt: e.ClosesAt,
		ClosingFirstDay: catalog.DateProto(e.ClosingFirst), ClosingLastDay: catalog.DateProto(e.ClosingLast)}
	if _, err := catalog.NewService(s.pool, s.clock, quietLog()).SaveEpoch(s.staff(authz.RoleSchoolAdmin), &epochsv1.SaveEpochRequest{IdempotencyKey: key(), Id: e.ID, Dates: d}); err != nil {
		s.t.Fatal(err)
	}
}

func quietLog() *slog.Logger { return slog.New(slog.NewTextHandler(io.Discard, nil)) }

func key() string { return uuid.New().String() }

func code(err error) codes.Code { return status.Code(err) }

func says(err error) string { return status.Convert(err).Message() }

// offering creates and releases an offering of a module in Epoch 2 and enrols the students as the school admin does.
func (s *site) offering(module string, weekday, first, last int, students ...string) string {
	s.t.Helper()
	return s.offeringIn(s.epoch(2), module, weekday, first, last, students...)
}

// offeringIn is offering in another epoch.
func (s *site) offeringIn(epoch, module string, weekday, first, last int, students ...string) string {
	s.t.Helper()
	admin := s.staff(authz.RoleSchoolAdmin)
	made, err := s.off.CreateOffering(admin, &epochsv1.CreateOfferingRequest{IdempotencyKey: key(),
		TeacherId: s.id(`SELECT owner_user_id::text FROM modules WHERE title = $1`, module),
		ModuleId:  s.id(`SELECT module_id::text FROM modules WHERE title = $1`, module),
		Fields:    &epochsv1.OfferingFields{EpochId: epoch, Weekday: int32(weekday), FirstWindow: int32(first), LastWindow: int32(last)}})
	if err != nil {
		s.t.Fatalf("offering %s: %v", module, err)
	}
	if _, err := s.off.ReleaseOffering(admin, &epochsv1.ReleaseOfferingRequest{IdempotencyKey: key(), OfferingId: made.Offering.Id, OverrideReason: "test"}); err != nil {
		s.t.Fatalf("release %s: %v", module, err)
	}
	for _, st := range students {
		if _, err := s.plans.Enrol(admin, &epochsv1.EnrolRequest{IdempotencyKey: key(), StudentId: st, OfferingId: made.Offering.Id}); err != nil {
			s.t.Fatalf("enrol %s: %v", st, err)
		}
	}
	return made.Offering.Id
}

func (s *site) teacherOf(offering string) string {
	s.t.Helper()
	return s.id(`SELECT user_id::text FROM module_offering_teachers WHERE offering_id = $1::uuid LIMIT 1`, offering)
}

// selfModule inserts an approved self module of a student in Epoch 2.
func (s *site) selfModule(student string) string {
	s.t.Helper()
	return s.selfModuleIn(student, s.epoch(2))
}

func (s *site) selfModuleIn(student, epoch string) string {
	s.t.Helper()
	return s.id(`INSERT INTO self_modules (student_id, epoch_id, title, workload_ws, state, submitted_at, decided_at, created_at, updated_at)
		VALUES ($1::uuid, $2::uuid, 'Solar-Wetterstation', 1.5, 'APPROVED', $3, $3, $3, $3) RETURNING self_module_id::text`, student, epoch, s.clock.Now())
}

const (
	done    = epochsv1.CompletionStatus_COMPLETION_STATUS_COMPLETED
	notDone = epochsv1.CompletionStatus_COMPLETION_STATUS_NOT_COMPLETED
	upgrade = epochsv1.CompletionStatus_COMPLETION_STATUS_COMPLETED_UPGRADE
	remove  = epochsv1.CompletionStatus_COMPLETION_STATUS_REMOVAL_REQUESTED
)

// recordErr records a status for students as the person.
func (s *site) recordErr(who, offering string, st epochsv1.CompletionStatus, students ...string) error {
	entries := make([]*epochsv1.CompletionEntry, len(students))
	for i, id := range students {
		entries[i] = &epochsv1.CompletionEntry{StudentId: id, Status: st}
	}
	_, err := s.sheets.RecordCompletions(s.as(who), &epochsv1.RecordCompletionsRequest{IdempotencyKey: key(), OfferingId: offering, Entries: entries})
	return err
}

func (s *site) record(who, offering string, st epochsv1.CompletionStatus, students ...string) {
	s.t.Helper()
	if err := s.recordErr(who, offering, st, students...); err != nil {
		s.t.Fatal(err)
	}
}

// told counts the notices of a kind a person has, about a subject or a related record when one is given.
func (s *site) told(kind, user string, about ...string) int {
	s.t.Helper()
	if user == "" {
		return 0
	}
	if len(about) == 0 {
		return s.n(`SELECT count(*) FROM notifications WHERE kind = $1 AND user_id = $2::uuid`, kind, user)
	}
	return s.n(`SELECT count(*) FROM notifications WHERE kind = $1 AND user_id = $2::uuid AND (subject_id = $3::uuid OR related_id = $3::uuid)`, kind, user, about[0])
}

func (s *site) all(kind string) int {
	s.t.Helper()
	return s.n(`SELECT count(*) FROM notifications WHERE kind = $1`, kind)
}

// plant makes every write of the kind fail until the returned function is called (a trigger that raises).
func (s *site) plant(table, op string) func() {
	s.t.Helper()
	s.exec(`CREATE OR REPLACE FUNCTION planted_failure() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN RAISE EXCEPTION 'planted'; END $$`)
	s.exec(`CREATE TRIGGER planted BEFORE ` + op + ` ON ` + table + ` FOR EACH ROW EXECUTE FUNCTION planted_failure()`)
	return func() { s.exec(`DROP TRIGGER planted ON ` + table) }
}

// reminder is the stored payload of a teacher's reminder of Epoch 2, doneWith that of the notice with some still open.
func reminder(module, count string) []byte {
	return notify.Params{Before: "2", After: module, Message: count}.Marshal()
}

func doneWith(open string) []byte { return notify.Params{Before: "2", After: open}.Marshal() }

// plansTeacher is the teacher's side of the plans, for her to-dos.
func plansTeacher(s *site) *plans.TeacherService { return plans.NewTeacherService(s.plans) }

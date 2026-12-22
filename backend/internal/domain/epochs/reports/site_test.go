package reports_test

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"strings"
	"testing"
	"time"
	"uuid"

	"github.com/jackc/pgx/v5/pgxpool"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"

	"github.com/helios57/schulkern/backend/internal/clock"
	"github.com/helios57/schulkern/backend/internal/clock/clocktest"
	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/session"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/reports"
	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
	"github.com/helios57/schulkern/backend/internal/testfx"
)

// The statuses of a completion sheet as the table keeps them.
const (
	done     = "COMPLETED"
	upgraded = "COMPLETED_UPGRADE"
	attended = "ATTENDED"
	notDone  = "NOT_COMPLETED"
	missing  = "WORK_MISSING"
	removal  = "REMOVAL_REQUESTED"
	open     = ""
)

// site is a clone of the fixtures on 2026-12-19, the day after Epoch 2 (2026-10-26 to 2026-12-18). The reports only read, so the
// modules, plans and completions are written into the tables: every number of a test stands next to its expected sum.
type site struct {
	t     *testing.T
	pool  *pgxpool.Pool
	clock *clocktest.FakeClock
	svc   *reports.Service
	codes int
}

func newSite(t *testing.T) *site {
	t.Helper()
	pool := testfx.NewPool(t)
	clk := clocktest.NewFakeClock(time.Date(2026, 12, 19, 10, 0, 0, 0, clock.Zurich))
	return &site{t: t, pool: pool, clock: clk, svc: reports.NewService(pool, clk, slog.New(slog.NewTextHandler(io.Discard, nil))), codes: 500}
}

func (s *site) exec(sql string, args ...any) {
	s.t.Helper()
	if _, err := s.pool.Exec(context.Background(), sql, args...); err != nil {
		s.t.Fatalf("%s: %v", sql, err)
	}
}

func one[T any](s *site, sql string, args ...any) T {
	s.t.Helper()
	var v T
	if err := s.pool.QueryRow(context.Background(), sql, args...).Scan(&v); err != nil {
		s.t.Fatalf("%s: %v", sql, err)
	}
	return v
}

func (s *site) id(sql string, args ...any) string { s.t.Helper(); return one[string](s, sql, args...) }
func (s *site) n(sql string, args ...any) int     { s.t.Helper(); return one[int](s, sql, args...) }

func (s *site) at(y, m, d int) {
	s.clock.Set(time.Date(y, time.Month(m), d, 10, 0, 0, 0, clock.Zurich))
}

func (s *site) as(userID string) context.Context {
	s.t.Helper()
	roles := one[int32](s, `SELECT roles FROM users WHERE user_id = $1::uuid`, userID)
	return session.WithPrincipal(context.Background(), session.Principal{UserID: userID, SessionID: "s", Roles: authz.Role(roles)})
}

func (s *site) user(name string) string {
	s.t.Helper()
	return s.id(`SELECT user_id::text FROM users WHERE first_name || ' ' || last_name = $1`, name)
}

func (s *site) staff(role authz.Role) context.Context {
	s.t.Helper()
	return s.as(s.id(`SELECT user_id::text FROM users WHERE roles & $1 <> 0 ORDER BY user_id LIMIT 1`, int32(role)))
}

func (s *site) student(name string) string {
	s.t.Helper()
	return s.id(`SELECT student_id::text FROM students WHERE first_name || ' ' || last_name = $1`, name)
}

// account is the account of a student, made for one who has none.
func (s *site) account(student string) context.Context {
	s.t.Helper()
	if s.n(`SELECT count(*) FROM students WHERE student_id = $1::uuid AND user_id IS NULL`, student) == 1 {
		s.exec(`WITH u AS (INSERT INTO users (first_name, last_name, email, roles, status, preferred_locale, created_at, updated_at)
			SELECT first_name, last_name, lower(first_name || '.' || student_id::text) || '@example.ch', $2, 'ACTIVE', 'de-CH', $3, $3 FROM students WHERE student_id = $1::uuid RETURNING user_id)
			UPDATE students SET user_id = u.user_id FROM u WHERE student_id = $1::uuid`, student, int32(authz.RoleStudentOS), s.clock.Now())
	}
	return s.as(s.id(`SELECT user_id::text FROM students WHERE student_id = $1::uuid`, student))
}

// guardian is a guardian of the student with an account; info picks the one who is only informed.
func (s *site) guardian(student string, info bool) context.Context {
	s.t.Helper()
	return s.as(s.id(`SELECT g.user_id::text FROM student_guardians sg JOIN guardians g USING (guardian_id)
		WHERE sg.student_id = $1::uuid AND sg.info_only = $2 AND g.user_id IS NOT NULL ORDER BY g.user_id LIMIT 1`, student, info))
}

func (s *site) epoch(number int) string {
	s.t.Helper()
	return s.id(`SELECT e.epoch_id::text FROM epochs e JOIN academic_years y USING (academic_year_id) WHERE e.number = $1 AND y.period @> '2026-12-19'::date`, number)
}

// level sets the student's level by name, by hand for the school year.
func (s *site) level(student, name string) {
	s.t.Helper()
	s.exec(`INSERT INTO student_levels (student_id, academic_year_id, level_id, set_at)
		SELECT $1::uuid, y.academic_year_id, l.level_id, $3 FROM academic_years y, school_levels l WHERE y.period @> '2026-12-19'::date AND l.name = $2
		ON CONFLICT (student_id, academic_year_id) DO UPDATE SET level_id = EXCLUDED.level_id`, student, name, s.clock.Now())
}

// evaluate sets how a level is evaluated.
func (s *site) evaluate(level, mode string) {
	s.t.Helper()
	s.exec(`INSERT INTO level_evaluations (level_id, mode, updated_at) SELECT level_id, $2, $3 FROM school_levels WHERE name = $1
		ON CONFLICT (level_id) DO UPDATE SET mode = EXCLUDED.mode`, level, mode, s.clock.Now())
}

// mod is a module for offer: ws in tenths, 0 for none.
type mod struct {
	title, subject, kind string
	ws                   int
}

// offer writes a released offering of a new module in an epoch, taught by Petra Lang.
func (s *site) offer(epoch int, m mod) string {
	s.t.Helper()
	s.codes++
	if m.kind == "" {
		m.kind = "GUIDED"
	}
	id := s.id(`WITH m AS (INSERT INTO modules (code, title, subject_id, kind, workload_ws, description, owner_user_id, created_at, updated_at)
		VALUES ('ZZZ-' || $1::integer, $2, (SELECT subject_id FROM subjects WHERE name = NULLIF($3, '')), $4,
		        CASE WHEN $4 IN ('STUDY_TIME', 'OFFER') THEN NULL ELSE greatest($5::integer, 10)::numeric / 10 END, 'Text', $7::uuid, $8, $8) RETURNING module_id)
		INSERT INTO module_offerings (module_id, epoch_id, workload_ws, status, released_at, created_at, updated_at)
		SELECT module_id, $6::uuid, NULLIF($5::integer, 0)::numeric / 10, 'RELEASED', $8, $8, $8 FROM m RETURNING offering_id::text`,
		s.codes, m.title, m.subject, m.kind, m.ws, s.epoch(epoch), s.user("Petra Lang"), s.clock.Now())
	s.exec(`INSERT INTO module_offering_teachers (offering_id, user_id) VALUES ($1::uuid, $2::uuid)`, id, s.user("Petra Lang"))
	return id
}

// plan makes the student's plan of an epoch with the band 22–24 and returns it.
func (s *site) plan(student string, epoch int) string {
	s.t.Helper()
	s.exec(`INSERT INTO epoch_plans (student_id, epoch_id, state, target_min_ws, target_max_ws, created_at, updated_at)
		VALUES ($1::uuid, $2::uuid, 'CONFIRMED', 22, 24, $3, $3) ON CONFLICT (student_id, epoch_id) DO NOTHING`, student, s.epoch(epoch), s.clock.Now())
	return s.id(`SELECT plan_id::text FROM epoch_plans WHERE student_id = $1::uuid AND epoch_id = $2::uuid`, student, s.epoch(epoch))
}

// enrol writes a confirmed enrolment with its completion ("" for none) and returns it.
func (s *site) enrol(student, offering string, epoch int, completion string) string {
	s.t.Helper()
	id := s.id(`INSERT INTO enrolments (plan_id, offering_id, status, created_at, updated_at) VALUES ($1::uuid, $2::uuid, 'CONFIRMED', $3, $3) RETURNING enrolment_id::text`,
		s.plan(student, epoch), offering, s.clock.Now())
	if completion != open {
		s.exec(`INSERT INTO module_completions (enrolment_id, status, upgrades, recorded_at) VALUES ($1::uuid, $2, '', $3)`, id, completion, s.clock.Now())
	}
	return id
}

// take offers a module and enrols the student in it.
func (s *site) take(student string, epoch int, m mod, completion string) string {
	s.t.Helper()
	return s.enrol(student, s.offer(epoch, m), epoch, completion)
}

// selfModule writes an approved self module with its completion.
func (s *site) selfModule(student string, epoch int, title string, ws int, completion string) string {
	s.t.Helper()
	id := s.id(`INSERT INTO self_modules (student_id, epoch_id, title, workload_ws, state, submitted_at, decided_by, decided_at, created_at, updated_at)
		VALUES ($1::uuid, $2::uuid, $3, $4::numeric / 10, 'APPROVED', $5, $6::uuid, $5, $5, $5) RETURNING self_module_id::text`,
		student, s.epoch(epoch), title, ws, s.clock.Now(), s.user("Lukas Meier"))
	if completion != open {
		s.exec(`INSERT INTO self_module_completions (self_module_id, status, comment, recorded_at) VALUES ($1::uuid, $2, 'Die Station läuft.', $3)`, id, completion, s.clock.Now())
	}
	return id
}

// norasEpoch2 writes the fixture of UJ-02: 13 modules with 19 WS and the self module of 1.5 WS; Deutsch: Rechtschreibung (1.5 WS) is not
// completed, everything else is, so 19 of 20.5 WS and 13 of 14 modules; a Lernzeit beside them.
func (s *site) norasEpoch2(nora string) (recht string) {
	s.t.Helper()
	for _, m := range []mod{
		{"Geschichte: Entdeckungen", "Geschichte", "GUIDED_TASKS", 15}, {"Englisch A2", "Englisch", "GUIDED_TASKS", 15},
		{"Mathematik: Prozentrechnen", "Mathematik", "GUIDED_TASKS", 15}, {"Französisch B1", "Französisch", "", 15},
		{"Geografie: Alpen", "Geografie", "GUIDED_TASKS", 15}, {"Deutsch: Erzählen", "Deutsch", "GUIDED_TASKS", 15},
		{"Chor", "", "", 10}, {"Naturlehre: Wasser", "Naturlehre", "GUIDED_TASKS", 15}, {"Geometrie: Dreiecke", "Mathematik", "", 10},
		{"Theater", "Theater", "", 20}, {"Klassenrat", "", "", 10},
	} {
		s.take(nora, 2, m, done)
	}
	holz := s.take(nora, 2, mod{"Holzwerkstatt II", "Werken", "", 20}, done)
	s.exec(`UPDATE module_completions SET tests_percent = 85, tasks_percent = 90, comment = 'Sorgfältig gearbeitet.' WHERE enrolment_id = $1::uuid`, holz)
	recht = s.take(nora, 2, mod{"Deutsch: Rechtschreibung", "Deutsch", "GUIDED_TASKS", 15}, notDone)
	s.exec(`UPDATE module_completions SET tests_percent = 45, tasks_percent = 60, comment = 'Drei Aufträge fehlen.' WHERE enrolment_id = $1::uuid`, recht)
	s.take(nora, 2, mod{"Lernzeit", "", "STUDY_TIME", 0}, open)
	s.selfModule(nora, 2, "Solar-Wetterstation", 15, done)
	return recht
}

func (s *site) report(ctx context.Context, student, epoch string) (*epochsv1.EpochReport, error) {
	r, err := s.svc.GetEpochReport(ctx, &epochsv1.GetEpochReportRequest{StudentId: student, EpochId: epoch})
	return r.GetReport(), err
}

func (s *site) must(student string, epoch int) *epochsv1.EpochReport {
	s.t.Helper()
	r, err := s.report(s.staff(authz.RoleSchoolAdmin), student, s.epoch(epoch))
	if err != nil {
		s.t.Fatal(err)
	}
	return r
}

// says is the code and the message of an error: "PermissionDenied student".
func says(err error) string {
	st := status.Convert(err)
	if st.Code() == codes.OK {
		return ""
	}
	return st.Code().String() + " " + st.Message()
}

// figures writes sums as "enrolled/completed/open/not completed WS, modules/completed/open/not completed, percent", in tenths of a WS.
func figures(f *epochsv1.ReportFigures) string {
	unit := "ws"
	if f.GetByModules() {
		unit = "modules"
	}
	return fmt.Sprintf("%d/%d/%d/%d %d/%d/%d/%d %d%% %s", f.GetEnrolledTenths(), f.GetCompletedTenths(), f.GetOpenTenths(), f.GetNotCompletedTenths(),
		f.GetModules(), f.GetCompletedModules(), f.GetOpenModules(), f.GetNotCompletedModules(), f.GetPercent(), unit)
}

func subjects(list []*epochsv1.SubjectFigures) string {
	var out []string
	for _, x := range list {
		name := x.Name
		if name == "" {
			name = strings.TrimPrefix(x.Group.String(), "SUBJECT_GROUP_")
		}
		out = append(out, fmt.Sprintf("%s %d/%d", name, x.Figures.CompletedTenths, x.Figures.EnrolledTenths))
	}
	return strings.Join(out, ", ")
}

func newKey() string { return uuid.New().String() }

func protoSize(m proto.Message) int { return proto.Size(m) }

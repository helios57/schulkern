package weekplans_test

import (
	"context"
	"log/slog"
	"strings"
	"testing"
	"time"
	"uuid"

	"github.com/jackc/pgx/v5/pgxpool"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/helios57/schulkern/backend/internal/clock"
	"github.com/helios57/schulkern/backend/internal/clock/clocktest"
	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/blob"
	"github.com/helios57/schulkern/backend/internal/core/people"
	"github.com/helios57/schulkern/backend/internal/core/session"
	"github.com/helios57/schulkern/backend/internal/crypto"
	"github.com/helios57/schulkern/backend/internal/domain/weekplans"
	commonv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/common/v1"
	weekplansv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/weekplans/v1"
	"github.com/helios57/schulkern/backend/internal/testfx"
)

// goals is the feature with the epochs in these tests.
type goals struct{ of, text string }

func (g goals) GoalOf(_ context.Context, _ people.Querier, _ time.Time, student string) (string, error) {
	if student == g.of {
		return g.text, nil
	}
	return "", nil
}

type site struct {
	t                *testing.T
	pool             *pgxpool.Pool
	clock            *clocktest.FakeClock
	log              *strings.Builder
	svc              *weekplans.Service
	admin            *weekplans.Settings
	norah, leo, mael string
	blobs            *blob.Store
}

// newSite is the school on Monday 2027-01-11: Lukas Meier coaches Norah (a login of her own), Leo and Mael (none); Mirjam Keller is the guardian of Norah
// and Leo. The levels of Norah and of Leo work with week plans.
func newSite(t *testing.T) *site {
	t.Helper()
	keys, err := crypto.ParseKeys(crypto.NewKeySpec())
	if err != nil {
		t.Fatal(err)
	}
	s := &site{t: t, pool: testfx.NewPool(t), clock: clocktest.NewFakeClock(testfx.FixtureStart()), log: &strings.Builder{}}
	s.norah, s.leo, s.mael = s.student("Norah Keller"), s.student("Leo Keller"), s.student("Mael Wyss")
	if s.blobs, err = blob.Open(t.TempDir()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.blobs.Close() })
	hooks := &people.Hooks{}
	hooks.SetGoals(goals{s.leo, "Ich lese jeden Tag."})
	s.svc = weekplans.NewService(s.pool, s.clock, slog.New(slog.NewTextHandler(s.log, nil)), keys, hooks, s.blobs)
	s.admin = s.svc.Settings()
	for _, name := range []string{"Primarschule", "Orientierungsschule"} {
		_, err := s.admin.SaveWeekPlanLevel(s.as("Karin Tobler"), &weekplansv1.SaveWeekPlanLevelRequest{IdempotencyKey: key(), LevelId: s.level(name), Enabled: true, Areas: []string{"Lesen", "Rechnen"}})
		s.ok(err)
	}
	return s
}

func (s *site) level(name string) string {
	return s.text(`SELECT level_id::text FROM school_levels WHERE name = $1`, name)
}

func (s *site) text(sql string, args ...any) string {
	s.t.Helper()
	var v string
	if err := s.pool.QueryRow(context.Background(), sql, args...).Scan(&v); err != nil {
		s.t.Fatalf("%s: %v", sql, err)
	}
	return v
}

func (s *site) exec(sql string, args ...any) {
	s.t.Helper()
	if _, err := s.pool.Exec(context.Background(), sql, args...); err != nil {
		s.t.Fatalf("%s: %v", sql, err)
	}
}

func (s *site) student(name string) string {
	s.t.Helper()
	return s.text(`SELECT student_id::text FROM students WHERE first_name || ' ' || last_name = $1`, name)
}

func (s *site) person(name string) string {
	s.t.Helper()
	return s.text(`SELECT user_id::text FROM users WHERE first_name || ' ' || last_name = $1 UNION SELECT user_id::text FROM students WHERE first_name || ' ' || last_name = $1 AND user_id IS NOT NULL`, name)
}

// as is a call of a person.
func (s *site) as(name string) context.Context {
	s.t.Helper()
	id := s.person(name)
	var roles int32
	s.ok(s.pool.QueryRow(context.Background(), `SELECT roles FROM users WHERE user_id = $1::uuid`, id).Scan(&roles))
	return session.WithPrincipal(context.Background(), session.Principal{UserID: id, SessionID: key(), Roles: authz.Role(roles)})
}

func key() string { return uuid.New().String() }

func (s *site) ok(err error) {
	s.t.Helper()
	if err != nil {
		s.t.Fatal(err)
	}
}

func (s *site) want(what string, err error, code codes.Code, message string) {
	s.t.Helper()
	if status.Code(err) != code || status.Convert(err).Message() != message {
		s.t.Errorf("%s: %v, want %s %q", what, err, code, message)
	}
}

func same(t *testing.T, what, got, want string) {
	t.Helper()
	if got != want {
		t.Errorf("%s:\n%s\nwant\n%s", what, got, want)
	}
}

func day(iso string) *commonv1.LocalDate {
	d, err := time.Parse(time.DateOnly, iso)
	if err != nil {
		panic(err)
	}
	return &commonv1.LocalDate{Year: int32(d.Year()), Month: int32(d.Month()), Day: int32(d.Day())}
}

func iso(d *commonv1.LocalDate) string {
	if d == nil {
		return "-"
	}
	return time.Date(int(d.Year), time.Month(d.Month), int(d.Day), 0, 0, 0, 0, clock.Zurich).Format(time.DateOnly)
}

// area is an area to save, with a task for each text.
func area(name string, tasks ...string) *weekplansv1.NewWeekPlanArea {
	a := &weekplansv1.NewWeekPlanArea{Name: name}
	for _, t := range tasks {
		a.Tasks = append(a.Tasks, &weekplansv1.NewWeekPlanTask{Text: t})
	}
	return a
}

// write saves a new plan as somebody.
func (s *site) write(ctx context.Context, student, first, last string, release bool, areas ...*weekplansv1.NewWeekPlanArea) (*weekplansv1.SaveWeekPlanResponse, error) {
	return s.svc.SaveWeekPlan(ctx, &weekplansv1.SaveWeekPlanRequest{IdempotencyKey: key(), StudentId: student, FirstDay: day(first), LastDay: day(last), Release: release, Areas: areas})
}

func (s *site) read(ctx context.Context, student, plan string) *weekplansv1.GetWeekPlansResponse {
	s.t.Helper()
	out, err := s.svc.GetWeekPlans(ctx, &weekplansv1.GetWeekPlansRequest{StudentId: student, PlanId: plan})
	s.ok(err)
	return out
}

// form is a plan as its form sends it back.
func form(student string, p *weekplansv1.WeekPlan) *weekplansv1.SaveWeekPlanRequest {
	out := &weekplansv1.SaveWeekPlanRequest{IdempotencyKey: key(), StudentId: student, PlanId: p.Id, RowVersion: p.RowVersion, FirstDay: p.FirstDay, LastDay: p.LastDay}
	for _, a := range p.Areas {
		x := &weekplansv1.NewWeekPlanArea{Id: a.Id, Name: a.Name}
		for _, t := range a.Tasks {
			if t.Own {
				continue
			}
			y := &weekplansv1.NewWeekPlanTask{Id: t.Id, Text: t.Text, Important: t.Important, Goal: t.Goal, Material: t.Material, Link: t.Link, PictureId: t.PictureId, Table: t.Table}
			for _, st := range t.Steps {
				y.Steps = append(y.Steps, &weekplansv1.NewWeekPlanStep{Id: st.Id, Text: st.Text})
			}
			x.Tasks = append(x.Tasks, y)
		}
		out.Areas = append(out.Areas, x)
	}
	return out
}

// show is a plan in words: "Lesen: Buch[x] (Seite 56[x], Seite 57), Panda*"; a star is a task of the child.
func show(p *weekplansv1.WeekPlan) string {
	if p == nil {
		return "-"
	}
	tick := func(done bool) string {
		if done {
			return "[x]"
		}
		return ""
	}
	tasks := func(list []*weekplansv1.WeekPlanTask) string {
		var out []string
		for _, t := range list {
			text := t.Text
			if t.Own {
				text += "*"
			}
			text += tick(t.Done)
			var steps []string
			for _, x := range t.Steps {
				steps = append(steps, x.Text+tick(x.Done))
			}
			if len(steps) > 0 {
				text += " (" + strings.Join(steps, ", ") + ")"
			}
			out = append(out, text)
		}
		return strings.Join(out, ", ")
	}
	var out []string
	for _, a := range p.Areas {
		out = append(out, a.Name+": "+tasks(a.Tasks))
	}
	if len(p.Loose) > 0 {
		out = append(out, "-: "+tasks(p.Loose))
	}
	return strings.Join(out, "; ")
}

// rows is an overview in words: "Leo K. missing until 2027-01-12".
func rows(out *weekplansv1.ListWeekPlansResponse) string {
	var list []string
	for _, r := range out.Rows {
		text := r.Name
		switch {
		case r.Plan != nil && r.Plan.Released:
			text += " released"
		case r.Plan != nil:
			text += " draft"
		case r.Missing:
			text += " missing"
		default:
			text += " none"
		}
		if r.LastUntil != nil {
			text += " until " + iso(r.LastUntil)
		}
		list = append(list, text)
	}
	return strings.Join(list, ", ")
}

func (s *site) list(ctx context.Context, on string, choice *weekplansv1.WeekPlanChoice) *weekplansv1.ListWeekPlansResponse {
	s.t.Helper()
	req := &weekplansv1.ListWeekPlansRequest{Choice: choice}
	if on != "" {
		req.Day = day(on)
	}
	out, err := s.svc.ListWeekPlans(ctx, req)
	s.ok(err)
	return out
}

// link makes somebody of the staff a guardian of a child too.
func (s *site) link(name, student string) {
	s.t.Helper()
	id := s.person(name)
	s.exec(`UPDATE users SET roles = roles | $2 WHERE user_id = $1::uuid`, id, int32(authz.RoleGuardian))
	s.exec(`INSERT INTO guardians (user_id, created_at, updated_at) VALUES ($1::uuid, $2, $2)`, id, s.clock.Now())
	s.exec(`INSERT INTO student_guardians (student_id, guardian_id, custody, academic_view, billing, pickup, consent_authority, info_only, valid_period)
		SELECT $1::uuid, guardian_id, true, true, false, true, true, false, '[2026-01-01,)' FROM guardians WHERE user_id = $2::uuid`, student, id)
}

func (s *site) deputy(coach, deputy, period string) {
	s.t.Helper()
	s.exec(`INSERT INTO coach_deputies (coach_user_id, deputy_user_id, period, set_at) VALUES ($1::uuid, $2::uuid, $3::text::daterange, '2027-01-01')`, s.person(coach), s.person(deputy), period)
}

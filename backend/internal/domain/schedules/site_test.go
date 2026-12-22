package schedules_test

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

	"github.com/helios57/schulkern/backend/internal/clock"
	"github.com/helios57/schulkern/backend/internal/clock/clocktest"
	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/halfdays"
	"github.com/helios57/schulkern/backend/internal/core/session"
	"github.com/helios57/schulkern/backend/internal/domain/schedules"
	commonv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/common/v1"
	schedulesv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/schedules/v1"
	"github.com/helios57/schulkern/backend/internal/testfx"
)

// The half-days of milestone 5B against a clone of the fixtures. The day is the journey's, Monday 2026-10-05; Leo attends six
// half-days, Mael seven; both enrolments end on 2027-07-02, the last school day.
const (
	leoWeek = "1111001010" // Monday to Thursday morning, Tuesday and Thursday afternoon
	leoPlus = "1111101010" // and Friday morning
	leoLow  = "1111000000" // only the four mornings
)

type site struct {
	t     *testing.T
	pool  *pgxpool.Pool
	clock *clocktest.FakeClock
	hooks *halfdays.Hooks
	svc   *schedules.Service
}

func newSite(t *testing.T) *site {
	t.Helper()
	pool := testfx.NewPool(t)
	clk := clocktest.NewFakeClock(time.Date(2026, 10, 5, 19, 40, 0, 0, clock.Zurich))
	hooks := &halfdays.Hooks{}
	s := &site{t: t, pool: pool, clock: clk, hooks: hooks,
		svc: schedules.NewService(pool, clk, slog.New(slog.NewTextHandler(io.Discard, nil)), hooks)}
	// The timetables of UJ-02 from the first school day on; the fixtures have none (internal/seed.WriteHalfDays writes them for the journeys).
	ctx := context.Background()
	if err := pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
		for student, text := range map[string]string{s.student("Leo", "Keller"): leoWeek, s.student("Mael", "Wyss"): "1111101010", s.student("Norah", "Keller"): "1111111010"} {
			week, err := halfdays.Parse(text)
			if err != nil {
				return err
			}
			if err := schedules.Set(ctx, tx, clk.Now(), student, time.Date(2026, 8, 17, 0, 0, 0, 0, time.UTC), week); err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	return s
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

func (s *site) student(first, last string) string {
	s.t.Helper()
	return s.text(`SELECT student_id::text FROM students WHERE first_name = $1 AND last_name = $2`, first, last)
}

func (s *site) user(name string) string {
	s.t.Helper()
	return s.text(`SELECT user_id::text FROM users WHERE first_name || ' ' || last_name = $1`, name)
}

// as is a context with the session of a person of the fixtures.
func (s *site) as(name string) context.Context {
	s.t.Helper()
	id := s.user(name)
	var roles int32
	if err := s.pool.QueryRow(context.Background(), `SELECT roles FROM users WHERE user_id = $1::uuid`, id).Scan(&roles); err != nil {
		s.t.Fatal(err)
	}
	return session.WithPrincipal(context.Background(), session.Principal{UserID: id, SessionID: "s", Roles: authz.Role(roles)})
}

func key() string { return uuid.New().String() }

func date(y, m, d int) *commonv1.LocalDate {
	return &commonv1.LocalDate{Year: int32(y), Month: int32(m), Day: int32(d)}
}

func iso(d *commonv1.LocalDate) string {
	return time.Date(int(d.GetYear()), time.Month(d.GetMonth()), int(d.GetDay()), 0, 0, 0, 0, time.UTC).Format(time.DateOnly)
}

func want(t *testing.T, err error, code codes.Code, message string) {
	t.Helper()
	if status.Code(err) != code || (message != "" && status.Convert(err).Message() != message) {
		t.Errorf("%v, want %s %q", err, code, message)
	}
}

func (s *site) get(ctx context.Context, student string) *schedulesv1.GetScheduleResponse {
	s.t.Helper()
	out, err := s.svc.GetSchedule(ctx, &schedulesv1.GetScheduleRequest{StudentId: student})
	if err != nil {
		s.t.Fatal(err)
	}
	return out
}

func (s *site) ask(ctx context.Context, student, week string, from *commonv1.LocalDate) (*schedulesv1.ScheduleRequest, error) {
	out, err := s.svc.RequestScheduleChange(ctx, &schedulesv1.RequestScheduleChangeRequest{IdempotencyKey: key(), StudentId: student, HalfDays: week,
		EffectiveFrom: from, Reason: "Ich arbeite neu am Freitag."})
	return out.GetRequest(), err
}

func (s *site) mustAsk(ctx context.Context, student, week string, from *commonv1.LocalDate) *schedulesv1.ScheduleRequest {
	s.t.Helper()
	r, err := s.ask(ctx, student, week, from)
	if err != nil {
		s.t.Fatal(err)
	}
	return r
}

// open is an open request as the school admin sees it; nil when it is not open.
func (s *site) open(id string) *schedulesv1.ScheduleRequest {
	s.t.Helper()
	list, err := s.svc.ListScheduleRequests(s.as("Karin Tobler"), &schedulesv1.ListScheduleRequestsRequest{})
	if err != nil {
		s.t.Fatal(err)
	}
	for _, r := range list.Open {
		if r.Id == id {
			return r
		}
	}
	return nil
}

func (s *site) approve(ctx context.Context, id string, version int64, reason string) (*schedulesv1.ScheduleRequest, error) {
	out, err := s.svc.ApproveScheduleChange(ctx, &schedulesv1.ApproveScheduleChangeRequest{IdempotencyKey: key(), RequestId: id, ScheduleVersion: version, OverrideReason: reason})
	return out.GetRequest(), err
}

func (s *site) mustApprove(id, reason string) *schedulesv1.ScheduleRequest {
	s.t.Helper()
	r, err := s.approve(s.as("Karin Tobler"), id, s.open(id).GetPreview().GetScheduleVersion(), reason)
	if err != nil {
		s.t.Fatal(err)
	}
	return r
}

// rows are the stored timetable of a student: "2026-08-17..2026-10-19 1111001010".
func (s *site) rows(student string) string {
	s.t.Helper()
	return s.text(`SELECT coalesce(string_agg(lower(valid_period) || '..' || upper(valid_period) || ' ' || halfdays_mask, E'\n' ORDER BY valid_period), '')
		FROM student_weekly_schedules WHERE student_id = $1::uuid`, student)
}

// told are the people with a notice of a kind.
func (s *site) told(kind string) string {
	s.t.Helper()
	return s.text(`SELECT coalesce(string_agg(u.first_name || ' ' || u.last_name, ', ' ORDER BY u.first_name), '') FROM notifications n JOIN users u USING (user_id) WHERE n.kind = $1`, kind)
}

func weeks(r *schedulesv1.GetScheduleResponse) string {
	var out []string
	for _, p := range append([]*schedulesv1.SchedulePeriod{r.Current}, r.Upcoming...) {
		out = append(out, iso(p.GetFrom())+".."+iso(p.GetThrough())+" "+p.GetHalfDays())
	}
	return strings.Join(out, "\n")
}

func (s *site) preview(ctx context.Context, student, week string, from *commonv1.LocalDate) *schedulesv1.SchedulePreview {
	s.t.Helper()
	out, err := s.svc.PreviewScheduleChange(ctx, &schedulesv1.PreviewScheduleChangeRequest{StudentId: student, HalfDays: week, EffectiveFrom: from})
	if err != nil {
		s.t.Fatal(err)
	}
	return out.Preview
}

// warned are the rules a preview warns of: "BELOW_MINIMUM,NOTICE".
func warned(p *schedulesv1.SchedulePreview) string {
	var out []string
	for _, w := range p.Warnings {
		out = append(out, strings.TrimPrefix(w.Rule.String(), "SCHEDULE_RULE_"))
	}
	return strings.Join(out, ",")
}

func (s *site) settingsRequest() *schedulesv1.SaveScheduleSettingsRequest {
	s.t.Helper()
	got, err := s.svc.GetScheduleSettings(s.as("Karin Tobler"), &schedulesv1.GetScheduleSettingsRequest{})
	if err != nil {
		s.t.Fatal(err)
	}
	set := got.Settings
	return &schedulesv1.SaveScheduleSettingsRequest{IdempotencyKey: key(), ExpectedVersion: set.Version, MinHalfDays: set.MinHalfDays, NoticeDays: set.NoticeDays,
		EpochStartOnly: set.EpochStartOnly, Levels: set.Levels}
}

// save changes the rules of the school as the school admin.
func (s *site) save(change func(*schedulesv1.SaveScheduleSettingsRequest)) {
	s.t.Helper()
	req := s.settingsRequest()
	change(req)
	if _, err := s.svc.SaveScheduleSettings(s.as("Karin Tobler"), req); err != nil {
		s.t.Fatal(err)
	}
}

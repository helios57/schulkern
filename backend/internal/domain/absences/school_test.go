package absences_test

import (
	"context"
	"fmt"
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
	"github.com/helios57/schulkern/backend/internal/core/command"
	"github.com/helios57/schulkern/backend/internal/core/feature"
	"github.com/helios57/schulkern/backend/internal/core/notify"
	"github.com/helios57/schulkern/backend/internal/core/override"
	"github.com/helios57/schulkern/backend/internal/core/presence"
	"github.com/helios57/schulkern/backend/internal/domain/absences"
	absencesv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/absences/v1"
	commonv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/common/v1"
	corev1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/core/v1"
	"github.com/helios57/schulkern/backend/internal/i18n"
	"github.com/helios57/schulkern/backend/internal/testfx"
)

// The absences against a clone of the fixtures (slices 6C.1, 6C.2; UJ-03.S73, E8, E15, E73): the clock stands on Tuesday 2026-11-17, 07:15.
type school struct {
	t        *testing.T
	pool     *pgxpool.Pool
	clock    *clocktest.FakeClock
	svc      *absences.Service
	hooks    *presence.Hooks
	requests *override.Service
	// facts are the changes that a handler of another feature saw, in order.
	facts []presence.AbsenceChanged
	// together are the children whom a handler heard of before the facts about each (presence.AbsencesFollow).
	together [][]string
	// during runs inside a command, while the handler of the other feature does.
	during    func()
	inside    func(tx pgx.Tx) error
	leo, mael string
}

const (
	mirjam = "mirjam@example.ch"
	reto   = "reto@example.ch"
	sandra = "sandra@example.ch"
	lukas  = "lukas.meier@example.ch"
	andrea = "andrea.brunner@example.ch"
	karin  = "karin.tobler@example.ch"

	whole = absencesv1.AbsenceHalf_ABSENCE_HALF_DAY
	am    = absencesv1.AbsenceHalf_ABSENCE_HALF_MORNING
	pm    = absencesv1.AbsenceHalf_ABSENCE_HALF_AFTERNOON
)

func quiet() *slog.Logger { return slog.New(slog.NewTextHandler(io.Discard, nil)) }

func newSchool(t *testing.T) *school {
	t.Helper()
	pool := testfx.NewPool(t)
	s := &school{t: t, pool: pool, clock: clocktest.NewFakeClock(at(2026, 11, 17, 7, 15)), hooks: &presence.Hooks{}}
	s.hooks.AddSource(absences.Source())
	s.wire(pool)
	s.leo, s.mael = s.student("Leo", "Keller"), s.student("Mael", "Wyss")
	return s
}

// wire builds the service as the composition root does, with a handler of its fact.
func (s *school) wire(pool *pgxpool.Pool) {
	reg := override.NewRegistry()
	s.svc = absences.NewService(command.Runner{Feature: absences.Name, Pool: pool, Clock: s.clock, Log: quiet()}, absences.Options{
		Presence: s.hooks, Requests: reg,
		Publish: func(_ context.Context, tx pgx.Tx, f feature.Fact) error {
			if many, ok := f.(presence.AbsencesFollow); ok {
				s.together = append(s.together, many.StudentIDs)
				return nil
			}
			s.facts = append(s.facts, f.(presence.AbsenceChanged))
			if s.during != nil {
				s.during()
			}
			if s.inside != nil {
				return s.inside(tx)
			}
			return nil
		}})
	s.svc.RegisterRequests(reg)
	s.requests = override.NewService(pool, s.clock, quiet(), reg, nil)
}

func at(y, m, d, h, min int) time.Time {
	return time.Date(y, time.Month(m), d, h, min, 0, 0, clock.Zurich)
}

func date(y, m, d int) *commonv1.LocalDate {
	return &commonv1.LocalDate{Year: int32(y), Month: int32(m), Day: int32(d)}
}

func days(first, last *commonv1.LocalDate, half absencesv1.AbsenceHalf) *absencesv1.AbsenceDays {
	return &absencesv1.AbsenceDays{FirstDay: first, LastDay: last, Half: half}
}

func key() string { return uuid.New().String() }

func (s *school) as(address string) context.Context { return testfx.As(s.t, s.pool, address) }

func (s *school) one(sql string, args ...any) (v string) {
	s.t.Helper()
	if err := s.pool.QueryRow(context.Background(), sql, args...).Scan(&v); err != nil {
		s.t.Fatalf("%s: %v", sql, err)
	}
	return v
}

func (s *school) exec(sql string, args ...any) {
	s.t.Helper()
	if _, err := s.pool.Exec(context.Background(), sql, args...); err != nil {
		s.t.Fatalf("%s: %v", sql, err)
	}
}

func (s *school) student(first, last string) string {
	return s.one(`SELECT student_id::text FROM students WHERE first_name = $1 AND last_name = $2`, first, last)
}

func (s *school) category(builtin string) string {
	return s.one(`SELECT category_id::text FROM absence_categories WHERE builtin = $1`, builtin)
}

// restrict records that a pickup restriction names the guardian for Mael from Monday 2026-11-16 on.
func (s *school) restrict(address string) {
	s.exec(`INSERT INTO pickup_restrictions (student_id, guardian_id, reference, valid_period, recorded_at)
		SELECT $1::uuid, guardian_id, 'KESB 2026-9', '[2026-11-16,)', '2026-11-16' FROM guardians g JOIN users u USING (user_id) WHERE u.email = $2`, s.mael, address)
}

func (s *school) report(who, student string, d *absencesv1.AbsenceDays, note string, send bool) (*absencesv1.ReportAbsenceResponse, error) {
	return s.svc.ReportAbsence(s.as(who), &absencesv1.ReportAbsenceRequest{IdempotencyKey: key(), StudentId: student, Days: d, CategoryId: s.category("ILLNESS"), Note: note, SendRequest: send})
}

func (s *school) mustReport(who, student string, d *absencesv1.AbsenceDays) *absencesv1.Absence {
	s.t.Helper()
	res, err := s.report(who, student, d, "", false)
	if err != nil || res.Absence == nil {
		s.t.Fatalf("reporting: %v, %v", res, err)
	}
	return res.Absence
}

func (s *school) preview(who, student string, d *absencesv1.AbsenceDays) (*absencesv1.PreviewAbsenceResponse, error) {
	return s.svc.PreviewAbsence(s.as(who), &absencesv1.PreviewAbsenceRequest{StudentId: student, Days: d})
}

func (s *school) change(who string, req *absencesv1.ChangeAbsenceRequest) (*absencesv1.ChangeAbsenceResponse, error) {
	req.IdempotencyKey = key()
	return s.svc.ChangeAbsence(s.as(who), req)
}

func (s *school) cancel(who, id string, version int64, reason string) (*absencesv1.CancelAbsenceResponse, error) {
	return s.svc.CancelAbsence(s.as(who), &absencesv1.CancelAbsenceRequest{IdempotencyKey: key(), AbsenceId: id, Version: version, OverrideReason: reason})
}

func (s *school) family(who string) *absencesv1.GetFamilyAbsencesResponse {
	s.t.Helper()
	res, err := s.svc.GetFamilyAbsences(s.as(who), &absencesv1.GetFamilyAbsencesRequest{})
	if err != nil {
		s.t.Fatal(err)
	}
	return res
}

func (s *school) list(who string, day *commonv1.LocalDate) *absencesv1.ListAbsencesResponse {
	s.t.Helper()
	res, err := s.svc.ListAbsences(s.as(who), &absencesv1.ListAbsencesRequest{Day: day})
	if err != nil {
		s.t.Fatal(err)
	}
	return res
}

func (s *school) open(who string) []*corev1.OverrideRequest {
	s.t.Helper()
	list, err := s.requests.ListOverrideRequests(s.as(who), &corev1.ListOverrideRequestsRequest{})
	if err != nil {
		s.t.Fatal(err)
	}
	return list.Requests
}

func (s *school) decide(who string, approve bool, reason string) {
	s.t.Helper()
	if _, err := s.requests.DecideOverrideRequest(s.as(who), &corev1.DecideOverrideRequestRequest{IdempotencyKey: key(), RequestId: s.open(who)[0].Id, Approve: approve, Reason: reason}); err != nil {
		s.t.Fatal(err)
	}
}

// spans writes days as "14–18", with "am" or "pm" for half days.
func spans(list []*absencesv1.AbsenceDays) string {
	var out []string
	for _, d := range list {
		text := fmt.Sprintf("%d–%d", d.FirstDay.Day, d.LastDay.Day)
		if d.Half != whole {
			text += map[absencesv1.AbsenceHalf]string{am: "am", pm: "pm"}[d.Half]
		}
		out = append(out, text)
	}
	return strings.Join(out, ",")
}

func (s *school) lastFact() presence.AbsenceChanged {
	s.t.Helper()
	if len(s.facts) == 0 {
		s.t.Fatal("no fact")
	}
	return s.facts[len(s.facts)-1]
}

// told are who got a notice of the kind, by first name.
func (s *school) told(kind string) string {
	return s.one(`SELECT coalesce(string_agg(u.first_name, ',' ORDER BY u.first_name), '') FROM notifications n JOIN users u USING (user_id) WHERE n.kind = $1`, kind)
}

func (s *school) notices() string { return s.one(`SELECT count(*)::text FROM notifications`) }

// text renders the last notice of the kind, as it stands for Mael.
func (s *school) text(kind string, l i18n.Locale) string {
	s.t.Helper()
	var payload []byte
	if err := s.pool.QueryRow(context.Background(), `SELECT payload FROM notifications WHERE kind = $1 ORDER BY created_at DESC, notification_id DESC LIMIT 1`, kind).Scan(&payload); err != nil {
		s.t.Fatalf("%s: %v", kind, err)
	}
	p, err := notify.ParseParams(payload)
	if err != nil {
		s.t.Fatal(err)
	}
	return absences.Renderers()[kind].Render(l, notify.View{Kind: kind, Params: p, Student: &notify.Student{FirstName: "Mael", LastName: "Wyss"}}).What
}

// secret: neither a notice, nor a job, nor a live event, nor the audit trail, nor the stored answer of a command holds the words (the category,
// the note).
func (s *school) secret(words ...string) {
	s.t.Helper()
	for _, w := range words {
		if n := s.one(`SELECT ((SELECT count(*) FROM notifications WHERE position(convert_to($1, 'UTF8') IN payload) > 0) + (SELECT count(*) FROM background_jobs WHERE position(convert_to($1, 'UTF8') IN payload) > 0)
			+ (SELECT count(*) FROM processed_commands WHERE position(convert_to($1, 'UTF8') IN response) > 0) + (SELECT count(*) FROM domain_events WHERE position(convert_to($1, 'UTF8') IN payload) > 0) + (SELECT count(*) FROM admin_audit_log a WHERE a::text LIKE '%' || $1 || '%'))::text`, w); n != "0" {
			s.t.Errorf("%q stands in %s notices, jobs, events, audit rows or stored answers", w, n)
		}
	}
}

func want(t *testing.T, what string, err error, code codes.Code, message string) {
	t.Helper()
	if status.Code(err) != code || status.Convert(err).Message() != message {
		t.Errorf("%s: %v, want %s %q", what, err, code, message)
	}
}

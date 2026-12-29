package exports_test

import (
	"context"
	"io"
	"log/slog"
	"slices"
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
	"github.com/helios57/schulkern/backend/internal/core/session"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/exports"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/offerings"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/plans"
	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
	"github.com/helios57/schulkern/backend/internal/testfx"
)

// The control sheet against a clone of the fixtures (UJ-16.S26).

type site struct {
	t     *testing.T
	pool  *pgxpool.Pool
	clock *clocktest.FakeClock
	svc   *exports.Service
	plans *plans.Service
	off   *offerings.Service
}

func newSite(t *testing.T) *site {
	t.Helper()
	pool := testfx.NewPool(t)
	clk := clocktest.NewFakeClock(time.Date(2026, 10, 6, 10, 0, 0, 0, clock.Zurich))
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	p, off := plans.NewService(pool, clk, log), offerings.NewService(pool, clk, log)
	off.Places = p
	return &site{t: t, pool: pool, clock: clk, svc: exports.NewService(pool, clk, log), plans: p, off: off}
}

func (s *site) id(sql string, args ...any) string {
	s.t.Helper()
	var id string
	if err := s.pool.QueryRow(context.Background(), sql, args...).Scan(&id); err != nil {
		s.t.Fatalf("%s: %v", sql, err)
	}
	return id
}

func (s *site) n(sql string, args ...any) (n int) {
	s.t.Helper()
	if err := s.pool.QueryRow(context.Background(), sql, args...).Scan(&n); err != nil {
		s.t.Fatalf("%s: %v", sql, err)
	}
	return n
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

func (s *site) staff(role authz.Role) context.Context {
	s.t.Helper()
	return s.as(s.id(`SELECT user_id::text FROM users WHERE roles & $1 <> 0 ORDER BY user_id LIMIT 1`, int32(role)))
}

func key() string { return uuid.New().String() }

func code(err error) codes.Code { return status.Code(err) }

// offering releases "Töpfern" in epoch 2 on Tuesday windows 4 to 4 and confirms n students in it.
func (s *site) offering(n int) (string, []string) {
	s.t.Helper()
	admin := s.staff(authz.RoleSchoolAdmin)
	module := "Töpfern"
	made, err := s.off.CreateOffering(admin, &epochsv1.CreateOfferingRequest{IdempotencyKey: key(),
		TeacherId: s.id(`SELECT owner_user_id::text FROM modules WHERE title = $1`, module),
		ModuleId:  s.id(`SELECT module_id::text FROM modules WHERE title = $1`, module),
		Fields:    &epochsv1.OfferingFields{EpochId: s.id(`SELECT epoch_id::text FROM epochs WHERE number = 2`), Weekday: 2, FirstWindow: 4, LastWindow: 4, GroupLabel: "G1"}})
	if err != nil {
		s.t.Fatal(err)
	}
	if _, err := s.off.ReleaseOffering(admin, &epochsv1.ReleaseOfferingRequest{IdempotencyKey: key(), OfferingId: made.Offering.Id, OverrideReason: "test"}); err != nil {
		s.t.Fatal(err)
	}
	rows, err := s.pool.Query(context.Background(), `SELECT user_id::text FROM students WHERE user_id IS NOT NULL ORDER BY user_id LIMIT $1`, n)
	if err != nil {
		s.t.Fatal(err)
	}
	var people []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			s.t.Fatal(err)
		}
		people = append(people, id)
	}
	rows.Close()
	for _, p := range people {
		if _, err := s.plans.Enrol(s.as(p), &epochsv1.EnrolRequest{IdempotencyKey: key(), OfferingId: made.Offering.Id}); err != nil {
			s.t.Fatal(err)
		}
	}
	return made.Offering.Id, people
}

// The order by class is that of the epoch's first day while the epoch lies ahead, not of today.
func TestExportControlSheet_classOfTheEpochStart(t *testing.T) {
	s := newSite(t)
	offering, _ := s.offering(3)
	teacher := s.staff(authz.RoleTeacher)
	names := func() []string {
		t.Helper()
		f, err := controlFile(s.svc.ExportControlSheet(teacher, &epochsv1.ExportControlSheetRequest{OfferingId: offering}))
		if err != nil {
			t.Fatal(err)
		}
		var out []string
		for _, line := range strings.Split(text(f.Data), "\n") {
			if s.n(`SELECT count(*)::integer FROM students WHERE first_name || ' ' || last_name = $1`, line) > 0 && !slices.Contains(out, line) {
				out = append(out, line)
			}
		}
		return out
	}
	before := names()
	if len(before) != 3 {
		t.Fatalf("the names: %v", before)
	}
	// The class of the first one ends before Epoch 2 (starting 26.10.2026) begins: on its first day she has none and stands last.
	s.exec(`UPDATE student_enrollments SET active_period = daterange(lower(active_period), '2026-10-20')
		WHERE student_id = (SELECT student_id FROM students WHERE first_name || ' ' || last_name = $1)`, before[0])
	if after := names(); !slices.Equal(after, append(slices.Clone(before[1:]), before[0])) {
		t.Fatalf("before %v, after %v", before, after)
	}
}

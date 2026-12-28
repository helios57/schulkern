package plans_test

import (
	"context"
	"io"
	"log/slog"
	"slices"
	"testing"
	"time"
	"uuid"

	"github.com/jackc/pgx/v5/pgxpool"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/encoding/protowire"

	"github.com/helios57/schulkern/backend/internal/clock"
	"github.com/helios57/schulkern/backend/internal/clock/clocktest"
	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/jobs"
	"github.com/helios57/schulkern/backend/internal/core/notify"
	"github.com/helios57/schulkern/backend/internal/core/people"
	"github.com/helios57/schulkern/backend/internal/core/session"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/catalog"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/offerings"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/plans"
	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
	"github.com/helios57/schulkern/backend/internal/i18n"
	"github.com/helios57/schulkern/backend/internal/testfx"
)

// The week planner of slice 2B.1 against a clone of the fixtures (UJ-15.S1, S3, S4, UJ-14.E22): a
// student picks one offering per time window, swaps and removes her choice inside the window.

type site struct {
	t     *testing.T
	pool  *pgxpool.Pool
	clock *clocktest.FakeClock
	svc   *plans.Service
	off   *offerings.Service
}

func newSite(t *testing.T) *site {
	t.Helper()
	return newSiteWith(t, false)
}

// newSiteWith opens the database as the installation does when kept: a family does not see what came with a copy (people.Keeper).
func newSiteWith(t *testing.T, kept bool) *site {
	t.Helper()
	clk := clocktest.NewFakeClock(time.Date(2026, 10, 6, 10, 0, 0, 0, clock.Zurich))
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	pool := testfx.NewPool(t)
	if kept {
		hooks := &people.Hooks{}
		hooks.AddHidden(plans.Hidden...)
		cfg := pool.Config()
		cfg.PrepareConn = people.NewKeeper(clk, log, hooks).PrepareConn
		var err error
		if pool, err = pgxpool.NewWithConfig(context.Background(), cfg); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(pool.Close)
	}
	svc, off := plans.NewService(pool, clk, log), offerings.NewService(pool, clk, log)
	// The feature's wiring: a cancel ends the enrolments, a raised maximum promotes the waitlist (slice 2D.3).
	off.Places = svc
	// One registry holds the kinds of both services, as in the installation.
	off.UseOverrides(svc.Overrides())
	return &site{t: t, pool: pool, clock: clk, svc: svc, off: off}
}

func (s *site) id(sql string, args ...any) string {
	s.t.Helper()
	var id string
	if err := s.pool.QueryRow(context.Background(), sql, args...).Scan(&id); err != nil {
		s.t.Fatalf("%s: %v", sql, err)
	}
	return id
}

func (s *site) as(userID string) context.Context {
	s.t.Helper()
	var roles int32
	if err := s.pool.QueryRow(context.Background(), `SELECT roles FROM users WHERE user_id = $1::uuid`, userID).Scan(&roles); err != nil {
		s.t.Fatal(err)
	}
	return session.WithPrincipal(context.Background(), session.Principal{UserID: userID, SessionID: "s", Roles: authz.Role(roles)})
}

func key() string { return uuid.New().String() }

func code(err error) codes.Code { return status.Code(err) }

// offer creates and releases an offering of a module of the catalog as the school admin; max 0 is none.
func (s *site) offer(module string, weekday, first, last, max int, release bool) string {
	s.t.Helper()
	admin := s.as(s.id(`SELECT user_id::text FROM users WHERE roles & $1 <> 0 ORDER BY user_id LIMIT 1`, int32(authz.RoleSchoolAdmin)))
	teacher := s.id(`SELECT owner_user_id::text FROM modules WHERE title = $1`, module)
	epoch := s.id(`SELECT epoch_id::text FROM epochs WHERE number = 2`)
	made, err := s.off.CreateOffering(admin, &epochsv1.CreateOfferingRequest{IdempotencyKey: key(), TeacherId: teacher,
		ModuleId: s.id(`SELECT module_id::text FROM modules WHERE title = $1`, module),
		Fields:   &epochsv1.OfferingFields{EpochId: epoch, NoFixedTime: weekday == 0, Weekday: int32(weekday), FirstWindow: int32(first), LastWindow: int32(last), MaxParticipants: int32(max)}})
	if err != nil {
		s.t.Fatalf("offering %s: %v", module, err)
	}
	if release {
		if _, err := s.off.ReleaseOffering(admin, &epochsv1.ReleaseOfferingRequest{IdempotencyKey: key(), OfferingId: made.Offering.Id, OverrideReason: "test"}); err != nil {
			s.t.Fatalf("release %s: %v", module, err)
		}
	}
	return made.Offering.Id
}

func (s *site) enrol(ctx context.Context, offering, replace string) (*epochsv1.EnrolResponse, error) {
	return s.svc.Enrol(ctx, &epochsv1.EnrolRequest{IdempotencyKey: key(), OfferingId: offering, ReplaceEnrolmentId: replace})
}

// UJ-15.S1 UJ-15.S3 UJ-15.S4 UJ-14.E22
func TestPlanner(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	nora := s.as(s.id(`SELECT user_id::text FROM students WHERE user_id IS NOT NULL ORDER BY user_id LIMIT 1`))
	guardian := s.as(s.id(`SELECT user_id::text FROM guardians ORDER BY user_id LIMIT 1`))
	math := s.offer("Mathematik: Prozentrechnen", 1, 4, 4, 0, true)
	theater := s.offer("Theater", 1, 4, 5, 0, true)
	history := s.offer("Geschichte: Entdeckungen", 1, 2, 2, 0, true)
	limited := s.offer("Töpfern", 1, 4, 4, 6, true)
	draft := s.offer("Zeichnen", 2, 3, 3, 0, false)

	// The grid: the released offerings only, the windows of the school, Epoch 2 (its window is open).
	grid, err := s.svc.GetWeekGrid(nora, &epochsv1.GetWeekGridRequest{})
	if err != nil || grid.Epoch.Number != 2 || grid.Epoch.State != epochsv1.EpochState_EPOCH_STATE_ENROLMENT_OPEN ||
		len(grid.Offerings) != 4 || len(grid.Windows) < 10 {
		t.Fatalf("the grid: %v %v", grid, err)
	}
	for _, o := range grid.Offerings {
		if o.Id == draft || o.Status != epochsv1.OfferingStatus_OFFERING_STATUS_RELEASED {
			t.Errorf("the grid holds %v", o)
		}
	}
	plan, err := s.svc.GetPlan(nora, &epochsv1.GetPlanRequest{})
	if err != nil || plan.Plan.Id != "" || plan.Plan.TargetMinTenths != 160 || plan.Plan.TargetMaxTenths != 180 || len(plan.Plan.Enrolments) != 0 {
		t.Fatalf("no plan yet: %v %v", plan, err)
	}

	// A pick is CONFIRMED at once without a maximum and counts in the meter.
	first, err := s.enrol(nora, math, "")
	if err != nil || first.Enrolment.Status != epochsv1.EnrolmentStatus_ENROLMENT_STATUS_CONFIRMED || first.Plan.TotalTenths != 15 ||
		first.Plan.Id == "" {
		t.Fatalf("math: %v %v", first, err)
	}
	// The same offering again changes nothing.
	if again, err := s.enrol(nora, math, ""); err != nil || again.Enrolment.Id != first.Enrolment.Id {
		t.Fatalf("math again: %v %v", again, err)
	}
	// A window another enrolment holds, without naming it, is the warning CLASH: saved as PENDING.
	if clash, err := s.enrol(nora, theater, ""); err != nil || clash.Enrolment.Status != epochsv1.EnrolmentStatus_ENROLMENT_STATUS_PENDING ||
		len(clash.Enrolment.Warnings) != 1 || clash.Enrolment.Warnings[0] != plans.WarnClash {
		t.Fatalf("theater into a held window: %v %v", clash, err)
	} else if w, err := s.svc.Withdraw(nora, &epochsv1.WithdrawRequest{IdempotencyKey: key(), EnrolmentId: clash.Enrolment.Id}); err != nil || len(w.Plan.Enrolments) != 1 {
		t.Fatalf("a pending enrolment is withdrawn: %v %v", w, err)
	}
	// UJ-15.S3: Theater (Mon W4-W5) replaces Math; a pick that stood alone in W5 goes too.
	swapped, err := s.enrol(nora, theater, first.Enrolment.Id)
	if err != nil || len(swapped.Plan.Enrolments) != 1 || swapped.Plan.Enrolments[0].OfferingId != theater || swapped.Plan.TotalTenths != 20 {
		t.Fatalf("theater replaces math: %v %v", swapped, err)
	}
	// A replaced enrolment of another plan or an unknown one is NOT_FOUND.
	if _, err := s.enrol(nora, history, uuid.New().String()); code(err) != codes.NotFound {
		t.Fatalf("an unknown enrolment: %v", err)
	}
	// Limited offerings are REQUESTED and count; the window it takes is freed by replacing Theater.
	asked, err := s.enrol(nora, limited, swapped.Enrolment.Id)
	if err != nil || asked.Enrolment.Status != epochsv1.EnrolmentStatus_ENROLMENT_STATUS_REQUESTED || asked.Plan.TotalTenths != 10 {
		t.Fatalf("limited: %v %v", asked, err)
	}
	hist, err := s.enrol(nora, history, "")
	if err != nil || hist.Plan.TotalTenths != 25 || len(hist.Plan.Enrolments) != 2 {
		t.Fatalf("history: %v %v", hist, err)
	}
	grid, _ = s.svc.GetWeekGrid(nora, &epochsv1.GetWeekGridRequest{})
	for _, o := range grid.Offerings {
		if (o.Id == limited && (o.Requested != 1 || o.Enrolled != 0)) || (o.Id == history && o.Enrolled != 1) {
			t.Errorf("the counts: %v", o)
		}
	}
	// A single pick standing alone in the second window goes with the long offering that covers it.
	if _, err := s.svc.Withdraw(nora, &epochsv1.WithdrawRequest{IdempotencyKey: key(), EnrolmentId: asked.Enrolment.Id}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.enrol(nora, s.offer("Naturlehre: Wasser", 1, 5, 5, 0, true), ""); err != nil {
		t.Fatal(err)
	}
	if long, err := s.enrol(nora, theater, ""); err != nil || len(long.Plan.Enrolments) != 2 {
		t.Fatalf("theater covers W5: %v %v", long, err)
	}

	// UJ-15.S4: removing frees the window and the WS; a second removal finds nothing.
	removed, err := s.svc.Withdraw(nora, &epochsv1.WithdrawRequest{IdempotencyKey: key(), EnrolmentId: hist.Enrolment.Id})
	if err != nil || len(removed.Plan.Enrolments) != 1 || removed.Plan.TotalTenths != 20 {
		t.Fatalf("withdraw: %v %v", removed, err)
	}
	if _, err := s.svc.Withdraw(nora, &epochsv1.WithdrawRequest{IdempotencyKey: key(), EnrolmentId: hist.Enrolment.Id}); code(err) != codes.NotFound {
		t.Fatalf("withdraw twice: %v", err)
	}
	// The same offering can be picked again: the cancelled row is used again.
	if back, err := s.enrol(nora, history, ""); err != nil || back.Enrolment.Id != hist.Enrolment.Id {
		t.Fatalf("history again: %v %v", back, err)
	}
	// A retry with the same key answers the same.
	retry := &epochsv1.EnrolRequest{IdempotencyKey: key(), OfferingId: s.offer("Englisch A2", 3, 1, 1, 0, true)}
	one, err1 := s.svc.Enrol(nora, retry)
	two, err2 := s.svc.Enrol(nora, retry)
	if err1 != nil || err2 != nil || one.Enrolment.Id != two.Enrolment.Id {
		t.Fatalf("a retry: %v %v", err1, err2)
	}
	if _, err := s.svc.Enrol(nora, &epochsv1.EnrolRequest{IdempotencyKey: "x", OfferingId: math}); code(err) != codes.InvalidArgument {
		t.Fatalf("a bad key: %v", err)
	}

	// UJ-14.E22: a draft does not exist for the student; nothing is saved.
	var before int
	_ = s.pool.QueryRow(context.Background(), `SELECT count(*) FROM enrolments`).Scan(&before)
	if _, err := s.enrol(nora, draft, ""); code(err) != codes.NotFound {
		t.Fatalf("the draft: %v", err)
	}
	var after int
	_ = s.pool.QueryRow(context.Background(), `SELECT count(*) FROM enrolments`).Scan(&after)
	if before != after {
		t.Fatalf("a draft was enrolled: %d -> %d", before, after)
	}
	for name, err := range map[string]error{
		"bad offering id": func() error { _, e := s.enrol(nora, "x", ""); return e }(),
		"bad replace id":  func() error { _, e := s.enrol(nora, math, "x"); return e }(),
		"bad enrolment": func() error {
			_, e := s.svc.Withdraw(nora, &epochsv1.WithdrawRequest{IdempotencyKey: key(), EnrolmentId: "x"})
			return e
		}(),
		"bad student": func() error { _, e := s.svc.GetPlan(nora, &epochsv1.GetPlanRequest{StudentId: "x"}); return e }(),
		"bad epoch":   func() error { _, e := s.svc.GetPlan(nora, &epochsv1.GetPlanRequest{EpochId: "x"}); return e }(),
	} {
		if code(err) != codes.InvalidArgument {
			t.Errorf("%s: %v", name, err)
		}
	}
	if _, err := s.svc.GetPlan(nora, &epochsv1.GetPlanRequest{EpochId: uuid.New().String()}); code(err) != codes.NotFound {
		t.Errorf("an unknown epoch: %v", err)
	}
	// Someone without a student record, or another student's ID, has no plan here.
	if _, err := s.svc.GetPlan(guardian, &epochsv1.GetPlanRequest{}); code(err) != codes.PermissionDenied {
		t.Errorf("a guardian: %v", err)
	}
	if _, err := s.svc.GetPlan(nora, &epochsv1.GetPlanRequest{StudentId: uuid.New().String()}); code(err) != codes.PermissionDenied {
		t.Errorf("another student: %v", err)
	}
	if _, err := s.svc.GetWeekGrid(context.Background(), &epochsv1.GetWeekGridRequest{}); code(err) != codes.Unauthenticated {
		t.Errorf("no session: %v", err)
	}

	// Outside the enrolment window she picks and removes nothing herself.
	s.clock.Set(time.Date(2026, 10, 9, 18, 0, 0, 0, clock.Zurich))
	if late, err := s.enrol(nora, s.offer("Französisch B1", 2, 1, 1, 0, true), ""); code(err) != codes.FailedPrecondition {
		t.Errorf("after the window: %v %v", late, err)
	}
	// A removal after the window is a soft rule (slice 2D.4): the warning, nothing removed.
	if gone, err := s.svc.Withdraw(nora, &epochsv1.WithdrawRequest{IdempotencyKey: key(), EnrolmentId: hist.Enrolment.Id}); err != nil ||
		len(gone.Warnings) != 1 || gone.Warnings[0] != plans.WarnWindowClosed || gone.Requested {
		t.Errorf("withdraw after the window: %v %v", gone, err)
	}
	s.clock.Set(time.Date(2026, 9, 27, 23, 0, 0, 0, clock.Zurich))
	// The epoch still to come is the one being planned, also while the running one lasts.
	grid, err = s.svc.GetWeekGrid(nora, &epochsv1.GetWeekGridRequest{})
	if err != nil || grid.Epoch.Number != 2 || grid.Epoch.State != epochsv1.EpochState_EPOCH_STATE_PLANNED {
		t.Fatalf("before the window: %v %v", grid, err)
	}
	grid, err = s.svc.GetWeekGrid(nora, &epochsv1.GetWeekGridRequest{EpochId: s.id(`SELECT epoch_id::text FROM epochs WHERE number = 2`)})
	if err != nil || grid.Epoch.Number != 2 || grid.Epoch.State != epochsv1.EpochState_EPOCH_STATE_PLANNED {
		t.Fatalf("the epoch named, before its window: %v %v", grid, err)
	}
	if _, err := s.enrol(nora, hist.Enrolment.OfferingId, ""); code(err) != codes.FailedPrecondition {
		t.Errorf("before the window: %v", err)
	}
	// With the window ended and no later one, the last epoch of the year is the one to plan.
	s.clock.Set(time.Date(2027, 6, 20, 9, 0, 0, 0, clock.Zurich))
	if grid, err = s.svc.GetWeekGrid(nora, &epochsv1.GetWeekGridRequest{}); err != nil || grid.Epoch.Number != 5 {
		t.Fatalf("the last epoch: %v %v", grid, err)
	}
}

// Every pick touches the plan of the student (UJ-15.S1): its version rises, also when the plan exists already.
func TestEnrol_touchesThePlan(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	nora := s.as(s.id(`SELECT user_id::text FROM students WHERE user_id IS NOT NULL ORDER BY user_id LIMIT 1`))
	last := 0
	for i, offering := range []string{s.offer("Mathematik: Prozentrechnen", 1, 4, 4, 0, true), s.offer("Geschichte: Entdeckungen", 1, 2, 2, 0, true)} {
		s.clock.Set(s.clock.Now().Add(time.Minute))
		if _, err := s.enrol(nora, offering, ""); err != nil {
			t.Fatal(err)
		}
		var plans, version int
		var at time.Time
		if err := s.pool.QueryRow(context.Background(), `SELECT count(*) OVER ()::integer, row_version::integer, updated_at FROM epoch_plans`).Scan(&plans, &version, &at); err != nil {
			t.Fatal(err)
		}
		if plans != 1 || version <= last || !at.Equal(s.clock.Now()) {
			t.Errorf("after pick %d: %d plans, version %d after %d, touched at %s", i+1, plans, version, last, at)
		}
		last = version
	}
}

// UJ-15.S24
func TestEnrolmentOpen(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	epochID := s.id(`SELECT epoch_id::text FROM epochs WHERE number = 2`)
	var d catalog.Dates
	{
		year, _, _ := catalog.YearOf(context.Background(), s.pool, catalog.Day(s.clock.Now()))
		list, _ := catalog.List(context.Background(), s.pool, year.ID)
		d = list[1].Dates
	}
	count := func() (n int) {
		_ = s.pool.QueryRow(context.Background(), `SELECT count(*) FROM notifications WHERE kind = $1`, plans.KindEnrolmentOpen).Scan(&n)
		return n
	}
	jobCount := func() (n int) {
		_ = s.pool.QueryRow(context.Background(), `SELECT count(*) FROM background_jobs WHERE kind = $1 AND status = 'QUEUED' AND idempotency_key LIKE $2`, catalog.JobEnrolmentOpen, catalog.JobEnrolmentOpen+":"+epochID+":%").Scan(&n)
		return n
	}
	run := func(opens time.Time) {
		payload := jobPayload(t, s, epochID, opens)
		if err := s.svc.OpenJob(context.Background(), jobs.Job{Payload: payload}); err != nil {
			t.Fatal(err)
		}
	}
	opens, _ := d.Window()
	// A window that has opened needs no job; one in the future is queued once.
	s.clock.Set(opens.Add(time.Hour))
	if err := catalog.ScheduleOpen(context.Background(), s.pool, s.clock.Now(), epochID, d); err != nil || jobCount() != 0 {
		t.Fatalf("an open window: %v %d", err, jobCount())
	}
	s.clock.Set(opens.Add(-8 * 24 * time.Hour))
	for range 2 {
		if err := catalog.ScheduleOpen(context.Background(), s.pool, s.clock.Now(), epochID, d); err != nil {
			t.Fatal(err)
		}
	}
	if jobCount() != 1 {
		t.Fatalf("one job per epoch and opening: %d", jobCount())
	}
	// For a window that was moved since, the job tells nobody.
	run(opens.Add(-24 * time.Hour))
	if count() != 0 {
		t.Fatalf("told too early: %d", count())
	}
	s.clock.Set(opens)
	run(opens)
	n := count()
	if n == 0 {
		t.Fatal("nobody was told")
	}
	var student, guardian int
	_ = s.pool.QueryRow(context.Background(), `SELECT count(*) FROM notifications n JOIN students s ON s.user_id = n.user_id WHERE n.kind = $1`, plans.KindEnrolmentOpen).Scan(&student)
	_ = s.pool.QueryRow(context.Background(), `SELECT count(*) FROM notifications n JOIN guardians g ON g.user_id = n.user_id WHERE n.kind = $1`, plans.KindEnrolmentOpen).Scan(&guardian)
	if student == 0 || guardian == 0 {
		t.Fatalf("students %d, guardians %d", student, guardian)
	}
	// Once the window has closed it tells nobody, and a payload that cannot be read ends the job.
	s.clock.Set(opens.Add(30 * 24 * time.Hour))
	run(opens)
	if err := s.svc.OpenJob(context.Background(), jobs.Job{Payload: []byte{0xff}}); err != nil {
		t.Fatal(err)
	}
	if count() != n {
		t.Fatalf("told after the window: %d", count())
	}
}

// jobPayload is the payload catalog.ScheduleOpen writes for the epoch and the opening instant.
func jobPayload(t *testing.T, _ *site, epochID string, opens time.Time) []byte {
	t.Helper()
	b := protowire.AppendString(protowire.AppendTag(nil, 1, protowire.BytesType), epochID)
	b = protowire.AppendVarint(protowire.AppendTag(b, 2, protowire.VarintType), uint64(opens.Unix()))
	// An unknown field is skipped.
	b = protowire.AppendVarint(protowire.AppendTag(b, 9, protowire.VarintType), 1)
	if gotID, gotOpens, ok := catalog.OpenPayload(b); !ok || gotID != epochID || !gotOpens.Equal(opens) {
		t.Fatalf("the payload: %q %v %v", gotID, gotOpens, ok)
	}
	return b
}

// plant makes every op on table fail until the returned func runs.
func (s *site) plant(table, op string) func() {
	s.t.Helper()
	ctx := context.Background()
	if _, err := s.pool.Exec(ctx, `CREATE OR REPLACE FUNCTION planted_failure() RETURNS trigger LANGUAGE plpgsql AS $$
		BEGIN RAISE EXCEPTION 'planted'; END $$`); err != nil {
		s.t.Fatal(err)
	}
	if _, err := s.pool.Exec(ctx, `CREATE TRIGGER planted BEFORE `+op+` ON `+table+` FOR EACH ROW EXECUTE FUNCTION planted_failure()`); err != nil {
		s.t.Fatal(err)
	}
	return func() {
		if _, err := s.pool.Exec(ctx, `DROP TRIGGER planted ON `+table); err != nil {
			s.t.Fatal(err)
		}
	}
}

// A write that fails in the middle of a change is INTERNAL, and the whole change is rolled back; a
// database that is gone answers INTERNAL on every call.
func TestPlanner_failures(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	nora := s.as(s.id(`SELECT user_id::text FROM students WHERE user_id IS NOT NULL ORDER BY user_id LIMIT 1`))
	math := s.offer("Mathematik: Prozentrechnen", 1, 4, 4, 0, true)
	history := s.offer("Geschichte: Entdeckungen", 1, 2, 2, 0, true)
	first, err := s.enrol(nora, math, "")
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct{ table, op string }{{"epoch_plans", "INSERT OR UPDATE"}, {"enrolments", "INSERT"}, {"enrolments", "UPDATE"}} {
		undo := s.plant(c.table, c.op)
		if _, err := s.enrol(nora, history, first.Enrolment.Id); code(err) != codes.Internal {
			t.Errorf("enrol with %s %s failing: %v", c.table, c.op, err)
		}
		if c.table == "enrolments" && c.op == "UPDATE" {
			if _, err := s.svc.Withdraw(nora, &epochsv1.WithdrawRequest{IdempotencyKey: key(), EnrolmentId: first.Enrolment.Id}); code(err) != codes.Internal {
				t.Errorf("withdraw with the update failing: %v", err)
			}
		}
		undo()
	}
	if got, err := s.svc.GetPlan(nora, &epochsv1.GetPlanRequest{}); err != nil || len(got.Plan.Enrolments) != 1 || got.Plan.Enrolments[0].OfferingId != math {
		t.Fatalf("nothing changed: %v %v", got, err)
	}

	s.pool.Close()
	ctx := context.Background()
	if _, err := s.svc.GetWeekGrid(nora, &epochsv1.GetWeekGridRequest{}); code(err) != codes.Internal {
		t.Errorf("grid: %v", err)
	}
	if _, err := s.svc.GetPlan(nora, &epochsv1.GetPlanRequest{}); code(err) != codes.Internal {
		t.Errorf("plan: %v", err)
	}
	if _, err := s.enrol(nora, math, ""); code(err) != codes.Internal {
		t.Errorf("enrol: %v", err)
	}
	if _, err := s.svc.Withdraw(nora, &epochsv1.WithdrawRequest{IdempotencyKey: key(), EnrolmentId: first.Enrolment.Id}); code(err) != codes.Internal {
		t.Errorf("withdraw: %v", err)
	}
	if err := s.svc.OpenJob(ctx, jobs.Job{Payload: jobPayload(t, s, uuid.New().String(), time.Unix(1_800_000_000, 0))}); err == nil {
		t.Error("the open job with the database gone")
	}
}

// The notice of an opened window names the epoch and the closing time, links to the planner and carries
// the topic of its email.
func TestRenderer(t *testing.T) {
	t.Parallel()
	got := plans.Renderer().Render(i18n.DeCH, notify.View{Kind: plans.KindEnrolmentOpen, Params: notify.Params{Before: "2", After: "09.10.2026, 18:00"}})
	if got.Topic != "Einschreibung offen" || got.Link != "/plan" || got.What != "Die Einschreibung für Epoche 2 ist offen bis 09.10.2026, 18:00." {
		t.Errorf("%+v", got)
	}
	plans.RegisterTopic()
}

// Every call needs a session, and a student other than the caller's own is refused.
func TestPlanner_noSession(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	none := context.Background()
	calls := map[string]error{
		"grid":  func() error { _, e := s.svc.GetWeekGrid(none, &epochsv1.GetWeekGridRequest{}); return e }(),
		"plan":  func() error { _, e := s.svc.GetPlan(none, &epochsv1.GetPlanRequest{}); return e }(),
		"enrol": func() error { _, e := s.enrol(none, uuid.New().String(), ""); return e }(),
		"withdraw": func() error {
			_, e := s.svc.Withdraw(none, &epochsv1.WithdrawRequest{IdempotencyKey: key(), EnrolmentId: uuid.New().String()})
			return e
		}(),
	}
	for name, err := range calls {
		if code(err) != codes.Unauthenticated {
			t.Errorf("%s: %v", name, err)
		}
	}
	guardian := s.as(s.id(`SELECT user_id::text FROM guardians ORDER BY user_id LIMIT 1`))
	nora := s.as(s.id(`SELECT user_id::text FROM students WHERE user_id IS NOT NULL ORDER BY user_id LIMIT 1`))
	other := uuid.New().String()
	if _, err := s.svc.GetWeekGrid(nora, &epochsv1.GetWeekGridRequest{StudentId: other}); code(err) != codes.PermissionDenied {
		t.Errorf("grid for another student: %v", err)
	}
	if _, err := s.svc.GetWeekGrid(guardian, &epochsv1.GetWeekGridRequest{}); code(err) != codes.PermissionDenied {
		t.Errorf("grid for a guardian: %v", err)
	}
	if _, err := s.svc.Enrol(guardian, &epochsv1.EnrolRequest{IdempotencyKey: key(), OfferingId: other}); code(err) != codes.PermissionDenied {
		t.Errorf("enrol as a guardian: %v", err)
	}
	if _, err := s.svc.Withdraw(guardian, &epochsv1.WithdrawRequest{IdempotencyKey: key(), EnrolmentId: other}); code(err) != codes.PermissionDenied {
		t.Errorf("withdraw as a guardian: %v", err)
	}
	// A year that does not exist has no epoch to plan.
	s.clock.Set(time.Date(2040, 1, 1, 9, 0, 0, 0, clock.Zurich))
	if _, err := s.svc.GetPlan(nora, &epochsv1.GetPlanRequest{}); code(err) != codes.NotFound {
		t.Errorf("no year: %v", err)
	}
}

// A table that cannot be read answers INTERNAL, whichever of the planner's reads meets it first.
func TestPlanner_unreadableTables(t *testing.T) {
	t.Parallel()
	for _, table := range []string{"time_windows", "module_offerings", "epoch_plans", "enrolments", "students", "epochs", "processed_commands"} {
		t.Run(table, func(t *testing.T) {
			s := newSite(t)
			nora := s.as(s.id(`SELECT user_id::text FROM students WHERE user_id IS NOT NULL ORDER BY user_id LIMIT 1`))
			math := s.offer("Mathematik: Prozentrechnen", 1, 4, 4, 0, true)
			history := s.offer("Geschichte: Entdeckungen", 1, 2, 2, 0, true)
			first, err := s.enrol(nora, math, "")
			if err != nil {
				t.Fatal(err)
			}
			ctx := context.Background()
			if _, err := s.pool.Exec(ctx, `ALTER TABLE `+table+` RENAME TO gone_`+table); err != nil {
				t.Fatal(err)
			}
			failed := 0
			for _, err := range []error{
				func() error { _, e := s.svc.GetWeekGrid(nora, &epochsv1.GetWeekGridRequest{}); return e }(),
				func() error { _, e := s.svc.GetPlan(nora, &epochsv1.GetPlanRequest{}); return e }(),
				func() error { _, e := s.enrol(nora, history, ""); return e }(),
				func() error { _, e := s.enrol(nora, history, first.Enrolment.Id); return e }(),
				func() error {
					_, e := s.svc.Withdraw(nora, &epochsv1.WithdrawRequest{IdempotencyKey: key(), EnrolmentId: first.Enrolment.Id})
					return e
				}(),
			} {
				if code(err) == codes.Internal {
					failed++
				}
			}
			if failed == 0 {
				t.Errorf("no call failed without %s", table)
			}
		})
	}
}

// The search list of slice 2B.2 (UJ-15.S5, S6, S7, S8, E8): text, filters and the clashes of the plan.
func TestSearchOfferings(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	nora := s.as(s.id(`SELECT user_id::text FROM students WHERE user_id IS NOT NULL ORDER BY user_id LIMIT 1`))
	math := s.offer("Mathematik: Prozentrechnen", 1, 4, 4, 0, true)
	theater := s.offer("Theater", 1, 4, 5, 0, true)
	wood := s.offer("Holzwerkstatt II", 2, 4, 5, 2, true)
	s.offer("Zeichnen", 0, 0, 0, 0, true)
	s.offer("Töpfern", 3, 1, 1, 0, false) // a draft
	if _, err := s.enrol(nora, math, ""); err != nil {
		t.Fatal(err)
	}
	search := func(req *epochsv1.SearchOfferingsRequest) *epochsv1.SearchOfferingsResponse {
		t.Helper()
		got, err := s.svc.SearchOfferings(nora, req)
		if err != nil {
			t.Fatal(err)
		}
		return got
	}
	titles := func(got *epochsv1.SearchOfferingsResponse) (out []string) {
		for _, h := range got.Hits {
			out = append(out, h.Offering.ModuleTitle)
		}
		return out
	}
	all := search(&epochsv1.SearchOfferingsRequest{})
	if len(all.Hits) != 4 || all.Total != 4 || all.Plan.TotalTenths != 15 || len(all.Subjects) != 4 {
		t.Fatalf("all: %v", titles(all))
	}
	for _, h := range all.Hits {
		switch h.Offering.Id {
		case theater:
			if len(h.ClashWith) != 1 || h.ClashWith[0].Title != "Mathematik: Prozentrechnen" || h.ClashWith[0].EnrolmentId == "" {
				t.Errorf("theater clashes with %v", h.ClashWith)
			}
		default:
			if len(h.ClashWith) != 0 {
				t.Errorf("%s clashes with %v", h.Offering.ModuleTitle, h.ClashWith)
			}
		}
	}
	// Text: title, subject and teacher, any case; 100 % is no wildcard.
	for query, want := range map[string]int{"holz": 1, "THEATER": 1, "werken": 1, "meier": 2, "zzz": 0, "%": 0, " holz ": 1} {
		if got := search(&epochsv1.SearchOfferingsRequest{Query: query}); len(got.Hits) != want {
			t.Errorf("%q: %v", query, titles(got))
		}
	}
	if got := search(&epochsv1.SearchOfferingsRequest{Subject: "Werken"}); len(got.Hits) != 1 || got.Hits[0].Offering.Id != wood {
		t.Errorf("subject: %v", titles(got))
	}
	if got := search(&epochsv1.SearchOfferingsRequest{Weekday: 1}); len(got.Hits) != 2 {
		t.Errorf("weekday: %v", titles(got))
	}
	if got := search(&epochsv1.SearchOfferingsRequest{NoFixedTime: true}); len(got.Hits) != 1 || got.Hits[0].Offering.ModuleTitle != "Zeichnen" {
		t.Errorf("no fixed time: %v", titles(got))
	}
	if got := search(&epochsv1.SearchOfferingsRequest{Kind: epochsv1.ModuleKind_MODULE_KIND_GUIDED_TASKS}); len(got.Hits) != 1 {
		t.Errorf("kind: %v", titles(got))
	}
	// Free windows: not the plan's own offering, nor the one that clashes; the one without a time stays.
	if got := search(&epochsv1.SearchOfferingsRequest{OnlyFreeWindows: true}); len(got.Hits) != 2 {
		t.Errorf("free windows: %v", titles(got))
	}
	// Places: the offering with two requested students is full.
	rows, err := s.pool.Query(context.Background(), `SELECT user_id::text FROM students WHERE user_id IS NOT NULL ORDER BY user_id OFFSET 1 LIMIT 2`)
	if err != nil {
		t.Fatal(err)
	}
	var ids []string
	for rows.Next() {
		var id string
		_ = rows.Scan(&id)
		ids = append(ids, id)
	}
	rows.Close()
	for _, id := range ids {
		if _, err := s.enrol(s.as(id), wood, ""); err != nil {
			t.Fatal(err)
		}
	}
	if got := search(&epochsv1.SearchOfferingsRequest{OnlyWithPlaces: true}); len(got.Hits) != 3 {
		t.Errorf("places: %v", titles(got))
	}
	if _, err := s.svc.SearchOfferings(nora, &epochsv1.SearchOfferingsRequest{EpochId: "x"}); code(err) != codes.InvalidArgument {
		t.Errorf("a bad epoch: %v", err)
	}
	if _, err := s.svc.SearchOfferings(context.Background(), &epochsv1.SearchOfferingsRequest{}); code(err) != codes.Unauthenticated {
		t.Errorf("no session: %v", err)
	}
}

// Warnings wait for a decision (slice 2B.4; UJ-15.E14, UJ-14.S5, E24, E25, S9, S18, E11): a rule not met,
// a clash by real times, a closed window each save the enrolment as PENDING with the note; touching
// ends and an offering without a fixed time are no clash; a pending enrolment is withdrawn any time.
func TestEnrol_warningsWait(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	nora := s.as(s.id(`SELECT user_id::text FROM students WHERE user_id IS NOT NULL ORDER BY user_id LIMIT 1`))
	math := s.offer("Mathematik: Prozentrechnen", 1, 4, 4, 0, true)
	other := s.offer("Theater", 1, 4, 5, 0, true)
	free := s.offer("Geschichte: Entdeckungen", 0, 0, 0, 0, true)
	next := s.offer("Töpfern", 1, 5, 5, 0, true)

	// The rule *Nur nach Absprache* of the module warns; the note is kept.
	if _, err := s.pool.Exec(context.Background(), `INSERT INTO module_rules (module_id, kind) SELECT module_id, 'AGREEMENT' FROM modules WHERE title = 'Mathematik: Prozentrechnen'`); err != nil {
		t.Fatal(err)
	}
	long := make([]byte, plans.MaxNote+1)
	for i := range long {
		long[i] = 'x'
	}
	if _, err := s.svc.Enrol(nora, &epochsv1.EnrolRequest{IdempotencyKey: key(), OfferingId: math, StudentNote: string(long)}); code(err) != codes.InvalidArgument {
		t.Fatalf("a note that is too long: %v", err)
	}
	got, err := s.svc.Enrol(nora, &epochsv1.EnrolRequest{IdempotencyKey: key(), OfferingId: math, StudentNote: " mit Absprache "})
	if err != nil || got.Enrolment.Status != epochsv1.EnrolmentStatus_ENROLMENT_STATUS_PENDING || got.Enrolment.StudentNote != "mit Absprache" ||
		!slices.Contains(got.Enrolment.Warnings, plans.WarnAgreement) || got.Plan.TotalTenths != 0 {
		t.Fatalf("a rule not met: %v %v", got, err)
	}
	// Theater overlaps Mathematik (13:30-14:30 in W4): a clash with the real times named.
	info, err := s.svc.GetOfferingInfo(nora, &epochsv1.GetOfferingInfoRequest{OfferingId: other})
	if err != nil || len(info.ClashWith) != 1 || info.ClashWith[0].StartsAt != "13:30" || !slices.Contains(info.Warnings, plans.WarnClash) {
		t.Fatalf("the clash before the tap: %v %v", info, err)
	}
	// W5 begins where W4 ends: no clash, no warning.
	if info, err = s.svc.GetOfferingInfo(nora, &epochsv1.GetOfferingInfoRequest{OfferingId: next}); err != nil || len(info.ClashWith) != 0 || slices.Contains(info.Warnings, plans.WarnClash) {
		t.Fatalf("touching ends: %v %v", info, err)
	}
	// An offering without a fixed time never clashes; it counts when confirmed.
	if f, err := s.enrol(nora, free, ""); err != nil || f.Enrolment.Status != epochsv1.EnrolmentStatus_ENROLMENT_STATUS_CONFIRMED {
		t.Fatalf("no fixed time: %v %v", f, err)
	}
	hit, err := s.svc.SearchOfferings(nora, &epochsv1.SearchOfferingsRequest{})
	if err != nil || len(hit.Hits) == 0 || len(hit.Hits[0].Rules) == 0 && hit.Hits[0].Offering.Id == math {
		t.Fatalf("the hits carry the rules: %v %v", hit, err)
	}
	// After the window a pending enrolment is withdrawn, a confirmed one is not.
	s.clock.Set(time.Date(2026, 10, 9, 18, 0, 0, 0, clock.Zurich))
	if _, err := s.svc.Withdraw(nora, &epochsv1.WithdrawRequest{IdempotencyKey: key(), EnrolmentId: got.Enrolment.Id}); err != nil {
		t.Fatalf("withdraw a pending one: %v", err)
	}
}

// After the window closes a pick never removes a confirmed enrolment: neither by naming it nor by the
// takeover of a second window; the overlap is the warning CLASH that the coach accepts.
func TestEnrol_noDirectRemovalAfterClose(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	nora := s.as(s.id(`SELECT user_id::text FROM students WHERE user_id IS NOT NULL ORDER BY user_id LIMIT 1`))
	noraID := s.id(`SELECT student_id::text FROM students WHERE user_id IS NOT NULL ORDER BY user_id LIMIT 1`)
	admin := s.staff(authz.RoleSchoolAdmin)
	late := func(offering, replace string) (*epochsv1.EnrolResponse, error) {
		return s.svc.Enrol(admin, &epochsv1.EnrolRequest{IdempotencyKey: key(), StudentId: noraID, OfferingId: offering, ReplaceEnrolmentId: replace})
	}
	math := s.offer("Mathematik: Prozentrechnen", 1, 4, 4, 0, true)
	wide := s.offer("Zeichnen", 1, 3, 4, 0, true)
	other := s.offer("Geschichte: Entdeckungen", 1, 2, 2, 0, true)
	first, err := s.enrol(nora, math, "")
	if err != nil || first.Enrolment.Status != epochsv1.EnrolmentStatus_ENROLMENT_STATUS_CONFIRMED {
		t.Fatalf("math: %v %v", first, err)
	}
	s.clock.Set(time.Date(2026, 10, 9, 18, 0, 0, 0, clock.Zurich))
	if _, err := late(other, first.Enrolment.Id); code(err) != codes.FailedPrecondition || status.Convert(err).Message() != "window_closed" {
		t.Fatalf("a replace after the close: %v", err)
	}
	over, err := late(wide, "")
	if err != nil || over.Enrolment.Status != epochsv1.EnrolmentStatus_ENROLMENT_STATUS_CONFIRMED ||
		!slices.Contains(over.Enrolment.Warnings, plans.WarnClash) || len(over.RemovedEnrolmentIds) != 0 {
		t.Fatalf("an overlap after the close: %v %v", over, err)
	}
	if st := s.id(`SELECT status FROM enrolments WHERE enrolment_id = $1::uuid`, first.Enrolment.Id); st != "CONFIRMED" {
		t.Errorf("the confirmed enrolment stays: %s", st)
	}
}

// A personal offering exists only for its student's family and the staff (slice 2B.4; UJ-14.S13, E11): another
// student gets NOT_FOUND, every teacher reads it (question 11, slice 2D.9); the circle is told when it is released.
func TestPersonalOffering(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	finn := s.id(`SELECT student_id::text FROM students WHERE user_id IS NOT NULL ORDER BY user_id LIMIT 1`)
	finnUser := s.id(`SELECT user_id::text FROM students WHERE student_id = $1::uuid`, finn)
	other := s.id(`SELECT user_id::text FROM students WHERE user_id IS NOT NULL AND student_id <> $1::uuid ORDER BY user_id LIMIT 1`, finn)
	admin := s.as(s.id(`SELECT user_id::text FROM users WHERE roles & $1 <> 0 ORDER BY user_id LIMIT 1`, int32(authz.RoleSchoolAdmin)))
	module := s.id(`SELECT module_id::text FROM modules WHERE title = 'Töpfern'`)
	epoch := s.id(`SELECT epoch_id::text FROM epochs WHERE number = 2`)
	made, err := s.off.CreateOffering(admin, &epochsv1.CreateOfferingRequest{IdempotencyKey: key(), ModuleId: module,
		TeacherId: s.id(`SELECT owner_user_id::text FROM modules WHERE module_id = $1::uuid`, module),
		Fields:    &epochsv1.OfferingFields{EpochId: epoch, NoFixedTime: true, PersonalForStudentId: finn}})
	if err != nil || made.Offering.PersonalStudentName == "" {
		t.Fatalf("create: %v %v", made, err)
	}
	if _, err := s.off.ReleaseOffering(admin, &epochsv1.ReleaseOfferingRequest{IdempotencyKey: key(), OfferingId: made.Offering.Id}); err != nil {
		t.Fatal(err)
	}
	id := made.Offering.Id
	finnCtx, otherCtx := s.as(finnUser), s.as(other)
	if info, err := s.svc.GetOfferingInfo(finnCtx, &epochsv1.GetOfferingInfoRequest{OfferingId: id}); err != nil || info.Offering.Id != id {
		t.Fatalf("her own: %v %v", info, err)
	}
	if _, err := s.off.GetOffering(finnCtx, &epochsv1.GetOfferingRequest{OfferingId: id}); err != nil {
		t.Fatalf("she reads it: %v", err)
	}
	if _, err := s.svc.GetOfferingInfo(otherCtx, &epochsv1.GetOfferingInfoRequest{OfferingId: id}); code(err) != codes.NotFound {
		t.Errorf("info for another: %v", err)
	}
	if _, err := s.enrol(otherCtx, id, ""); code(err) != codes.NotFound {
		t.Errorf("enrol of another: %v", err)
	}
	if _, err := s.off.GetOffering(otherCtx, &epochsv1.GetOfferingRequest{OfferingId: id}); code(err) != codes.NotFound {
		t.Errorf("get for another: %v", err)
	}
	for who, ctx := range map[string]context.Context{"finn": finnCtx, "other": otherCtx} {
		grid, err := s.svc.GetWeekGrid(ctx, &epochsv1.GetWeekGridRequest{})
		if err != nil || (who == "finn") != slices.ContainsFunc(grid.Offerings, func(o *epochsv1.Offering) bool { return o.Id == id }) {
			t.Errorf("the grid of %s: %v %v", who, grid, err)
		}
		hits, err := s.svc.SearchOfferings(ctx, &epochsv1.SearchOfferingsRequest{Query: "Töpfern"})
		if err != nil || (who == "finn") != (len(hits.Hits) > 0) {
			t.Errorf("the search of %s: %v %v", who, hits, err)
		}
	}
	// The student is told, the other is not.
	if n := s.id(`SELECT count(*)::text FROM notifications WHERE kind = $1 AND user_id = $2::uuid`, offerings.KindPersonalOffering, finnUser); n != "1" {
		t.Errorf("notices for the student: %s", n)
	}
	if n := s.id(`SELECT count(*)::text FROM notifications WHERE kind = $1 AND user_id = $2::uuid`, offerings.KindPersonalOffering, other); n != "0" {
		t.Errorf("notices for another: %s", n)
	}
	// Who it is for is fixed once released; the picker finds students by name.
	if _, err := s.off.UpdateOffering(admin, &epochsv1.UpdateOfferingRequest{IdempotencyKey: key(), OfferingId: id,
		Fields: &epochsv1.OfferingFields{EpochId: epoch, NoFixedTime: true}}); code(err) != codes.FailedPrecondition {
		t.Errorf("personal fixed: %v", err)
	}
	if got, err := s.off.SearchStudents(admin, &epochsv1.SearchStudentsRequest{Query: " "}); err != nil || len(got.Students) != 0 {
		t.Errorf("empty search: %v %v", got, err)
	}
	name := s.id(`SELECT lower(left(last_name, 3)) FROM students WHERE student_id = $1::uuid`, finn)
	if got, err := s.off.SearchStudents(admin, &epochsv1.SearchStudentsRequest{Query: name}); err != nil || len(got.Students) == 0 {
		t.Errorf("picker: %v %v", got, err)
	}
}

// UJ-15.S3: a pick that stood alone in the second window of a two-window offering goes with it only on the same grid; a choice of
// another grid at the same time stays and the pick is the warning CLASH.
func TestPlanner_theSubsumedPickIsOfTheSameGrid(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	nora := s.as(s.id(`SELECT user_id::text FROM students WHERE user_id IS NOT NULL ORDER BY user_id LIMIT 1`))
	alone := s.offer("Naturlehre: Wasser", 1, 5, 5, 0, true)
	picked, err := s.enrol(nora, alone, "")
	if err != nil {
		t.Fatal(err)
	}
	other := s.id(`INSERT INTO time_grids (name, level_id) VALUES ('Zweitraster', (SELECT level_id FROM school_levels ORDER BY grade_from LIMIT 1)) RETURNING time_grid_id::text`)
	s.mustExec(`INSERT INTO time_windows (grid_id, weekday, position, starts_at, ends_at, kind)
		SELECT $1::uuid, weekday, position, starts_at, ends_at, kind FROM time_windows WHERE grid_id = (SELECT time_grid_id FROM time_grids WHERE is_default)`, other)
	s.mustExec(`UPDATE module_offerings SET grid_id = $2::uuid WHERE offering_id = $1::uuid`, alone, other)
	long, err := s.enrol(nora, s.offer("Theater", 1, 4, 5, 0, true), "")
	if err != nil || long.Enrolment.Status != epochsv1.EnrolmentStatus_ENROLMENT_STATUS_PENDING || len(long.Enrolment.Warnings) != 1 || long.Enrolment.Warnings[0] != plans.WarnClash {
		t.Fatalf("the long offering over a pick of another grid: %v %v", long, err)
	}
	if s.count(`SELECT count(*) FROM enrolments WHERE enrolment_id = $1::uuid AND status = 'CONFIRMED'`, picked.Enrolment.Id) != 1 {
		t.Fatal("the pick of the other grid was removed")
	}
}

// plantWhen is plant for the rows that match the condition ("" for every row).
func (s *site) plantWhen(table, op, when string) func() {
	s.t.Helper()
	if when == "" {
		return s.plant(table, op)
	}
	ctx := context.Background()
	if _, err := s.pool.Exec(ctx, `CREATE OR REPLACE FUNCTION planted_failure() RETURNS trigger LANGUAGE plpgsql AS $$
		BEGIN RAISE EXCEPTION 'planted'; END $$`); err != nil {
		s.t.Fatal(err)
	}
	if _, err := s.pool.Exec(ctx, `CREATE TRIGGER planted BEFORE `+op+` ON `+table+` FOR EACH ROW WHEN (`+when+`) EXECUTE FUNCTION planted_failure()`); err != nil {
		s.t.Fatal(err)
	}
	return func() {
		if _, err := s.pool.Exec(ctx, `DROP TRIGGER planted ON `+table); err != nil {
			s.t.Fatal(err)
		}
	}
}

func msg(err error) string { return status.Convert(err).Message() }

package epochs_test

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/helios57/schulkern/backend/internal/clock/clocktest"
	"github.com/helios57/schulkern/backend/internal/core/feature"
	"github.com/helios57/schulkern/backend/internal/core/halfdays"
	"github.com/helios57/schulkern/backend/internal/core/ical"
	"github.com/helios57/schulkern/backend/internal/core/jobs"
	"github.com/helios57/schulkern/backend/internal/core/notify"
	"github.com/helios57/schulkern/backend/internal/core/override"
	"github.com/helios57/schulkern/backend/internal/core/people"
	"github.com/helios57/schulkern/backend/internal/core/settings"
	"github.com/helios57/schulkern/backend/internal/domain/epochs"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/offerings"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/plans"
	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
	"github.com/helios57/schulkern/backend/internal/testfx"
)

// registrar keeps what a feature registers, as a gRPC server would.
type registrar map[string]any

func (r registrar) RegisterService(sd *grpc.ServiceDesc, impl any) { r[sd.ServiceName] = impl }

// Enabled, the feature registers its CatalogService; disabled, the service answers UNIMPLEMENTED
// (ADR-24).
func TestFeature_enabledAndDisabled(t *testing.T) {
	name := epochsv1.CatalogService_ServiceDesc.ServiceName
	on, err := feature.New([]feature.Feature{epochs.Feature()}, []string{epochs.Name})
	if err != nil {
		t.Fatal(err)
	}
	got := registrar{}
	usages := &settings.Usages{}
	if err := on.Start(feature.Deps{Notices: notify.NewRegistry(), Usages: usages}, got, jobs.NewRunner(nil, nil, nil)); err != nil {
		t.Fatal(err)
	}
	if _, ok := got[name]; !ok || on.Unimplemented("/"+name+"/ListEpochs") {
		t.Fatalf("enabled: %v", got)
	}
	// Enabled, it counts what its modules use in the settings (slice 2A.8): the fixture's modules.
	uses, err := usages.Count(context.Background(), testfx.NewPool(t), testfx.FixtureStart())
	if err != nil || len(uses.Subjects) == 0 {
		t.Fatalf("the uses of the settings: %v %v", uses, err)
	}

	off, err := feature.New([]feature.Feature{epochs.Feature()}, nil)
	if err != nil {
		t.Fatal(err)
	}
	var stub *grpc.ServiceDesc
	capture := capturing(func(sd *grpc.ServiceDesc) { stub = sd })
	if err := off.Start(feature.Deps{}, capture, jobs.NewRunner(nil, nil, nil)); err != nil {
		t.Fatal(err)
	}
	if !off.Unimplemented("/" + name + "/SaveEpoch") {
		t.Error("disabled: SaveEpoch is not UNIMPLEMENTED")
	}
	for _, m := range stub.Methods {
		_, err := m.Handler(nil, context.Background(), func(any) error { return nil }, nil)
		if status.Code(err) != codes.Unimplemented {
			t.Errorf("disabled %s: %v", m.MethodName, err)
		}
	}
}

type capturing func(*grpc.ServiceDesc)

func (c capturing) RegisterService(sd *grpc.ServiceDesc, _ any) { c(sd) }

// Enabled, the feature also registers its ModuleService (slice 2A.2); disabled, it is UNIMPLEMENTED.
func TestFeature_moduleService(t *testing.T) {
	name := epochsv1.ModuleService_ServiceDesc.ServiceName
	on, err := feature.New([]feature.Feature{epochs.Feature()}, []string{epochs.Name})
	if err != nil {
		t.Fatal(err)
	}
	got := registrar{}
	if err := on.Start(feature.Deps{}, got, jobs.NewRunner(nil, nil, nil)); err != nil {
		t.Fatal(err)
	}
	if _, ok := got[name]; !ok || on.Unimplemented("/"+name+"/CreateModule") {
		t.Fatalf("enabled: %v", got)
	}
	off, err := feature.New([]feature.Feature{epochs.Feature()}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !off.Unimplemented("/" + name + "/CreateModule") {
		t.Error("disabled: CreateModule is not UNIMPLEMENTED")
	}
}

// Given the registry of the requests to the owners of soft rules, the feature registers its three kinds there: a removal after
// the window, a place over the maximum (package plans) and the cancel of an offering with enrolments (package offerings;
// slice 2D.5).
func TestFeature_registersItsKindsOfRequest(t *testing.T) {
	on, err := feature.New([]feature.Feature{epochs.Feature()}, []string{epochs.Name})
	if err != nil {
		t.Fatal(err)
	}
	requests := override.NewRegistry()
	if err := on.Start(feature.Deps{Notices: notify.NewRegistry(), Overrides: requests}, registrar{}, jobs.NewRunner(nil, nil, nil)); err != nil {
		t.Fatal(err)
	}
	// A kind that is registered gets as far as the database, which refuses the request of nobody; one that is not stops before.
	pool := testfx.NewPool(t)
	for kind, registered := range map[string]bool{plans.KindWithdrawRequest: true, plans.KindOverMaximumRequest: true, offerings.KindCancelRequest: true, "later.kind": false} {
		err := pgx.BeginFunc(context.Background(), pool, func(tx pgx.Tx) error {
			_, err := requests.Create(context.Background(), tx, testfx.FixtureStart(), override.New{Kind: kind, Requester: "00000000-0000-4000-8000-000000000009"})
			return err
		})
		if err == nil || strings.Contains(err.Error(), "no kind") == registered {
			t.Errorf("%s (registered: %v): %v", kind, registered, err)
		}
	}
}

// Every start of the feature asks for the backfill of the coach reminders, and the key makes it one job; a start that cannot queue it fails.
func TestFeature_startQueuesTheRemindersBackfillOnce(t *testing.T) {
	pool := testfx.NewPool(t)
	ctx := context.Background()
	deps := feature.Deps{Pool: pool, Clock: clocktest.NewFakeClock(testfx.FixtureStart()), Notices: notify.NewRegistry()}
	for i := 0; i < 2; i++ {
		on, err := feature.New([]feature.Feature{epochs.Feature()}, []string{epochs.Name})
		if err != nil {
			t.Fatal(err)
		}
		if err := on.Start(deps, registrar{}, jobs.NewRunner(nil, nil, nil)); err != nil {
			t.Fatal(err)
		}
	}
	var n int
	if err := pool.QueryRow(ctx, `SELECT count(*)::integer FROM background_jobs WHERE kind = 'epochs.reminders_backfill'`).Scan(&n); err != nil || n != 1 {
		t.Fatalf("%d backfill jobs: %v", n, err)
	}
	if _, err := pool.Exec(ctx, `DELETE FROM background_jobs WHERE kind = 'epochs.reminders_backfill'`); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `CREATE FUNCTION planted_failure() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN RAISE EXCEPTION 'planted'; END $$`); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `CREATE TRIGGER planted BEFORE INSERT ON background_jobs FOR EACH ROW EXECUTE FUNCTION planted_failure()`); err != nil {
		t.Fatal(err)
	}
	on, err := feature.New([]feature.Feature{epochs.Feature()}, []string{epochs.Name})
	if err != nil {
		t.Fatal(err)
	}
	if err := on.Start(deps, registrar{}, jobs.NewRunner(nil, nil, nil)); err == nil {
		t.Fatal("a start that cannot queue the backfill was fine")
	}
}

// Enabled, the feature takes its places in core: its topic among the choices of how to be mailed, the start of an epoch for a change of
// half-days (slice 5B.3), and what a teacher who leaves hands over, her modules here (slice 5C.3; UJ-11.S4).
func TestFeature_takesItsPlacesInCore(t *testing.T) {
	on, err := feature.New([]feature.Feature{epochs.Feature()}, []string{epochs.Name})
	if err != nil {
		t.Fatal(err)
	}
	topics, half, staff := notify.NewTopics(), &halfdays.Hooks{}, &people.Hooks{}
	if err := on.Start(feature.Deps{Topics: topics, HalfDays: half, People: staff, Calendar: &ical.Sources{}}, registrar{}, jobs.NewRunner(nil, nil, nil)); err != nil {
		t.Fatal(err)
	}
	if _, ok := topics.Find(epochs.Name); !ok {
		t.Error("no topic of its notices")
	}
	ctx, pool, now := context.Background(), testfx.NewPool(t), testfx.FixtureStart()
	if first, ok, err := half.NextEpochStart(ctx, pool, now); err != nil || !ok || !first.After(now) {
		t.Errorf("the next start of an epoch: %v, %v, %v", first, ok, err)
	}
	var owner string
	if err := pool.QueryRow(ctx, `SELECT owner_user_id::text FROM modules WHERE owner_user_id IS NOT NULL AND archived_at IS NULL LIMIT 1`).Scan(&owner); err != nil {
		t.Fatal(err)
	}
	units, err := staff.Units(ctx, pool, owner, now)
	if err != nil || !slices.ContainsFunc(units, func(u people.HandoverUnit) bool { return u.Kind == "modules" }) {
		t.Errorf("what she hands over: %v, %v", units, err)
	}
}

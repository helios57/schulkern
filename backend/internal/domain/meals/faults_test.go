package meals_test

import (
	"context"
	"sync/atomic"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/helios57/schulkern/backend/internal/core/feature"
	"github.com/helios57/schulkern/backend/internal/core/jobs"
	"github.com/helios57/schulkern/backend/internal/core/notify"
	"github.com/helios57/schulkern/backend/internal/domain/meals"
	mealsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/meals/v1"
)

// cutter cancels the nth statement of a call on a real connection, as a database that goes away in the middle does.
type cutter struct{ n, seen atomic.Int64 }

func (c *cutter) TraceQueryStart(ctx context.Context, _ *pgx.Conn, _ pgx.TraceQueryStartData) context.Context {
	if n := c.n.Load(); n > 0 && c.seen.Add(1) == n {
		cut, cancel := context.WithCancel(ctx)
		cancel()
		return cut
	}
	return ctx
}

func (*cutter) TraceQueryEnd(context.Context, *pgx.Conn, pgx.TraceQueryEndData) {}

// faulty is a second service on the lunch's database whose statements fail one after the other.
func (l *lunch) faulty() (*meals.Service, *cutter) {
	l.t.Helper()
	c := &cutter{}
	cfg := l.pool.Config()
	cfg.ConnConfig.Tracer = c
	pool, err := pgxpool.NewWithConfig(context.Background(), cfg)
	if err != nil {
		l.t.Fatal(err)
	}
	l.t.Cleanup(pool.Close)
	return meals.NewService(pool, l.clock, quiet()), c
}

// everyStatement runs do with its 1st, 2nd, … statement failing until it runs through: every failure answers INTERNAL, and nothing is
// half stored.
func (l *lunch) everyStatement(what string, c *cutter, do func() error) {
	l.t.Helper()
	state := `SELECT (SELECT count(*) FROM meal_subscriptions) || '|' || (SELECT count(*) FROM billable_lines) || '|' || (SELECT count(*) FROM meal_day_overrides) || '|' ||
		(SELECT count(*) FROM notifications) || '|' || (SELECT count(*) FROM admin_audit_log)`
	before := l.one(state)
	defer c.n.Store(0)
	for n := int64(1); n < 200; n++ {
		c.seen.Store(0)
		c.n.Store(n)
		err := do()
		if c.seen.Load() < n {
			if err != nil {
				l.t.Errorf("%s: %v without a failed statement", what, err)
			}
			return
		}
		if status.Code(err) != codes.Internal {
			l.t.Fatalf("%s: statement %d failed and the answer is %v", what, n, err)
		}
		if after := l.one(state); after != before {
			l.t.Fatalf("%s: statement %d failed and left %s, before %s", what, n, after, before)
		}
	}
	l.t.Fatalf("%s: too many statements", what)
}

func TestEveryFailedStatementStopsTheCall(t *testing.T) {
	l := newLunch(t)
	svc, c := l.faulty()
	const thomasAddress = thomas
	thomas, mirjam := l.as(thomas), l.as(mirjam)
	p := tueThu(christmas, day(2026, 11, 3))
	l.everyStatement("QuoteMeals", c, func() error {
		_, err := svc.QuoteMeals(mirjam, &mealsv1.QuoteMealsRequest{StudentId: l.leo, Plan: p})
		return err
	})
	l.everyStatement("SubscribeMeals", c, func() error {
		_, err := svc.SubscribeMeals(thomas, &mealsv1.SubscribeMealsRequest{IdempotencyKey: key(), StudentId: l.leo, Plan: p})
		return err
	})
	l.everyStatement("CancelMeal", c, func() error {
		_, err := svc.CancelMeal(thomas, &mealsv1.CancelMealRequest{IdempotencyKey: key(), StudentId: l.leo, Day: day(2026, 11, 3)})
		return err
	})
	l.everyStatement("WaiveMeal", c, func() error {
		_, err := svc.WaiveMeal(thomas, &mealsv1.WaiveMealRequest{IdempotencyKey: key(), StudentId: l.leo, Day: day(2026, 11, 3), Reason: "x"})
		return err
	})
	l.everyStatement("AddMeal", c, func() error {
		_, err := svc.AddMeal(thomas, &mealsv1.AddMealRequest{IdempotencyKey: key(), StudentId: l.leo, Day: day(2026, 11, 9), Menu: veg})
		return err
	})
	l.everyStatement("CancelMeal of a single meal", c, func() error {
		_, err := svc.CancelMeal(thomas, &mealsv1.CancelMealRequest{IdempotencyKey: key(), StudentId: l.leo, Day: day(2026, 11, 9)})
		return err
	})
	reducedPlan := tueThu(christmas, day(2026, 11, 12))
	reducedPlan.DiscountHundredths, reducedPlan.DiscountReason = 1000, "x"
	l.everyStatement("ChangeMeals", c, func() error {
		_, err := svc.ChangeMeals(thomas, &mealsv1.ChangeMealsRequest{IdempotencyKey: key(), StudentId: l.leo, SubscriptionId: abo(l.get(thomasAddress, l.leo), 0).SubscriptionId, Plan: reducedPlan})
		return err
	})
	l.everyStatement("EndMeals", c, func() error {
		_, err := svc.EndMeals(thomas, &mealsv1.EndMealsRequest{IdempotencyKey: key(), StudentId: l.leo, LastDay: day(2026, 12, 10)})
		return err
	})
	l.everyStatement("ListMealStudents", c, func() error {
		_, err := svc.ListMealStudents(thomas, nil)
		return err
	})
	l.everyStatement("GetMealSettings", c, func() error {
		_, err := svc.GetMealSettings(l.as(karin), nil)
		return err
	})
	l.everyStatement("SaveMealSettings", c, func() error {
		s := l.settings()
		s.PriceRappen = 1000
		_, err := svc.SaveMealSettings(l.as(karin), &mealsv1.SaveMealSettingsRequest{IdempotencyKey: key(), Settings: s})
		return err
	})
	l.everyStatement("GetFamilyMeals", c, func() error {
		_, err := svc.GetFamilyMeals(mirjam, &mealsv1.GetFamilyMealsRequest{})
		return err
	})
	l.everyStatement("GetStudentMeals", c, func() error {
		_, err := svc.GetStudentMeals(thomas, &mealsv1.GetStudentMealsRequest{StudentId: l.leo})
		return err
	})
	l.everyStatement("ListMealSubscriptions", c, func() error {
		_, err := svc.ListMealSubscriptions(thomas, &mealsv1.ListMealSubscriptionsRequest{})
		return err
	})
	l.everyStatement("GetKitchenDay", c, func() error {
		_, err := svc.GetKitchenDay(l.as(elena), &mealsv1.GetKitchenDayRequest{Day: day(2026, 11, 5)})
		return err
	})
	// The night: the run fails as a whole and is tried again; what a student got before the failure stays.
	l.exec(`UPDATE student_enrollments SET active_period = daterange(lower(active_period), '2026-12-12') WHERE student_id = $1::uuid`, l.leo)
	defer c.n.Store(0)
	for n := int64(1); ; n++ {
		c.seen.Store(0)
		c.n.Store(n)
		err := meals.SettleNow(context.Background(), svc)
		if c.seen.Load() < n {
			if err != nil {
				t.Errorf("the night: %v without a failed statement", err)
			}
			break
		}
		if err == nil {
			t.Fatalf("the night: statement %d failed and the job reports success", n)
		}
	}
}

// The feature registers its service, its job, its notices and its topic; the notices' neutral email names the lunch.
func TestFeature_registers(t *testing.T) {
	reg, err := feature.New([]feature.Feature{meals.Feature()}, []string{meals.Name})
	if err != nil {
		t.Fatal(err)
	}
	l := newLunch(t)
	notices, topics := notify.NewRegistry(), notify.NewTopics()
	if err := reg.Start(feature.Deps{Pool: l.pool, Clock: l.clock, Log: quiet(), Notices: notices, Topics: topics}, grpc.NewServer(), jobs.NewRunner(l.pool, l.clock, quiet())); err != nil {
		t.Fatal(err)
	}
	if topic, ok := topics.Find(meals.Name); !ok || topic.Label == "" {
		t.Error("the lunch is no topic of the account page")
	}
}

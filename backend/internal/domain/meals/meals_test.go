package meals_test

import (
	"context"
	"io"
	"log/slog"
	"strings"
	"sync"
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
	"github.com/helios57/schulkern/backend/internal/core/notify"
	"github.com/helios57/schulkern/backend/internal/core/session"
	"github.com/helios57/schulkern/backend/internal/domain/meals"
	commonv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/common/v1"
	mealsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/meals/v1"
	"github.com/helios57/schulkern/backend/internal/i18n"
	"github.com/helios57/schulkern/backend/internal/testfx"
)

// The lunch against a clone of the fixtures (slice 3A.1; UJ-03.S11): the clock stands on Monday 2026-11-02, 10:00.
type lunch struct {
	t     *testing.T
	pool  *pgxpool.Pool
	clock *clocktest.FakeClock
	svc   *meals.Service
	leo   string
}

func newLunch(t *testing.T) *lunch {
	t.Helper()
	pool := testfx.NewPool(t)
	clk := clocktest.NewFakeClock(at(2026, 11, 2, 10, 0))
	l := &lunch{t: t, pool: pool, clock: clk, svc: meals.NewService(pool, clk, quiet())}
	l.leo = l.student("Leo", "Keller")
	return l
}

func quiet() *slog.Logger { return slog.New(slog.NewTextHandler(io.Discard, nil)) }

func at(y, m, d, h, min int) time.Time {
	return time.Date(y, time.Month(m), d, h, min, 0, 0, clock.Zurich)
}

func day(y, m, d int) *commonv1.LocalDate {
	return &commonv1.LocalDate{Year: int32(y), Month: int32(m), Day: int32(d)}
}

func key() string { return uuid.New().String() }

func (l *lunch) one(sql string, args ...any) string {
	l.t.Helper()
	var v string
	if err := l.pool.QueryRow(context.Background(), sql, args...).Scan(&v); err != nil {
		l.t.Fatalf("%s: %v", sql, err)
	}
	return v
}

func (l *lunch) exec(sql string, args ...any) {
	l.t.Helper()
	if _, err := l.pool.Exec(context.Background(), sql, args...); err != nil {
		l.t.Fatalf("%s: %v", sql, err)
	}
}

func (l *lunch) student(first, last string) string {
	l.t.Helper()
	return l.one(`SELECT student_id::text FROM students WHERE first_name = $1 AND last_name = $2`, first, last)
}

// The personas of the fixtures, by their addresses.
const (
	mirjam = "mirjam@example.ch"
	thomas = "thomas.frei@example.ch"
	elena  = "elena.rossi@example.ch"
	andrea = "andrea.brunner@example.ch"
	karin  = "karin.tobler@example.ch"
	reto   = "reto@example.ch"
)

// as is the context of a call by the person with the address.
func (l *lunch) as(address string) context.Context {
	l.t.Helper()
	var id string
	var roles int32
	if err := l.pool.QueryRow(context.Background(), `SELECT user_id::text, roles FROM users WHERE email = $1`, address).Scan(&id, &roles); err != nil {
		l.t.Fatal(err)
	}
	return session.WithPrincipal(context.Background(), session.Principal{UserID: id, SessionID: "s", Roles: authz.Role(roles)})
}

const veg = mealsv1.MealMenu_MEAL_MENU_VEGETARIAN

func tueThu(first *commonv1.LocalDate) *mealsv1.MealPlan {
	return &mealsv1.MealPlan{Weekdays: []int32{2, 4}, Menu: veg, FirstDay: first}
}

// abo is the n-th subscription that has not ended: 0 the one that runs or comes next, 1 the one planned after it; nil without one.
func abo(s *mealsv1.StudentMeals, n int) *mealsv1.MealSubscription {
	if n >= len(s.Subscriptions) {
		return nil
	}
	return s.Subscriptions[n]
}

// withdraw takes back a planned subscription.
func (l *lunch) withdraw(who, id string) error {
	_, err := l.svc.EndMeals(l.as(who), &mealsv1.EndMealsRequest{IdempotencyKey: key(), StudentId: l.leo, WithdrawSubscriptionId: id})
	return err
}

// goOn takes the end of a subscription back.
func (l *lunch) goOn(who, id string) error {
	_, err := l.svc.EndMeals(l.as(who), &mealsv1.EndMealsRequest{IdempotencyKey: key(), StudentId: l.leo, ResumeSubscriptionId: id})
	return err
}

func (l *lunch) subscribe(ctx context.Context, student string, p *mealsv1.MealPlan) *mealsv1.StudentMeals {
	l.t.Helper()
	out, err := l.svc.SubscribeMeals(ctx, &mealsv1.SubscribeMealsRequest{IdempotencyKey: key(), StudentId: student, Plan: p})
	if err != nil {
		l.t.Fatal(err)
	}
	return out.Student
}

func (l *lunch) cancel(ctx context.Context, student string, d *commonv1.LocalDate) error {
	_, err := l.svc.CancelMeal(ctx, &mealsv1.CancelMealRequest{IdempotencyKey: key(), StudentId: student, Day: d})
	return err
}

func (l *lunch) waive(ctx context.Context, d *commonv1.LocalDate, reason string) error {
	_, err := l.svc.WaiveMealMonth(ctx, &mealsv1.WaiveMealMonthRequest{IdempotencyKey: key(), StudentId: l.leo, Month: d, Reason: reason})
	return err
}

// count is how many eat the vegetarian menu on the day, as the kitchen reads it.
func (l *lunch) count(d *commonv1.LocalDate) int32 {
	l.t.Helper()
	out, err := l.svc.GetKitchenDay(l.as(elena), &mealsv1.GetKitchenDayRequest{Day: d})
	if err != nil {
		l.t.Fatal(err)
	}
	for _, x := range out.Totals {
		if x.Menu == veg {
			return x.Count
		}
	}
	return -1
}

func (l *lunch) settle() {
	l.t.Helper()
	if err := meals.SettleNow(context.Background(), l.svc); err != nil {
		l.t.Fatal(err)
	}
}

func (l *lunch) told(kind string) string {
	return l.one(`SELECT coalesce(string_agg(u.first_name, ',' ORDER BY u.first_name), '') FROM notifications n JOIN users u USING (user_id) WHERE n.kind = $1`, kind)
}

func want(t *testing.T, what string, err error, code codes.Code, message string) {
	t.Helper()
	if status.Code(err) != code || status.Convert(err).Message() != message {
		t.Errorf("%s: %v, want %s %q", what, err, code, message)
	}
}

// UJ-03.S11, S87: the month in advance, a cancellation before and after the cutoff that change nothing on the bill, and the month taken back.
func TestSubscription_billedInAdvanceCancelledAndWaived(t *testing.T) {
	l := newLunch(t)
	mirjam, thomas := l.as(mirjam), l.as(thomas)
	quote, err := l.svc.QuoteMeals(mirjam, &mealsv1.QuoteMealsRequest{StudentId: l.leo, Plan: tueThu(day(2026, 11, 3))})
	if err != nil || quote.FlatRappen != 7500 || !proto.Equal(quote.FlatFrom, day(2026, 11, 1)) {
		t.Fatalf("quote: %v, %v", quote, err)
	}
	st := l.subscribe(mirjam, l.leo, tueThu(day(2026, 11, 3)))
	if st.TotalRappen != 7500 || len(st.Lines) != 1 || st.Lines[0].FlatWeekdays != 2 || !proto.Equal(st.Lines[0].Day, day(2026, 11, 3)) || abo(st, 0).LastDay != nil {
		t.Fatalf("subscribed: %v", st)
	}
	if got := l.one(`SELECT text || ' | ' || calculation FROM billable_lines`); got != "Mittagstisch Pauschale November 2026 | 2 Wochentage · 03.11.2026 · 1 × CHF 75.00" {
		t.Errorf("the line reads %q", got)
	}
	if l.told(meals.KindSubscribed) != "" || l.one(`SELECT count(*)::text FROM admin_audit_log WHERE action = 'MEAL_SUBSCRIBED'`) != "0" {
		t.Error("a guardian's own subscription tells nobody and is no act of the office")
	}

	l.clock.Set(at(2026, 11, 10, 7, 40))
	if n := l.count(day(2026, 11, 10)); n != 1 {
		t.Fatalf("Tuesday: %d vegetarian", n)
	}
	if err := l.cancel(mirjam, l.leo, day(2026, 11, 10)); err != nil {
		t.Fatal(err)
	}
	l.clock.Set(at(2026, 11, 12, 8, 30))
	if err := l.cancel(mirjam, l.leo, day(2026, 11, 12)); err != nil {
		t.Fatal(err)
	}
	if l.count(day(2026, 11, 10)) != 0 || l.count(day(2026, 11, 12)) != 0 || l.count(day(2026, 11, 17)) != 1 {
		t.Error("the cancelled meals are still in the count, or another day changed")
	}
	got, err := l.svc.GetStudentMeals(thomas, &mealsv1.GetStudentMealsRequest{StudentId: l.leo})
	if err != nil {
		t.Fatal(err)
	}
	if d := got.Student.Days; d[0].State != off || d[1].State != late || d[1].CanCancel || got.Student.TotalRappen != 7500 || !got.Student.Lines[0].CanWaive {
		t.Errorf("after two cancellations: %v", got.Student)
	}
	if strings.Join(got.Student.BillingNames, ",") != "Mirjam Keller" {
		t.Errorf("who is told: %v", got.Student.BillingNames)
	}

	waive := &mealsv1.WaiveMealMonthRequest{IdempotencyKey: key(), StudentId: l.leo, Month: day(2026, 11, 12)}
	_, err = l.svc.WaiveMealMonth(thomas, waive)
	want(t, "without a reason", err, codes.InvalidArgument, "reason_required")
	if l.told(meals.KindWaivedMonth) != "" || l.one(`SELECT count(*)::text FROM billable_lines`) != "1" || l.one(`SELECT count(*)::text FROM admin_audit_log WHERE action = 'MEAL_WAIVED'`) != "0" {
		t.Error("a waiver without a reason stored something")
	}
	const reason = "Kind krank, Mutter hat angerufen"
	waive.Reason, waive.Message = reason, "Gute Besserung"
	after, err := l.svc.WaiveMealMonth(thomas, waive)
	if err != nil || after.Student.TotalRappen != 0 || len(after.Student.Lines) != 2 || after.Student.Lines[0].CanWaive || after.Student.Lines[1].Kind != mealsv1.MealLineKind_MEAL_LINE_KIND_GOODWILL {
		t.Fatalf("waived: %v, %v", after, err)
	}
	if again, err := l.svc.WaiveMealMonth(thomas, waive); err != nil || !proto.Equal(again, after) {
		t.Errorf("the same request again: %v, %v", again, err)
	}
	want(t, "a second waiver", l.waive(thomas, day(2026, 11, 12), reason), codes.FailedPrecondition, "not_billed")
	if got := l.one(`SELECT reason || '|' || before_value || '|' || after_value || '|' || override FROM admin_audit_log WHERE action = 'MEAL_WAIVED'`); got != reason+"|2026-11|-7500|true" {
		t.Errorf("audit: %s", got)
	}
	if l.told(meals.KindWaivedMonth) != "Mirjam" {
		t.Errorf("told: %q", l.told(meals.KindWaivedMonth))
	}
	for _, sql := range []string{
		`SELECT count(*)::text FROM notifications WHERE position('krank' IN encode(payload, 'escape')) > 0`,
		`SELECT count(*)::text FROM domain_events WHERE position('krank' IN encode(payload, 'escape')) > 0`,
		`SELECT count(*)::text FROM domain_events WHERE 'kitchen' = ANY(scopes) AND position('` + l.leo + `' IN encode(payload, 'escape')) > 0`,
	} {
		if n := l.one(sql); n != "0" {
			t.Errorf("%s: %s", sql, n)
		}
	}
	// The night changes nothing.
	l.settle()
	if n := l.one(`SELECT count(*)::text FROM billable_lines`); n != "2" {
		t.Errorf("after the night %s lines", n)
	}
}

func TestSubscription_refusals(t *testing.T) {
	l := newLunch(t)
	mirjam := l.as(mirjam)
	try := func(ctx context.Context, student string, p *mealsv1.MealPlan) error {
		_, err := l.svc.SubscribeMeals(ctx, &mealsv1.SubscribeMealsRequest{IdempotencyKey: key(), StudentId: student, Plan: p})
		return err
	}
	first := day(2026, 11, 3)
	with := func(change func(p *mealsv1.MealPlan)) *mealsv1.MealPlan {
		p := tueThu(first)
		change(p)
		return p
	}
	want(t, "no weekday", try(mirjam, l.leo, with(func(p *mealsv1.MealPlan) { p.Weekdays = nil })), codes.InvalidArgument, "weekdays")
	want(t, "no menu", try(mirjam, l.leo, with(func(p *mealsv1.MealPlan) { p.Menu = 0 })), codes.InvalidArgument, "menu")
	want(t, "no such day", try(mirjam, l.leo, tueThu(day(2026, 11, 31))), codes.InvalidArgument, "first_day")
	want(t, "a day in no school year", try(mirjam, l.leo, tueThu(day(2027, 7, 20))), codes.FailedPrecondition, "outside_year")
	want(t, "today after the cutoff", try(mirjam, l.leo, tueThu(day(2026, 11, 2))), codes.FailedPrecondition, "first_day_past")
	want(t, "no meal day left", try(mirjam, l.leo, tueThu(day(2027, 7, 2))), codes.FailedPrecondition, "no_meals")
	want(t, "not an ID", try(mirjam, "x", tueThu(first)), codes.InvalidArgument, "student_id")
	want(t, "Reto for Leo", try(l.as(reto), l.leo, tueThu(first)), codes.PermissionDenied, "student")
	want(t, "an unknown student", try(l.as(thomas), key(), tueThu(first)), codes.PermissionDenied, "student")
	_, err := l.svc.SubscribeMeals(mirjam, &mealsv1.SubscribeMealsRequest{IdempotencyKey: "x", StudentId: l.leo, Plan: tueThu(first)})
	want(t, "no key", err, codes.InvalidArgument, "idempotency_key")
	_, err = l.svc.SubscribeMeals(mirjam, &mealsv1.SubscribeMealsRequest{IdempotencyKey: key(), StudentId: l.leo, Plan: tueThu(first), Message: strings.Repeat("x", 501)})
	want(t, "a long message", err, codes.InvalidArgument, "message")
	if n := l.one(`SELECT count(*)::text FROM meal_subscriptions`) + l.one(`SELECT count(*)::text FROM billable_lines`); n != "00" {
		t.Fatalf("something was stored: %s", n)
	}

	// An information-only guardian neither sees nor books; without the right billing the amounts are not hers.
	guardian := func(set string) {
		l.exec(`UPDATE student_guardians SET `+set+` WHERE student_id = $1::uuid`, l.leo)
	}
	guardian("info_only = true, custody = false, academic_view = false, billing = false, pickup = false, consent_authority = false")
	want(t, "information only", try(mirjam, l.leo, tueThu(first)), codes.PermissionDenied, "student")
	fam, err := l.svc.GetFamilyMeals(mirjam, &mealsv1.GetFamilyMealsRequest{})
	if err != nil || len(fam.Children) != 1 || fam.Children[0].FirstName != "Norah" {
		t.Errorf("information only: %v, %v", fam, err)
	}
	guardian("info_only = false, custody = true, billing = false")
	st := l.subscribe(mirjam, l.leo, tueThu(first))
	if st.ShowsBilling || len(st.Lines) != 0 || st.TotalRappen != 0 || abo(st, 0) == nil {
		t.Errorf("without billing: %v", st)
	}
	want(t, "a second subscription", try(mirjam, l.leo, tueThu(day(2026, 11, 17))), codes.FailedPrecondition, "already_subscribed")

	want(t, "a day without a meal", l.cancel(mirjam, l.leo, day(2026, 11, 4)), codes.FailedPrecondition, "no_meal")
	want(t, "a past day", l.cancel(mirjam, l.leo, day(2026, 11, 1)), codes.FailedPrecondition, "day_past")
	want(t, "no day", l.cancel(mirjam, l.leo, nil), codes.InvalidArgument, "day")
	want(t, "Reto cancels", l.cancel(l.as(reto), l.leo, day(2026, 11, 3)), codes.PermissionDenied, "student")
	want(t, "Mirjam waives", l.waive(mirjam, day(2026, 11, 3), "x"), codes.PermissionDenied, "goodwill")
	want(t, "Andrea waives", l.waive(l.as(andrea), day(2026, 11, 3), "x"), codes.PermissionDenied, "goodwill")
	want(t, "a month without a line", l.waive(l.as(thomas), day(2026, 12, 3), "x"), codes.FailedPrecondition, "not_billed")
	want(t, "a long reason", l.waive(l.as(thomas), day(2026, 11, 3), strings.Repeat("x", 501)), codes.InvalidArgument, "reason")
	want(t, "no month", l.waive(l.as(thomas), nil, "x"), codes.InvalidArgument, "month")
	_, err = l.svc.GetKitchenDay(l.as(elena), &mealsv1.GetKitchenDayRequest{Day: day(2026, 13, 1)})
	want(t, "no such day in the kitchen", err, codes.InvalidArgument, "day")
	_, err = l.svc.GetFamilyMeals(context.Background(), nil)
	want(t, "nobody", err, codes.Unauthenticated, "no session")
}

// Staff keep the lunch of any child; the guardians are told, the change is audited.
func TestStaff_subscribeAndCancelTellTheGuardians(t *testing.T) {
	l := newLunch(t)
	thomas := l.as(thomas)
	// Staff may choose a first day whose cutoff has passed.
	st := l.subscribe(thomas, l.leo, tueThu(day(2026, 10, 27)))
	if !proto.Equal(st.Lines[0].Day, day(2026, 10, 27)) || strings.Join(st.ToldNames, ",") != "Mirjam Keller" {
		t.Errorf("subscribed: %v", st)
	}
	for range 2 { // cancelling again changes nothing
		if err := l.cancel(l.as(andrea), l.leo, day(2026, 11, 3)); err != nil {
			t.Fatal(err)
		}
	}
	if l.told(meals.KindSubscribed) != "Mirjam" || l.told(meals.KindCancelled) != "Mirjam" {
		t.Errorf("told: %q, %q", l.told(meals.KindSubscribed), l.told(meals.KindCancelled))
	}
	if got := l.one(`SELECT after_value FROM admin_audit_log WHERE action = 'MEAL_SUBSCRIBED'`); got != "days=2,4; menu=VEGETARIAN; from=2026-10-27" {
		t.Errorf("audit: %q", got)
	}
	list, err := l.svc.ListMealSubscriptions(thomas, &mealsv1.ListMealSubscriptionsRequest{})
	if err != nil || len(list.Rows) != 1 || list.Rows[0].ClassName != "3./4. Klasse" || list.Rules.Billing.Rates[2].PriceRappen != 7500 {
		t.Errorf("list: %v, %v", list, err)
	}
	// After its end the subscription is over.
	if _, err := l.end("thomas.frei@example.ch", l.leo, 2026, 12, 18); err != nil {
		t.Fatal(err)
	}
	l.clock.Set(at(2027, 1, 11, 7, 0))
	if list, err = l.svc.ListMealSubscriptions(thomas, &mealsv1.ListMealSubscriptionsRequest{}); err != nil || len(list.Rows) != 0 || !proto.Equal(list.Rules.FirstOpenDay, day(2027, 1, 11)) {
		t.Errorf("in January: %v, %v", list, err)
	}
	months := meals.Renderers()[meals.KindWaivedMonth].Render(i18n.DeCH, notify.View{Kind: meals.KindWaivedMonth, Params: notify.Params{After: "2027-02"}, Student: &notify.Student{FirstName: "Leo", Keeps: true}})
	if months.What != "Der Mittagstisch von Leo im Februar 2027 wird nicht verrechnet." || months.Link != "/meals/children" {
		t.Errorf("a month taken back: %+v", months)
	}
	for kind, r := range meals.Renderers() {
		if kind == meals.KindWaivedMonth || kind == meals.KindWeekly || strings.HasPrefix(kind, "meals.own_") {
			continue // about a month, and about no child
		}
		text := r.Render(i18n.DeCH, notify.View{Kind: kind, Params: notify.Params{After: "2026-11-03", Subject: "2026-11-03", Message: "Hallo"}, Student: &notify.Student{FirstName: "Leo", Keeps: true}})
		if !strings.Contains(text.What, "Leo") || !strings.Contains(text.What, "03.11.2026") || !strings.HasSuffix(text.What, "Nachricht dazu: «Hallo»") || text.Link != "/meals/children" {
			t.Errorf("%s: %+v", kind, text)
		}
	}
}

// The night bills the month that begins; a day off changes no month but the single meal on it.
func TestNight_billsTheNextMonthAndFollowsTheCalendar(t *testing.T) {
	l := newLunch(t)
	l.subscribe(l.as(mirjam), l.leo, tueThu(day(2026, 11, 3)))
	nora := l.student("Norah", "Keller")
	if _, err := l.svc.AddMeal(l.as(mirjam), &mealsv1.AddMealRequest{IdempotencyKey: key(), StudentId: nora, Day: day(2026, 12, 8), Menu: veg}); err != nil {
		t.Fatal(err)
	}
	lines := func() string { return l.billed(l.leo) + "; " + l.billed(nora) }
	l.clock.Set(at(2026, 12, 1, 0, 5))
	l.settle()
	l.settle()
	if got := lines(); got != "FLAT:2026-11 7500, FLAT:2026-12 7500; DAY:2026-12-08 950" {
		t.Fatalf("on 1 December: %s", got)
	}
	l.exec(`INSERT INTO school_holidays (academic_year_id, name, first_day, last_day) SELECT academic_year_id, 'Weiterbildung', '2026-12-08', '2026-12-08' FROM academic_years`)
	l.settle()
	l.settle()
	if got := lines(); got != "FLAT:2026-11 7500, FLAT:2026-12 7500; " {
		t.Errorf("a day off added: %s", got)
	}
	if served, _ := l.svc.GetKitchenDay(l.as(elena), &mealsv1.GetKitchenDayRequest{Day: day(2026, 12, 8)}); served.Served || len(served.Guests) != 0 {
		t.Errorf("the kitchen on the day off: %v", served)
	}
	l.exec(`DELETE FROM school_holidays WHERE name = 'Weiterbildung'`)
	l.settle()
	if got := lines(); got != "FLAT:2026-11 7500, FLAT:2026-12 7500; DAY:2026-12-08 950" {
		t.Errorf("the day off removed: %s", got)
	}
	if n := l.one(`SELECT count(*)::text FROM background_jobs WHERE kind = 'meals.settle'`); n != "2" {
		t.Errorf("%s nights are queued, want the one after the subscription and the one after the last run", n)
	}
	// Whoever has left before the month begins owes nothing for it.
	l.exec(`UPDATE student_enrollments SET active_period = daterange(lower(active_period), '2026-12-19') WHERE student_id = $1::uuid`, l.leo)
	l.clock.Set(at(2027, 1, 4, 0, 5))
	l.settle()
	if got := l.billed(l.leo); strings.Contains(got, "2027-01") {
		t.Errorf("after the last day: %s", got)
	}
}

// Two people act on the same child at once: one subscription, one waiver (AGENTS §10).
func TestCommands_oneAfterTheOther(t *testing.T) {
	l := newLunch(t)
	race := func(do func(ctx context.Context) error) (ok int) {
		t.Helper()
		var wg sync.WaitGroup
		errs := make([]error, 6)
		who := []context.Context{l.as(thomas), l.as(karin)}
		for i := range errs {
			wg.Go(func() { errs[i] = do(who[i%2]) })
		}
		wg.Wait()
		for _, err := range errs {
			if err == nil {
				ok++
			} else if status.Code(err) != codes.FailedPrecondition {
				t.Errorf("a loser got %v", err)
			}
		}
		return ok
	}
	if n := race(func(ctx context.Context) error {
		_, err := l.svc.SubscribeMeals(ctx, &mealsv1.SubscribeMealsRequest{IdempotencyKey: key(), StudentId: l.leo, Plan: tueThu(day(2026, 11, 3))})
		return err
	}); n != 1 {
		t.Errorf("%d subscriptions at once", n)
	}
	if n := race(func(ctx context.Context) error { return l.waive(ctx, day(2026, 11, 3), "x") }); n != 1 {
		t.Errorf("%d waivers at once", n)
	}
	if n := l.one(`SELECT count(*)::text FROM billable_lines`); n != "2" {
		t.Errorf("%s lines", n)
	}
}

// A database that fails answers INTERNAL without detail, and the job asks to be run again.
func TestDatabaseGone(t *testing.T) {
	l := newLunch(t)
	mirjam, elena := l.as(mirjam), l.as(elena)
	l.pool.Close()
	_, err := l.svc.GetFamilyMeals(mirjam, nil)
	want(t, "reading", err, codes.Internal, "internal")
	_, err = l.svc.GetKitchenDay(elena, nil)
	want(t, "the kitchen", err, codes.Internal, "internal")
	want(t, "a command", l.cancel(mirjam, l.leo, day(2026, 11, 3)), codes.Internal, "internal")
	if err := meals.SettleNow(context.Background(), l.svc); err == nil {
		t.Error("the job reports success")
	}
}

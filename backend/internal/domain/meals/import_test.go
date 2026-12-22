package meals_test

import (
	"context"
	"github.com/helios57/schulkern/backend/internal/core/auth"
	"github.com/helios57/schulkern/backend/internal/core/session"
	"strings"
	"sync"
	"testing"
	"time"

	"google.golang.org/grpc/codes"

	"github.com/helios57/schulkern/backend/internal/domain/meals"
	mealsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/meals/v1"
)

// The one-time import of the subscriptions (slice 3A.7; UJ-03.S14, E13).

const importHeader = "external_id;meals_per_week;period;discount_percent;discount_reason;site\n"

func (l *lunch) importer() meals.MealImportService { return meals.MealImportService{Service: l.svc} }

func (l *lunch) dryRun(csv string) *mealsv1.MealImportRun {
	l.t.Helper()
	out, err := l.importer().DryRunMealImport(l.as(karin), &mealsv1.DryRunMealImportRequest{Csv: []byte(csv)})
	if err != nil {
		l.t.Fatal(err)
	}
	return out.Run
}

// stepped is the person with a session that entered its second factor ago before now.
func (l *lunch) stepped(address string, ago time.Duration) context.Context {
	l.t.Helper()
	ctx := l.as(address)
	p, _ := session.PrincipalFrom(ctx)
	l.exec(`INSERT INTO auth_totp (user_id, secret, created_at, confirmed_at) VALUES ($1::uuid, 'x', $2, $2) ON CONFLICT DO NOTHING`, p.UserID, l.clock.Now())
	p.SessionID = l.one(`INSERT INTO auth_sessions (user_id, session_hash, session_expires_at, refresh_hash, refresh_expires_at, generation, method, created_at, last_seen_at, second_factor_at)
		VALUES ($1::uuid, uuidv7()::text::bytea, $2::timestamptz + interval '1 day', uuidv7()::text::bytea, $2::timestamptz + interval '1 day', 1, 'MAGIC_LINK', $2, $2, $3) RETURNING session_id::text`,
		p.UserID, l.clock.Now(), l.clock.Now().Add(-ago))
	return session.WithPrincipal(ctx, p)
}

func (l *lunch) apply(run, csv string) (*mealsv1.MealImportRun, error) {
	out, err := l.importer().ApplyMealImport(l.stepped(karin, time.Minute), &mealsv1.ApplyMealImportRequest{RunId: run, Csv: []byte(csv)})
	return out.GetRun(), err
}

func problems(r *mealsv1.MealImportRun) string {
	var out []string
	for _, i := range r.Issues {
		out = append(out, strings.Join([]string{string(rune('0' + i.Line)), i.Column, i.Code, i.Who, i.Detail}, ","))
	}
	return strings.Join(out, " / ")
}

// external is the external ID of a student.
func (l *lunch) external(first, last string) string {
	return l.one(`SELECT external_id FROM students WHERE first_name = $1 AND last_name = $2`, first, last)
}

// oldList is the file of the journey: Leo, Nora and Mael, and Mara with more meals than Lernwil serves.
func (l *lunch) oldList() string {
	l.sites()
	l.exec(`UPDATE meal_settings SET periods = ARRAY['YEAR', 'MONTH', 'QUARTER']`)
	return importHeader + l.external("Leo", "Keller") + ";2;MONTH;0;;Spielhausen\n" + l.external("Norah", "Keller") + ";3;YEAR;12;Familienrabatt;Spielhausen\n" +
		l.external("Mael", "Wyss") + ";1;QUARTER;0;;Lernwil\n" + l.external("Mara", "Egli") + ";4;YEAR;0;;Lernwil\n"
}

func TestImport_oncePerStudent(t *testing.T) {
	l := newLunch(t)
	csv := l.oldList()
	dry := l.dryRun(csv)
	if dry.Rows != 4 || dry.Added != 3 || dry.Present != 0 || dry.Errors != 1 || !dry.Committable || dry.Applied || dry.ByName != "Karin Tobler" {
		t.Fatalf("the dry run: %v", dry)
	}
	if got := problems(dry); got != "5,meals_per_week,too_many_meals,Mara Egli,3|Lernwil" {
		t.Errorf("the problem: %s", got)
	}
	if n := l.one(`SELECT count(*)::text FROM meal_subscriptions`); n != "0" {
		t.Errorf("a dry run wrote %s subscriptions", n)
	}
	run, err := l.apply(dry.Id, csv)
	if err != nil || !run.Applied || run.Added != 3 || len(run.NewRows) != 3 || len(run.Issues) != 1 {
		t.Fatalf("the commit: %v, %v", run, err)
	}
	if got := l.one(`SELECT string_agg(s.first_name || ' ' || m.weekdays || ' ' || m.period_kind || ' ' || m.menu || ' ' || m.discount_percent::float8 || ' ' || coalesce(m.discount_reason, '-') || ' ' ||
		m.first_day || ' ' || m.weekdays_unconfirmed, ' / ' ORDER BY s.first_name) FROM meal_subscriptions m JOIN students s USING (student_id)`); got !=
		"Leo 3 MONTH STANDARD 0 - 2026-11-03 true / Mael 1 QUARTER STANDARD 0 - 2026-11-03 true / Norah 11 YEAR STANDARD 12 Familienrabatt 2026-11-03 true" {
		t.Errorf("the subscriptions: %s", got)
	}
	// Billed from the day of the import on, and in the kitchen at once; nobody is told.
	if got := l.one(`SELECT min(service_from)::text || ' ' || count(*) FROM billable_lines`); got != "2026-11-03 5" {
		t.Errorf("the lines: %s", got)
	}
	lernwil := l.one(`SELECT site_id::text FROM sites WHERE name = 'Lernwil'`)
	if k, err := l.svc.GetKitchenDay(l.as(elena), &mealsv1.GetKitchenDayRequest{Day: day(2026, 11, 9), SiteId: lernwil}); err != nil || len(k.Guests) != 1 || k.Guests[0].Name != "Mael Wyss" {
		t.Errorf("the kitchen: %v, %v", k, err)
	}
	if n := l.one(`SELECT count(*)::text FROM notifications`); n != "0" {
		t.Errorf("%s notices", n)
	}
	// The same commit again answers with its report and changes nothing.
	if again, err := l.apply(dry.Id, csv); err != nil || again.Added != 3 || l.one(`SELECT count(*)::text FROM meal_subscriptions`) != "3" {
		t.Errorf("committed twice: %v, %v", again, err)
	}

	// The second file (E13): the three are there and stay; the unknown child and the unknown period are named.
	second := l.dryRun(csv + "S-9999;2;YEAR;0;;Lernwil\n" + l.external("Leo", "Keller") + ";2;WEEK;0;;Spielhausen\n")
	if second.Added != 0 || second.Present != 3 || second.Errors != 3 || second.Committable {
		t.Errorf("the second dry run: %v", second)
	}
	if got := problems(second); got != "2,,exists,Leo Keller, / 3,,exists,Norah Keller, / 4,,exists,Mael Wyss, / 5,meals_per_week,too_many_meals,Mara Egli,3|Lernwil / 6,external_id,student_unknown,S-9999,S-9999 / 7,period,period_unknown,Leo Keller,WEEK" {
		t.Errorf("the second file: %s", got)
	}
	_, err = l.apply(second.Id, csv)
	want(t, "nothing to commit", err, codes.FailedPrecondition, "not_committable")
}

func TestImport_everyProblemByLineAndColumn(t *testing.T) {
	l := newLunch(t)
	l.sites()
	l.exec(`UPDATE student_enrollments SET active_period = daterange(lower(active_period), '2026-10-01') WHERE student_id = (SELECT student_id FROM students WHERE first_name = 'Mara' AND last_name = 'Egli')`)
	leo, nora, mara := l.external("Leo", "Keller"), l.external("Norah", "Keller"), l.external("Mara", "Egli")
	for _, c := range []struct{ name, row, problem string }{
		{"no ID", ";2;YEAR;;;", "2,external_id,id_missing,,"},
		{"no number", leo + ";zwei;YEAR;;;", "2,meals_per_week,meals_invalid,Leo Keller,zwei"},
		{"six meals", leo + ";6;YEAR;;;", "2,meals_per_week,meals_invalid,Leo Keller,6"},
		{"a period the school does not offer", leo + ";2;QUARTER;;;", "2,period,period_not_offered,Leo Keller,QUARTER"},
		{"more than all", leo + ";2;YEAR;101;x;", "2,discount_percent,discount_invalid,Leo Keller,101"},
		{"a negative reduction", leo + ";2;YEAR;-5;x;", "2,discount_percent,discount_invalid,Leo Keller,-5"},
		{"no reason", leo + ";2;YEAR;12;;", "2,discount_reason,reason_missing,Leo Keller,"},
		{"a long reason", leo + ";2;YEAR;12;" + strings.Repeat("x", 501) + ";", "2,discount_reason,value_too_long,Leo Keller,"},
		{"an unknown site", leo + ";2;YEAR;;;Altdorf", "2,site,site_unknown,Leo Keller,Altdorf"},
		{"a child who left", mara + ";2;YEAR;;;", "2,external_id,student_left,Mara Egli," + mara},
		{"the same child twice", nora + ";2;YEAR;12,5 %;Rabatt;\n" + nora + ";1;YEAR;;;", "3,external_id,duplicate,Norah Keller," + nora},
		{"a row that is cut off", leo + ";2", "2,,columns," + leo + ","},
	} {
		if got := problems(l.dryRun(importHeader + c.row + "\n")); got != c.problem {
			t.Errorf("%s: %s, want %s", c.name, got, c.problem)
		}
	}
	if r := l.dryRun("external_id;period\nx;YEAR\n"); r.Errors != 1 || r.Issues[0].Code != "missing_column" || r.Committable {
		t.Errorf("a missing column: %v", r)
	}
	// Without a site the child eats where her class is, and a reduction may have decimals.
	r := l.dryRun("external_id,meals_per_week,period,discount_percent,discount_reason,extra\n" + leo + ",2,year,\"12,5 %\",Rabatt,x\n")
	if r.Added != 1 || r.NewRows[0].Site != "Spielhausen" || r.NewRows[0].Subscription.DiscountHundredths != 1250 || len(r.IgnoredColumns) != 1 {
		t.Errorf("the class's site: %v", r)
	}
}

func TestImport_inTheSummerAndWithoutAYear(t *testing.T) {
	l := newLunch(t)
	csv := importHeader + l.external("Leo", "Keller") + ";2;YEAR;;;\n"
	// After Christmas that period is over.
	l.clock.Set(at(2027, 1, 11, 8, 0))
	if got := problems(l.dryRun(strings.Replace(csv, "YEAR", "UNTIL_CHRISTMAS", 1))); got != "2,period,period_over,Leo Keller,UNTIL_CHRISTMAS" {
		t.Errorf("after Christmas: %s", got)
	}
	// In the summer without a next school year there is no day to start on.
	l.exec(`DELETE FROM academic_years WHERE lower(period) > '2027-07-15'`)
	l.clock.Set(at(2027, 7, 20, 8, 0))
	if r := l.dryRun(csv); r.Committable || problems(r) != "0,,period_over,," {
		t.Errorf("no school year: %v", r)
	}
}

func TestImport_refusals(t *testing.T) {
	l := newLunch(t)
	csv := l.oldList()
	ctx := l.as(karin)
	_, err := l.importer().DryRunMealImport(ctx, &mealsv1.DryRunMealImportRequest{})
	want(t, "no file", err, codes.InvalidArgument, "file")
	_, err = l.importer().DryRunMealImport(ctx, &mealsv1.DryRunMealImportRequest{Csv: make([]byte, 120<<10+1)})
	want(t, "a large file", err, codes.InvalidArgument, "too_large")
	_, err = l.apply("x", "")
	want(t, "no file to commit", err, codes.InvalidArgument, "file")
	_, err = l.apply("x", csv)
	want(t, "no such run", err, codes.NotFound, "run")
	_, err = l.apply(key(), csv)
	want(t, "an unknown run", err, codes.NotFound, "run")
	run := l.dryRun(csv)
	_, err = l.apply(run.Id, csv+"\n")
	want(t, "another file", err, codes.FailedPrecondition, "files_changed")
	_, err = l.importer().DryRunMealImport(t.Context(), &mealsv1.DryRunMealImportRequest{Csv: []byte(csv)})
	want(t, "nobody", err, codes.Unauthenticated, "no session")
	_, err = l.importer().ApplyMealImport(t.Context(), &mealsv1.ApplyMealImportRequest{Csv: []byte(csv)})
	want(t, "nobody commits", err, codes.Unauthenticated, "no session")
}

// Two commits of the same run, and a guardian who subscribes her child meanwhile: one subscription each, no error for the import.
func TestImport_atTheSameTime(t *testing.T) {
	l := newLunch(t)
	csv := l.oldList()
	run := l.dryRun(csv)
	guardian := l.as(mirjam)
	var wg sync.WaitGroup
	for range 2 {
		wg.Go(func() {
			if _, err := l.apply(run.Id, csv); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Go(func() {
		_, err := l.svc.SubscribeMeals(guardian, &mealsv1.SubscribeMealsRequest{IdempotencyKey: key(), StudentId: l.leo, Plan: tueThu(month, day(2026, 11, 3))})
		if err != nil {
			want(t, "the guardian came second", err, codes.FailedPrecondition, "already_subscribed")
		}
	})
	wg.Wait()
	if n := l.one(`SELECT count(*)::text || ' ' || count(DISTINCT student_id) FROM meal_subscriptions`); n != "3 3" {
		t.Errorf("subscriptions and children: %s", n)
	}
}

func TestConfirmWeekdays(t *testing.T) {
	l := newLunch(t)
	csv := l.oldList()
	if _, err := l.apply(l.dryRun(csv).Id, csv); err != nil {
		t.Fatal(err)
	}
	confirm := func(address, student, subscription string) (*mealsv1.StudentMeals, error) {
		out, err := l.svc.ConfirmWeekdays(l.as(address), &mealsv1.ConfirmWeekdaysRequest{IdempotencyKey: key(), StudentId: student, SubscriptionId: subscription})
		return out.GetStudent(), err
	}
	open := func() string {
		return l.one(`SELECT coalesce(string_agg(DISTINCT s.first_name, ', '), '-') FROM meal_subscriptions m JOIN students s USING (student_id) WHERE weekdays_unconfirmed`)
	}
	mael := l.student("Mael", "Wyss")
	sub := abo(l.get(thomas, mael), 0)
	if !sub.WeekdaysUnconfirmed {
		t.Fatal("Mael's weekdays are not open")
	}
	_, err := confirm(mirjam, mael, sub.SubscriptionId)
	want(t, "another family's child", err, codes.PermissionDenied, "student")
	_, err = confirm(reto, mael, key())
	want(t, "another subscription", err, codes.NotFound, "subscription")
	_, err = confirm(reto, mael, "x")
	want(t, "no ID", err, codes.InvalidArgument, "subscription_id")
	if s, err := confirm(reto, mael, sub.SubscriptionId); err != nil || abo(s, 0).WeekdaysUnconfirmed || open() != "Leo, Norah" {
		t.Errorf("Reto confirms: %v, %v, open %s", s, err, open())
	}

	// Mirjam changes Leo's weekdays, which answers the question; finance changing Nora's menu alone does not.
	leo := abo(l.get(mirjam, l.leo), 0)
	if _, err := l.change(mirjam, l.leo, leo.SubscriptionId, tueThu(month, day(2026, 11, 3))); err != nil {
		t.Fatal(err)
	}
	nora := l.get(thomas, l.student("Norah", "Keller"))
	keep := &mealsv1.MealPlan{Weekdays: abo(nora, 0).Weekdays, Menu: veg, Period: abo(nora, 0).Period, FirstDay: day(2026, 11, 3),
		DiscountHundredths: 1200, DiscountReason: "Familienrabatt"}
	if _, err := l.change(thomas, nora.StudentId, abo(nora, 0).SubscriptionId, keep); err != nil {
		t.Fatal(err)
	}
	if open() != "Norah" {
		t.Errorf("open afterwards: %s", open())
	}
	list, err := l.svc.ListMealSubscriptions(l.as(thomas), &mealsv1.ListMealSubscriptionsRequest{})
	if err != nil {
		t.Fatal(err)
	}
	n := 0
	for _, r := range list.Rows {
		if r.Subscription.WeekdaysUnconfirmed {
			n++
		}
	}
	if n != 1 {
		t.Errorf("%d open rows in the list", n)
	}
}

// The commit bills a whole school: it asks for a fresh second factor like the roster, and says when the file did something else than the dry
// run promised.
func TestImport_stepUpAndWhatChangedBetween(t *testing.T) {
	l := newLunch(t)
	csv := l.oldList()
	dry := l.dryRun(csv)
	apply := func(ctx context.Context) (*mealsv1.MealImportRun, error) {
		out, err := l.importer().ApplyMealImport(ctx, &mealsv1.ApplyMealImportRequest{RunId: dry.Id, Csv: []byte(csv)})
		return out.GetRun(), err
	}
	_, err := apply(l.stepped(karin, 11*time.Minute))
	want(t, "a second factor of 11 minutes ago", err, codes.FailedPrecondition, auth.StepUpRequired)
	p, _ := session.PrincipalFrom(l.as(karin))
	p.SessionID = key()
	_, err = apply(session.WithPrincipal(context.Background(), p))
	want(t, "a session that is gone", err, codes.Unauthenticated, "no session")
	if n := l.one(`SELECT count(*)::text FROM meal_subscriptions`); n != "0" {
		t.Fatalf("a refused commit wrote %s subscriptions", n)
	}
	// Leo is subscribed by hand between the dry run and the commit.
	l.subscribe(l.as(mirjam), l.leo, tueThu(month, day(2026, 11, 3)))
	run, err := apply(l.stepped(karin, time.Minute))
	if err != nil || run.Previewed != 3 || run.Added != 2 {
		t.Errorf("announced 3, added 2: %v, %v", run, err)
	}
}

package meals_test

import (
	"flag"
	"fmt"
	"math/rand/v2"
	"regexp"
	"strings"
	"testing"
	"time"

	"google.golang.org/protobuf/encoding/prototext"
	"google.golang.org/protobuf/proto"

	"github.com/helios57/schulkern/backend/internal/domain/meals"
	mealsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/meals/v1"
)

var plannedSequences = flag.Int("meals.sequences", 15, "how many random sequences TestPlanned_theSameWithAndWithoutAnAbsence plays")

// pair is the same lunch in two schools: in the first one the child is reported absent, in the second nobody ever did. Reto, whom a pickup restriction
// names and who pays, must not be able to tell them apart while the days are not over (REQ-CUST-SAFE-012): every answer, refusal, notice and event
// that reaches him is the same, letter for letter.
type pair struct {
	t     *testing.T
	in    [2]*school // absent, not absent
	rnd   *rand.Rand
	log   []string
	seen  map[string]int
	away  map[int]bool // November days on which he is reported absent now
	days  []int        // the November days it is about: on each of them the restriction holds, or it begins later
	names [2]map[string]string
	// sister: his other child is reported absent.
	sister bool
}

var anyID = regexp.MustCompile(`[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}`)

// plain writes an answer or a refusal without what differs between two databases: the IDs become their order of appearance.
func (p *pair) plain(world int, m proto.Message, err error) string {
	if err != nil {
		return "refused: " + err.Error()
	}
	raw, err := prototext.MarshalOptions{}.Marshal(m)
	if err != nil {
		p.t.Fatal(err)
	}
	return anyID.ReplaceAllStringFunc(strings.Join(strings.Fields(string(raw)), " "), func(id string) string {
		if _, known := p.names[world][id]; !known {
			p.names[world][id] = fmt.Sprintf("id%d", len(p.names[world]))
		}
		return p.names[world][id]
	})
}

// same runs a call in both schools and compares what comes back.
func (p *pair) same(what string, call func(s *school) (proto.Message, error)) {
	p.t.Helper()
	p.log = append(p.log, what)
	var got [2]string
	for i, s := range p.in {
		m, err := call(s)
		got[i] = p.plain(i, m, err)
	}
	if got[0] != got[1] {
		p.t.Fatalf("%s\nwith the absence\n%s\nwithout it\n%s\nafter\n%s", what, got[0], got[1], strings.Join(p.log, "\n"))
	}
	kind, _, _ := strings.Cut(what, " ")
	if strings.HasPrefix(got[0], "refused") {
		kind += " refused"
	}
	p.seen[kind]++
}

func (p *pair) both(do func(s *school)) {
	for _, s := range p.in {
		do(s)
	}
}

// look compares everything that reaches him: his pages, his notices and how many live events he got.
func (p *pair) look(after string) {
	p.t.Helper()
	p.same("Page of the child after "+after, func(s *school) (proto.Message, error) {
		return s.svc.GetStudentMeals(s.as(reto), &mealsv1.GetStudentMealsRequest{StudentId: s.leo})
	})
	p.same("Page of the family after "+after, func(s *school) (proto.Message, error) {
		return s.svc.GetFamilyMeals(s.as(reto), &mealsv1.GetFamilyMealsRequest{})
	})
	var heard [2]string
	for i, s := range p.in {
		heard[i] = s.heard(reto) + " " + s.one(`SELECT coalesce(string_agg(kind || ' ' || encode(payload, 'hex'), ',' ORDER BY n.created_at, n.kind), '') FROM notifications n JOIN users u USING (user_id) WHERE u.email = $1`, reto)
	}
	if heard[0] != heard[1] {
		p.t.Fatalf("after %s he heard %q with the absence and %q without it\nafter\n%s", after, heard[0], heard[1], strings.Join(p.log, "\n"))
	}
}

// absent reports the child absent on the day, or expected again, only in the first school.
func (p *pair) absent(d int) string {
	halves := wholeDay
	if p.away[d] {
		halves = nothing
	}
	p.away[d] = !p.away[d]
	what := fmt.Sprintf("absent on %d: %v", d, p.away[d])
	p.log = append(p.log, what)
	p.in[0].report(p.in[0].leo, halves, day(2026, 11, d))
	p.seen["an absence"]++
	return what
}

// waives credits the meal of the day. What was cancelled by hand can be waived in the other school too; a waiver that rests on the absence cannot, and
// he must not see it.
func (p *pair) waives(d int) string {
	what := fmt.Sprintf("finance waives %d", d)
	p.log = append(p.log, what)
	if p.in[0].waive(p.in[0].as(thomas), day(2026, 11, d), "x") == nil {
		p.seen["a waiver"]++
		_ = p.in[1].waive(p.in[1].as(thomas), day(2026, 11, d), "x")
	}
	return what
}

func (p *pair) step() {
	d := p.days[p.rnd.IntN(len(p.days))]
	on := day(2026, 11, d)
	first := day(2026, 11, []int{10, 12, 13, 16, 17, 24}[p.rnd.IntN(6)])
	plan := &mealsv1.MealPlan{Weekdays: [][]int32{{2, 4}, {4}, {2, 4, 5}, {5}, {1, 3}}[p.rnd.IntN(5)], Menu: veg, Period: []mealsv1.MealPeriod{christmas, month}[p.rnd.IntN(2)], FirstDay: first}
	abo := func(s *school) string {
		if list := s.get(reto, s.leo).Subscriptions; len(list) > 0 {
			return list[len(list)-1].SubscriptionId
		}
		return key()
	}
	what := ""
	switch p.rnd.IntN(19) {
	case 0, 1, 2:
		what = fmt.Sprintf("Cancel %d", d)
		p.same(what, func(s *school) (proto.Message, error) {
			return s.svc.CancelMeal(s.as(reto), &mealsv1.CancelMealRequest{IdempotencyKey: key(), StudentId: s.leo, Day: on})
		})
	case 3, 4, 5:
		what = fmt.Sprintf("SignIn %d", d)
		p.same(what, func(s *school) (proto.Message, error) {
			return s.svc.AddMeal(s.as(reto), &mealsv1.AddMealRequest{IdempotencyKey: key(), StudentId: s.leo, Day: on, Menu: veg})
		})
	case 6:
		what = fmt.Sprintf("Quote %v", plan)
		p.same(what, func(s *school) (proto.Message, error) {
			return s.svc.QuoteMeals(s.as(reto), &mealsv1.QuoteMealsRequest{StudentId: s.leo, Plan: plan, SubscriptionId: abo(s)})
		})
	case 7:
		what = fmt.Sprintf("Change %v", plan)
		p.same(what, func(s *school) (proto.Message, error) {
			return s.svc.ChangeMeals(s.as(reto), &mealsv1.ChangeMealsRequest{IdempotencyKey: key(), StudentId: s.leo, SubscriptionId: abo(s), Plan: plan})
		})
	case 8:
		what = fmt.Sprintf("Subscribe %v", plan)
		p.same(what, func(s *school) (proto.Message, error) {
			return s.svc.SubscribeMeals(s.as(reto), &mealsv1.SubscribeMealsRequest{IdempotencyKey: key(), StudentId: s.leo, Plan: plan})
		})
	case 9:
		what = "End"
		p.same(what, func(s *school) (proto.Message, error) {
			req := &mealsv1.EndMealsRequest{IdempotencyKey: key(), StudentId: s.leo, WithdrawSubscriptionId: abo(s)}
			return s.svc.EndMeals(s.as(reto), req)
		})
	case 10:
		what = fmt.Sprintf("the other household cancels %d", d)
		p.log = append(p.log, what)
		p.both(func(s *school) { _ = s.cancel(s.as(sandra), s.leo, on) })
	case 11, 12, 13:
		what = p.absent(d)
	case 14:
		what = p.waives(d)
	case 15, 16:
		// Absent, credited, expected again: the office signs the child in, in the school in which it can. He hears nothing of any of it.
		if !p.away[d] {
			p.look(p.absent(d))
		}
		p.look(p.waives(d))
		p.look(p.absent(d))
		what = fmt.Sprintf("the office signs in for %d", d)
		if p.in[0].one(`SELECT count(*)::text FROM meal_day_overrides WHERE student_id = $1::uuid AND meal_date = $2::date AND absence_over`, p.in[0].leo, fmt.Sprintf("2026-11-%d", d)) == "0" {
			return // she had no lunch on that day, or somebody had cancelled it by hand
		}
		p.log = append(p.log, what)
		s := p.in[0]
		if _, err := s.svc.AddMeal(s.as(karin), &mealsv1.AddMealRequest{IdempotencyKey: key(), StudentId: s.leo, Day: on, Menu: veg}); err != nil {
			p.t.Fatalf("%s: %v\n%s", what, err, strings.Join(p.log, "\n"))
		}
		if m := s.meal(sandra, on); m == nil || m.State != mealsv1.MealDayState_MEAL_DAY_STATE_ON || m.Waived {
			p.t.Fatalf("%s: the other household reads %v\n%s", what, m, strings.Join(p.log, "\n"))
		}
		p.seen["the office signs in"]++
	case 17:
		// His other child, whom no restriction concerns, is absent in both schools: he reads it, and nothing of it changes what he reads of this one.
		halves := wholeDay
		if p.sister = !p.sister; !p.sister {
			halves = nothing
		}
		what = fmt.Sprintf("the other child is absent on %d: %v", d, p.sister)
		p.log = append(p.log, what)
		p.both(func(s *school) { s.report(s.other, halves, day(2026, 11, 12)) })
		for _, s := range p.in {
			if m := s.mealOf(reto, s.other, day(2026, 11, 12)); m == nil || (m.State != mealsv1.MealDayState_MEAL_DAY_STATE_ON) != p.sister {
				p.t.Fatalf("%s: he reads %v\n%s", what, m, strings.Join(p.log, "\n"))
			}
		}
		p.seen["the other child"]++
	case 18:
		what = "the lines leave with an export"
		p.log = append(p.log, what)
		p.both(func(s *school) {
			s.exec(`UPDATE billable_lines SET consumed_at = $1 WHERE consumed_at IS NULL`, s.clock.Now())
		})
	}
	p.look(what)
}

func TestPlanned_theSameWithAndWithoutAnAbsence(t *testing.T) {
	seen := map[string]int{}
	worlds := [2]*school{newSchool(t), newSchool(t)}
	for _, s := range worlds {
		s.leo = s.student("Mael", "Wyss")
		s.exec(`UPDATE meal_settings SET periods = periods || '{MONTH}'`)
		s.other = s.student("Leo", "Keller")
		s.exec(`INSERT INTO student_guardians (student_id, guardian_id, custody, academic_view, billing, pickup, consent_authority, info_only, valid_period)
			SELECT $1::uuid, g.guardian_id, true, true, true, true, true, false, '[2026-08-01,)' FROM guardians g JOIN users u USING (user_id) WHERE u.email = $2`, s.other, reto)
	}
	// The days with the last one excluded: open, from a day within the sequence on, and to a day within it, which is the last day of the restriction.
	periods := []struct {
		period string
		days   []int
	}{{"[2026-11-02,)", []int{12, 13, 17}}, {"[2026-11-12,)", []int{12, 13, 17}}, {"[2026-11-30,)", []int{12, 13, 17}}, {"[2026-11-02,2026-11-13)", []int{12}}, {"[2026-11-12,2026-11-13)", []int{12}}}
	for n := range uint64(*plannedSequences) {
		span := periods[n/2%uint64(len(periods))]
		p := &pair{t: t, in: worlds, rnd: rand.New(rand.NewPCG(n, 12)), seen: seen, away: map[int]bool{}, days: span.days, names: [2]map[string]string{{}, {}}}
		p.log = append(p.log, fmt.Sprintf("sequence %d, restricted in %s", n, span.period))
		clear(worlds[0].away)
		clear(worlds[1].away)
		reduced := tueThu([]mealsv1.MealPeriod{christmas, month}[n%2], day(2026, 11, 3))
		reduced.DiscountHundredths, reduced.DiscountReason = int32(n%3)*1250, "x"
		if n%3 == 0 {
			reduced.DiscountReason = ""
		}
		p.both(func(s *school) {
			for _, table := range []string{"pickup_restrictions", "meal_day_overrides", "billable_lines", "meal_subscriptions", "processed_commands", "background_jobs"} {
				s.exec(`DELETE FROM ` + table)
			}
			s.exec(`INSERT INTO pickup_restrictions (student_id, guardian_id, reference, valid_period, recorded_at)
				SELECT $1::uuid, g.guardian_id, 'Entscheid', $3::text::daterange, '2026-11-02' FROM guardians g JOIN users u USING (user_id) WHERE u.email = $2`, s.leo, reto, span.period)
			s.clock.Set(at(2026, 11, 2, 10, 0))
			s.subscribe(s.as(karin), s.other, tueThu(christmas, day(2026, 11, 3)))
			if n%5 != 4 { // else he subscribes himself
				s.subscribe(s.as(karin), s.leo, reduced)
			}
			if n%2 == 0 {
				if _, err := s.svc.AddMeal(s.as(karin), &mealsv1.AddMealRequest{IdempotencyKey: key(), StudentId: s.leo, Day: day(2026, 11, 13), Menu: veg}); err != nil {
					t.Fatal(err)
				}
			}
			s.quiet()
		})
		// To the evening of Thursday: no day of an absence is over.
		for now := at(2026, 11, 9, 7, 0); now.Before(at(2026, 11, 12, 23, 0)); {
			p.step()
			next := now.Add([]time.Duration{time.Minute, time.Hour, 5 * time.Hour, 14 * time.Hour}[p.rnd.IntN(4)])
			if next.After(at(2026, 11, 12, 23, 59)) {
				break
			}
			if next.Day() != now.Day() {
				midnight := time.Date(next.Year(), next.Month(), next.Day(), 0, 5, 0, 0, next.Location())
				p.log = append(p.log, "the night to "+midnight.Format("Mon 02.01."))
				p.both(func(s *school) {
					s.clock.Set(midnight)
					s.settle()
				})
				p.look("the night")
			}
			now = next
			p.both(func(s *school) { s.clock.Set(now) })
			p.log = append(p.log, now.Format("Mon 02.01. 15:04"))
		}
	}
	for _, what := range []string{"an absence", "a waiver", "the office signs in", "the other child", "Cancel refused", "SignIn refused", "Quote refused", "Change refused", "Subscribe refused", "End refused"} {
		if seen[what] == 0 {
			t.Errorf("no sequence had: %s", what)
		}
	}
	t.Log(seen)
}

// A waiver of an absence that was withdrawn stands: the meal is credited, so no guardian signs the child in and believes that she eats. The office
// takes the credit back with the sign-in: she eats, and the meal is billed again (ADR-23).
func TestAbsence_waivedThenWithdrawn(t *testing.T) {
	s := newSchool(t)
	s.subscribe(s.as(mirjam), s.leo, tueThu(christmas, day(2026, 11, 3)))
	s.clock.Set(at(2026, 11, 9, 7, 0))
	thu := day(2026, 11, 12)
	s.report(s.leo, wholeDay, thu)
	if err := s.waive(s.as(thomas), thu, "x"); err != nil {
		t.Fatal(err)
	}
	s.report(s.leo, nothing, thu)
	if m := s.meal(mirjam, thu); m.State != off || !m.Waived || m.CanSignIn {
		t.Errorf("the family reads %v", m)
	}
	_, err := s.svc.AddMeal(s.as(mirjam), &mealsv1.AddMealRequest{IdempotencyKey: key(), StudentId: s.leo, Day: thu, Menu: veg})
	if err == nil || !strings.Contains(err.Error(), "already_waived") || s.count(thu) != 0 {
		t.Errorf("signed in: %v, %d eat", err, s.count(thu))
	}
	// Absent again: the way back is the absence.
	bill := s.get(thomas, s.leo).TotalRappen
	office := func() error {
		_, err := s.svc.AddMeal(s.as(karin), &mealsv1.AddMealRequest{IdempotencyKey: key(), StudentId: s.leo, Day: thu, Menu: veg})
		return err
	}
	s.report(s.leo, wholeDay, thu)
	if err := office(); err == nil || !strings.Contains(err.Error(), "already_waived") || s.meal(karin, thu).CanSignIn {
		t.Errorf("signed in while she is absent: %v", err)
	}
	s.report(s.leo, nothing, thu)
	s.quiet()
	if m := s.meal(karin, thu); !m.CanSignIn {
		t.Errorf("the office reads %v", m)
	}
	if err := office(); err != nil {
		t.Fatal(err)
	}
	after := s.get(thomas, s.leo).TotalRappen
	if m := s.meal(mirjam, thu); m.State != mealsv1.MealDayState_MEAL_DAY_STATE_ON || m.Waived || s.count(thu) != 1 || after <= bill || s.told(meals.KindAdded) == "" {
		t.Errorf("signed in by the office: %v, %d eat, billed %d and then %d, told %q", m, s.count(thu), bill, after, s.told(meals.KindAdded))
	}
	// And once more: a second waiver credits the same meal again.
	s.report(s.leo, wholeDay, thu)
	if err := s.waive(s.as(thomas), thu, "x"); err != nil || s.get(thomas, s.leo).TotalRappen != bill {
		t.Errorf("waived again: %v, billed %d, want %d", err, s.get(thomas, s.leo).TotalRappen, bill)
	}
}

// Finance credited the meal before the restriction was recorded, so the credit is on the bill already. Once it holds Reto reads the lunch and the bill as
// planned, also after the office has signed the child in again and taken the credit back; the other household reads both lines (REQ-CUST-SAFE-012).
func TestAbsence_aCreditFromBeforeTheRestriction(t *testing.T) {
	s := newSchool(t)
	s.leo = s.student("Mael", "Wyss")
	s.subscribe(s.as(karin), s.leo, tueThu(christmas, day(2026, 11, 3)))
	s.clock.Set(at(2026, 11, 9, 7, 0))
	s.exec(`INSERT INTO pickup_restrictions (student_id, guardian_id, reference, valid_period, recorded_at)
		SELECT $1::uuid, g.guardian_id, 'Entscheid', '[2026-11-09,)', '2026-11-09' FROM guardians g JOIN users u USING (user_id) WHERE u.email = $2`, s.leo, reto)
	planned, thu := s.view(reto), day(2026, 11, 12)
	s.exec(`UPDATE pickup_restrictions SET ended_at = '2026-11-09'`) // not recorded yet
	s.report(s.leo, wholeDay, thu)
	if err := s.waive(s.as(thomas), thu, "x"); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(s.view(reto), "waived:true") {
		t.Fatal("without a restriction he reads the credit")
	}
	s.exec(`UPDATE pickup_restrictions SET ended_at = NULL`)
	s.quiet()
	same := func(what string) {
		t.Helper()
		if got := s.view(reto); got != planned || s.heard(reto) != "0 0" {
			t.Errorf("%s: he heard %s and reads\n%s\nplanned was\n%s", what, s.heard(reto), got, planned)
		}
	}
	same("credited")
	s.report(s.leo, nothing, thu)
	same("expected again")
	if _, err := s.svc.AddMeal(s.as(karin), &mealsv1.AddMealRequest{IdempotencyKey: key(), StudentId: s.leo, Day: thu, Menu: veg}); err != nil {
		t.Fatal(err)
	}
	same("signed in by the office")
	if n := len(s.get(sandra, s.leo).Lines) - len(s.get(reto, s.leo).Lines); n != 2 {
		t.Errorf("the other household reads %d lines more, want the credit and what took it back", n)
	}
}

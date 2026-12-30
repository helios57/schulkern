package meals_test

import (
	"strings"
	"testing"

	"google.golang.org/grpc/codes"
	"google.golang.org/protobuf/proto"

	"github.com/helios57/schulkern/backend/internal/domain/meals"
	mealsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/meals/v1"
)

// The end of a subscription, and who reads what it costs (slice 3A.3; UJ-03.S15).

func (l *lunch) end(address, student string, y, m, d int) (*mealsv1.StudentMeals, error) {
	out, err := l.svc.EndMeals(l.as(address), &mealsv1.EndMealsRequest{IdempotencyKey: key(), StudentId: student, LastDay: day(y, m, d)})
	if err != nil {
		return nil, err
	}
	return out.Student, nil
}

// UJ-03.S15: a guardian ends with a month, staff on any day; the month that has begun costs what it costs.
func TestEnd(t *testing.T) {
	l := newLunch(t)
	l.sites()
	st := l.subscribe(l.as(mirjam), l.leo, tueThu(day(2026, 11, 3)))
	if len(st.EndDays) != 2 || !proto.Equal(st.EndDays[0], day(2026, 11, 30)) || !proto.Equal(st.EndDays[1], day(2026, 12, 31)) {
		t.Errorf("the ends to choose from: %v", st.EndDays)
	}
	_, err := l.end(mirjam, l.leo, 2026, 11, 19)
	want(t, "Mirjam inside the month", err, codes.FailedPrecondition, "not_month_end")
	_, err = l.end(reto, l.leo, 2026, 11, 30)
	want(t, "Reto", err, codes.PermissionDenied, "student")
	_, err = l.end(thomas, l.leo, 2026, 10, 30)
	want(t, "before it starts", err, codes.FailedPrecondition, "no_subscription")
	_, err = l.svc.EndMeals(l.as(thomas), &mealsv1.EndMealsRequest{IdempotencyKey: key(), StudentId: l.leo})
	want(t, "no day", err, codes.InvalidArgument, "last_day")
	_, err = l.svc.EndMeals(l.as(thomas), &mealsv1.EndMealsRequest{IdempotencyKey: key(), StudentId: l.leo, LastDay: day(2026, 11, 19), Message: strings.Repeat("x", 501)})
	want(t, "a long message", err, codes.InvalidArgument, "message")

	l.clock.Set(at(2026, 11, 18, 10, 0))
	if st, err = l.end(thomas, l.leo, 2026, 11, 19); err != nil {
		t.Fatal(err)
	}
	if st.TotalRappen != 7500 || len(st.Lines) != 1 || len(st.EndDays) != 0 || !proto.Equal(abo(st, 0).EndedOn, day(2026, 11, 19)) {
		t.Errorf("ended on the 19th: %v", st)
	}
	if l.count(day(2026, 11, 19)) != 1 || l.count(day(2026, 11, 24)) != 0 {
		t.Error("the kitchen does not follow the end")
	}
	if l.told(meals.KindEnded) != "Mirjam" || l.one(`SELECT after_value FROM admin_audit_log WHERE action = 'MEAL_SUBSCRIPTION_ENDED'`) != "2026-11-19" {
		t.Error("the end is not told or not audited")
	}
	_, err = l.end(thomas, l.leo, 2026, 11, 26)
	want(t, "a second, later end", err, codes.FailedPrecondition, "no_subscription")

	// Mirjam ends Leo's next subscription with a month herself: nobody is told, and January is not billed.
	l.subscribe(l.as(mirjam), l.leo, tueThu(day(2026, 12, 1)))
	if _, err := l.end(mirjam, l.leo, 2026, 12, 31); err != nil || l.told(meals.KindEnded) != "Mirjam" {
		t.Errorf("Mirjam ends with December: %v, told %q", err, l.told(meals.KindEnded))
	}
	l.goTo(2027, 1, 12)
	if got := l.billed(l.leo); got != "FLAT:2026-11 7500, FLAT:2026-12 7500" {
		t.Errorf("billed: %s", got)
	}
	if list, err := l.svc.ListMealStudents(l.as(thomas), nil); err != nil || len(list.Students) != 55 || list.Students[0].LastName != "Aebi" || list.Students[0].ClassName == "" {
		t.Errorf("the students: %v, %v", list.GetStudents(), err)
	}
}

// A guardian without the right billing keeps the lunch and learns nothing about what it costs: no line, no quote, no month taken back.
func TestAmounts_onlyForWhoPays(t *testing.T) {
	l := newLunch(t)
	l.subscribe(l.as(thomas), l.leo, tueThu(day(2026, 11, 3)))
	l.must(l.waive(l.as(thomas), day(2026, 11, 5), "Test"))
	quote := func() *mealsv1.QuoteMealsResponse {
		t.Helper()
		out, err := l.svc.QuoteMeals(l.as(mirjam), &mealsv1.QuoteMealsRequest{StudentId: l.leo, Plan: tueThu(day(2026, 11, 3))})
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	if s := l.get(mirjam, l.leo); !s.ShowsBilling || len(s.Lines) != 2 || s.Lines[0].CanWaive {
		t.Errorf("who pays: %v", s)
	}
	if q := quote(); q.FlatRappen != 7500 {
		t.Errorf("a quote for who pays: %v", q)
	}
	l.exec(`UPDATE student_guardians SET billing = false WHERE student_id = $1::uuid`, l.leo)
	if s := l.get(mirjam, l.leo); s.ShowsBilling || s.TotalRappen != 0 || len(s.Lines) != 0 {
		t.Errorf("who does not pay: %v", s)
	}
	if q := quote(); q.FlatRappen != 0 || q.FlatFrom != nil {
		t.Errorf("a quote for who does not pay: %v", q)
	}
}

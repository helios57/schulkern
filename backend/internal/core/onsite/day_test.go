package onsite_test

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/helios57/schulkern/backend/internal/core/onsite"
	"github.com/helios57/schulkern/backend/internal/core/presence"
	corev1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/core/v1"
)

// Who is where on a day (slice 7B.3, REQ-CUST-SAFE-013), asked with the fixtures: the 5./6. Klasse and the OS are at Lernwil, the others at Spielhausen.

func (s *site) twoSites() {
	s.t.Helper()
	s.exec(`UPDATE classes SET site_id = CASE WHEN name IN ('Basisstufe', '3./4. Klasse') THEN $2::uuid ELSE $1::uuid END`, s.lernwil, s.spielhausen)
}

func (s *site) student(name string) string {
	s.t.Helper()
	return s.text(`SELECT student_id::text FROM students WHERE first_name || ' ' || last_name = $1`, name)
}

type away []presence.Span

func (a away) Away(_ context.Context, _ presence.Querier, first, last time.Time, _ []string) (out []presence.Span, _ error) {
	for _, x := range a {
		if !x.Day.Before(first) && !x.Day.After(last) {
			out = append(out, x)
		}
	}
	return out, nil
}

type elsewhere []onsite.Elsewhere

func (e elsewhere) Elsewhere(context.Context, onsite.Querier, time.Time, []string) ([]onsite.Elsewhere, error) {
	return e, nil
}

type nowhere struct{}

func (nowhere) Elsewhere(context.Context, onsite.Querier, time.Time, []string) ([]onsite.Elsewhere, error) {
	return nil, errors.New("broken")
}

func date(m time.Month, d int) time.Time { return time.Date(2027, m, d, 0, 0, 0, 0, time.UTC) }

// timesOf are the times of a person of the day: "07:30-12:00 Lernwil/Primarschule".
func (s *site) timesOf(d onsite.Day, name string) string {
	s.t.Helper()
	i := slices.IndexFunc(d.People, func(x onsite.Somebody) bool { return x.First+" "+x.Last == name })
	if i < 0 {
		return ""
	}
	sites := map[string]string{s.lernwil: "Lernwil", s.spielhausen: "Spielhausen"}
	var out []string
	for _, x := range d.People[i].Stays {
		where := map[onsite.State]string{onsite.Here: sites[x.SiteID], onsite.Trip: "trip", onsite.Gone: "gone"}[x.State]
		out = append(out, x.From+"-"+x.Until+" "+where)
	}
	return strings.Join(out, ", ")
}

func TestDay(t *testing.T) {
	s := newSite(t)
	s.twoSites()
	ctx, tuesday := context.Background(), date(1, 12)
	office := s.as("Andrea Brunner")
	if _, err := s.svc.SaveStaffPlan(office, &corev1.SaveStaffPlanRequest{IdempotencyKey: key(), PersonId: s.user("Petra Lang"), From: on(1, 11), Slots: slots(s.lernwil, s.primary, "2 am pm")}); err != nil {
		t.Fatal(err)
	}
	p := &presence.Hooks{}
	p.AddSource(away{{StudentID: s.student("Julia Widmer"), Day: tuesday, Halves: presence.Whole, Why: presence.Absent},
		{StudentID: s.student("Marco Bieri"), Day: tuesday, Halves: presence.Whole, Why: presence.OutWithSchool}})
	h := onsite.NewHooks(p)
	h.AddPlaces(elsewhere{{StudentID: s.student("Leo Keller"), SiteID: s.lernwil, From: "13:30", Until: "15:00"}})
	d, err := h.On(ctx, s.pool, s.clock.Now(), tuesday)
	if err != nil {
		t.Fatal(err)
	}
	for name, want := range map[string]string{
		"Petra Lang":   "07:30-12:00 Lernwil, 13:30-16:00 Lernwil",
		"Julia Widmer": "07:30-16:00 gone", "Marco Bieri": "07:30-16:00 trip", "Emma Vogel": "07:30-16:00 Lernwil",
		"Leo Keller": "07:30-13:30 Spielhausen, 13:30-15:00 Lernwil, 15:00-16:00 Spielhausen", "Lukas Meier": "",
	} {
		if got := s.timesOf(d, name); got != want {
			t.Errorf("%s: %q, want %q", name, got, want)
		}
	}
	if !d.School || !d.Planned[s.lernwil] || d.Planned[s.spielhausen] || !d.Levels[s.lernwil][s.primary] || len(d.Levels[s.spielhausen]) == 0 {
		t.Errorf("the day: school %v, planned %v, levels %v", d.School, d.Planned, d.Levels)
	}
	if d.People[0].Kind != onsite.Grownup || d.People[len(d.People)-1].Kind != onsite.Child {
		t.Error("the adults do not stand first")
	}
	// Every site has everybody once, and no child stands on two lists.
	count := func(site string) int { return len(d.At(site, "14:00").Here) }
	if l, sp := count(s.lernwil), count(s.spielhausen); l+sp != 1+55-2 {
		t.Errorf("%d and %d people are there at 14:00", l, sp)
	}

	// By the weeks alone nobody is absent, and a holiday is a day like the others.
	usual, err := h.Usual(ctx, s.pool, tuesday)
	if err != nil || s.timesOf(usual, "Julia Widmer") != "07:30-12:00 Lernwil, 12:00-13:30 Lernwil, 13:30-16:00 Lernwil" {
		t.Errorf("the usual day of Julia: %q, %v", s.timesOf(usual, "Julia Widmer"), err)
	}
	if _, err := s.svc.SaveStaffDay(office, &corev1.SaveStaffDayRequest{IdempotencyKey: key(), PersonId: s.user("Ruth Ammann"), Day: on(2, 23), Part: am,
		What: &corev1.SaveStaffDayRequest_Place{Place: &corev1.StaffPlace{SiteId: s.spielhausen}}}); err != nil {
		t.Fatal(err)
	}
	holiday, err := h.On(ctx, s.pool, s.clock.Now(), date(2, 23))
	if err != nil || holiday.School || len(holiday.People) != 1 || s.timesOf(holiday, "Ruth Ammann") != "07:30-12:00 Spielhausen" || !holiday.Planned[s.spielhausen] {
		t.Errorf("in the holidays: %+v, %v", holiday.People, err)
	}
	if usual, err := h.Usual(ctx, s.pool, date(2, 23)); err != nil || s.timesOf(usual, "Petra Lang") == "" || s.timesOf(usual, "Ruth Ammann") != "" || s.timesOf(usual, "Emma Vogel") == "" {
		t.Errorf("the usual day in the holidays: %d people, %v", len(usual.People), err)
	}

	// What cannot be read is an error, never a list without them.
	h.AddPlaces(nowhere{})
	if _, err := h.On(ctx, s.pool, s.clock.Now(), tuesday); err == nil {
		t.Error("a day without the places of a feature")
	}
	gone, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := h.On(gone, s.pool, s.clock.Now(), tuesday); err == nil {
		t.Error("a day without a database")
	}
}

// Who gives the numbers in place of somebody from whom a child is kept, and for which site she reads none (REQ-CUST-SAFE-012, UJ-09.E81).
func TestWhoCounts(t *testing.T) {
	s := newSite(t)
	s.twoSites()
	ctx, tuesday := context.Background(), date(1, 12)
	emma := s.student("Emma Vogel")
	for _, day := range []time.Time{tuesday, date(2, 23), date(8, 1), date(1, 4)} {
		sites, err := onsite.SitesOf(ctx, s.pool, []string{emma}, tuesday, day)
		if err != nil || fmt.Sprint(sites) != fmt.Sprint(map[string]bool{s.lernwil: true}) {
			t.Errorf("the sites on %v: %v, %v", day, sites, err)
		}
	}
	office := s.as("Andrea Brunner")
	for _, who := range []string{"Claudia Schmid", "Petra Lang"} {
		if _, err := s.svc.SaveStaffPlan(office, &corev1.SaveStaffPlanRequest{IdempotencyKey: key(), PersonId: s.user(who), From: on(1, 11), Slots: slots(s.lernwil, "", "2 pm")}); err != nil {
			t.Fatal(err)
		}
	}
	h := onsite.NewHooks(&presence.Hooks{})
	asks := func(site, at, reader string) string {
		t.Helper()
		d, err := h.On(ctx, s.pool, s.clock.Now(), tuesday)
		if err != nil {
			t.Fatal(err)
		}
		name, err := onsite.WhoCounts(ctx, s.pool, s.clock.Now(), d, site, at, s.user(reader))
		if err != nil {
			t.Fatal(err)
		}
		return name
	}
	if got := asks(s.lernwil, "14:00", "Claudia Schmid"); got != "Petra Lang" {
		t.Errorf("at Lernwil: %q", got)
	}
	if got := asks(s.spielhausen, "14:00", "Claudia Schmid"); got != "Karin Tobler" {
		t.Errorf("where nobody is planned: %q", got)
	}
	// Somebody a restriction names herself, also a later one, gives no numbers.
	s.exec(`INSERT INTO pickup_restrictions (student_id, user_id, person_name, reference, valid_period, recorded_at) VALUES ($1::uuid, $2::uuid, 'P. Lang', 'Entscheid', daterange('2027-03-01', NULL), $3)`,
		s.student("Leo Keller"), s.user("Petra Lang"), s.clock.Now())
	if got := asks(s.lernwil, "14:00", "Claudia Schmid"); got != "Karin Tobler" {
		t.Errorf("without the one a restriction names: %q", got)
	}
	s.exec(`UPDATE users SET status = 'LOCKED' WHERE roles & 256 <> 0`)
	if got := asks(s.lernwil, "14:00", "Claudia Schmid"); got != "" {
		t.Errorf("nobody is left: %q", got)
	}
	gone, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := onsite.WhoCounts(gone, s.pool, s.clock.Now(), onsite.Day{}, "", "14:00", emma); err == nil {
		t.Error("who counts without a database")
	}
	if _, err := onsite.SitesOf(gone, s.pool, []string{emma}, tuesday, tuesday); err == nil {
		t.Error("the sites without a database")
	}
}

type ticked map[string]onsite.Ticked

func (t ticked) CheckedIn(context.Context, pgx.Tx, time.Time) (map[string]onsite.Ticked, error) {
	return t, nil
}

func (t ticked) Missed(_ context.Context, _ pgx.Tx, first, _ time.Time, students []string) (map[string]map[time.Time]presence.Halves, error) {
	return map[string]map[time.Time]presence.Halves{students[0]: {first: presence.Whole}}, nil
}

// Without a feature that keeps the check-in nothing is known of it.
func TestCheckedIn(t *testing.T) {
	h := onsite.NewHooks(&presence.Hooks{})
	if got, err := h.CheckedIn(context.Background(), nil, time.Time{}); err != nil || len(got) != 0 {
		t.Errorf("without a check-in: %v, %v", got, err)
	}
	h.SetCheckIn(ticked{"leo": onsite.Arrived})
	if got, err := h.CheckedIn(context.Background(), nil, time.Time{}); err != nil || got["leo"] != onsite.Arrived {
		t.Errorf("%v, %v", got, err)
	}
	for want, h := range map[int]*onsite.Hooks{0: onsite.NewHooks(&presence.Hooks{}), 1: h} {
		if got, err := h.Missed(context.Background(), nil, time.Time{}, time.Time{}, []string{"leo"}); err != nil || len(got) != want {
			t.Errorf("missed: %v, %v", got, err)
		}
	}
}

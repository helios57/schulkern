package onsite_test

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/helios57/schulkern/backend/internal/core/onsite"
	"github.com/helios57/schulkern/backend/internal/core/presence"
	"github.com/helios57/schulkern/backend/internal/core/settings"
	corev1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/core/v1"
)

// Whom the check-in of a half-day asks for (REQ-CUST-SAFE-001): each child on one list alone, whoever is reported absent or away with the school beside the others,
// and somebody who comes later with the time.
func TestCalled(t *testing.T) {
	s := newSite(t)
	s.twoSites()
	ctx, tuesday := context.Background(), date(1, 12)
	if _, err := s.svc.SaveStaffPlan(s.as("Andrea Brunner"), &corev1.SaveStaffPlanRequest{IdempotencyKey: key(), PersonId: s.user("Petra Lang"), From: on(1, 11), Slots: slots(s.lernwil, s.primary, "2 am")}); err != nil {
		t.Fatal(err)
	}
	p := &presence.Hooks{}
	julia, marco, emma, leo := s.student("Julia Widmer"), s.student("Marco Bieri"), s.student("Emma Vogel"), s.student("Leo Keller")
	p.AddSource(away{{StudentID: julia, Day: tuesday, Halves: presence.Halves{Morning: true}, Why: presence.Absent}, {StudentID: marco, Day: tuesday, Halves: presence.Whole, Why: presence.OutWithSchool},
		{StudentID: emma, Day: tuesday, From: "07:30", Until: "10:00", Why: presence.Absent}})
	h := onsite.NewHooks(p)
	h.AddPlaces(elsewhere{{StudentID: leo, SiteID: s.lernwil, From: "07:30", Until: "11:00"}})
	d, err := h.On(ctx, s.pool, s.clock.Now(), tuesday)
	if err != nil {
		t.Fatal(err)
	}
	find := func(site string, part settings.Part, id string) (onsite.Called, bool) {
		list := d.Called(site, part)
		i := slices.IndexFunc(list, func(c onsite.Called) bool { return c.ID == id })
		if i < 0 {
			return onsite.Called{}, false
		}
		return list[i], true
	}
	if c, ok := find(s.lernwil, settings.Morning, julia); !ok || !c.Excused {
		t.Errorf("Julia in the morning: %+v", c)
	}
	if c, ok := find(s.lernwil, settings.Afternoon, julia); !ok || c.Excused {
		t.Errorf("Julia in the afternoon: %+v", c)
	}
	if c, ok := find(s.lernwil, settings.Morning, marco); !ok || !c.Trip {
		t.Errorf("Marco is away with the school: %+v", c)
	}
	if c, ok := find(s.lernwil, settings.Morning, emma); !ok || c.Why != onsite.Partly || c.From != "10:00" {
		t.Errorf("Emma comes later: %+v", c)
	}
	if _, here := find(s.spielhausen, settings.Morning, leo); here {
		t.Error("Leo stands on the list of his own site although he is elsewhere for most of the morning")
	}
	if _, there := find(s.lernwil, settings.Morning, leo); !there {
		t.Error("Leo is on no list")
	}
	both := len(d.Called(s.lernwil, settings.Morning)) + len(d.Called(s.spielhausen, settings.Morning))
	if children := len(slices.DeleteFunc(slices.Clone(d.People), func(x onsite.Somebody) bool { return x.Kind != onsite.Child })); both != children {
		t.Errorf("%d rows for %d children", both, children)
	}

	// Whom the site awaits at a time.
	for _, x := range []struct {
		who, id string
		part    settings.Part
		clock   string
		want    onsite.Await
		at      string
		been    bool
	}{
		{"Julia, absent in the morning", julia, settings.Morning, "08:10", onsite.Excused, "", false},
		{"Julia in the afternoon", julia, settings.Afternoon, "13:40", onsite.Now, "13:30", true},
		{"Marco, away with the school", marco, settings.Morning, "08:10", onsite.Away, "", false},
		{"Emma before she comes", emma, settings.Morning, "08:10", onsite.Coming, "10:00", false},
		{"Emma since she should be here", emma, settings.Morning, "10:20", onsite.Now, "10:00", true},
		{"Emma, asked after the day", emma, settings.Morning, "24:00", onsite.Now, "10:00", true},
	} {
		c, _ := find(s.lernwil, x.part, x.id)
		if a, at, been := d.Awaits(c.Somebody, s.lernwil, x.part, x.clock); a != x.want || at != x.at || been != x.been {
			t.Errorf("%s: %v %q %t, want %v %q %t", x.who, a, at, been, x.want, x.at, x.been)
		}
	}
	if !d.Staffed(s.lernwil, s.primary) || d.Staffed(s.lernwil, "") || !d.Staffed(s.spielhausen, s.primary) {
		t.Error("the staff plan puts Petra at the primary level of Lernwil, and says nothing about Spielhausen")
	}

	// Who stays over noon: whoever eats at the school; of the others nothing says so. Marco is away with the school.
	if noon, err := h.OverNoon(ctx, s.pool, d); err != nil || len(noon) != 0 {
		t.Errorf("without a feature that knows it: %v, %v", noon, err)
	}
	p.SetLunch(func(context.Context, presence.Querier, time.Time, []string) (map[string]bool, error) {
		return map[string]bool{emma: true, marco: true}, nil
	})
	if noon, err := h.OverNoon(ctx, s.pool, d); err != nil || !noon[emma] || noon[marco] || noon[leo] {
		t.Errorf("who stays over noon: %v, %v", noon, err)
	}
	p.SetLunch(func(context.Context, presence.Querier, time.Time, []string) (map[string]bool, error) {
		return nil, context.Canceled
	})
	if _, err := h.OverNoon(ctx, s.pool, d); err == nil {
		t.Error("nobody says that the lunch cannot be read")
	}
	p.SetLunch(nil)

	// The team of the level: who is planned with it, the class teachers and the coaches; nobody of another site.
	team, err := onsite.TeamAt(ctx, s.pool, s.clock.Now(), d, s.lernwil, s.primary)
	if err != nil || !slices.Contains(team, s.user("Petra Lang")) || !slices.Contains(team, s.user("Daniel Ryser")) || slices.Contains(team, s.user("Lukas Meier")) || slices.Contains(team, s.user("Andrea Brunner")) {
		t.Errorf("the team: %v, %v", team, err)
	}
	// A coach whose only child there is kept from her by a pickup restriction is not in the team, so no notice tells her where the child is.
	s.exec(`UPDATE student_enrollments SET coach_user_id = $1::uuid WHERE student_id = $2::uuid`, s.user("Lukas Meier"), emma)
	in := func() bool {
		t.Helper()
		team, err := onsite.TeamAt(ctx, s.pool, s.clock.Now(), d, s.lernwil, s.primary)
		if err != nil || !slices.Contains(team, s.user("Daniel Ryser")) {
			t.Errorf("the team: %v, %v", team, err)
		}
		return slices.Contains(team, s.user("Lukas Meier"))
	}
	if !in() {
		t.Error("the coach of a child is not in the team")
	}
	s.exec(`INSERT INTO pickup_restrictions (student_id, user_id, person_name, reference, valid_period, recorded_at)
		VALUES ($1::uuid, $2::uuid, 'Lukas Meier', 'Entscheid', '[2027-01-01,)', $3)`, emma, s.user("Lukas Meier"), s.clock.Now())
	if in() {
		t.Error("whom a restriction keeps from the child is in the team")
	}
	// Open for her: the level where her week puts her, and the one of the class that she leads; coaching a child of another level is not enough.
	home, err := onsite.HomeLevels(ctx, s.pool, d, s.lernwil, s.user("Petra Lang"))
	if err != nil || len(home) != 2 || !home[s.primary] {
		t.Errorf("the levels of Petra: %v, %v", home, err)
	}
	if home, err = onsite.HomeLevels(ctx, s.pool, d, s.lernwil, s.user("Ruth Ammann")); err != nil || len(home) != 0 {
		t.Errorf("the levels of a coach: %v, %v", home, err)
	}
	gone, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := onsite.HomeLevels(gone, s.pool, d, s.lernwil, s.user("Petra Lang")); err == nil {
		t.Error("levels without a database")
	}
	if _, err := onsite.TeamAt(gone, s.pool, s.clock.Now(), d, s.lernwil, s.primary); err == nil {
		t.Error("a team without a database")
	}
}

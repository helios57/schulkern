package settings_test

import (
	"context"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/helios57/schulkern/backend/internal/core/settings"
	"github.com/helios57/schulkern/backend/internal/testfx"
)

// UJ-17.S87 UJ-17.E71 (REQ-CUST-ACAD-050): the travel times of the pairs of sites, written through the package as the RPC service does.

func TestCleanTravel(t *testing.T) {
	for name, list := range map[string][]settings.Travel{
		"the same site twice": {{A: "a", B: "a", Minutes: 5}},
		"below 0":             {{A: "a", B: "b", Minutes: -1}},
		"above the limit":     {{A: "a", B: "b", Minutes: settings.MaxTravelMinutes + 1}},
	} {
		if _, err := settings.CleanTravel(list); !invalidAs(err, "site_travel") {
			t.Errorf("%s: %v", name, err)
		}
	}
	if _, err := settings.CleanTravel([]settings.Travel{{A: "a", B: "b", Minutes: 5}, {A: "b", B: "a", Minutes: 6}}); !invalidAs(err, "site_travel_duplicate") {
		t.Errorf("a pair twice: %v", err)
	}
	if _, err := settings.CleanTravel(make([]settings.Travel, 201)); !invalidAs(err, "site_travel") {
		t.Errorf("too many: %v", err)
	}
	got, err := settings.CleanTravel([]settings.Travel{{A: "b", B: "a", Minutes: 5}, {A: "c", B: "d", Minutes: 0}})
	if err != nil || len(got) != 1 || got[0] != (settings.Travel{A: "a", B: "b", Minutes: 5}) {
		t.Errorf("the smaller ID first, 0 left out: %v %v", got, err)
	}
}

func TestSaveTravel_setChangeRemoveAndUnknown(t *testing.T) {
	ctx := context.Background()
	pool := testfx.NewPool(t)
	save := func(list ...settings.Travel) ([]settings.Change, error) {
		var changes []settings.Change
		err := in(t, pool, func(tx pgx.Tx) (err error) {
			changes, err = settings.SaveTravel(ctx, tx, list)
			return err
		})
		return changes, err
	}
	if err := in(t, pool, func(tx pgx.Tx) error {
		_, err := settings.SaveSites(ctx, tx, testfx.FixtureStart(), []settings.Site{{Name: "Nord"}, {Name: "Ost"}, {Name: "Süd"}}, nil, nil)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	s := read(t, pool).Sites
	a, b, c := s[0].ID, s[1].ID, s[2].ID

	changes, err := save(settings.Travel{A: b, B: a, Minutes: 40}, settings.Travel{A: a, B: c, Minutes: 15})
	if err != nil || len(changes) != 2 {
		t.Fatalf("set: %v %v", changes, err)
	}
	if got := read(t, pool).Travel; len(got) != 2 {
		t.Fatalf("read %v", got)
	}
	// The same list again changes nothing; a new time is one change; a pair left out goes.
	if changes, err = save(settings.Travel{A: a, B: b, Minutes: 40}, settings.Travel{A: a, B: c, Minutes: 15}); err != nil || len(changes) != 0 {
		t.Fatalf("unchanged: %v %v", changes, err)
	}
	if changes, err = save(settings.Travel{A: a, B: b, Minutes: 45}); err != nil || len(changes) != 2 ||
		changes[0].After != siteTravelJSON("Nord – Ost", "45") || changes[1].After != siteTravelJSON("Nord – Süd", "0") {
		t.Fatalf("changed and removed: %v %v", changes, err)
	}
	// A site that is not saved, and a bad value, are refused.
	if _, err = save(settings.Travel{A: a, B: "00000000-0000-7000-8000-000000000000", Minutes: 5}); !invalidAs(err, "site_unknown") {
		t.Fatalf("unknown site: %v", err)
	}
	if _, err = save(settings.Travel{A: a, B: a, Minutes: 5}); !invalidAs(err, "site_travel") {
		t.Fatalf("same site: %v", err)
	}
	// A pair goes with its site.
	if err := in(t, pool, func(tx pgx.Tx) error {
		_, err := settings.SaveSites(ctx, tx, testfx.FixtureStart(), []settings.Site{{ID: a, Name: "Nord"}, {ID: b, Name: "Ost"}}, nil, nil)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if got := read(t, pool).Travel; len(got) != 1 || got[0].Minutes != 45 {
		t.Fatalf("after the site went: %v", got)
	}
}

func siteTravelJSON(name, minutes string) string {
	return `{"name":"` + name + `","site":"` + minutes + `"}`
}

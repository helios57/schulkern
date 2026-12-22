package settingsrpc_test

import (
	"context"
	"testing"

	corev1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/core/v1"
	"github.com/helios57/schulkern/backend/internal/seed"
	"github.com/helios57/schulkern/backend/internal/testfx"
)

// UJ-17.E116 (Go), issue 364: a class changes its site in its own card without a new version of the settings, so *Standorte*
// sends the site each class had when it opened. Another admin's move is never overwritten; a class that is at the chosen site
// already (her own save whose answer was lost) is no collision.
func TestSaveSites_aClassMovedMeanwhile(t *testing.T) {
	s := newSite(t, "")
	ctx := s.as(seed.Karin.Persona)
	out, err := s.save(ctx, sites([]*corev1.Site{{Name: "Dorf"}, {Name: "Lernwil"}, {Name: "Spielhausen"}}, nil, nil))
	if err != nil {
		t.Fatal(err)
	}
	list := out.GetSettings().GetSites()
	opened, first, second := list[0].GetId(), list[1].GetId(), list[2].GetId()
	var class string
	read := func() (at string) {
		t.Helper()
		if err := s.pool.QueryRow(context.Background(), `SELECT class_id::text, site_id::text FROM classes WHERE name = 'Basisstufe'`).Scan(&class, &at); err != nil {
			t.Fatal(err)
		}
		return at
	}
	if at := read(); at != opened {
		t.Fatalf("the class starts at the first site, not %s", at)
	}
	move := func(from, to string) error {
		_, err := s.save(ctx, sites(list, []*corev1.SiteAssignment{{Id: class, SiteId: to, FromSiteId: from}}, nil))
		return err
	}
	// The class card of another admin: no new version.
	if _, err := s.pool.Exec(context.Background(), `UPDATE classes SET site_id = $2::uuid WHERE class_id = $1::uuid`, class, first); err != nil {
		t.Fatal(err)
	}
	if err := move(opened, second); !testfx.Stale(err) || read() != first {
		t.Fatalf("over the move of somebody else: %v", err)
	}
	if err := move(opened, first); err != nil {
		t.Fatalf("the class is there already: %v", err)
	}
	if err := move(first, second); err != nil || read() != second {
		t.Fatalf("with the new state: %v", err)
	}
	// Archived in the class card meanwhile: the class is not in the form any more, and it stays where it was.
	if _, err := s.pool.Exec(context.Background(), `UPDATE classes SET archived_at = $2 WHERE class_id = $1::uuid`, class, s.clock.Now()); err != nil {
		t.Fatal(err)
	}
	if err := move(second, first); !testfx.Stale(err) || read() != second {
		t.Fatalf("a class archived meanwhile: %v", err)
	}
}

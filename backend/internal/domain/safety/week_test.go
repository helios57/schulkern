package safety

import (
	"testing"
	"time"

	"github.com/helios57/schulkern/backend/internal/core/lists"
	"github.com/helios57/schulkern/backend/internal/core/onsite"
	"github.com/helios57/schulkern/backend/internal/core/settings"
	"github.com/helios57/schulkern/backend/internal/i18n"
)

// A child with a module at the other site has a mark on both papers, and counts on one of them, as on the lists (REQ-CUST-SAFE-014).
func TestSheet_countsNobodyTwice(t *testing.T) {
	t.Parallel()
	here := func(site, from, until string) onsite.Stay {
		return onsite.Stay{From: from, Until: until, State: onsite.Here, SiteID: site}
	}
	day := onsite.Day{Date: time.Date(2027, 1, 11, 0, 0, 0, 0, time.UTC), School: true, Times: settings.SchoolDay{Parts: settings.Parts{Noon: "12:00"}, Begins: "07:30", Ends: "16:00"}, People: []onsite.Somebody{
		{Kind: onsite.Grownup, ID: "p", First: "Petra", Last: "Lang", SiteID: "S", Stays: []onsite.Stay{here("S", "07:30", "12:00")}},
		{Kind: onsite.Child, ID: "l", First: "Leo", Last: "Keller", SiteID: "S", Stays: []onsite.Stay{here("S", "07:30", "10:00"), here("L", "10:00", "11:00"), here("S", "11:00", "12:00")}},
	}}
	for site, want := range map[string]struct {
		sum  [2]int
		mark mark
	}{"S": {[2]int{1, 1}, partly}, "L": {[2]int{0, 0}, partly}} {
		w := &sheet{look: lists.Look{Locale: i18n.DeCH}, site: place{ID: site}, days: []onsite.Day{day}}
		w.collect()
		if w.sums[0] != want.sum {
			t.Errorf("%s: %v children and adults, want %v", site, w.sums[0], want.sum)
		}
		found := false
		for _, g := range w.groups {
			for _, r := range g.rows {
				if r.name == "Leo K." {
					found = r.marks[0] == want.mark
				}
			}
		}
		if !found {
			t.Errorf("%s: no partly mark of Leo: %+v", site, w.groups)
		}
	}
}

package settingsrpc_test

import (
	"testing"

	"google.golang.org/grpc/codes"

	corev1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/core/v1"
	"github.com/helios57/schulkern/backend/internal/seed"
)

// UJ-17.S87 UJ-17.E71 (REQ-CUST-ACAD-050): the school admin sets the travel time of a pair of sites, saved whole with the sites; a pair
// set to 0 or left out goes; the pair is read in either order; one audit row per change and nobody is told; bad input is refused (the roles are the authz matrix and UJ-17.E71).
func TestSaveSites_travelTimes(t *testing.T) {
	s := newSite(t, "")
	ctx := s.as(seed.Karin.Persona)
	out, err := s.save(ctx, sites([]*corev1.Site{{Name: "Lernwil"}, {Name: "Spielhausen"}}, nil, nil))
	if err != nil || len(out.GetSettings().GetSiteTravel()) != 0 {
		t.Fatalf("two sites, no travel time: %v %v", out, err)
	}
	a, b := out.GetSettings().GetSites()[0].GetId(), out.GetSettings().GetSites()[1].GetId()
	withTravel := func(minutes int32, first, second string) *corev1.SaveSchoolSettingsRequest {
		req := sites(out.GetSettings().GetSites(), nil, nil)
		req.GetSites().Travel = []*corev1.SiteTravel{{SiteA: first, SiteB: second, Minutes: minutes}}
		return req
	}
	quiet := s.quiet()
	// Set, the second site first: the pair is one entry whatever the order.
	if out, err = s.save(ctx, withTravel(40, b, a)); err != nil {
		t.Fatal(err)
	}
	got := out.GetSettings().GetSiteTravel()
	if len(got) != 1 || got[0].GetMinutes() != 40 || min(got[0].GetSiteA(), got[0].GetSiteB()) != got[0].GetSiteA() {
		t.Fatalf("travel %v", got)
	}
	s.noNotices(quiet)
	rows := s.listAudit()
	if len(rows) != 3 || rows[2] != [3]string{"site_travel", `{"name":"Lernwil – Spielhausen","site":"0"}`, `{"name":"Lernwil – Spielhausen","site":"40"}`} {
		t.Fatalf("audit %v", rows)
	}
	// Changed, then removed by 0.
	if out, err = s.save(ctx, withTravel(25, a, b)); err != nil || out.GetSettings().GetSiteTravel()[0].GetMinutes() != 25 {
		t.Fatalf("changed: %v %v", out, err)
	}
	if out, err = s.save(ctx, withTravel(0, a, b)); err != nil || len(out.GetSettings().GetSiteTravel()) != 0 {
		t.Fatalf("zero removes: %v %v", out, err)
	}
	// A site that goes takes its pairs with it.
	if _, err = s.save(ctx, withTravel(30, a, b)); err != nil {
		t.Fatal(err)
	}
	if out, err = s.save(ctx, sites([]*corev1.Site{{Id: a, Name: "Lernwil"}}, nil, nil)); err != nil || len(out.GetSettings().GetSiteTravel()) != 0 {
		t.Fatalf("a site removed: %v %v", out, err)
	}
	// Refused: the same site twice, minutes out of range, a pair twice, an unknown site, an ID that is no UUID.
	for name, req := range map[string]*corev1.SaveSchoolSettingsRequest{
		"site_travel":           withTravel(10, a, a),
		"site_travel/range":     withTravel(601, a, b),
		"site_unknown":          withTravel(10, a, "00000000-0000-7000-8000-000000000000"),
		"site_unknown/not uuid": withTravel(10, a, "x"),
	} {
		if _, err := s.save(ctx, req); code(err) != codes.InvalidArgument {
			t.Errorf("%s: %v", name, err)
		}
	}
	dup := withTravel(10, a, b)
	dup.GetSites().Travel = append(dup.GetSites().Travel, &corev1.SiteTravel{SiteA: b, SiteB: a, Minutes: 20})
	if _, err := s.save(ctx, dup); code(err) != codes.InvalidArgument {
		t.Errorf("a pair twice: %v", err)
	}
}

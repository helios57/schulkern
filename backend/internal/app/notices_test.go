package app

import (
	"strings"
	"testing"

	"google.golang.org/grpc"

	"github.com/helios57/schulkern/backend/internal/clock/clocktest"
	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/blob"
	"github.com/helios57/schulkern/backend/internal/core/feature"
	"github.com/helios57/schulkern/backend/internal/core/jobs"
	"github.com/helios57/schulkern/backend/internal/core/notify"
	"github.com/helios57/schulkern/backend/internal/core/override"
	"github.com/helios57/schulkern/backend/internal/core/people"
	"github.com/helios57/schulkern/backend/internal/core/presence"
	"github.com/helios57/schulkern/backend/internal/core/settings"
	"github.com/helios57/schulkern/backend/internal/crypto"
	"github.com/helios57/schulkern/backend/internal/i18n"
	"github.com/helios57/schulkern/backend/internal/testfx"
)

// familyPages are the addresses that show a guardian her own child (or a student herself) when they name nobody.
var familyPages = []string{"/plan", "/half-days", "/meals/children", "/post/conferences/children"}

// toldToFamilies are the notices about no student that lead to a family's page: only students and guardians get them.
var toldToFamilies = map[string]string{
	"epochs.enrolment_open":     "the window of an epoch opens: the students and their guardians (plans, open.go)",
	"epochs.year_planning_open": "the planning of the year opens: the students and their guardians (catalog, year.go)",
}

type anyService struct{}

func (anyService) RegisterService(*grpc.ServiceDesc, any) {}

// UJ-11.E50 (Go): whichever package renders a notice, somebody who reads it as staff never finds her own child behind its link. Every
// kind of every feature is asked as a coach who is a mother too: about a student who is not hers, a link to a family's page names that
// student; and a kind that is about no student leads there only when nobody but families gets it.
func TestNotices_noStaffLinkOpensTheOwnChild(t *testing.T) {
	catalog := Catalog()
	var names []string
	for _, f := range catalog {
		names = append(names, f.Name)
	}
	blobs, err := blob.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = blobs.Close() }()
	reg, err := feature.New(catalog, names)
	if err != nil {
		t.Fatal(err)
	}
	notices := notify.NewRegistry()
	if err := reg.Start(feature.Deps{Pool: testfx.NewPool(t), Clock: clocktest.NewFakeClock(testfx.FixtureStart()), Log: quiet(), Notices: notices, Usages: &settings.Usages{}, People: &people.Hooks{}, Presence: &presence.Hooks{}, Overrides: override.NewRegistry(), FieldKeys: fieldKeys(t, crypto.NewKeySpec()), Blobs: blobs}, anyService{}, jobs.NewRunner(nil, nil, nil)); err != nil {
		t.Fatal(err)
	}
	family := func(link string) bool {
		path, _, _ := strings.Cut(link, "?")
		for _, page := range familyPages {
			if path == page || strings.HasPrefix(path, page+"/") {
				return !strings.Contains(link, "student=nora")
			}
		}
		return false
	}
	reader := authz.Subject{UserID: "a", Roles: authz.RoleTeacher | authz.RoleGuardian}
	about, used := 0, map[string]bool{}
	for kind, r := range notices.Kinds() {
		v := notify.View{Kind: kind, RelatedID: "x", Reader: reader}
		if r.AboutStudent {
			about++
			v.SubjectKind, v.SubjectID = notify.SubjectStudent, "nora"
			v.Student = &notify.Student{ID: "nora", FirstName: "Nora", LastName: "Keller", Sight: authz.StudentSight{Enrolled: true}}
		}
		link := r.Render(i18n.DeCH, v).Link
		switch {
		case !family(link):
		case !r.AboutStudent && toldToFamilies[kind] != "":
			used[kind] = true
		default:
			t.Errorf("%s leads somebody who reads it as staff to %s, her own child", kind, link)
		}
	}
	if about < 40 {
		t.Errorf("%d kinds about a student, fewer than there are", about)
	}
	for kind := range toldToFamilies {
		if !used[kind] {
			t.Errorf("%s needs no exception", kind)
		}
	}
}

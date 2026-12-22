package plans_test

import (
	"testing"

	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/notify"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/plans"
	"github.com/helios57/schulkern/backend/internal/i18n"
)

// UJ-11.E50 (Go): a notice about a coachee never opens the reader's own child: a coach who is a mother too opens the coachee's plan, the
// office the person page, and only the family the page /plan. That holds for every notice of the plans.
func TestStaffLinks_neverTheOwnChild(t *testing.T) {
	both := authz.RoleTeacher | authz.RoleGuardian
	seen := 0
	// The notices of an entry by staff, a move, the waitlist and the series (issue 434).
	named := map[string]bool{plans.KindStaffEnrolment: true, plans.KindMoved: true, plans.KindPromoted: true, plans.KindSeriesRemoved: true,
		plans.KindSeriesEpochRemoved: true, plans.KindSeriesAdded: true, plans.KindSeriesLoosened: true}
	for _, renderers := range []map[string]notify.Renderer{plans.DrawRenderers(), plans.CoachRenderers(), plans.DecisionRenderers(), plans.PlanRenderers(),
		plans.GridUnlockRenderers(), plans.GridRuleRenderers(), plans.ReminderRenderers(), plans.RequestRenderers(), plans.CoachReminderRenderers(), plans.RemarkRenderers()} {
		for kind, r := range plans.StaffLinks(renderers) {
			if !r.AboutStudent {
				continue
			}
			link := func(roles authz.Role, sight authz.StudentSight) string {
				return r.Render(i18n.DeCH, notify.View{Kind: kind, Reader: authz.Subject{UserID: "a", Roles: roles}, Student: &notify.Student{ID: "nora", Sight: sight}}).Link
			}
			if link(both, authz.StudentSight{Guardian: true}) != "/plan" {
				continue
			}
			seen++
			delete(named, kind)
			if got := link(both, authz.StudentSight{Enrolled: true}); got != "/coachees?student=nora" {
				t.Errorf("%s for a coach who is a mother: %s", kind, got)
			}
			if got := link(authz.RoleSecretary|authz.RoleGuardian, authz.StudentSight{Enrolled: true}); got == "/plan" {
				t.Errorf("%s for the office: %s", kind, got)
			}
			if got := link(authz.RoleStudentOS, authz.StudentSight{Own: true}); got != "/plan" {
				t.Errorf("%s for the student: %s", kind, got)
			}
		}
	}
	if len(named) > 0 {
		t.Errorf("not led to the coachee: %v", named)
	}
	if seen < 10 {
		t.Errorf("%d notices lead to the plan, fewer than there are", seen)
	}
}

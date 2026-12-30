package dates_test

import (
	"context"
	"testing"

	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/dates"
	"github.com/helios57/schulkern/backend/internal/core/people"
)

// REQ-CUST-ACAD-098: in the team of a child's level is who works at her site and level or coaches a child there; nobody by her office alone.
func TestTeamOf(t *testing.T) {
	s := newSite(t)
	ctx, today := context.Background(), s.clock.Now()
	s.exec(`INSERT INTO staff_places (user_id, site_id, level_id) VALUES ($1::uuid, $2::uuid, $3::uuid)`, s.user(petra), s.lernwil, s.os)
	here, _, err := people.WhoIsHere(ctx, s.pool, today)
	if err != nil {
		t.Fatal(err)
	}
	child := map[string]people.ListedStudent{}
	for _, x := range here {
		child[x.ID] = x.ListedStudent
	}
	leo, nora := child[s.student("Leo Keller")], child[s.student("Norah Keller")]
	type answer struct{ coach, team, class bool }
	for _, x := range []struct {
		who       string
		roles     authz.Role
		leo, nora answer
	}{
		{lukas, authz.RoleTeacher, answer{true, true, true}, answer{true, true, false}},
		{petra, authz.RoleTeacher, answer{}, answer{team: true, class: true}}, // class teacher of an OS class
		{petra, authz.RoleCareStaff, answer{}, answer{team: true}},
		{office, authz.RoleSecretary, answer{}, answer{}},
	} {
		team, err := dates.TeamOf(ctx, s.pool, today, s.user(x.who), x.roles, here)
		if err != nil {
			t.Fatal(err)
		}
		for _, c := range []struct {
			child people.ListedStudent
			want  answer
		}{{leo, x.leo}, {nora, x.nora}} {
			if got := (answer{team.IsCoach(c.child), team.Has(c.child), team.HasClass(c.child)}); got != c.want {
				t.Errorf("%s (%v) and %s: %+v, want %+v", x.who, x.roles, c.child.FirstName, got, c.want)
			}
		}
	}
}

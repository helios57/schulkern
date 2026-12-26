package dates

import (
	"context"
	"slices"
	"time"

	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/command"
	"github.com/helios57/schulkern/backend/internal/core/people"
)

// Team is the one answer to "is she in the team of the child's level": a teacher or somebody of the care who works at the child's site and level (WorksAt), or
// who coaches a child there herself. Whoever stands in for a coach is coach of those children alone, not in the team of their level. A feature asks it at every
// read and adds what its own rule needs; nobody of the office is in a team by her office.
type Team struct {
	user     string
	works    []Place
	coaches  []Place
	classes  []Place
	relation authz.Relations
}

// TeamOf reads it for a member of the staff; here are all children who are at the school (people.WhoIsHere).
func TeamOf(ctx context.Context, db command.Querier, today time.Time, userID string, roles authz.Role, here []people.Pupil) (Team, error) {
	t := Team{user: userID}
	if roles&(authz.RoleTeacher|authz.RoleCareStaff) == 0 {
		return t, nil
	}
	var err error
	if roles.Has(authz.RoleTeacher) {
		if t.relation, err = people.RelationsHere(ctx, db, here, today, userID); err != nil {
			return t, err
		}
		for _, x := range here {
			at := Place{Site: x.SiteID, Level: x.LevelID}
			if t.IsCoach(x.ListedStudent) && !slices.Contains(t.coaches, at) {
				t.coaches = append(t.coaches, at)
			}
			if t.relation.ClassMembers[x.ID] && !slices.Contains(t.classes, at) {
				t.classes = append(t.classes, at)
			}
		}
	}
	t.works, err = WorksAt(ctx, db, userID)
	return t, err
}

// ActsAsCoach reports whether she is the child's coach or stands in for the coach today.
func (t Team) ActsAsCoach(student string) bool { return t.relation.CoachOf(student) }

// IsCoach reports whether she is the child's coach herself.
func (t Team) IsCoach(x people.ListedStudent) bool { return t.ActsAsCoach(x.ID) && x.CoachID == t.user }

// Has reports whether she is in the team of the child's level at her site.
func (t Team) Has(x people.ListedStudent) bool {
	at := func(p Place) bool { return p.At(x.SiteID, x.LevelID) }
	return slices.ContainsFunc(t.works, at) || slices.Contains(t.coaches, Place{Site: x.SiteID, Level: x.LevelID})
}

// HasClass reports whether she is the class teacher of a class with children of the child's level at her site. That alone is no place in the team (Has): the week
// plans are read by whoever works or coaches there (REQ-CUST-ACAD-098), the notes of a conference by her too (REQ-CUST-COMM-028).
func (t Team) HasClass(x people.ListedStudent) bool {
	return slices.Contains(t.classes, Place{Site: x.SiteID, Level: x.LevelID})
}

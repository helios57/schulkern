package people

import (
	"context"
	"slices"
	"time"

	"github.com/helios57/schulkern/backend/internal/core/attending"
	"github.com/helios57/schulkern/backend/internal/core/authz"
)

// Pupil is a child who is at the school, with her class, level and coach of Day (attending.At).
type Pupil struct {
	ListedStudent
	Day time.Time
}

// ListedOn returns the children, each on her own day, by last name; a day without an enrolment is left out.
func ListedOn(ctx context.Context, db Querier, days map[string]time.Time) ([]ListedStudent, error) {
	ids, on := attending.Days(days)
	return listed(ctx, db, `unnest($1::uuid[], $2::date[]) AS d (id, day) JOIN students s ON s.student_id = d.id
		JOIN student_enrollments e ON e.student_id = s.student_id AND e.active_period @> d.day`, `d.day`, ids, on)
}

// WhoIsHere returns the children who are at the school, by last name, and those who have left it, by the ID (attending.At).
func WhoIsHere(ctx context.Context, db Querier, today time.Time) (here []Pupil, left map[string]attending.Left, err error) {
	days, left, err := attending.At(ctx, db, today)
	if err != nil {
		return nil, nil, err
	}
	list, err := ListedOn(ctx, db, days)
	if err != nil {
		return nil, nil, err
	}
	here = make([]Pupil, len(list))
	for i, x := range list {
		here[i] = Pupil{ListedStudent: x, Day: days[x.ID]}
	}
	return here, left, nil
}

// RelationsHere is CoachRelationsAt for the children who are at the school, each on her day.
func RelationsHere(ctx context.Context, db Querier, here []Pupil, today time.Time, userID string) (authz.Relations, error) {
	out, on := authz.Relations{Coachees: map[string]bool{}, ClassMembers: map[string]bool{}}, map[time.Time]authz.Relations{}
	for _, x := range here {
		r, asked := on[x.Day]
		if !asked {
			var err error
			if r, err = CoachRelationsAt(ctx, db, x.Day, today, userID); err != nil {
				return out, err
			}
			on[x.Day] = r
		}
		if r.Coachees[x.ID] {
			out.Coachees[x.ID] = true
		}
		if r.ClassMembers[x.ID] {
			out.ClassMembers[x.ID] = true
		}
	}
	return out, nil
}

// Hers are the children of here who may give the caller a place or a team, however they are hers: without those a pickup restriction keeps from her
// (REQ-CUST-SAFE-012). A read does not find them anyway; a command runs on the real tables, and what it allows for the other children of a place would tell
// where the child is.
func Hers(ctx context.Context, here []Pupil) []Pupil {
	kept := KeptBack(ctx)
	if len(kept) == 0 {
		return here
	}
	return slices.DeleteFunc(slices.Clone(here), func(x Pupil) bool { return slices.Contains(kept, x.ID) })
}

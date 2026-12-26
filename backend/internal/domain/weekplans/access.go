package weekplans

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/helios57/schulkern/backend/internal/core/attending"
	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/command"
	"github.com/helios57/schulkern/backend/internal/core/dates"
	"github.com/helios57/schulkern/backend/internal/core/people"
	"github.com/helios57/schulkern/backend/internal/core/session"
)

// sight is a child with what the caller may do with her week plans now.
type sight struct {
	people.ListedStudent
	// short is her name as a list shows it, unique among the children of her class (people.ShortNames), also where she stands alone.
	short string
	// paper is her name on paper, unique among all the children of the school: a paper lies beside those of other classes, and an old plan names the class of
	// its first day.
	paper string
	// levelOn: her level works with week plans. While it does not, her plans are read and not changed.
	levelOn bool
	// read opens the released plans.
	read bool
	// makes is making the plans: only whoever makes them knows of a draft.
	makes bool
	// coach is the coach herself or the school admin: she writes and hides the look back, and knows of a hidden one. Her deputy does not.
	coach bool
	// own is the child herself.
	own bool
	// gone is the last day of a child who has left; zero for one who is here.
	gone time.Time
}

// ticks reports whether the caller ticks off.
func (x sight) ticks() bool { return x.own || x.makes }

// reflects reports whether the caller writes the look back and knows of a hidden one.
func (x sight) reflects() bool { return x.own || x.coach }

// levelsOn are the levels that work with week plans.
func levelsOn(ctx context.Context, db people.Querier) (map[string]bool, error) {
	rows, err := db.Query(ctx, `SELECT level_id::text FROM week_plan_levels WHERE enabled`)
	if err != nil {
		return nil, fmt.Errorf("weekplans: reading the levels: %w", err)
	}
	ids, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return nil, fmt.Errorf("weekplans: reading the levels: %w", err)
	}
	out := map[string]bool{}
	for _, id := range ids {
		out[id] = true
	}
	return out, nil
}

// sights is the one answer to "whose week plans may she read now, and what may she do with them": every RPC asks here, in the transaction that answers. The
// children stand by last name, only those whose plans the caller may read; ids narrows them to these.
//
//   - Whoever is linked to the child as a guardian reads as one, whatever she is at the school (people.OwnChildren), and nobody whom a pickup restriction
//     of the child names reads anything, also when it begins later (REQ-CUST-SAFE-012).
//   - The school admin: every child, also one who has left. The coach of today and the coach's deputy of today make the plans of their coachees.
//   - The team: a teacher or the care staff who works at the child's site and level (dates.WorksAt), or coaches somebody there herself. Without either she reads none.
//   - The child herself, and her guardians with custody or the academic view, never one who is only informed; also after she has left.
func (s *Service) sights(ctx context.Context, db people.Querier, now time.Time, p session.Principal, ids ...string) ([]sight, error) {
	today := command.Today(now)
	on, err := levelsOn(ctx, db)
	if err != nil {
		return nil, err
	}
	here, left, err := people.WhoIsHere(ctx, db, today)
	if err != nil {
		return nil, err
	}
	everybody := make([]people.ListedStudent, len(here))
	for i, x := range here {
		everybody[i] = x.ListedStudent
	}
	short := people.ShortNames(everybody)
	list := make([]sight, 0, len(here))
	for _, x := range here {
		if len(ids) == 0 || slices.Contains(ids, x.ID) {
			list = append(list, sight{ListedStudent: x.ListedStudent, short: short[x.ID], levelOn: on[x.LevelID]})
		}
	}
	var gone []string
	for id := range left {
		if len(ids) == 0 || slices.Contains(ids, id) {
			gone = append(gone, id)
		}
	}
	former, err := names(ctx, db, gone, left)
	if err != nil {
		return nil, err
	}
	for _, x := range former {
		everybody = append(everybody, x.ListedStudent)
	}
	for i := range everybody {
		everybody[i].ClassID = ""
	}
	paper := people.ShortNames(everybody)
	for i := range list {
		list[i].paper = paper[list[i].ID]
	}
	own, err := people.OwnChildren(ctx, db, today, p.UserID)
	if err != nil {
		return nil, err
	}
	if err := s.staff(ctx, db, today, p, here, list, own); err != nil {
		return nil, err
	}
	for _, x := range former {
		if !slices.Contains(gone, x.ID) {
			continue
		}
		x.paper = paper[x.ID]
		x.read = p.Roles.Has(authz.RoleSchoolAdmin) && !own[x.ID]
		x.coach = x.read
		x.gone = left[x.ID].Last
		list = append(list, x)
	}
	if err := family(ctx, db, today, p, list); err != nil {
		return nil, err
	}
	return slices.DeleteFunc(list, func(x sight) bool { return !x.read }), nil
}

// names are all children who have left, by last name, and none when ids is empty: nothing but their names is asked about them. No two of them read the same.
func names(ctx context.Context, db people.Querier, ids []string, left map[string]attending.Left) ([]sight, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	rows, err := db.Query(ctx, `SELECT student_id::text, first_name, last_name FROM students WHERE student_id = ANY($1::uuid[]) ORDER BY lower(last_name), lower(first_name), student_id`, slices.Collect(maps.Keys(left)))
	if err != nil {
		return nil, fmt.Errorf("weekplans: reading who has left: %w", err)
	}
	out, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (x sight, err error) {
		return x, r.Scan(&x.ID, &x.FirstName, &x.LastName)
	})
	if err != nil {
		return nil, fmt.Errorf("weekplans: reading who has left: %w", err)
	}
	all := make([]people.ListedStudent, len(out))
	for i, x := range out {
		all[i] = x.ListedStudent
	}
	short := people.ShortNames(all)
	for i := range out {
		out[i].short = short[out[i].ID]
	}
	return out, nil
}

// place is a site with a level.
type place struct{ site, level string }

// staff sets what a member of the staff may do with each child who is at the school. here are all of them: a coach reads the others of the places where she
// coaches somebody herself.
func (s *Service) staff(ctx context.Context, db people.Querier, today time.Time, p session.Principal, here []people.Pupil, list []sight, own map[string]bool) error {
	admin := p.Roles.Has(authz.RoleSchoolAdmin)
	team := p.Roles&(authz.RoleTeacher|authz.RoleCareStaff) != 0
	if !admin && !team {
		return nil
	}
	rel := authz.Relations{}
	coaches := map[place]bool{}
	var works []dates.Place
	if p.Roles.Has(authz.RoleTeacher) {
		var err error
		if rel, err = people.RelationsHere(ctx, db, here, today, p.UserID); err != nil {
			return err
		}
		for _, x := range here {
			// Who stands in for a coach reads those she stands in for, not the others of their level.
			if rel.CoachOf(x.ID) && x.CoachID == p.UserID {
				coaches[place{x.SiteID, x.LevelID}] = true
			}
		}
	}
	if team {
		var err error
		if works, err = dates.WorksAt(ctx, db, p.UserID); err != nil {
			return err
		}
	}
	for i := range list {
		x := &list[i]
		if own[x.ID] {
			continue
		}
		x.makes = admin || rel.CoachOf(x.ID)
		x.coach = admin || x.makes && x.CoachID == p.UserID
		x.read = x.makes || coaches[place{x.SiteID, x.LevelID}] || slices.ContainsFunc(works, func(w dates.Place) bool { return w.At(x.SiteID, x.LevelID) })
	}
	return nil
}

// family lets the child read and tick off her own plans, and her guardians read them.
func family(ctx context.Context, db people.Querier, today time.Time, p session.Principal, list []sight) error {
	own, guarded, err := childrenOf(ctx, db, today, p)
	if err != nil {
		return err
	}
	for i := range list {
		x := &list[i]
		if own == x.ID && own != "" {
			x.read, x.own = true, true
		} else if guarded[x.ID] {
			x.read = true
		}
	}
	return nil
}

// childrenOf are the child whose account it is ("" for none) and the children whose guardian the person is with the right to read.
func childrenOf(ctx context.Context, db people.Querier, today time.Time, p session.Principal) (own string, guarded map[string]bool, err error) {
	guarded = map[string]bool{}
	if p.Roles.Has(authz.RoleStudentOS) {
		rows, err := db.Query(ctx, `SELECT student_id::text FROM students WHERE user_id = $1::uuid`, p.UserID)
		if err != nil {
			return "", nil, fmt.Errorf("weekplans: reading the child: %w", err)
		}
		ids, err := pgx.CollectRows(rows, pgx.RowTo[string])
		if err != nil {
			return "", nil, fmt.Errorf("weekplans: reading the child: %w", err)
		}
		if len(ids) > 0 {
			own = ids[0]
		}
	}
	if p.Roles.Has(authz.RoleGuardian) {
		rel, err := people.GuardianRelations(ctx, db, today, p.UserID)
		if err != nil {
			return "", nil, err
		}
		for id, g := range rel.Guardian {
			if rel.ActsFor(id) && !g.Restricted {
				guarded[id] = true
			}
		}
	}
	return own, guarded, nil
}

// one is sights for one child whose plans the caller may read; PERMISSION_DENIED "student" for any other, also for an unknown one.
func (s *Service) one(ctx context.Context, db people.Querier, now time.Time, p session.Principal, studentID string) (sight, error) {
	list, err := s.sights(ctx, db, now, p, studentID)
	if err != nil {
		return sight{}, err
	}
	if len(list) != 1 {
		return sight{}, errDenied
	}
	return list[0], nil
}

// Menu says who has the week plans in her menu (people.WeekPlans). It is asked with every start of the portal, so it asks no more than it needs.
type Menu struct{}

// Shows implements people.WeekPlans.
func (Menu) Shows(ctx context.Context, db people.Querier, now time.Time, userID string, roles authz.Role) (bool, error) {
	today := command.Today(now)
	if roles.Has(authz.RoleSchoolAdmin) {
		return true, nil // she switches the levels on there
	}
	on, err := levelsOn(ctx, db)
	if err != nil {
		return false, err
	}
	p := session.Principal{UserID: userID, Roles: roles}
	if len(on) > 0 && roles&(authz.RoleTeacher|authz.RoleCareStaff) != 0 {
		works, err := dates.WorksAt(ctx, db, userID)
		if err != nil {
			return false, err
		}
		if slices.ContainsFunc(works, func(w dates.Place) bool { return w.Gone == "" && (w.Level == "" || on[w.Level]) }) {
			return true, nil
		}
		if roles.Has(authz.RoleTeacher) {
			here, _, err := people.WhoIsHere(ctx, db, today)
			if err != nil {
				return false, err
			}
			rel, err := people.RelationsHere(ctx, db, here, today, userID)
			if err != nil {
				return false, err
			}
			if slices.ContainsFunc(here, func(x people.Pupil) bool { return on[x.LevelID] && rel.CoachOf(x.ID) }) {
				return true, nil
			}
		}
	}
	own, guarded, err := childrenOf(ctx, db, today, p)
	if err != nil {
		return false, err
	}
	if own != "" {
		guarded[own] = true
	}
	if len(guarded) == 0 {
		return false, nil
	}
	rows, err := db.Query(ctx, `
		SELECT EXISTS (SELECT 1 FROM week_plans WHERE student_id = ANY($1::uuid[]) AND released_at IS NOT NULL)
		    OR EXISTS (SELECT 1 FROM unnest($1::uuid[]) c JOIN week_plan_levels l ON l.enabled AND l.level_id = student_level_id(c, $2::date, $2::date))`, slices.Collect(maps.Keys(guarded)), command.ISO(today))
	if err != nil {
		return false, fmt.Errorf("weekplans: asking for the menu: %w", err)
	}
	return pgx.CollectOneRow(rows, pgx.RowTo[bool])
}

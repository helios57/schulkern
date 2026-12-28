package chores

import (
	"cmp"
	"context"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/command"
	"github.com/helios57/schulkern/backend/internal/core/lists"
	"github.com/helios57/schulkern/backend/internal/core/onsite"
	"github.com/helios57/schulkern/backend/internal/core/people"
	"github.com/helios57/schulkern/backend/internal/core/session"
	corev1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/core/v1"
)

// Whose list it is: a class or a level at a site, by the rules of the level (REQ-CUST-OPS-040).

type (
	period   = corev1.ChorePeriod
	checking = corev1.ChoreChecking
)

const (
	weeks    = corev1.ChorePeriod_CHORE_PERIOD_WEEKS
	epoch    = corev1.ChorePeriod_CHORE_PERIOD_EPOCH
	oneDay   = corev1.ChorePeriod_CHORE_PERIOD_DAY
	never    = corev1.ChoreChecking_CHORE_CHECKING_NONE
	weekly   = corev1.ChoreChecking_CHORE_CHECKING_WEEKLY
	daily    = corev1.ChoreChecking_CHORE_CHECKING_DAILY
	isDone   = corev1.ChoreState_CHORE_STATE_DONE
	isSkippd = corev1.ChoreState_CHORE_STATE_SKIPPED
)

var (
	periods   = map[string]period{"WEEKS": weeks, "EPOCH": epoch, "DAY": oneDay}
	checkings = map[string]checking{"NONE": never, "WEEKLY": weekly, "DAILY": daily}
)

func nameOf[T comparable](names map[string]T, value T) string {
	for name, v := range names {
		if v == value {
			return name
		}
	}
	return ""
}

// rule is what a level has set.
type rule struct {
	*corev1.ChoreRules
	// since is the first day on which a skipped chore brings anything; nil from the beginning.
	since *time.Time
}

// ruleSet are the rules by level; "" is a child without a level, who has the defaults.
type ruleSet map[string]rule

func (r ruleSet) of(level string) rule {
	if x, ok := r[level]; ok {
		return x
	}
	return rule{ChoreRules: &corev1.ChoreRules{LevelId: level, Period: weeks, Checking: weekly, Parents: true}}
}

// readRules reads the rules of every level, in the order of the grades.
func readRules(ctx context.Context, db command.Querier) (ruleSet, []*corev1.ChoreRules, error) {
	rows, err := db.Query(ctx, `
		SELECT l.level_id::text, l.name, coalesce(r.by_level, false), coalesce(r.period, 'WEEKS'), coalesce(r.checking, 'WEEKLY'), coalesce(r.parents, true),
		       coalesce(r.again, false), coalesce(r.row_version, 0), r.again_since
		FROM school_levels l LEFT JOIN chore_rules r USING (level_id) ORDER BY l.grade_from, l.level_id`)
	if err != nil {
		return nil, nil, err
	}
	set := ruleSet{}
	list, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (*corev1.ChoreRules, error) {
		x := rule{ChoreRules: &corev1.ChoreRules{}}
		var p, c string
		err := r.Scan(&x.LevelId, &x.LevelName, &x.ByLevel, &p, &c, &x.Parents, &x.Again, &x.Version, &x.since)
		x.Period, x.Checking = periods[p], checkings[c]
		set[x.LevelId] = x
		return x.ChoreRules, err
	})
	return set, list, err
}

// school is who is at the school today, with the rules of the levels.
type school struct {
	today time.Time
	here  []people.Pupil
	rules ruleSet
}

func readSchool(ctx context.Context, db command.Querier, now time.Time) (school, error) {
	s := school{today: command.Today(now)}
	var err error
	if s.here, _, err = people.WhoIsHere(ctx, db, s.today); err != nil {
		return s, err
	}
	s.rules, _, err = readRules(ctx, db)
	return s, err
}

// levels are the levels of the children by their IDs.
func (s school) levels() map[string]string {
	out := make(map[string]string, len(s.here))
	for _, x := range s.here {
		out[x.ID] = x.LevelID
	}
	return out
}

// ofClass are the rules of a class as a list, whose period and checking are one for all: those that most of its children have whose level keeps its chores by class. ok is false for a class whose
// children all belong to lists of their level.
func (s school) ofClass(id string) (rules *corev1.ChoreRules, ok bool) {
	count, all := map[string]int{}, 0
	for _, x := range s.here {
		if x.ClassID != id {
			continue
		}
		all++
		if !s.rules.of(x.LevelID).ByLevel {
			count[x.LevelID]++
		}
	}
	best, most := "", 0
	for level, n := range count {
		if n > most || n == most && level < best {
			best, most = level, n
		}
	}
	return s.rules.of(best).ChoreRules, most > 0 || all == 0
}

// group is a list of chores with the caller's rights.
type group struct {
	classID, className, teacher, yearID string
	site, level                         string
	rules                               *corev1.ChoreRules // of the list
	byLevel                             ruleSet
	levels                              map[string]string // of the children of the school
	from, to                            time.Time         // the school year, to exclusive
	edit                                bool
	members                             []people.Pupil
	// own are the children about whom the caller reads only as a guardian does.
	own    map[string]bool
	reader string
}

func (g group) name() string { return cmp.Or(g.className, g.rules.LevelName) }

// where is the condition for the chores of the list, on the table ch, with the arguments $1 to $4.
const where = `(ch.class_id = NULLIF($1, '')::uuid AND ch.academic_year_id = NULLIF($2, '')::uuid
	OR ch.level_id = NULLIF($3, '')::uuid AND ch.site_id IS NOT DISTINCT FROM NULLIF($4, '')::uuid)`

func (g group) args(more ...any) []any {
	return append([]any{g.classID, g.yearID, g.level, g.site}, more...)
}

func (g group) member(id string) bool {
	return slices.ContainsFunc(g.members, func(x people.Pupil) bool { return x.ID == id })
}

// of is the rule about one child: that of her level, also in a class in which most children have another one. Only for whoever has left it is the one of the list.
func (g group) of(student string) rule {
	if level, ok := g.levels[student]; ok {
		return g.byLevel.of(level)
	}
	return rule{ChoreRules: g.rules}
}

// makesUp reports whether a chore that the child skipped on a day brings anything.
func (g group) makesUp(student string, day time.Time) bool {
	r := g.of(student)
	return r.Again && (r.since == nil || !day.Before(*r.since))
}

// hidden reports whether the caller reads nothing about the child here: her own one, whose level shows the guardians nothing.
func (g group) hidden(student string) bool { return g.own[student] && !g.of(student).Parents }

// leftOut reports whether a child of the list is hidden from the caller, so what she reads is not the whole list.
func (g group) leftOut() bool {
	return slices.ContainsFunc(g.members, func(x people.Pupil) bool { return g.hidden(x.ID) })
}

// shown are the children of the list whom the caller reads about.
func (g group) shown() []people.Pupil {
	return slices.DeleteFunc(slices.Clone(g.members), func(x people.Pupil) bool { return g.hidden(x.ID) })
}

// decides refuses a change about an own child where the caller reads less than the team does.
func (g group) decides(student string) error {
	if g.own[student] && (g.rules.Checking == daily || !g.of(student).Parents) {
		return command.Denied("own_child")
	}
	return nil
}

// asked names a list in a request.
type asked struct{ class, site, level string }

func (a asked) clean() (asked, error) {
	for _, x := range []struct {
		field string
		value *string
	}{{"class_id", &a.class}, {"site_id", &a.site}, {"level_id", &a.level}} {
		if *x.value == "" {
			continue
		}
		if *x.value = command.Canonical(*x.value); *x.value == "" {
			return a, command.Invalid(x.field)
		}
	}
	if (a.class == "") == (a.level == "") {
		return a, command.Invalid("class_id")
	}
	return a, nil
}

// places are the levels at the sites in which the caller works: those of the children who are hers and those of her week in the staff plan.
func (s *Service) places(ctx context.Context, db command.Querier, now time.Time, here []people.Pupil, userID string) (func(site, level string) bool, error) {
	today := command.Today(now)
	taught, err := s.duty.Taught(ctx, db, today, userID)
	if err != nil {
		return nil, err
	}
	also := map[string]bool{}
	for id := range taught {
		also[id] = true
	}
	own, err := lists.Reader{Now: now, Duty: s.duty}.OwnPlaces(ctx, db, here, userID, also)
	if err != nil {
		return nil, err
	}
	planned, err := onsite.PlacesOf(ctx, db, today, userID)
	if err != nil {
		return nil, err
	}
	return func(site, level string) bool {
		return own[lists.Place{SiteID: site, LevelID: level}] || slices.ContainsFunc(planned, func(p onsite.PlannedAt) bool {
			return p.SiteID == site && (p.LevelID == "" || p.LevelID == level)
		})
	}, nil
}

// open reads a list and decides (PROFILES §3, ADR-27). A class: the school admin and the class teacher change it, the office, every teacher and care person
// read it. A level at a site: the school admin and its teachers change it, its team and the office read it. NOT_FOUND for none, PERMISSION_DENIED for
// anybody else.
func (s *Service) open(ctx context.Context, db command.Querier, now time.Time, p session.Principal, a asked, write bool) (group, error) {
	a, err := a.clean()
	if err != nil {
		return group{}, err
	}
	g := group{classID: a.class, site: a.site, level: a.level, reader: p.UserID}
	at, err := readSchool(ctx, db, now)
	if err != nil {
		return g, err
	}
	g.byLevel, g.levels = at.rules, at.levels()
	staff := p.Roles&(authz.RoleTeacher|authz.RoleCareStaff) != 0
	admin, office := p.Roles.Has(authz.RoleSchoolAdmin), p.Roles&authz.Office != 0
	read := office
	if a.class != "" {
		err = db.QueryRow(ctx, `
			SELECT c.name, coalesce(c.class_teacher_user_id::text, ''), y.academic_year_id::text, lower(y.period), upper(y.period)
			FROM classes c JOIN released_years y USING (academic_year_id)
			WHERE c.class_id = $1::uuid AND y.period @> $2::date`, a.class, command.ISO(at.today)).Scan(&g.className, &g.teacher, &g.yearID, &g.from, &g.to)
		if errors.Is(err, pgx.ErrNoRows) {
			return g, command.Missing("class")
		}
		if err != nil {
			return g, err
		}
		g.rules, _ = at.ofClass(a.class)
		g.edit = admin || p.Roles.Has(authz.RoleTeacher) && g.teacher == p.UserID
		read = read || staff
		for _, x := range at.here {
			if x.ClassID == a.class && !at.rules.of(x.LevelID).ByLevel {
				g.members = append(g.members, x)
			}
		}
	} else {
		g.rules = at.rules[a.level].ChoreRules
		for _, x := range at.here {
			if x.LevelID == a.level && x.SiteID == a.site {
				g.members = append(g.members, x)
			}
		}
		if g.rules == nil || !g.rules.ByLevel || len(people.Hers(ctx, g.members)) == 0 { // a level where only a child kept from the caller is, is none, as in a read
			return g, command.Missing("class")
		}
		if err := db.QueryRow(ctx, `SELECT lower(period), upper(period) FROM released_years WHERE upper(period) > $1::date ORDER BY period LIMIT 1`, command.ISO(at.today)).Scan(&g.from, &g.to); err != nil {
			return g, err
		}
		g.edit = admin
		if staff && !admin {
			at, err := s.places(ctx, db, now, at.here, p.UserID)
			if err != nil {
				return g, err
			}
			team := at(a.site, a.level)
			g.edit, read = team && p.Roles.Has(authz.RoleTeacher), read || team
		}
	}
	if !read && !g.edit || write && !g.edit {
		return g, command.Denied("class")
	}
	slices.SortStableFunc(g.members, func(a, b people.Pupil) int {
		return cmp.Or(strings.Compare(people.Sorted(a.LastName), people.Sorted(b.LastName)), strings.Compare(people.Sorted(a.FirstName), people.Sorted(b.FirstName)), strings.Compare(a.ID, b.ID))
	})
	g.own, err = people.OwnChildren(ctx, db, at.today, p.UserID)
	return g, err
}

// ListChoreClasses returns the lists whose chores the caller reads: the classes by name, then the levels.
func (s *Service) ListChoreClasses(ctx context.Context, _ *corev1.ListChoreClassesRequest) (*corev1.ListChoreClassesResponse, error) {
	p, err := command.Principal(ctx)
	if err != nil {
		return nil, err
	}
	out := &corev1.ListChoreClassesResponse{}
	return out, s.run.Read(ctx, "listing the lists", func(tx pgx.Tx, now time.Time) error {
		at, err := readSchool(ctx, tx, now)
		if err != nil {
			return err
		}
		scope, err := lists.Reader{Now: now, Duty: s.duty}.ScopeOf(ctx, tx, p.UserID, lists.ListChores)
		if err != nil {
			return err
		}
		out.Scope = &corev1.ListScope{SiteId: scope.SiteID, LevelId: scope.LevelID, Chosen: scope.Chosen}
		admin, office := p.Roles.Has(authz.RoleSchoolAdmin), p.Roles&authz.Office != 0
		staff := p.Roles&(authz.RoleTeacher|authz.RoleCareStaff) != 0
		if !office && !staff {
			return nil
		}
		sites, err := people.Sites(ctx, tx)
		if err != nil {
			return err
		}
		siteName := map[string]string{}
		for _, x := range sites {
			siteName[x.ID] = x.Name
		}
		rows, err := tx.Query(ctx, `
			SELECT c.class_id::text, c.name, coalesce(c.class_teacher_user_id = $1::uuid, false), coalesce(coalesce(c.site_id, (SELECT site_id FROM sites ORDER BY site_id LIMIT 1))::text, '')
			FROM classes c JOIN released_years y USING (academic_year_id)
			WHERE y.period @> $2::date AND c.archived_at IS NULL ORDER BY c.name`, p.UserID, command.ISO(at.today))
		if err != nil {
			return err
		}
		var id, name, site string
		var own bool
		if _, err := pgx.ForEachRow(rows, []any{&id, &name, &own, &site}, func() error {
			if rules, ok := at.ofClass(id); ok {
				out.Classes = append(out.Classes, &corev1.ChoreClass{ClassId: id, Name: name, SiteId: site, SiteName: siteName[site], Rules: rules, Own: own,
					Editable: admin || own && p.Roles.Has(authz.RoleTeacher)})
			}
			return nil
		}); err != nil {
			return err
		}
		team := func(string, string) bool { return false }
		if staff {
			if team, err = s.places(ctx, tx, now, at.here, p.UserID); err != nil {
				return err
			}
		}
		found := map[lists.Place]bool{}
		var levels []*corev1.ChoreClass
		for _, x := range at.here {
			at, rules := lists.PlaceOf(x.ListedStudent), at.rules.of(x.LevelID).ChoreRules
			if !rules.ByLevel || found[at] {
				continue
			}
			found[at] = true
			if own := team(at.SiteID, at.LevelID); own || office {
				levels = append(levels, &corev1.ChoreClass{SiteId: at.SiteID, SiteName: siteName[at.SiteID], Rules: rules, Own: own,
					Editable: admin || own && p.Roles.Has(authz.RoleTeacher)})
			}
		}
		slices.SortFunc(levels, func(a, b *corev1.ChoreClass) int {
			return cmp.Or(strings.Compare(a.SiteName, b.SiteName), strings.Compare(a.Rules.LevelName, b.Rules.LevelName), strings.Compare(a.Rules.LevelId, b.Rules.LevelId))
		})
		out.Classes = append(out.Classes, levels...)
		return nil
	})
}

// shortNames are the first names with as many letters of the last names as tell the children from each other: what hangs on a wall says no more. The whole last
// name stands there only where nothing shorter differs.
func shortNames(list []people.Pupil) map[string]string {
	first := func(x people.Pupil) string { return strings.ToLower(x.FirstName) }
	alike := map[string][]people.Pupil{}
	for _, x := range list {
		alike[first(x)] = append(alike[first(x)], x)
	}
	out := make(map[string]string, len(list))
	for _, x := range list {
		out[x.ID] = strings.TrimSpace(x.FirstName + " " + x.LastName)
		letters := []rune(x.LastName)
		for n := 1; n < max(len(letters), 2) && n <= len(letters); n++ {
			begin := string(letters[:n])
			if !slices.ContainsFunc(alike[first(x)], func(y people.Pupil) bool {
				return y.ID != x.ID && strings.HasPrefix(strings.ToLower(y.LastName), strings.ToLower(begin))
			}) {
				out[x.ID] = x.FirstName + " " + strings.TrimRight(begin, " -'’") + "."
				break
			}
		}
	}
	return out
}

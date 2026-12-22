// Package lists is the telephone list of the children with their contact persons and the class list with the coaches (REQ-CUST-GOV-049 to
// -052, slices 9B.5 and 9B.6; UJ-17.S120 to S127), and serves schulkern.core.v1.ContactListService. It keeps no contact data of its own: the
// guardians, their numbers and addresses are package people's, the emergency contacts package contacts'. Who sees which child, and what of her,
// is decided in one place (Children), which the page, the PDF and a child's page in the office all ask.
package lists

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/contacts"
	"github.com/helios57/schulkern/backend/internal/core/duty"
	"github.com/helios57/schulkern/backend/internal/core/notify"
	"github.com/helios57/schulkern/backend/internal/core/people"
	"github.com/helios57/schulkern/backend/internal/core/settings"
)

// Viewer is who reads a list.
type Viewer struct {
	UserID string
	Roles  authz.Role
}

// Person is somebody the school calls about a child.
type Person struct {
	ID       string
	Guardian bool
	// RoleID and Role are her role; Role alone is what the family wrote.
	RoleID, Role string
	// FirstName and LastName; an emergency contact has her whole name in FirstName.
	FirstName, LastName string
	Phones              []people.Phone
	Email               string
	NoCustody           bool
}

// Name is the whole name.
func (p Person) Name() string {
	if p.LastName == "" {
		return p.FirstName
	}
	return p.FirstName + " " + p.LastName
}

// Home is a household of a child: its address, the private numbers and the first names of the guardians with custody who live there.
type Home struct {
	Address   people.Address
	Phones    []string
	Guardians []string
}

// Child is a child of the telephone list as the viewer may see her.
type Child struct {
	people.ListedStudent
	Emails  []string
	Homes   []Home
	Persons []Person
	// NotTo are the names of those the school does not hand her over to; they are not among the persons.
	NotTo []string
	// Own: the viewer is a guardian of the child, or a pickup restriction keeps the child from her. She reads what a guardian reads.
	Own bool
}

// Settings are the settings of the lists.
type Settings struct {
	TeachersOwnSite bool
	Version         int64
}

// ReadSettings reads them; lock holds the row until the commit, so that one save comes after the other.
func ReadSettings(ctx context.Context, db people.Querier, lock bool) (Settings, error) {
	var s Settings
	sql := `SELECT teachers_own_site, row_version FROM contact_list_settings`
	if lock {
		sql += ` FOR UPDATE`
	}
	if err := db.QueryRow(ctx, sql).Scan(&s.TeachersOwnSite, &s.Version); err != nil {
		return s, fmt.Errorf("lists: reading the settings: %w", err)
	}
	return s, nil
}

// Reader reads the lists at an instant.
type Reader struct {
	Now  time.Time
	Duty *duty.Hooks
}

func (r Reader) today() time.Time { return duty.DayOf(r.Now) }

// students returns the children enrolled on the day that the viewer may see, and whether the school keeps her to her own sites. The office and,
// as the school has it from the start, every teacher see every child (head of the partner school, 2026-12-22). With the setting a teacher sees the
// children of the sites where she has a class or coachees or stands in for somebody; a teacher without any of them sees nobody.
func (r Reader) students(ctx context.Context, db people.Querier, day time.Time, v Viewer) (list []people.ListedStudent, ownSite bool, err error) {
	if !authz.Allow(authz.Subject{UserID: v.UserID, Roles: v.Roles}, authz.ActionContactLists) {
		return nil, false, nil
	}
	list, err = people.EnrolledStudents(ctx, db, day)
	if err != nil || v.Roles&authz.Office != 0 {
		return list, false, err
	}
	s, err := ReadSettings(ctx, db, false)
	if err != nil || !s.TeachersOwnSite {
		return list, false, err
	}
	sites, err := people.Sites(ctx, db)
	if err != nil || len(sites) < 2 {
		return list, false, err
	}
	// The sites of today's children, also when the list is of another school year.
	now, err := notify.EnrolledDay(ctx, db, r.today())
	if err != nil {
		return nil, false, err
	}
	mine, err := people.CoachRelationsAt(ctx, db, now, r.today(), v.UserID)
	if err != nil {
		return nil, false, err
	}
	stood, err := r.Duty.StandsInFor(ctx, db, r.Now, v.UserID)
	if err != nil {
		return nil, false, err
	}
	current := list
	if !now.Equal(day) {
		if current, err = people.EnrolledStudents(ctx, db, now); err != nil {
			return nil, false, err
		}
	}
	own := map[string]bool{}
	for _, st := range current {
		if mine.Coachees[st.ID] || mine.ClassMembers[st.ID] || slices.Contains(stood, st.ID) {
			own[st.SiteID] = true
		}
	}
	return slices.DeleteFunc(list, func(st people.ListedStudent) bool { return !own[st.SiteID] }), true, nil
}

// Phones is the telephone list the viewer reads: the children of the school today, in the summer those of the last day of the school year.
func (r Reader) Phones(ctx context.Context, db people.Querier, v Viewer) (list []Child, ownSite bool, err error) {
	day, err := notify.EnrolledDay(ctx, db, r.today())
	if err != nil {
		return nil, false, err
	}
	students, ownSite, err := r.students(ctx, db, day, v)
	if err != nil {
		return nil, false, err
	}
	list, err = r.children(ctx, db, v, students)
	return list, ownSite, err
}

// children adds to the students what the viewer may read of them today.
func (r Reader) children(ctx context.Context, db people.Querier, v Viewer, students []people.ListedStudent) ([]Child, error) {
	today := r.today()
	ids := make([]string, len(students))
	for i, s := range students {
		ids[i] = s.ID
	}
	own, err := people.OwnChildren(ctx, db, today, v.UserID)
	if err != nil {
		return nil, err
	}
	guardians, err := people.ListGuardians(ctx, db, today, ids)
	if err != nil {
		return nil, err
	}
	called, err := contacts.OfEach(ctx, db, today, ids)
	if err != nil {
		return nil, err
	}
	notTo, err := people.NotToEach(ctx, db, people.On(today), ids)
	if err != nil {
		return nil, err
	}
	out := make([]Child, len(students))
	for i, s := range students {
		if own[s.ID] {
			out[i] = ownChild(v, s, guardians[s.ID], called[s.ID])
		} else {
			out[i] = staffChild(s, guardians[s.ID], called[s.ID], notTo[s.ID])
		}
	}
	return out, nil
}

func guardianPerson(g people.ListedGuardian) Person {
	return Person{ID: g.GuardianID, Guardian: true, RoleID: g.RoleID, Role: g.Role, FirstName: g.FirstName, LastName: g.LastName, Phones: g.Contact.Phones,
		Email: g.Email, NoCustody: !g.Custody}
}

func contactPerson(c contacts.Contact) Person {
	p := Person{ID: c.ID, Guardian: c.Guardian, RoleID: c.RoleID, Role: c.Relationship, FirstName: c.Name, Email: c.Email}
	for i, n := range c.Phones {
		p.Phones = append(p.Phones, people.Phone{Kind: c.Kinds[i], Number: n})
	}
	return p
}

// staffChild is a child as the staff reads her: the parents first, those with custody in their own order (the one of the emergency contacts), then
// the others, then the emergency contacts in the parents' order. Whoever a pickup restriction names is left out of everything and named in NotTo.
func staffChild(s people.ListedStudent, guardians []people.ListedGuardian, called contacts.List, notTo []people.NotTo) Child {
	out := Child{ListedStudent: s}
	for _, n := range notTo {
		if !slices.Contains(out.NotTo, n.Name) {
			out.NotTo = append(out.NotTo, n.Name)
		}
	}
	for _, e := range []string{s.Email, s.AccountEmail} {
		if e != "" && !slices.Contains(out.Emails, e) {
			out.Emails = append(out.Emails, e)
		}
	}
	forbidden := func(guardianID, name string) bool {
		return slices.ContainsFunc(notTo, func(n people.NotTo) bool { return n.Is(guardianID, name) })
	}
	guardians = slices.DeleteFunc(slices.Clone(guardians), func(g people.ListedGuardian) bool { return forbidden(g.GuardianID, "") })
	var custodians, others []people.ListedGuardian
	for _, c := range called.Contacts {
		if i := slices.IndexFunc(guardians, func(g people.ListedGuardian) bool { return c.Guardian && g.GuardianID == c.ID }); i >= 0 {
			custodians = append(custodians, guardians[i])
		}
	}
	for _, g := range guardians {
		if !slices.ContainsFunc(custodians, func(c people.ListedGuardian) bool { return c.GuardianID == g.GuardianID }) {
			others = append(others, g)
		}
	}
	for _, g := range slices.Concat(custodians, others) {
		out.Persons = append(out.Persons, guardianPerson(g))
	}
	for _, c := range called.Contacts {
		if !c.Guardian && !forbidden("", c.Name) {
			out.Persons = append(out.Persons, contactPerson(c))
		}
	}
	out.Homes = homes(custodians)
	return out
}

// homes groups the guardians by household; one without an address has a home of her own, which counts only when she has a private number.
func homes(guardians []people.ListedGuardian) []Home {
	var out []Home
	at := map[string]int{}
	for _, g := range guardians {
		var private []string
		for _, p := range g.Contact.Phones {
			if p.Kind == people.PhonePrivate {
				private = append(private, p.Number)
			}
		}
		if g.HouseholdID == "" && len(private) == 0 {
			continue
		}
		where := g.HouseholdID
		if where == "" {
			where = g.GuardianID
		}
		i, ok := at[where]
		if !ok {
			i = len(out)
			at[where] = i
			out = append(out, Home{Address: g.Contact.Address})
		}
		out[i].Guardians = append(out[i].Guardians, g.FirstName)
		for _, n := range private {
			if !slices.Contains(out[i].Phones, n) {
				out[i].Phones = append(out[i].Phones, n)
			}
		}
	}
	return out
}

// ownChild is a child of the viewer's own as she reads her in her account as a guardian: her own entry with her own address, and with custody the
// people the school calls, whose list she keeps. She learns neither the other household's address nor whether a restriction exists, and the child's
// own number and addresses are left out, because her account as a guardian does not show them.
func ownChild(v Viewer, s people.ListedStudent, guardians []people.ListedGuardian, called contacts.List) Child {
	s.Mobile, s.Email, s.AccountEmail = "", "", ""
	out := Child{ListedStudent: s, Own: true}
	at := slices.IndexFunc(guardians, func(g people.ListedGuardian) bool { return g.UserID == v.UserID })
	if at < 0 {
		return out // a restriction names her, and she is not linked to the child any more
	}
	me := guardians[at]
	if !me.Custody {
		out.Persons = []Person{guardianPerson(me)}
		return out
	}
	out.Homes = homes([]people.ListedGuardian{me})
	for _, c := range called.Contacts {
		if c.ID == me.GuardianID {
			out.Persons = append(out.Persons, guardianPerson(me))
		} else {
			out.Persons = append(out.Persons, contactPerson(c))
		}
	}
	return out
}

// Scope is what somebody narrows the two lists to; "" is all.
type Scope struct {
	SiteID, LevelID string
	// Chosen: she chose it herself.
	Chosen bool
}

// ScopeOf returns her saved choice, else her own place (OwnPlace).
func (r Reader) ScopeOf(ctx context.Context, db people.Querier, userID string) (Scope, error) {
	var site, level *string
	err := db.QueryRow(ctx, `SELECT site_id::text, level_id::text FROM contact_list_scopes WHERE user_id = $1::uuid`, userID).Scan(&site, &level)
	if errors.Is(err, pgx.ErrNoRows) {
		return r.OwnPlace(ctx, db, userID)
	}
	if err != nil {
		return Scope{}, fmt.Errorf("lists: reading the choice: %w", err)
	}
	return Scope{SiteID: deref(site), LevelID: deref(level), Chosen: true}, nil
}

// OwnPlace is the site and the level that follow from the children she is responsible for: those of the class she is class teacher of, and without
// a class those she coaches. When they differ in the site or the level, all stands for that one, as for whoever has none.
func (r Reader) OwnPlace(ctx context.Context, db people.Querier, userID string) (Scope, error) {
	day, err := notify.EnrolledDay(ctx, db, r.today())
	if err != nil {
		return Scope{}, err
	}
	rows, err := db.Query(ctx, `
		WITH mine AS (
			SELECT coalesce(coalesce(c.site_id, (SELECT site_id FROM sites ORDER BY site_id LIMIT 1))::text, '') AS site,
			       coalesce(student_level_id(e.student_id, $2::date, $2::date)::text, '') AS level,
			       coalesce(c.class_teacher_user_id = $1::uuid, false) AS own_class
			FROM student_enrollments e JOIN classes c USING (class_id)
			WHERE e.active_period @> $2::date AND (c.class_teacher_user_id = $1::uuid OR e.coach_user_id = $1::uuid))
		SELECT DISTINCT site, level FROM mine WHERE own_class OR NOT EXISTS (SELECT 1 FROM mine WHERE own_class)`, userID, day.Format(time.DateOnly))
	if err != nil {
		return Scope{}, fmt.Errorf("lists: reading her children: %w", err)
	}
	var out Scope
	var s, l string
	first := true
	if _, err := pgx.ForEachRow(rows, []any{&s, &l}, func() error {
		if first {
			out.SiteID, out.LevelID, first = s, l, false
		}
		if s != out.SiteID {
			out.SiteID = ""
		}
		if l != out.LevelID {
			out.LevelID = ""
		}
		return nil
	}); err != nil {
		return Scope{}, fmt.Errorf("lists: reading her children: %w", err)
	}
	return out, nil
}

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

// places are the sites and the levels the children have: what the filter of a list offers.
func places(ctx context.Context, db people.Querier, students []people.ListedStudent) (sites []people.Ref, levels []settings.Level, err error) {
	has := map[string]bool{}
	for _, s := range students {
		has[s.SiteID], has[s.LevelID] = true, true
	}
	all, err := people.Sites(ctx, db)
	if err != nil {
		return nil, nil, err
	}
	known, err := settings.ReadLevels(ctx, db)
	if err != nil {
		return nil, nil, fmt.Errorf("lists: reading the levels: %w", err)
	}
	return slices.DeleteFunc(all, func(s people.Ref) bool { return !has[s.ID] }), slices.DeleteFunc(known, func(l settings.Level) bool { return !has[l.ID] }), nil
}

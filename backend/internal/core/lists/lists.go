// Package lists is the telephone list of the children with their contact persons, the class list with the coaches and the coach list (REQ-CUST-GOV-049 to
// -052, -065, slices 9B.5 to 9B.7; UJ-17.S120 to S129), and serves schulkern.core.v1.ContactListService. It keeps no contact data of its own: the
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

	"github.com/helios57/schulkern/backend/internal/core/attending"
	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/contacts"
	"github.com/helios57/schulkern/backend/internal/core/duty"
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
	// Pickup: the family wrote that this emergency contact may collect the child.
	Pickup bool
	// Forbidden: a pickup restriction names her today. Only the card of the office has such a person.
	Forbidden bool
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

// Seen are the children a viewer finds.
type Seen struct {
	List []people.ListedStudent
	// OwnSite: the school keeps her to her own sites. NoSite: she has none, so she finds nobody. Others: there are children, at other sites.
	OwnSite, NoSite, Others bool
}

// ofYear returns the children of the day of the year that the viewer may see.
func (r Reader) ofYear(ctx context.Context, db people.Querier, y Year, v Viewer, action authz.Action) (Seen, error) {
	if !authz.Allow(authz.Subject{UserID: v.UserID, Roles: v.Roles}, action) {
		return Seen{}, nil
	}
	if y.Prepared {
		return r.prepared(ctx, db, y, v, action)
	}
	list, err := people.EnrolledStudents(ctx, db, y.Day)
	if err != nil {
		return Seen{}, err
	}
	return r.seen(ctx, db, list, nil, v)
}

// Enrolled returns the children who are at the school (people.WhoIsHere) and whom the viewer finds on a list with the action.
func (r Reader) Enrolled(ctx context.Context, db people.Querier, v Viewer, action authz.Action) (Seen, error) {
	if !authz.Allow(authz.Subject{UserID: v.UserID, Roles: v.Roles}, action) {
		return Seen{}, nil
	}
	here, _, err := people.WhoIsHere(ctx, db, r.today())
	if err != nil {
		return Seen{}, err
	}
	list := make([]people.ListedStudent, len(here))
	for i, x := range here {
		list[i] = x.ListedStudent
	}
	return r.seen(ctx, db, list, here, v)
}

// seen narrows a list to what the viewer may see; here are the children who are at the school, nil when they are not read yet. The office and,
// as the school has it from the start, every teacher see every child (head of the partner school, 2026-12-22). With the setting a teacher sees the
// children of the sites where she has a class or coachees or stands in for somebody; a teacher without any of them sees nobody.
func (r Reader) seen(ctx context.Context, db people.Querier, list []people.ListedStudent, here []people.Pupil, v Viewer) (Seen, error) {
	// The setting is about teachers: the office sees every child, and so do the care staff on the list they have.
	if v.Roles&authz.Office != 0 || v.Roles&authz.RoleTeacher == 0 {
		return Seen{List: list}, nil
	}
	s, err := ReadSettings(ctx, db, false)
	if err != nil || !s.TeachersOwnSite {
		return Seen{List: list}, err
	}
	sites, err := people.Sites(ctx, db)
	if err != nil || len(sites) < 2 {
		return Seen{List: list}, err
	}
	// The sites of today's children, also when the list is of another school year.
	if here == nil {
		if here, _, err = people.WhoIsHere(ctx, db, r.today()); err != nil {
			return Seen{}, err
		}
	}
	places, err := r.OwnPlaces(ctx, db, here, v.UserID, nil)
	if err != nil {
		return Seen{}, err
	}
	own := map[string]bool{}
	for at := range places {
		own[at.SiteID] = true
	}
	all := len(list)
	list = slices.DeleteFunc(list, func(st people.ListedStudent) bool { return !own[st.SiteID] })
	return Seen{List: list, OwnSite: true, NoSite: len(own) == 0, Others: len(list) < all}, nil
}

// Place is a site with a level; a school without sites or levels has "" for it.
type Place struct{ SiteID, LevelID string }

// PlaceOf is where a child is at school.
func PlaceOf(x people.ListedStudent) Place { return Place{SiteID: x.SiteID, LevelID: x.LevelID} }

// OwnPlaces are the places of a teacher, each a site with its level, never the one without the other: those of the children who are at the school (here,
// people.WhoIsHere) whose class she has, whom she coaches, also as a deputy, for whom she stands in now, or who are among also, the children a feature knows
// to be hers. A teacher without any of them has none, and a child whom a pickup restriction keeps from her gives none (people.Hers). userID is the caller.
func (r Reader) OwnPlaces(ctx context.Context, db people.Querier, here []people.Pupil, userID string, also map[string]bool) (map[Place]bool, error) {
	mine, err := people.RelationsHere(ctx, db, here, r.today(), userID)
	if err != nil {
		return nil, err
	}
	stood, err := r.Duty.StandsInFor(ctx, db, r.Now, userID)
	if err != nil {
		return nil, err
	}
	out := map[Place]bool{}
	for _, x := range people.Hers(ctx, here) {
		if mine.Coachees[x.ID] || mine.ClassMembers[x.ID] || also[x.ID] || slices.Contains(stood, x.ID) {
			out[PlaceOf(x.ListedStudent)] = true
		}
	}
	return out, nil
}

// Phones is the telephone list the viewer reads: the children who are at the school (people.WhoIsHere).
func (r Reader) Phones(ctx context.Context, db people.Querier, v Viewer) ([]Child, Seen, error) {
	seen, err := r.Enrolled(ctx, db, v, authz.ActionContactLists)
	if err != nil {
		return nil, seen, err
	}
	list, err := r.children(ctx, db, v, seen.List, false)
	return list, seen, err
}

// One is a child as the viewer reads her on the telephone list. Whether the viewer may read her at all is for the caller to decide.
func (r Reader) One(ctx context.Context, db people.Querier, v Viewer, student people.ListedStudent) (Child, error) {
	list, err := r.children(ctx, db, v, []people.ListedStudent{student}, false)
	if err != nil {
		return Child{}, err
	}
	return list[0], nil
}

// children adds to the students what the viewer may read of them today. card is the card of the contact persons on a child's page in the office, where
// the roles are set: it names everybody who has or may get one, also whom a restriction names (Forbidden) and, on the page of her own child, the
// others, whose numbers and addresses she does not read; a list to call from leaves them out.
func (r Reader) children(ctx context.Context, db people.Querier, v Viewer, students []people.ListedStudent, card bool) ([]Child, error) {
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
	banned, err := people.RestrictedFor(ctx, db, people.Days{From: today}, v.UserID)
	if err != nil {
		return nil, err
	}
	out := make([]Child, len(students))
	for i, s := range students {
		if own[s.ID] {
			out[i] = ownChild(v, s, guardians[s.ID], called[s.ID], card && !banned[s.ID])
		} else {
			out[i] = staffChild(s, guardians[s.ID], called[s.ID], notTo[s.ID], card)
		}
	}
	return out, nil
}

func guardianPerson(g people.ListedGuardian) Person {
	return Person{ID: g.GuardianID, Guardian: true, RoleID: g.RoleID, Role: g.Role, FirstName: g.FirstName, LastName: g.LastName, Phones: g.Contact.Phones,
		Email: g.Email, NoCustody: !g.Custody}
}

func contactPerson(c contacts.Contact) Person {
	p := Person{ID: c.ID, Guardian: c.Guardian, RoleID: c.RoleID, Role: c.Relationship, FirstName: c.Name, Email: c.Email, Pickup: c.Pickup && !c.Guardian}
	for i, n := range c.Phones {
		p.Phones = append(p.Phones, people.Phone{Kind: c.Kinds[i], Number: n})
	}
	return p
}

// staffChild is a child as the staff reads her: the parents first, those with custody in their own order (the one of the emergency contacts), then
// the others, then the emergency contacts in the parents' order. Whoever a pickup restriction names is left out of everything and named in NotTo; on
// the card of the office she stands among the persons, marked.
func staffChild(s people.ListedStudent, guardians []people.ListedGuardian, called contacts.List, notTo []people.NotTo, card bool) Child {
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
	// Also a restriction that has only a name finds a guardian or a contact who is called so.
	forbidden := func(guardianID, name string) bool {
		return slices.ContainsFunc(notTo, func(n people.NotTo) bool { return n.Is(guardianID, name) })
	}
	add := func(p Person) {
		id := ""
		if p.Guardian {
			id = p.ID
		}
		if p.Forbidden = forbidden(id, p.Name()); card || !p.Forbidden {
			out.Persons = append(out.Persons, p)
		}
	}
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
		add(guardianPerson(g))
	}
	for _, c := range called.Contacts {
		if !c.Guardian {
			add(contactPerson(c))
		}
	}
	out.Homes = homes(slices.DeleteFunc(custodians, func(g people.ListedGuardian) bool { return forbidden(g.GuardianID, g.FirstName+" "+g.LastName) }))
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
// own number and addresses are left out, because her account as a guardian does not show them. Whoever is not linked to the child, but kept from her
// by a restriction, reads her name and her class. With names the others stand there too, with their name and role alone.
func ownChild(v Viewer, s people.ListedStudent, guardians []people.ListedGuardian, called contacts.List, names bool) Child {
	s.Mobile, s.Email, s.AccountEmail = "", "", ""
	out := Child{ListedStudent: s, Own: true}
	at := slices.IndexFunc(guardians, func(g people.ListedGuardian) bool { return g.UserID == v.UserID })
	if at < 0 {
		out.BirthDate = nil
		return out
	}
	me := guardians[at]
	if me.Custody {
		out.Homes = homes([]people.ListedGuardian{me})
		for _, c := range called.Contacts {
			if c.ID == me.GuardianID {
				out.Persons = append(out.Persons, guardianPerson(me))
			} else {
				out.Persons = append(out.Persons, contactPerson(c))
			}
		}
	} else {
		out.Persons = []Person{guardianPerson(me)}
	}
	if !names {
		return out
	}
	add := func(p Person) {
		if !slices.ContainsFunc(out.Persons, func(have Person) bool { return have.ID == p.ID }) {
			out.Persons = append(out.Persons, Person{ID: p.ID, Guardian: p.Guardian, RoleID: p.RoleID, Role: p.Role, FirstName: p.FirstName, LastName: p.LastName})
		}
	}
	for _, g := range guardians {
		add(guardianPerson(g))
	}
	for _, c := range called.Contacts {
		add(contactPerson(c))
	}
	return out
}

// The lists that keep a choice of the site and the level per person; the names stand in contact_list_scopes.
const (
	ListPhones  = "PHONES"
	ListClasses = "CLASSES"
	ListCoaches = "COACHES"
	// ListNumbers is the phone list of the parents, which the feature comm serves (slice 9B.8).
	ListNumbers = "NUMBERS"
	// ListEmergency is the emergency list, which the feature health serves (slice 9B.16).
	ListEmergency = "EMERGENCY"
	// ListDiagnoses is the list of the diagnoses, which the feature health serves (slice 9B.17).
	ListDiagnoses = "DIAGNOSES"
	// ListLunch is the lunch list, which the feature meals serves (slice 7B.7).
	ListLunch = "LUNCH"
	// ListAbsences is the week of the absences, which the feature absences serves (REQ-CUST-SAFE-017).
	ListAbsences = "ABSENCES"
	// ListDocuments is the list of the documents that are missing (core papers, slice 9B.47).
	ListDocuments = "DOCUMENTS"
	// ListOwn are the lists the team puts together itself (core childlists, slice 9B.21).
	ListOwn = "OWN"
	// ListChores are the chore lists (core chores).
	ListChores = "CHORES"
)

// ScopeLists says who may read each list and so keep a choice for it. A list that is new adds its line here and its value to ListKind
// (lists.proto).
var ScopeLists = map[string]authz.Action{
	ListPhones:  authz.ActionContactLists,
	ListClasses: authz.ActionContactLists,
	ListCoaches: authz.ActionCoachList,
	ListNumbers: authz.ActionPhoneSchool,

	ListEmergency: authz.ActionEmergencyList,
	ListDiagnoses: authz.ActionDiagnoses,
	ListLunch:     authz.ActionLunchList,
	ListAbsences:  authz.ActionAbsencesRead,
	ListDocuments: authz.ActionDocumentsWork,
	ListOwn:       authz.ActionChildLists,
	ListChores:    authz.ActionChoresTeam,
}

// Scope is what somebody narrows a list to; "" is all.
type Scope struct {
	SiteID, LevelID string
	// Chosen: she chose it herself.
	Chosen bool
}

// ScopeOf returns her saved choice for the list, else her own place (OwnPlace).
func (r Reader) ScopeOf(ctx context.Context, db people.Querier, userID, list string) (Scope, error) {
	var site, level *string
	err := db.QueryRow(ctx, `SELECT site_id::text, level_id::text FROM contact_list_scopes WHERE user_id = $1::uuid AND list = $2`, userID, list).Scan(&site, &level)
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
	here, _, err := attending.At(ctx, db, r.today())
	if err != nil {
		return Scope{}, err
	}
	students, days := attending.Days(here)
	rows, err := db.Query(ctx, `
		WITH mine AS (
			SELECT coalesce(coalesce(c.site_id, (SELECT site_id FROM sites ORDER BY site_id LIMIT 1))::text, '') AS site,
			       coalesce(student_level_id(e.student_id, d.day, d.day)::text, '') AS level,
			       coalesce(c.class_teacher_user_id = $1::uuid, false) AS own_class
			FROM unnest($2::uuid[], $3::date[]) AS d (student_id, day) JOIN student_enrollments e ON e.student_id = d.student_id AND e.active_period @> d.day
			JOIN classes c ON c.class_id = e.class_id
			WHERE (c.class_teacher_user_id = $1::uuid OR e.coach_user_id = $1::uuid) AND NOT pickup_restricted(e.student_id, $1::uuid, daterange($4::date, NULL)))
		SELECT DISTINCT site, level FROM mine WHERE own_class OR NOT EXISTS (SELECT 1 FROM mine WHERE own_class)`, userID, students, days, r.today().Format(time.DateOnly))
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

package lists_test

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"google.golang.org/grpc/codes"

	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/people"
	corev1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/core/v1"
	"github.com/helios57/schulkern/backend/internal/pdf"
)

// UJ-17.S122 (Go): the parents come first in their own order, then the emergency contacts in the parents' order, each with a role, the kind of
// every number and the address of every household with custody.
func TestPhoneList_contactPersons(t *testing.T) {
	s := newSchool(t)
	s.family()
	petra := s.as("Petra Lang")
	c := s.child(petra, s.mael)
	equal(t, "his contact persons", persons(c.Persons), []string{sandra, reto, verena, urs})
	equal(t, "his homes", homes(c), []string{"Bernstrasse|Thun|+41330004345|Sandra", "Hofmatt|Lernwil||Reto"})
	if c.Mobile != "+41790004370" || !slices.Equal(c.Emails, []string{"mael@example.ch"}) || c.ClassName != "3./4. Klasse" || c.SiteId != s.spielhausen ||
		c.LevelId != s.mittelstufe || c.BirthDate.GetYear() != 2016 || c.OwnChild || c.NotTo != nil {
		t.Errorf("Mael: %v", c)
	}
	// Parents in one household have one home with both names, and a private number of both stands once.
	s.exec(`UPDATE guardians SET household_id = (SELECT household_id FROM guardians WHERE guardian_id = $1::uuid) WHERE guardian_id = $2::uuid`, s.guardian("Sandra Wyss"), s.guardian("Reto Wyss"))
	s.exec(`INSERT INTO guardian_phones VALUES ($1::uuid, 'PRIVATE', '+41330004345')`, s.guardian("Reto Wyss"))
	equal(t, "one home", homes(s.child(petra, s.mael)), []string{"Bernstrasse|Thun|+41330004345|Sandra+Reto"})
	// Whoever has no custody stands after the parents with custody and says so; her address is not the child's. Without an address a private number
	// alone is a home.
	s.exec(`UPDATE student_guardians SET info_only = true WHERE student_id = $1::uuid AND guardian_id = $2::uuid`, s.mael, s.guardian("Sandra Wyss"))
	s.exec(`UPDATE guardians SET household_id = NULL WHERE guardian_id = $1::uuid`, s.guardian("Reto Wyss"))
	c = s.child(petra, s.mael)
	equal(t, "without custody", persons(c.Persons), []string{"Vater Reto Wyss | MOBILE +41790004341 | PRIVATE +41330004345 | WORK +41440004342 | reto@example.ch", sandra + " | ohne Sorgerecht", verena, urs})
	equal(t, "her address", homes(c), []string{"||+41330004345|Reto"})
	// The address of the account stands beside the one the office keeps, once.
	lara := s.child(petra, s.student("Lara Wenger"))
	s.exec(`UPDATE students SET email = 'lara.privat@example.ch' WHERE student_id = $1::uuid`, lara.StudentId)
	if both := s.child(petra, lara.StudentId); len(lara.Emails) != 1 || !slices.Equal(both.Emails, []string{"lara.privat@example.ch", lara.Emails[0]}) {
		t.Errorf("Lara: %v, then %v", lara.Emails, both.Emails)
	}
	if lara.Mobile != "" || lara.Homes != nil {
		t.Errorf("what nobody entered: %v", lara)
	}
}

// UJ-17.E120 (Go; REQ-CUST-SAFE-012): whom a restriction names on the day is not on the list, also as an emergency contact with her name; her name
// stands in the red note, and the other parent stays. On the other days she is on it.
//
// @UJ-17.E120
func TestPhoneList_restriction(t *testing.T) {
	for _, c := range []struct {
		name, period   string
		notTo, persons []string
		homes          int
	}{
		{"Reto Wyss", "[2027-01-11,2027-01-12)", []string{"Reto Wyss"}, []string{sandra, verena, urs}, 1},
		{"Reto Wyss", "[2027-01-01,)", []string{"Reto Wyss"}, []string{sandra, verena, urs}, 1},
		{"Reto Wyss", "[2027-01-12,)", nil, []string{sandra, reto, verena, urs}, 2},
		{"Reto Wyss", "[2027-01-01,2027-01-11)", nil, []string{sandra, reto, verena, urs}, 2},
		{"  verena   MUSTER ", "[2027-01-01,)", []string{"verena   MUSTER"}, []string{sandra, reto, urs}, 2},
		{"Kurt Unbekannt", "[2027-01-01,)", []string{"Kurt Unbekannt"}, []string{sandra, reto, verena, urs}, 2},
	} {
		s := newSchool(t)
		s.family()
		s.forbid(s.mael, c.name, c.period)
		for _, who := range []string{"Petra Lang", "Andrea Brunner"} {
			got := s.child(s.as(who), s.mael)
			equal(t, c.name+" "+c.period+": the note", got.NotTo, c.notTo)
			equal(t, c.name+" "+c.period, persons(got.Persons), c.persons)
			if len(got.Homes) != c.homes {
				t.Errorf("%s %s: homes %v", c.name, c.period, homes(got))
			}
		}
	}
	// She counts by her name also when somebody entered her once more as an emergency contact.
	s := newSchool(t)
	s.family()
	s.exec(`UPDATE emergency_contacts SET name = 'Reto  wyss' WHERE name = 'Urs Hug'`)
	s.forbid(s.mael, "Reto Wyss", "[2027-01-01,)")
	petra := s.as("Petra Lang")
	equal(t, "entered again", persons(s.child(petra, s.mael).Persons), []string{sandra, verena})
	// One that the authority lifted (the column of slice 9B.2) keeps nobody away.
	s.exec(`ALTER TABLE pickup_restrictions ADD COLUMN IF NOT EXISTS ended_at timestamptz`)
	if s.child(petra, s.mael).NotTo == nil {
		t.Error("an open restriction does not count")
	}
	s.exec(`UPDATE pickup_restrictions SET ended_at = '2027-01-05'`)
	if got := s.child(petra, s.mael); got.NotTo != nil {
		t.Errorf("lifted: %v", got.NotTo)
	}
}

// UJ-17.E121 (Go): somebody of the staff who is a guardian of the child reads what she reads as a guardian, in the list, in the PDF and on the page
// of the office: never the other household's address, the child's own number or that a restriction exists, whatever her link is.
func TestPhoneList_ownChild(t *testing.T) {
	custody := people.Flags{Custody: true, AcademicView: true}
	petra := "Petra Lang | petra.lang@example.ch"
	// Her contact list as a guardian: the name and the numbers of the other parents, not their address.
	family := []string{"Mutter Sandra Wyss | MOBILE +41790004344 | PRIVATE +41330004345", verena, "Vater Reto Wyss | MOBILE +41790004341 | WORK +41440004342", urs, petra}
	for _, c := range []struct {
		name    string
		do      func(s *school)
		persons []string
	}{
		{"with custody", func(s *school) { s.link("Petra Lang", s.mael, custody) }, family},
		{"for information", func(s *school) { s.link("Petra Lang", s.mael, people.Flags{InfoOnly: true}) }, []string{petra + " | ohne Sorgerecht"}},
		{"the bills alone", func(s *school) { s.link("Petra Lang", s.mael, people.Flags{Billing: true}) }, []string{petra + " | ohne Sorgerecht"}},
		{"the other parent is restricted", func(s *school) {
			s.link("Petra Lang", s.mael, custody)
			s.forbid(s.mael, "Reto Wyss", "[2027-01-01,)")
		}, family},
		{"restricted herself", func(s *school) {
			s.link("Petra Lang", s.mael, custody)
			s.forbid(s.mael, "Petra Lang", "[2027-01-01,)")
		}, family},
		{"restricted and not linked any more", func(s *school) {
			s.link("Petra Lang", s.mael, custody)
			s.forbid(s.mael, "Petra Lang", "[2027-01-01,)")
			s.exec(`DELETE FROM student_guardians WHERE guardian_id = $1::uuid`, s.guardian("Petra Lang"))
		}, nil},
	} {
		t.Run(c.name, func(t *testing.T) {
			s := newSchool(t)
			s.family()
			c.do(s)
			ctx := s.as("Petra Lang")
			got := s.child(ctx, s.mael)
			equal(t, "whom she sees", persons(got.Persons), c.persons)
			if !got.OwnChild || got.NotTo != nil || len(got.Homes) != 0 || got.FirstName != "Mael" || got.ClassName != "3./4. Klasse" {
				t.Errorf("her child: %v", got)
			}
			file := s.pdf(ctx, "", "", s.mael)
			for _, word := range []string{"Bernstrasse", "Hofmatt", "Thun", "+41790004370", "+41 79 000 43 70", "mael@example.ch", "sandra@example.ch", "Nicht an", "KESB"} {
				if strings.Contains(got.String(), word) || strings.Contains(file, word) {
					t.Errorf("she reads %q", word)
				}
			}
			// A colleague reads the child as the staff does.
			if other := s.child(s.as("Lukas Meier"), s.mael); other.OwnChild || !strings.Contains(other.String(), "Hofmatt") && !strings.Contains(other.String(), "Bernstrasse") {
				t.Errorf("for a colleague: %v", other)
			}
			// The same holds for somebody of the office on the child's page: no number or address more.
			s.exec(`UPDATE users SET roles = roles | $2 WHERE user_id = $1::uuid`, s.user("Petra Lang"), int32(authz.RoleSecretary))
			page, err := s.svc.GetContactPersons(s.as("Petra Lang"), &corev1.GetContactPersonsRequest{StudentId: s.mael})
			if err != nil {
				t.Fatal(err)
			}
			want := c.persons
			if !strings.HasPrefix(strings.Join(want, ";"), "Mutter") && want != nil {
				// Without custody the others stand there by name and role alone, so that she can set a role.
				want = append(slices.Clone(want), "Mutter Sandra Wyss", "Vater Reto Wyss", "Grossmutter Verena Muster", "Partner:in Urs Hug")
			}
			equal(t, "on the page", persons(page.Persons), want)
		})
	}
	// Her own address stands there.
	s := newSchool(t)
	s.family()
	s.exec(`UPDATE users SET roles = roles | $2 WHERE user_id = $1::uuid`, s.user("Sandra Wyss"), int32(authz.RoleTeacher))
	got := s.child(s.as("Sandra Wyss"), s.mael)
	equal(t, "her own home", homes(got), []string{"Bernstrasse|Thun|+41330004345|Sandra"})
	equal(t, "herself with her address", persons(got.Persons)[:1], []string{sandra})
}

// UJ-17.S120, E122 and E123 (Go): who sees which children. A teacher and the office see every child; when the school wants it, a teacher sees those of
// the sites where she has a class or coachees or stands in; nobody else gets anything.
func TestPhoneList_whoSeesWhom(t *testing.T) {
	s := newSchool(t)
	all, atSpielhausen, atLernwil := 55, 19, 36
	see := func(what, who string, children int, ownSite bool) {
		t.Helper()
		head, list := s.phones(s.as(who))
		if len(list) != children || int(head.Children) != children || head.OwnSiteOnly != ownSite {
			t.Errorf("%s: %s sees %d children (%d), own site %v; want %d, %v", what, who, len(list), head.Children, head.OwnSiteOnly, children, ownSite)
		}
	}
	for _, who := range []string{"Karin Tobler", "Andrea Brunner", "Petra Lang", "Lukas Meier", "Ruth Ammann"} {
		see("from the start", who, all, false)
	}
	s.exec(`UPDATE contact_list_settings SET teachers_own_site = true`)
	see("own site", "Karin Tobler", all, false)
	see("own site", "Andrea Brunner", all, false)
	see("own site", "Miriam Hofer", atSpielhausen, true) // class and coachees there
	see("own site", "Ruth Ammann", atSpielhausen, true)  // no class, coachees there
	see("own site", "Simon Hunziker", atLernwil, true)
	see("own site", "Lukas Meier", all, true) // a class at one site and coachees at the other
	// Whoever stands in for somebody sees that site too, and a teacher without anybody sees nobody.
	s.exec(`UPDATE student_enrollments SET coach_user_id = $1::uuid WHERE coach_user_id = $2::uuid`, s.user("Simon Hunziker"), s.user("Ruth Ammann"))
	see("without anybody", "Ruth Ammann", 0, true)
	s.hooks.Substitutions = standsIn{s.user("Ruth Ammann"), s.student("Lara Wenger")}
	see("standing in", "Ruth Ammann", atLernwil, true)
	// With one site there is nothing to keep her to.
	s.exec(`UPDATE classes SET site_id = NULL`)
	s.exec(`DELETE FROM sites WHERE name = 'Spielhausen'`)
	see("one site", "Simon Hunziker", all, false)

	for _, who := range []string{"Mirjam Keller", "Elena Rossi", "Beat Zimmermann", "Claudia Schmid", "Thomas Frei", "Marc Bühler"} {
		ctx := s.as(who)
		want(t, who, s.svc.GetPhoneList(&corev1.GetPhoneListRequest{}, &sent[corev1.GetPhoneListResponse]{ctx: ctx}), codes.PermissionDenied, "lists")
		want(t, who+", the file", s.svc.ExportPhoneList(&corev1.ExportPhoneListRequest{StudentIds: []string{s.mael}}, &sent[corev1.ExportPhoneListResponse]{ctx: ctx}), codes.PermissionDenied, "lists")
	}
	want(t, "nobody", s.svc.GetPhoneList(&corev1.GetPhoneListRequest{}, &sent[corev1.GetPhoneListResponse]{ctx: context.Background()}), codes.Unauthenticated, "no session")
}

// The list on the days when a school year ends and begins: in the summer everybody of the last day stands on it, in the new year too while it
// has no classes or not all of them (#499), a month after the first whoever is enrolled then; a student who left before is gone.
func TestPhoneList_summer(t *testing.T) {
	s := newSchool(t)
	s.exec(`UPDATE student_enrollments SET active_period = daterange(lower(active_period), '2027-03-01') WHERE student_id = $1::uuid`, s.student("Leo Keller"))
	year := s.text(`INSERT INTO academic_years (name, period, released_at) VALUES ('2027/28', '[2027-08-16,2028-07-08)', '2026-08-17') RETURNING academic_year_id::text`)
	class := s.text(`INSERT INTO classes (academic_year_id, name) VALUES ($1::uuid, 'Neu') RETURNING class_id::text`, year)
	s.exec(`UPDATE contact_list_settings SET teachers_own_site = true`)
	for _, c := range []struct {
		day      string
		all, own int // the children for the office and for Miriam Hofer, whose class is in Spielhausen
	}{{"2027-02-28", 55, 19}, {"2027-03-01", 54, 18}, {"2027-07-02", 54, 18}, {"2027-07-05", 54, 18}, {"2027-08-15", 54, 18}, {"2027-08-30", 54, 18}, {"2027-08-31", 54, 17}, {"2027-09-29", 54, 17}, {"2027-09-30", 1, 0}} {
		if c.day == "2027-08-31" { // the first class of the new year, at the other site
			s.exec(`INSERT INTO student_enrollments (student_id, active_period, grade, class_id) VALUES ($1::uuid, '[2027-08-31,2028-07-08)', 7, $2::uuid)`, s.mael, class)
		}
		at, err := time.Parse(time.DateOnly, c.day)
		if err != nil {
			t.Fatal(err)
		}
		s.clock.Set(at.Add(10 * time.Hour))
		_, all := s.phones(s.as("Karin Tobler"))
		_, own := s.phones(s.as("Miriam Hofer"))
		if head, _ := s.phones(s.as("Miriam Hofer")); (head.Scope.SiteId == s.spielhausen) != (c.own > 0) {
			t.Errorf("%s: her own place is %v", c.day, head.Scope)
		}
		if len(all) != c.all || len(own) != c.own {
			t.Errorf("%s: %d children, %d of her site; want %d and %d", c.day, len(all), len(own), c.all, c.own)
		}
	}
}

// UJ-17.E120, E121 (Go): a restriction names somebody of the staff who is no guardian of the child, by the account the school admin chose. She reads
// neither the numbers nor the addresses nor whose name is forbidden, on the page and in the file; a colleague reads her name in the red note.
func TestPhoneList_forbiddenColleague(t *testing.T) {
	s := newSchool(t)
	s.family()
	s.exec(`INSERT INTO pickup_restrictions (student_id, person_name, user_id, reference, valid_period, recorded_at)
		VALUES ($1::uuid, 'S. Hunziker', $2::uuid, 'KESB 2027-1', '[2027-01-01,)', '2027-01-01')`, s.mael, s.user("Simon Hunziker"))
	simon := s.as("Simon Hunziker")
	if c := s.child(simon, s.mael); !c.OwnChild || c.Persons != nil || c.Homes != nil || c.Mobile != "" || c.Emails != nil || c.NotTo != nil || c.BirthDate != nil || c.ClassName != "3./4. Klasse" {
		t.Errorf("he reads %v", c)
	}
	file := s.pdf(simon, "", "", s.mael)
	for _, text := range []string{"Sandra", "Hofmatt", "+41 79 000 43 70", "S. Hunziker"} {
		if strings.Contains(file, text) {
			t.Errorf("%q in his file", text)
		}
	}
	if c := s.child(s.as("Petra Lang"), s.mael); !slices.Equal(c.NotTo, []string{"S. Hunziker"}) || len(c.Persons) != 4 {
		t.Errorf("a colleague reads %v", c)
	}
}

// UJ-17.E120 (Go): a restriction that has only a name finds the guardian who is called so.
func TestPhoneList_forbiddenByNameOnly(t *testing.T) {
	s := newSchool(t)
	s.family()
	s.exec(`INSERT INTO pickup_restrictions (student_id, person_name, reference, valid_period, recorded_at) VALUES ($1::uuid, 'Wyss Reto', 'KESB 2027-1', '[2027-01-01,)', '2027-01-01')`, s.mael)
	c := s.child(s.as("Petra Lang"), s.mael)
	if got := strings.Join(persons(c.Persons), ";") + strings.Join(homes(c), ";"); strings.Contains(got, "Reto") || !slices.Equal(c.NotTo, []string{"Wyss Reto"}) {
		t.Errorf("%s, not to %v", got, c.NotTo)
	}
}

// A school year that was made longer without its enrolments still finds everybody, today and in the summer, on the last day somebody was enrolled
// (UJ-17.S127; the settings let the enrolments follow, core/people.MoveYear).
func TestLists_longerYear(t *testing.T) {
	s := newSchool(t)
	s.exec(`UPDATE academic_years SET period = daterange(lower(period), '2027-07-10')`)
	petra := s.as("Petra Lang")
	for _, day := range []time.Time{time.Date(2027, 7, 6, 8, 0, 0, 0, time.UTC), time.Date(2027, 7, 20, 8, 0, 0, 0, time.UTC)} {
		s.clock.Set(day)
		_, phones := s.phones(petra)
		if _, classes := s.classes(petra, ""); len(phones) != 55 || len(classes) != 55 {
			t.Errorf("%s: %d on the telephone list, %d on the class list", day.Format(time.DateOnly), len(phones), len(classes))
		}
	}
}

// UJ-17.S120 (Go): what the lists are narrowed to: her class, else her coachees, else everything; then her own choice, also everything; a site or a level
// that is gone turns to all.
func TestScope(t *testing.T) {
	s := newSchool(t)
	scope := func(who string) string {
		t.Helper()
		head, _ := s.phones(s.as(who))
		name := map[string]string{"": "alle", s.lernwil: "Lernwil", s.spielhausen: "Spielhausen", s.mittelstufe: "Mittelstufe", s.oberstufe: "Oberstufe"}
		return fmt.Sprintf("%s/%s/%v", name[head.Scope.SiteId], name[head.Scope.LevelId], head.Scope.Chosen)
	}
	for who, want := range map[string]string{
		"Petra Lang":   "Lernwil/Oberstufe/false",       // her class, although she coaches children of two other classes
		"Lukas Meier":  "Spielhausen/Mittelstufe/false", // his class, although most coachees are elsewhere
		"Ruth Ammann":  "Spielhausen/Mittelstufe/false", // no class: her coachees
		"Miriam Hofer": "Spielhausen/alle/false",        // a class of two levels
		"Karin Tobler": "alle/alle/false",
	} {
		if got := scope(who); got != want {
			t.Errorf("%s starts with %s, want %s", who, got, want)
		}
	}
	head, _ := s.phones(s.as("Petra Lang"))
	names := func(list []*corev1.ListPlace) string {
		var out []string
		for _, p := range list {
			out = append(out, p.Name)
		}
		return strings.Join(out, ", ")
	}
	// Nobody is in the Spielgruppe, so the filter does not offer it.
	if got := names(head.Sites) + " · " + names(head.Levels); got != "Lernwil, Spielhausen · Kindergarten, Unterstufe, Mittelstufe, Oberstufe" {
		t.Errorf("the filter offers %s", got)
	}
	petra := s.as("Petra Lang")
	set := func(site, level string) error {
		_, err := s.svc.SetListScope(petra, &corev1.SetListScopeRequest{IdempotencyKey: idem(), List: corev1.ListKind_LIST_KIND_PHONES, SiteId: site, LevelId: level})
		return err
	}
	for _, c := range [][3]string{{s.spielhausen, s.mittelstufe, "Spielhausen/Mittelstufe/true"}, {"", s.oberstufe, "alle/Oberstufe/true"}, {"", "", "alle/alle/true"},
		{s.spielhausen, s.mittelstufe, "Spielhausen/Mittelstufe/true"}} {
		if err := set(c[0], c[1]); err != nil || scope("Petra Lang") != c[2] {
			t.Errorf("chosen %s, %v; want %s", scope("Petra Lang"), err, c[2])
		}
	}
	if got := scope("Lukas Meier"); got != "Spielhausen/Mittelstufe/false" {
		t.Errorf("her choice reached a colleague: %s", got)
	}
	want(t, "no UUID", set("x", ""), codes.InvalidArgument, "site_id")
	want(t, "no UUID", set("", "x"), codes.InvalidArgument, "level_id")
	want(t, "no site", set(idem(), ""), codes.NotFound, "site")
	want(t, "no level", set("", idem()), codes.NotFound, "level")
	s.exec(`UPDATE classes SET site_id = NULL`)
	s.exec(`DELETE FROM sites WHERE name = 'Spielhausen'`)
	if got := scope("Petra Lang"); got != "alle/Mittelstufe/true" {
		t.Errorf("without the site: %s", got)
	}
	// The same key sent again is the same choice; another person's key is refused; nothing of it is audited.
	again := &corev1.SetListScopeRequest{IdempotencyKey: idem(), List: corev1.ListKind_LIST_KIND_PHONES, LevelId: s.oberstufe}
	for range 2 {
		if out, err := s.svc.SetListScope(petra, again); err != nil || out.Scope.LevelId != s.oberstufe || !out.Scope.Chosen {
			t.Errorf("again: %v, %v", out, err)
		}
	}
	_, err := s.svc.SetListScope(s.as("Lukas Meier"), again)
	want(t, "somebody else's key", err, codes.InvalidArgument, "idempotency_key")
	_, err = s.svc.SetListScope(petra, &corev1.SetListScopeRequest{IdempotencyKey: idem()})
	want(t, "no list", err, codes.InvalidArgument, "list")
	// Every list keeps its own.
	if first, _ := s.classes(petra, ""); first.Head.Scope.Chosen || first.Head.Scope.LevelId != s.oberstufe {
		t.Errorf("the class list took over the choice: %v", first.Head.Scope)
	}
	if _, err = s.svc.SetListScope(petra, &corev1.SetListScopeRequest{IdempotencyKey: idem(), List: corev1.ListKind_LIST_KIND_CLASSES, LevelId: s.mittelstufe}); err != nil {
		t.Fatal(err)
	}
	if first, _ := s.classes(petra, ""); first.Head.Scope.LevelId != s.mittelstufe || scope("Petra Lang") != "alle/Oberstufe/true" {
		t.Errorf("the choice of the class list: %v; the telephone list: %s", first.Head.Scope, scope("Petra Lang"))
	}
	_, err = s.svc.SetListScope(petra, &corev1.SetListScopeRequest{List: corev1.ListKind_LIST_KIND_PHONES})
	want(t, "no key", err, codes.InvalidArgument, "idempotency_key")
	_, err = s.svc.SetListScope(s.as("Mirjam Keller"), again)
	want(t, "a guardian", err, codes.PermissionDenied, "lists")
	if n := s.text(`SELECT count(*)::text FROM admin_audit_log`); n != "0" {
		t.Errorf("%s audit rows for a view", n)
	}
}

// UJ-17.S123 (Go): the file holds the children of the page in its order, with title, date, site and level, and never a child outside of them; the audit
// row says how many, never whom.
func TestExportPhoneList(t *testing.T) {
	s := newSchool(t)
	s.family()
	s.forbid(s.mael, "Reto Wyss", "[2027-01-01,)")
	petra := s.as("Petra Lang")
	leo, lara := s.student("Leo Keller"), s.student("Lara Wenger")
	file := s.pdf(petra, s.spielhausen, s.mittelstufe, s.mael, leo, lara, idem(), s.mael)
	in := func(text string, there bool) {
		t.Helper()
		if strings.Contains(file, string(pdf.Literal(text))) != there {
			t.Errorf("%q in the file: %v", text, !there)
		}
	}
	for _, text := range []string{"Telefonnummern", "Spiel-Schule · 11.01.2027 · Spielhausen · Mittelstufe · Auswahl: 2 von 9", "Wyss Mael", "Keller Leo", "+41 79 000 43 44", "+41 79 000 43 70",
		"22.08.2016 · 3./4. Klasse · Bernstrasse, 3600 Thun", "Mutter", "Sandra", "Verena Muster", "! Nicht an Reto Wyss übergeben", "Seite 1 von 1", "Gedruckt am 11.01.2027 um 08:00"} {
		in(text, true)
	}
	for _, text := range []string{"Wenger Lara", "Reto", "+41 79 000 43 41", "Sandra Wyss"} {
		in(text, false)
	}
	// Every line about her begins below her name (#502).
	for _, text := range []string{"22.08.2016 · 3./4. Klasse · Bernstrasse, 3600 Thun", "! Nicht an Reto Wyss übergeben", "Mutter", "Rolle"} {
		if got, name := leftOf(t, file, text), leftOf(t, file, "Wyss Mael"); got != name {
			t.Errorf("%q begins at %v, the name at %v", text, got, name)
		}
	}
	if strings.Contains(file, "KESB") || strings.Index(file, "(Wyss Mael)") > strings.Index(file, "(Keller Leo)") || strings.Count(file, "(Wyss Mael)") != 1 {
		t.Error("the reason is in the file, or not the order of the page")
	}
	if got := s.text(`SELECT string_agg(action || ' ' || field || ' ' || after_value, '; ') FROM admin_audit_log`); got != `PHONE_LIST_EXPORTED phone_list {"site":"Spielhausen","level":"Mittelstufe","children":2,"of":9}` {
		t.Errorf("the trail: %s", got)
	}

	// Everybody: several pages, each with the heads of the columns, and two homes named.
	s.exec(`DELETE FROM pickup_restrictions`)
	_, list := s.phones(petra)
	var ids []string
	for _, c := range list {
		ids = append(ids, c.StudentId)
	}
	file = s.pdf(petra, "", "", ids...)
	in("Spiel-Schule · 11.01.2027 · Alle Standorte · Alle Stufen · 55 Kinder", true)
	in("22.08.2016 · 3./4. Klasse · Bei Sandra: Bernstrasse, 3600 Thun · Bei Reto: Hofmatt, 3600 Lernwil", true)
	if pages := strings.Count(file, "(Natel)"); pages < 3 || !strings.Contains(file, string(pdf.Literal(fmt.Sprintf("Seite %d von %d", pages, pages)))) {
		t.Errorf("%d pages with heads", pages)
	}
	file = s.pdf(petra, "", s.oberstufe, lara)
	in("Spiel-Schule · 11.01.2027 · Alle Standorte · Oberstufe · Auswahl: 1 von 27", true)
	file = s.pdf(petra, s.lernwil, "", lara)
	in("Spiel-Schule · 11.01.2027 · Lernwil · Alle Stufen · Auswahl: 1 von 36", true)

	// Every name has its own letters, and an address longer than the row is broken, not cut.
	long := "Obere Bahnhofstrasse beim alten Schulhaus Lernwil"
	s.exec(`UPDATE users SET last_name = 'Jovanović' WHERE user_id = $1::uuid`, s.user("Sandra Wyss"))
	s.exec(`UPDATE households SET street = $1`, long)
	file = s.pdf(petra, "", "", s.mael)
	in("Sandra Jovanović", true)
	if got := strings.Count(file, "alten") + strings.Count(file, "Thun"); got < 3 || strings.Contains(file, "...") || strings.Contains(file, "") {
		t.Errorf("an address is cut: %d", got)
	}

	// A teacher whom the school keeps to her site gets nobody else, whatever she asks for.
	s.exec(`UPDATE contact_list_settings SET teachers_own_site = true`)
	if got := s.pdf(s.as("Simon Hunziker"), "", "", s.mael, lara); strings.Contains(got, "Mael") || !strings.Contains(got, "Wenger Lara") {
		t.Error("a child of another site is in the file")
	}
	send := func(req *corev1.ExportPhoneListRequest) error {
		return s.svc.ExportPhoneList(req, &sent[corev1.ExportPhoneListResponse]{ctx: petra})
	}
	want(t, "nobody", send(&corev1.ExportPhoneListRequest{}), codes.InvalidArgument, "student_ids")
	want(t, "no UUID", send(&corev1.ExportPhoneListRequest{StudentIds: []string{"x"}}), codes.InvalidArgument, "student_ids")
	want(t, "no site", send(&corev1.ExportPhoneListRequest{StudentIds: ids, SiteId: idem()}), codes.NotFound, "site")
	want(t, "no level", send(&corev1.ExportPhoneListRequest{StudentIds: ids, LevelId: "x"}), codes.InvalidArgument, "level_id")
	want(t, "the reader left", s.svc.ExportPhoneList(&corev1.ExportPhoneListRequest{StudentIds: ids}, &sent[corev1.ExportPhoneListResponse]{ctx: petra, broken: 1}), codes.Canceled, "gone")
	want(t, "the reader left", s.svc.GetPhoneList(&corev1.GetPhoneListRequest{}, &sent[corev1.GetPhoneListResponse]{ctx: petra, broken: 1}), codes.Canceled, "gone")
}

// A school of 300 children comes in pieces that fit a message, and every contact of a child is printed.
func TestPhoneList_large(t *testing.T) {
	s := newSchool(t)
	s.exec(`WITH n AS (INSERT INTO students (first_name, last_name, preferred_locale, created_at, updated_at)
			SELECT 'Kind ' || i, 'Muster', 'de-CH', '2027-01-01', '2027-01-01' FROM generate_series(1, 245) i RETURNING student_id)
		INSERT INTO student_enrollments (student_id, active_period, grade, class_id) SELECT student_id, '[2026-08-17,2027-07-03)', 5, (SELECT class_id FROM classes WHERE name = '3./4. Klasse') FROM n`)
	s.exec(`INSERT INTO emergency_contacts (student_id, contact_id, place, name, phones, set_at)
		SELECT student_id, uuidv7(), p, 'Kontakt ' || p, '{+41790004444,+41330004444}', '2027-01-01' FROM students, generate_series(1, 10) p`)
	ctx := s.as("Petra Lang")
	out := &sent[corev1.GetPhoneListResponse]{ctx: ctx}
	if err := s.svc.GetPhoneList(&corev1.GetPhoneListRequest{}, out); err != nil || len(out.got) != 3 || len(out.got[2].Children) != 100 {
		t.Fatalf("%d pieces, %v", len(out.got), err)
	}
	if file := s.pdf(ctx, "", "", s.mael, s.student("Leo Keller")); strings.Count(file, "(Kontakt 10)") != 2 {
		t.Error("a contact is missing in the file")
	}
}

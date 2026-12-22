package contacts_test

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
	"google.golang.org/grpc/codes"

	"github.com/helios57/schulkern/backend/internal/core/contacts"
	"github.com/helios57/schulkern/backend/internal/core/duty"
	"github.com/helios57/schulkern/backend/internal/core/settings"
	corev1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/core/v1"
	"github.com/helios57/schulkern/backend/internal/testfx"
)

// REQ-CUST-GOV-051: an emergency contact has a role from the school's list, the kind of every number and an address; a guardian shows the role the office
// gave her. The roles to choose from come with the list, for who keeps it.
func TestContacts_rolesAndKinds(t *testing.T) {
	s := newSite(t)
	sandra := s.as("Sandra Wyss")
	first := s.list(sandra)
	if len(first.Roles) != 5 || first.Roles[0].Name != "Mutter" || s.list(s.as("Lukas Meier")).Roles != nil {
		t.Fatalf("the roles: %v", first.Roles)
	}
	const mobile, private, work = corev1.PhoneKind_PHONE_KIND_MOBILE, corev1.PhoneKind_PHONE_KIND_PRIVATE, corev1.PhoneKind_PHONE_KIND_WORK
	list, err := s.save(sandra, 0, &corev1.SaveEmergencyContactRequest{Name: "Ruth Ammann", Relationship: "Grossmutter", RoleId: first.Roles[3].Id, Phones: []string{"079 000 43 51", "033 000 43 50"},
		Email: " Ruth.Muster@example.ch "})
	if err != nil {
		t.Fatal(err)
	}
	ruth := list.Contacts[2]
	if ruth.Relationship != "Grosseltern" || ruth.RoleId != first.Roles[3].Id || ruth.PhoneKinds[0] != mobile || ruth.PhoneKinds[1] != private || ruth.Email != "ruth.muster@example.ch" {
		t.Errorf("Ruth: %v", ruth)
	}
	// The kinds she says count; without a role the words of the family stand there.
	list, err = s.save(sandra, 1, &corev1.SaveEmergencyContactRequest{ContactId: ruth.Id, Name: "Ruth Ammann", Relationship: "Gotte", Phones: []string{"", "033 000 43 50"},
		PhoneKinds: []corev1.PhoneKind{mobile, work}})
	if err != nil {
		t.Fatal(err)
	}
	if ruth = list.Contacts[2]; ruth.Relationship != "Gotte" || ruth.RoleId != "" || len(ruth.PhoneKinds) != 1 || ruth.PhoneKinds[0] != work || ruth.Email != "" {
		t.Errorf("changed: %v", ruth)
	}
	for field, in := range map[string]*corev1.SaveEmergencyContactRequest{
		"email":       {Name: "A", Phones: []string{"079 000 43 51"}, Email: "kein"},
		"phone_kinds": {Name: "A", Phones: []string{"079 000 43 51"}, PhoneKinds: []corev1.PhoneKind{0}},
		"role_id":     {Name: "A", Phones: []string{"079 000 43 51"}, RoleId: key()},
	} {
		_, err := s.save(sandra, 2, in)
		want(t, field, err, codes.InvalidArgument, field)
	}
	_, err = s.save(sandra, 2, &corev1.SaveEmergencyContactRequest{Name: "A", Phones: []string{"079 000 43 51"}, PhoneKinds: []corev1.PhoneKind{mobile, work}})
	want(t, "more kinds than numbers", err, codes.InvalidArgument, "phone_kinds")
	_, err = s.save(sandra, 2, &corev1.SaveEmergencyContactRequest{Name: "A", Phones: []string{"079 000 43 51"}, RoleId: "x"})
	want(t, "no UUID", err, codes.InvalidArgument, "role_id")
	// The role of a guardian stands beside her name, also after the list moved.
	s.exec(`INSERT INTO guardian_roles SELECT $1::uuid, g.guardian_id, r.role_id FROM guardians g JOIN users u USING (user_id), contact_roles r WHERE u.first_name = 'Reto' AND r.name = 'Vater'`, s.mael)
	if list, err = s.up(sandra, 2, ruth.Id); err != nil {
		t.Fatal(err)
	}
	if got := s.list(sandra).List.Contacts; got[0].Relationship != "Vater" || got[0].Guardian != true || got[0].PhoneKinds != nil || got[1].Relationship != "Gotte" || len(list.Contacts) != 3 {
		t.Errorf("the list: %v", got)
	}
}

// inTx runs do in a transaction and rolls it back when it fails.
func (s *site) inTx(do func(tx pgx.Tx) error) error {
	return pgx.BeginFunc(context.Background(), s.pool, do)
}

// The rules of the list of the roles; who may save them and the audit trail are tested in package lists.
func TestSaveRoles(t *testing.T) {
	s := newSite(t)
	ctx := context.Background()
	have, err := contacts.Roles(ctx, s.pool)
	if err != nil {
		t.Fatal(err)
	}
	save := func(roles ...contacts.Role) (changes []settings.Change, err error) {
		err = s.inTx(func(tx pgx.Tx) error { changes, err = contacts.SaveRoles(ctx, tx, roles); return err })
		return changes, err
	}
	mother, father := have[0], have[1]
	s.exec(`INSERT INTO guardian_roles SELECT $1::uuid, guardian_id, $2::uuid FROM guardians LIMIT 1`, s.mael, mother.ID)
	for what, c := range map[string]struct {
		roles []contacts.Role
		want  string
	}{
		"a renamed one, a new one, four gone": {[]contacts.Role{{ID: mother.ID, Name: "Mama"}, {Name: "Gotte"}}, "6 <nil>"},
		"people have it":                      {[]contacts.Role{father}, "0 contacts: people have the role"},
		"no name":                             {[]contacts.Role{mother, {Name: " "}}, "0 contacts: invalid name:2"},
		"a line break is a space":             {[]contacts.Role{mother, {Name: "a\nb"}}, "5 <nil>"},
		"a control character":                 {[]contacts.Role{mother, {Name: "a\x01b"}}, "0 contacts: invalid name:2"},
		"twice":                               {[]contacts.Role{mother, {Name: "MUTTER"}}, "0 contacts: invalid duplicate:2"},
		"unknown":                             {[]contacts.Role{{ID: key(), Name: "X"}}, "0 contacts: invalid roles"},
		"too many":                            {make([]contacts.Role, contacts.MaxRoles+1), "0 contacts: invalid roles"},
		"another order":                       {[]contacts.Role{have[4], have[3], have[2], father, mother}, "1 <nil>"},
		"nothing":                             {slices.Clone(have), "0 <nil>"},
	} {
		changes, err := save(c.roles...)
		if got := fmt.Sprint(len(changes), " ", err); got != c.want {
			t.Errorf("%s: %s, want %s (%v)", what, got, c.want, changes)
		}
		// The next case starts from the same list.
		s.exec(`DELETE FROM contact_roles WHERE role_id <> $1::uuid`, mother.ID)
		for i, r := range have {
			s.exec(`INSERT INTO contact_roles (role_id, name, place) VALUES ($1::uuid, $2, $3) ON CONFLICT (role_id) DO UPDATE SET name = EXCLUDED.name, place = EXCLUDED.place`, r.ID, r.Name, i+1)
		}
	}
	for _, table := range []string{"emergency_contacts", "contact_roles"} {
		s.exec(`ALTER TABLE ` + table + ` RENAME TO gone`)
		if _, err := save(mother); err == nil {
			t.Errorf("saved without %s", table)
		}
		if _, err := contacts.Roles(ctx, s.pool); err == nil {
			t.Errorf("read without %s", table)
		}
		s.exec(`ALTER TABLE gone RENAME TO ` + table)
	}
}

// What a source holds fills only what is empty: a guardian without a role, a list that nobody has changed.
func TestFill(t *testing.T) {
	s := newSite(t)
	ctx := context.Background()
	role := func(text string) string {
		t.Helper()
		id, err := contacts.FindRole(ctx, s.pool, text)
		if err != nil {
			t.Fatal(err)
		}
		if id == "" {
			return ""
		}
		return s.text(`SELECT name FROM contact_roles WHERE role_id = $1::uuid`, id)
	}
	s.exec(`UPDATE contact_roles SET name = 'Mama' WHERE import_code = 'MOTHER'`)
	s.exec(`INSERT INTO contact_roles (name, place) VALUES ('Mother', 6)`)
	for text, want := range map[string]string{" mother ": "Mama", "FATHER": "Vater", "partner:IN": "Partner:in", "beistand": "Beistand", "Mutter": "", "": ""} {
		if got := role(text); got != want {
			t.Errorf("%q is %q, want %q", text, got, want)
		}
	}
	father, _ := contacts.FindRole(ctx, s.pool, "father")
	fill := func(email, roleID string, write bool) (did bool) {
		t.Helper()
		if err := s.inTx(func(tx pgx.Tx) (err error) {
			did, err = contacts.FillGuardianRole(ctx, tx, s.mael, email, roleID, write)
			return err
		}); err != nil {
			t.Fatal(err)
		}
		return did
	}
	if !fill("reto@example.ch", father, false) || !fill("RETO@example.ch", father, true) || fill("reto@example.ch", father, true) || fill("sandra@example.ch", "", true) || !fill("neu@example.ch", father, false) {
		t.Error("a role is filled once, and only a role")
	}
	now, day := testfx.FixtureStart(), duty.DayOf(testfx.FixtureStart())
	ruth := contacts.Input{Name: "Ruth Muster", Phones: []string{"079 000 43 51"}}
	put := func(write bool, in ...contacts.Input) (names []string, err error) {
		err = s.inTx(func(tx pgx.Tx) error {
			names, err = contacts.Fill(ctx, tx, now, day, s.mael, s.text(`SELECT user_id::text FROM users WHERE first_name = 'Karin'`), in, write)
			return err
		})
		return names, err
	}
	// A parent with custody stands on the list already; she comes a second time under no other role.
	reto := contacts.Input{Name: "reto WYSS", Phones: ruth.Phones}
	for i, want := range []string{"Ruth Muster", "Ruth Muster", ""} {
		names, err := put(i == 1, reto, ruth)
		if got := strings.Join(names, ", "); got != want || err != nil {
			t.Errorf("time %d: %q, %v; want %q", i, got, err, want)
		}
	}
	if n := s.text(`SELECT count(*)::text FROM emergency_contacts WHERE student_id = $1::uuid`, s.mael); n != "3" {
		t.Errorf("%s people on the list", n)
	}
	s.exec(`DELETE FROM emergency_contact_lists`)
	if _, err := put(true, contacts.Input{Name: "Ohne Nummer"}); err == nil || contacts.CheckInput(contacts.Input{Name: "Ohne Nummer"}) == nil || contacts.CheckInput(ruth) != nil {
		t.Error("a contact without a number is taken")
	}
	s.exec(`ALTER TABLE guardian_roles RENAME TO gone`)
	if err := s.inTx(func(tx pgx.Tx) error {
		_, err := contacts.FillGuardianRole(ctx, tx, s.mael, "reto@example.ch", father, true)
		return err
	}); err == nil {
		t.Error("a role without its table")
	}
	s.exec(`ALTER TABLE contact_roles RENAME TO gone_too`)
	if _, err := contacts.FindRole(ctx, s.pool, "father"); err == nil {
		t.Error("a role found without its table")
	}
}

// What a guardian is to a child: set, changed, taken away; only for one who is linked to the child, and only a role of the list.
func TestSetGuardianRole(t *testing.T) {
	s := newSite(t)
	ctx := context.Background()
	reto := s.text(`SELECT guardian_id::text FROM guardians JOIN users USING (user_id) WHERE first_name = 'Reto' AND last_name = 'Wyss'`)
	leo := s.text(`SELECT student_id::text FROM students WHERE first_name = 'Leo'`)
	id := func(name string) string {
		return s.text(`SELECT role_id::text FROM contact_roles WHERE name = $1`, name)
	}
	set := func(student, role string) (got string) {
		err := s.inTx(func(tx pgx.Tx) error {
			before, after, err := contacts.SetGuardianRole(ctx, tx, "2027-01-11", student, reto, role)
			got = before + ">" + after
			return err
		})
		if err != nil {
			return err.Error()
		}
		return got
	}
	for _, c := range [][3]string{{s.mael, id("Vater"), ">Vater"}, {s.mael, id("Partner:in"), "Vater>Partner:in"}, {s.mael, "", "Partner:in>"}, {s.mael, "", ">"},
		{leo, id("Vater"), "contacts: no such contact"}, {s.mael, key(), "contacts: invalid role"}} {
		if got := set(c[0], c[1]); got != c[2] {
			t.Errorf("%s, want %s", got, c[2])
		}
	}
	vater := id("Vater")
	for _, table := range []string{"guardian_roles", "contact_roles", "student_guardians"} {
		s.exec(`ALTER TABLE ` + table + ` RENAME TO gone_` + table)
		if got := set(s.mael, vater); !strings.HasPrefix(got, "contacts: ") {
			t.Errorf("without %s: %s", table, got)
		}
	}
}

package lists_test

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/helios57/schulkern/backend/internal/core/people"
	corev1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/core/v1"
)

func (s *school) roles() *corev1.GetContactRolesResponse {
	s.t.Helper()
	out, err := s.svc.GetContactRoles(s.as("Andrea Brunner"), &corev1.GetContactRolesRequest{})
	if err != nil {
		s.t.Fatal(err)
	}
	return out
}

func roleNames(r []*corev1.ContactRole) string {
	var out []string
	for _, x := range r {
		out = append(out, fmt.Sprintf("%s %d", x.Name, x.People))
	}
	return strings.Join(out, ", ")
}

func (s *school) saveRoles(who string, version int64, roles ...*corev1.ContactRole) error {
	s.t.Helper()
	_, err := s.svc.SaveContactRoles(s.as(who), &corev1.SaveContactRolesRequest{IdempotencyKey: idem(), ExpectedVersion: version, Roles: roles})
	return err
}

// UJ-17.S124 and E124 (Go): the office keeps the list of the roles; what people have never goes, a stale list never wins.
func TestContactRoles(t *testing.T) {
	s := newSchool(t)
	s.family()
	was := s.roles()
	if got := roleNames(was.Roles); got != "Mutter 1, Vater 1, Partner:in 1, Grosseltern 0, Beistand 0" || !was.SeveralSites || was.TeachersOwnSite {
		t.Fatalf("at the start: %s, %v", got, was)
	}
	save := func(version int64, roles ...*corev1.ContactRole) error {
		t.Helper()
		return s.saveRoles("Andrea Brunner", version, roles...)
	}
	named := func(i int, name string) *corev1.ContactRole {
		return &corev1.ContactRole{Id: was.Roles[i].Id, Name: name}
	}
	mother, partner := named(0, "Mutter"), named(2, "Partner:in")
	heard := `SELECT count(*)::text FROM domain_events WHERE type = 'schulkern.core.v1.ContactListsChanged'`
	before := s.text(heard)
	// Two names change places in one save; a new one stands between; one that nobody has goes.
	if err := save(was.Version, named(1, "Mutter"), named(0, "Vater"), &corev1.ContactRole{Name: "  Gross  mutter "}, partner, named(4, "Beiständin")); err != nil {
		t.Fatal(err)
	}
	now := s.roles()
	if got := roleNames(now.Roles); got != "Mutter 1, Vater 1, Gross mutter 0, Partner:in 1, Beiständin 0" || now.Version != was.Version+1 {
		t.Errorf("saved: %s", got)
	}
	if s.text(heard) == before {
		t.Error("no open list hears of the new names")
	}
	if got := s.text(`SELECT string_agg(coalesce(before_value, '') || '>' || coalesce(after_value, ''), ', ' ORDER BY entry_id) FROM admin_audit_log
		WHERE action = 'SETTINGS_CHANGED' AND field = 'contact_role'`); got != "Grosseltern>, Vater>Mutter, Mutter>Vater, >Gross mutter, Beistand>Beiständin" {
		t.Errorf("the trail: %s", got)
	}
	// The import finds its three roles whatever they are called.
	if got := s.text(`SELECT string_agg(name, ', ' ORDER BY import_code) FROM contact_roles WHERE import_code IS NOT NULL`); got != "Mutter, Vater, Partner:in" {
		t.Errorf("for the import: %s", got)
	}
	v := now.Version
	want(t, "stale", save(was.Version, mother), codes.Aborted, "stale")
	want(t, "in use", save(v, named(1, "Mutter"), partner), codes.FailedPrecondition, "role_in_use:1:Vater")
	want(t, "empty", save(v, named(0, " ")), codes.InvalidArgument, "name:1")
	want(t, "long", save(v, mother, &corev1.ContactRole{Name: strings.Repeat("ä", 41)}), codes.InvalidArgument, "name:2")
	want(t, "twice", save(v, named(0, "Vater"), named(1, "VATER")), codes.InvalidArgument, "duplicate:2")
	want(t, "unknown", save(v, &corev1.ContactRole{Id: idem(), Name: "X"}), codes.InvalidArgument, "roles")
	want(t, "the same twice", save(v, mother, named(0, "Y")), codes.InvalidArgument, "roles")
	want(t, "no UUID", save(v, &corev1.ContactRole{Id: "x", Name: "X"}), codes.InvalidArgument, "roles")
	many := make([]*corev1.ContactRole, 31)
	for i := range many {
		many[i] = &corev1.ContactRole{Name: fmt.Sprint("Rolle ", i)}
	}
	want(t, "too many", save(v, many...), codes.InvalidArgument, "roles")
	if got := s.roles(); got.Version != v || roleNames(got.Roles) != roleNames(now.Roles) {
		t.Errorf("a refused save changed something: %s", roleNames(got.Roles))
	}
	// Nothing changed is no change; another order alone is one.
	order := slices.Clone(now.Roles)
	if err := save(v, order...); err != nil || s.roles().Version != v {
		t.Errorf("nothing changed: %v, version %d", err, s.roles().Version)
	}
	slices.Reverse(order)
	if err := save(v, order...); err != nil || s.roles().Version != v+1 || s.roles().Roles[0].Name != "Beiständin" {
		t.Errorf("the other way round: %v", err)
	}
	if got := s.text(`SELECT after_value FROM admin_audit_log WHERE field = 'contact_role_order'`); got != "Beiständin, Partner:in, Gross mutter, Vater, Mutter" {
		t.Errorf("the order in the trail: %s", got)
	}
	for _, who := range []string{"Petra Lang", "Mirjam Keller"} {
		ctx := s.as(who)
		_, err := s.svc.GetContactRoles(ctx, &corev1.GetContactRolesRequest{})
		want(t, who, err, codes.PermissionDenied, "lists")
		want(t, who, s.saveRoles(who, v), codes.PermissionDenied, "lists")
		_, err = s.svc.SetGuardianRole(ctx, &corev1.SetGuardianRoleRequest{IdempotencyKey: idem()})
		want(t, who, err, codes.PermissionDenied, "lists")
		_, err = s.svc.GetContactPersons(ctx, &corev1.GetContactPersonsRequest{StudentId: s.mael})
		want(t, who, err, codes.PermissionDenied, "lists")
	}
}

// Two people save the list at once: one wins, the other is told that it changed. And a role that somebody gives to a guardian while another takes it off
// the list is either kept or not given, never both.
func TestContactRoles_atOnce(t *testing.T) {
	s := newSchool(t)
	both := func(a, b func() error) (errs [2]error) {
		var wg sync.WaitGroup
		for i, do := range []func() error{a, b} {
			wg.Go(func() { errs[i] = do() })
		}
		wg.Wait()
		return errs
	}
	save := func(who string, version int64, roles []*corev1.ContactRole) func() error {
		ctx := s.as(who)
		return func() error {
			_, err := s.svc.SaveContactRoles(ctx, &corev1.SaveContactRolesRequest{IdempotencyKey: idem(), ExpectedVersion: version, Roles: roles})
			return err
		}
	}
	renamed := func(name string) []*corev1.ContactRole {
		roles := s.roles().Roles
		roles[4] = &corev1.ContactRole{Id: roles[4].Id, Name: name}
		return roles
	}
	version := s.roles().Version
	errs := both(save("Andrea Brunner", version, renamed("Beiständin")), save("Karin Tobler", version, renamed("Vormund")))
	if a, b := status.Code(errs[0]), status.Code(errs[1]); a+b != codes.Aborted || a*b != 0 {
		t.Errorf("two saves: %v", errs)
	}
	reto, andrea := s.guardian("Reto Wyss"), s.as("Andrea Brunner")
	for i := range 10 {
		now := s.roles()
		if len(now.Roles) < 5 {
			if err := s.saveRoles("Karin Tobler", now.Version, append(now.Roles, &corev1.ContactRole{Name: "Neu"})...); err != nil {
				t.Fatal(err)
			}
			now = s.roles()
		}
		errs := both(save("Karin Tobler", now.Version, now.Roles[:4]), func() error {
			_, err := s.svc.SetGuardianRole(andrea, &corev1.SetGuardianRoleRequest{IdempotencyKey: idem(), StudentId: s.mael, GuardianId: reto, RoleId: now.Roles[4].Id})
			return err
		})
		removed, given := errs[0] == nil, errs[1] == nil
		if removed == given || (!removed && status.Code(errs[0]) != codes.FailedPrecondition) || (!given && status.Code(errs[1]) != codes.NotFound) {
			t.Fatalf("round %d: removed %v, given %v", i, errs[0], errs[1])
		}
		s.exec(`DELETE FROM guardian_roles`)
	}
}

// UJ-17.S122 (Go): the office says what a guardian is to a child, one audit row, and takes it away again.
func TestSetGuardianRole(t *testing.T) {
	s := newSchool(t)
	andrea, reto := s.as("Andrea Brunner"), s.guardian("Reto Wyss")
	page := func() *corev1.GetContactPersonsResponse {
		t.Helper()
		out, err := s.svc.GetContactPersons(andrea, &corev1.GetContactPersonsRequest{StudentId: s.mael})
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	set := func(req *corev1.SetGuardianRoleRequest) error {
		if req.IdempotencyKey == "" {
			req.IdempotencyKey = idem()
		}
		_, err := s.svc.SetGuardianRole(andrea, req)
		return err
	}
	roles := page().Roles
	father := &corev1.SetGuardianRoleRequest{StudentId: s.mael, GuardianId: reto, RoleId: roles[1].Id}
	for range 2 { // the same command twice does it once
		if err := set(father); err != nil {
			t.Fatal(err)
		}
	}
	if err := set(&corev1.SetGuardianRoleRequest{StudentId: s.mael, GuardianId: reto, RoleId: roles[1].Id}); err != nil {
		t.Fatal(err)
	}
	got := page()
	if len(got.Persons) != 2 || got.Persons[0].Role != "Vater" || got.Persons[0].RoleId != roles[1].Id || got.Roles[1].People != 1 {
		t.Errorf("his page: %v", got)
	}
	for _, role := range []string{roles[2].Id, ""} {
		if err := set(&corev1.SetGuardianRoleRequest{StudentId: s.mael, GuardianId: reto, RoleId: role}); err != nil {
			t.Fatal(err)
		}
	}
	if page().Persons[0].Role != "" {
		t.Error("the role is not taken away")
	}
	if got := s.text(`SELECT string_agg(action || ' ' || coalesce(before_value, '') || '>' || coalesce(after_value, '') || ' ' || (related_id = $1::uuid)::text, ', ' ORDER BY entry_id)
		FROM admin_audit_log`, s.mael); got != "CONTACT_ROLE_SET >Vater true, CONTACT_ROLE_SET Vater>Partner:in true, CONTACT_ROLE_SET Partner:in> true" {
		t.Errorf("the trail: %s", got)
	}
	want(t, "no student", set(&corev1.SetGuardianRoleRequest{GuardianId: reto}), codes.InvalidArgument, "student_id")
	want(t, "no guardian", set(&corev1.SetGuardianRoleRequest{StudentId: s.mael}), codes.InvalidArgument, "guardian_id")
	want(t, "no UUID", set(&corev1.SetGuardianRoleRequest{StudentId: s.mael, GuardianId: reto, RoleId: "x"}), codes.InvalidArgument, "role_id")
	want(t, "no role", set(&corev1.SetGuardianRoleRequest{StudentId: s.mael, GuardianId: reto, RoleId: idem()}), codes.NotFound, "role")
	want(t, "of another child", set(&corev1.SetGuardianRoleRequest{StudentId: s.student("Leo Keller"), GuardianId: reto}), codes.NotFound, "person")
	_, err := s.svc.GetContactPersons(andrea, &corev1.GetContactPersonsRequest{StudentId: "x"})
	want(t, "no UUID", err, codes.InvalidArgument, "student_id")
	_, err = s.svc.GetContactPersons(andrea, &corev1.GetContactPersonsRequest{StudentId: idem()})
	want(t, "no child", err, codes.NotFound, "student")
	if n := s.text(`SELECT count(*)::text FROM processed_commands WHERE response <> ''`); n != "0" {
		t.Errorf("%s stored answers hold something", n)
	}
}

// UJ-17.E124 (Go): who has a role is named with the child; a guardian whose link has ended does not hold it. The office takes it away from an
// emergency contact, the parents with custody are told the role and never the contact, and the role can go.
func TestRoleHolders(t *testing.T) {
	s := newSchool(t)
	s.family()
	andrea := s.as("Andrea Brunner")
	was := s.roles()
	holders := func(role int) string {
		t.Helper()
		out, err := s.svc.GetRoleHolders(andrea, &corev1.GetRoleHoldersRequest{RoleId: was.Roles[role].Id})
		if err != nil {
			t.Fatal(err)
		}
		var list []string
		for _, h := range out.Holders {
			list = append(list, fmt.Sprintf("%s of %s, guardian %v, his page %v", h.Name, h.StudentName, h.Guardian, h.StudentId == s.mael))
		}
		return strings.Join(list, "; ")
	}
	if got := holders(1); got != "Reto Wyss of Mael Wyss, guardian true, his page true" {
		t.Errorf("Vater: %s", got)
	}
	if got := holders(2); got != "Urs Hug of Mael Wyss, guardian false, his page true" {
		t.Errorf("Partner:in: %s", got)
	}
	s.exec(`UPDATE student_guardians SET valid_period = daterange(lower(valid_period), '2027-01-11') WHERE student_id = $1::uuid AND guardian_id = $2::uuid`, s.mael, s.guardian("Reto Wyss"))
	if got := holders(1); got != "" || s.roles().Roles[1].People != 0 {
		t.Errorf("Vater after the link ended: %q, %d", got, s.roles().Roles[1].People)
	}
	keep := func(list ...int) []*corev1.ContactRole {
		var out []*corev1.ContactRole
		for _, i := range list {
			out = append(out, &corev1.ContactRole{Id: was.Roles[i].Id, Name: was.Roles[i].Name})
		}
		return out
	}
	if err := s.saveRoles("Andrea Brunner", was.Version, keep(0, 2, 3, 4)...); err != nil {
		t.Errorf("the role of an ended link stays: %v", err)
	}

	c := s.child(andrea, s.mael)
	contact := c.Persons[len(c.Persons)-1]
	clear := &corev1.ClearContactRoleRequest{IdempotencyKey: idem(), StudentId: s.mael, ContactId: contact.Id}
	for range 2 { // the same command twice does it once
		if _, err := s.svc.ClearContactRole(andrea, clear); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := s.svc.ClearContactRole(andrea, &corev1.ClearContactRoleRequest{IdempotencyKey: idem(), StudentId: s.mael, ContactId: contact.Id}); err != nil {
		t.Fatal(err)
	}
	if got := person(s.child(andrea, s.mael).Persons[len(c.Persons)-1]); got != strings.TrimPrefix(urs, "Partner:in ") {
		t.Errorf("afterwards: %s", got)
	}
	if got := s.text(`SELECT string_agg(u.first_name || ' ' || n.kind || ' ' || (convert_from(n.payload, 'UTF8') LIKE '%Partner:in%')::text || (convert_from(n.payload, 'UTF8') LIKE '%Urs%')::text, '; ')
		FROM notifications n JOIN users u USING (user_id)`); got != "Sandra core.contact_role_gone truefalse" {
		t.Errorf("told: %s", got)
	}
	if got := s.text(`SELECT string_agg(field || ' ' || before_value || '>' || coalesce(after_value, '') || ' ' || (subject_id = $1::uuid)::text, '; ') FROM admin_audit_log WHERE action = 'CONTACT_ROLE_SET'`, s.mael); got != "contact_role Partner:in> true" {
		t.Errorf("the trail: %s", got)
	}
	if got := s.text(`SELECT row_version::text FROM emergency_contact_lists WHERE student_id = $1::uuid`, s.mael); got != "5" {
		t.Errorf("the version of the list is %s", got)
	}
	if err := s.saveRoles("Andrea Brunner", s.roles().Version, keep(0, 3, 4)...); err != nil {
		t.Errorf("the role nobody has stays: %v", err)
	}
	for what, req := range map[string]*corev1.ClearContactRoleRequest{
		"student_id": {IdempotencyKey: idem(), StudentId: "x", ContactId: contact.Id},
		"contact_id": {IdempotencyKey: idem(), StudentId: s.mael, ContactId: "x"},
	} {
		_, err := s.svc.ClearContactRole(andrea, req)
		want(t, what, err, codes.InvalidArgument, what)
	}
	// A guardian's role is hers (SetGuardianRole), and a contact of another child is unknown here.
	for _, id := range []string{s.guardian("Sandra Wyss"), idem()} {
		_, err := s.svc.ClearContactRole(andrea, &corev1.ClearContactRoleRequest{IdempotencyKey: idem(), StudentId: s.mael, ContactId: id})
		want(t, "no such contact", err, codes.NotFound, "person")
	}
	_, err := s.svc.GetRoleHolders(andrea, &corev1.GetRoleHoldersRequest{RoleId: "x"})
	want(t, "no UUID", err, codes.InvalidArgument, "role_id")
	for _, who := range []string{"Petra Lang", "Mirjam Keller"} {
		_, err := s.svc.GetRoleHolders(s.as(who), &corev1.GetRoleHoldersRequest{RoleId: was.Roles[0].Id})
		want(t, who, err, codes.PermissionDenied, "lists")
		_, err = s.svc.ClearContactRole(s.as(who), clear)
		want(t, who, err, codes.PermissionDenied, "lists")
	}
}

// UJ-17.E120, E124 (Go): on the child's page in the office stands also whom a restriction names, marked, so her role can be set and taken away and the role
// can go; the list to call from leaves her out. Somebody who is not among the persons is named beside them.
func TestGetContactPersons_restriction(t *testing.T) {
	s := newSchool(t)
	s.family()
	s.forbid(s.mael, "Reto Wyss", "[2027-01-01,)")
	s.forbid(s.mael, "Verena Muster", "[2027-01-01,)")
	s.forbid(s.mael, "Karl Hug", "[2027-01-01,)")
	andrea := s.as("Andrea Brunner")
	card := func(who context.Context) (out []string, all *corev1.GetContactPersonsResponse) {
		t.Helper()
		all, err := s.svc.GetContactPersons(who, &corev1.GetContactPersonsRequest{StudentId: s.mael})
		if err != nil {
			t.Fatal(err)
		}
		for _, p := range all.Persons {
			out = append(out, fmt.Sprintf("%s %s %v %d", p.Role, strings.TrimSpace(p.FirstName+" "+p.LastName), p.Forbidden, len(p.Phones)))
		}
		return out, all
	}
	got, all := card(andrea)
	equal(t, "the card", got, []string{"Mutter Sandra Wyss false 2", "Vater Reto Wyss true 2", "Grossmutter Verena Muster true 2", "Partner:in Urs Hug false 2"})
	equal(t, "somebody else", all.NotTo, []string{"Karl Hug"})
	if called := strings.Join(persons(s.child(andrea, s.mael).Persons), ";"); strings.Contains(called, "Reto") || strings.Contains(called, "Verena") {
		t.Errorf("the list to call from: %s", called)
	}
	was := s.roles()
	if _, err := s.svc.SetGuardianRole(andrea, &corev1.SetGuardianRoleRequest{IdempotencyKey: idem(), StudentId: s.mael, GuardianId: s.guardian("Reto Wyss")}); err != nil {
		t.Fatal(err)
	}
	if err := s.saveRoles("Andrea Brunner", was.Version, was.Roles[0], was.Roles[2], was.Roles[3], was.Roles[4]); err != nil {
		t.Errorf("the role of somebody a restriction names stays: %v", err)
	}
}

// UJ-17.E121 (Go): on the page of her own child somebody of the office sets the roles of everybody and reads no number or address of the others; whom a
// restriction keeps from the child finds nobody there, and the child is not named to her among those who have a role.
func TestGetContactPersons_ownChildOfTheOffice(t *testing.T) {
	s := newSchool(t)
	s.family()
	s.forbid(s.mael, "Reto Wyss", "[2027-01-01,)")
	andrea := s.as("Andrea Brunner")
	s.link("Andrea Brunner", s.mael, people.Flags{AcademicView: true})
	read := func() []string {
		t.Helper()
		all, err := s.svc.GetContactPersons(andrea, &corev1.GetContactPersonsRequest{StudentId: s.mael})
		if err != nil || all.NotTo != nil {
			t.Fatalf("%v, %v", all, err)
		}
		var out []string
		for _, p := range all.Persons {
			out = append(out, fmt.Sprintf("%s %s %v %d%s", p.Role, strings.TrimSpace(p.FirstName+" "+p.LastName), p.Forbidden, len(p.Phones), p.Email))
		}
		slices.Sort(out)
		return out
	}
	equal(t, "her card", read(), []string{" Andrea Brunner false 0andrea.brunner@example.ch", "Grossmutter Verena Muster false 0", "Mutter Sandra Wyss false 0", "Partner:in Urs Hug false 0", "Vater Reto Wyss false 0"})
	holders := func() int {
		t.Helper()
		out, err := s.svc.GetRoleHolders(andrea, &corev1.GetRoleHoldersRequest{RoleId: s.roles().Roles[0].Id})
		if err != nil {
			t.Fatal(err)
		}
		return len(out.Holders)
	}
	if holders() != 1 {
		t.Error("Sandra is not named as a mother")
	}
	s.exec(`DELETE FROM student_guardians WHERE guardian_id = $1::uuid`, s.guardian("Andrea Brunner"))
	s.forbid(s.mael, "Andrea Brunner", "[2027-01-01,)")
	if got := read(); got != nil || holders() != 0 {
		t.Errorf("a restriction names her: %v, %d", got, holders())
	}
}

// UJ-17.E123 (Go): the school admin alone decides whom a teacher sees; a stale save is refused.
func TestSaveContactListSettings(t *testing.T) {
	s := newSchool(t)
	version := s.roles().Version
	save := func(who string, version int64, own bool) error {
		_, err := s.svc.SaveContactListSettings(s.as(who), &corev1.SaveContactListSettingsRequest{IdempotencyKey: idem(), ExpectedVersion: version, TeachersOwnSite: own})
		return err
	}
	want(t, "the secretary", save("Andrea Brunner", version, true), codes.PermissionDenied, "lists")
	want(t, "a teacher", save("Petra Lang", version, true), codes.PermissionDenied, "lists")
	for range 2 { // the second time nothing changes
		if err := save("Karin Tobler", s.roles().Version, true); err != nil || !s.roles().TeachersOwnSite {
			t.Fatal(err)
		}
	}
	want(t, "stale", save("Karin Tobler", version, false), codes.Aborted, "stale")
	if got := s.text(`SELECT string_agg(field || ' ' || before_value || '>' || after_value, ', ') FROM admin_audit_log`); got != "contact_list_children all>own_site" {
		t.Errorf("the trail: %s", got)
	}
}

// Without its tables no list answers half of it: every read says INTERNAL and nothing of a person.
func TestLists_withoutTheDatabase(t *testing.T) {
	calls := func(s *school, petra, karin context.Context) map[string]error {
		out := map[string]error{
			"the list":    s.svc.GetPhoneList(&corev1.GetPhoneListRequest{}, &sent[corev1.GetPhoneListResponse]{ctx: petra}),
			"the file":    s.svc.ExportPhoneList(&corev1.ExportPhoneListRequest{StudentIds: []string{s.mael}}, &sent[corev1.ExportPhoneListResponse]{ctx: petra}),
			"the classes": s.svc.GetClassList(&corev1.GetClassListRequest{}, &sent[corev1.GetClassListResponse]{ctx: petra}),
			"their file":  s.svc.ExportClassListPdf(&corev1.ExportClassListPdfRequest{StudentIds: []string{s.mael}}, &sent[corev1.ExportClassListPdfResponse]{ctx: petra}),
		}
		_, out["a page"] = s.svc.GetContactPersons(karin, &corev1.GetContactPersonsRequest{StudentId: s.mael})
		_, out["the roles"] = s.svc.GetContactRoles(karin, &corev1.GetContactRolesRequest{})
		return out
	}
	list, file, page, roles, classes, printed := "the list", "the file", "a page", "the roles", "the classes", "their file"
	for table, broken := range map[string][]string{
		"contact_list_scopes": {list, classes}, "contact_list_settings": {list, file, roles, classes, printed}, "sites": {list, file, roles, classes, printed}, "emergency_contacts": {list, file, page, roles},
		"emergency_contact_lists": {list, file, page}, "guardian_phones": {list, file, page}, "pickup_restrictions": {list, file, page, classes, printed}, "contact_roles": {list, file, page, roles},
		"academic_years": {list, file, classes, printed}, "student_enrollments": {list, file, classes, printed}, "admin_audit_log": {file, printed}, "school_settings": {file, printed}, "coach_deputies": {list, file, classes, printed},
		"student_guardians": {list, file, page, roles}, "students": {list, file, page, classes, printed},
	} {
		s := newSchool(t)
		s.exec(`UPDATE contact_list_settings SET teachers_own_site = true`)
		petra, karin := s.as("Petra Lang"), s.as("Karin Tobler")
		s.exec(`ALTER TABLE ` + table + ` RENAME TO gone`)
		for what, err := range calls(s, petra, karin) {
			if slices.Contains(broken, what) {
				want(t, "without "+table+", "+what, err, codes.Internal, "internal")
			} else if err != nil {
				t.Errorf("without %s, %s: %v", table, what, err)
			}
		}
		if table == "contact_list_settings" {
			_, err := s.svc.SaveContactRoles(karin, &corev1.SaveContactRolesRequest{IdempotencyKey: idem()})
			want(t, "saving the roles", err, codes.Internal, "internal")
		}
	}
	s := newSchool(t)
	petra := s.as("Petra Lang")
	s.pool.Close()
	_, err := s.svc.SetListScope(petra, &corev1.SetListScopeRequest{IdempotencyKey: idem(), List: corev1.ListKind_LIST_KIND_PHONES})
	want(t, "a choice", err, codes.Internal, "internal")
}

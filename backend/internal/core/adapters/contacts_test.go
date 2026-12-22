package adapters_test

import (
	"context"
	"strings"
	"testing"

	"github.com/helios57/schulkern/backend/internal/core/adapters"
)

// UJ-17.E125 (Go): the fields of the old administration for mother, father and partner become contact persons with their role, whatever the school calls
// the role; a role it does not have is a problem of its field. A second sync overwrites nothing that the office or the family changed since.
//
// @UJ-17.E125
func TestRoster_contactPersons(t *testing.T) {
	s := newSite(t)
	ctx, bg := s.as("UP-09"), context.Background()
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := s.pool.Exec(bg, sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	exec(`UPDATE contact_roles SET name = 'Mama' WHERE import_code = 'MOTHER'`)
	cols := append(append([]string{}, adapters.StudentColumns...), adapters.StudentOptionalColumns...)
	row := func(values map[string]string) string {
		out := make([]string, len(cols))
		for i, c := range cols {
			out[i] = values[c]
		}
		return strings.Join(out, ";")
	}
	file := func(rows ...string) []byte {
		return []byte(strings.Join(cols, ";") + "\n" + strings.Join(rows, "\n") + "\n")
	}
	staff := []byte(strings.Join(adapters.StaffColumns, ";") + "\n")
	nora := map[string]string{"external_id": "S-1042", "first_name": "Norah", "last_name": "Keller", "birth_date": "2012-03-14", "grade": "10", "class": "OS 7/8",
		"student_email": "nora.keller@example.ch", "student_phone": "079 000 43 80", "guardian1_email": "mirjam@example.ch", "guardian1_role": "mother",
		"contact1_name": "Urs Hug", "contact1_role": "Partner", "contact1_mobile": "079 000 43 81", "contact1_phone_work": "044 000 43 82", "contact1_email": "urs.hug@example.ch",
		"contact2_name": "Verena Muster", "contact2_role": "grosseltern", "contact2_phone_private": "033 000 43 83"}
	lou := map[string]string{"external_id": "S-3001", "first_name": "Lou", "last_name": "Sommer", "birth_date": "2016-01-01", "grade": "5", "class": "3./4. Klasse",
		"guardian1_first_name": "Eva", "guardian1_last_name": "Sommer", "guardian1_email": "eva.sommer@example.ch", "guardian1_role": "Mama",
		"guardian2_first_name": "Jan", "guardian2_last_name": "Sommer", "guardian2_email": "jan.sommer@example.ch", "guardian2_role": "Götti",
		"student_phone": "abc", "contact1_role": "partner", "contact1_mobile": "079 000 43 84", "contact2_name": "Anna Muster"}
	bad := map[string]string{"external_id": "S-3002", "first_name": "Mo", "last_name": "Sommer", "grade": "5", "class": "3./4. Klasse",
		"contact1_name": "Zu Viele", "contact1_mobile": "079 000 43 85", "contact1_phone_private": "033 000 43 86", "contact1_phone_work": "044 000 43 87", "contact1_email": "kein"}
	dry := s.dryRun(ctx, file(row(nora), row(lou), row(bad)), staff)
	problems := map[string]string{}
	for _, i := range dry.GetIssues() {
		problems[i.GetExternalId()+" "+i.GetColumn()] = i.GetCode()
	}
	for where, code := range map[string]string{"S-3001 guardian2_role": "role_unknown", "S-3001 student_phone": "value_invalid", "S-3001 contact1_name": "value_missing",
		"S-3001 contact2_mobile": "value_missing", "S-3002 contact1_phone_work": "value_invalid", "S-3002 contact1_email": "value_invalid"} {
		if problems[where] != code {
			t.Errorf("%s: %q, want %q", where, problems[where], code)
		}
	}
	if len(problems) != 6 {
		t.Errorf("problems: %v", problems)
	}
	for field, after := range map[string]string{"student_phone": "+41790004380", "guardian1_role": "mother", "contacts": "Urs Hug, Verena Muster"} {
		if c := change(dry, "Norah Keller", field); c.GetAfter() != after {
			t.Errorf("%s in the report: %v", field, c)
		}
	}
	if n := s.num(`SELECT (SELECT count(*) FROM guardian_roles) + (SELECT count(*) FROM emergency_contacts) + (SELECT count(*) FROM students WHERE mobile IS NOT NULL)`); n != 0 {
		t.Fatalf("the dry run wrote %d rows", n)
	}
	s.apply(ctx, dry.GetId())
	has := func(sql, want string) {
		t.Helper()
		if got := s.str(`SELECT coalesce((` + sql + `), '')`); got != want {
			t.Errorf("got  %s\nwant %s", got, want)
		}
	}
	roles := `SELECT string_agg(u.first_name || ' ' || r.name, ', ' ORDER BY u.first_name) FROM guardian_roles gr JOIN guardians g USING (guardian_id) JOIN users u USING (user_id) JOIN contact_roles r USING (role_id)`
	people := `SELECT string_agg(coalesce(c.name, 'Elternteil') || ' ' || coalesce(r.name, '-') || ' ' || c.phones::text || ' ' || c.phone_kinds::text || ' ' || coalesce(c.email, '-'), ', ' ORDER BY c.place)
		FROM emergency_contacts c LEFT JOIN contact_roles r USING (role_id)`
	has(roles, "Eva Mama, Mirjam Mama")
	has(people, "Elternteil - {} {} -, Urs Hug Partner:in {+41790004381,+41440004382} {MOBILE,WORK} urs.hug@example.ch, Verena Muster Grosseltern {+41330004383} {PRIVATE} -")
	has(`SELECT mobile FROM students WHERE external_id = 'S-1042'`, "+41790004380")

	// The mother took the partner off the list, the office set another role and another number: the same file again changes none of it.
	exec(`DELETE FROM emergency_contacts WHERE name = 'Urs Hug'`)
	exec(`UPDATE guardian_roles SET role_id = (SELECT role_id FROM contact_roles WHERE name = 'Beistand')`)
	exec(`UPDATE students SET mobile = '+41790004399' WHERE external_id = 'S-1042'`)
	again := s.dryRun(ctx, file(row(nora)), staff)
	for _, field := range []string{"student_phone", "guardian1_role", "contacts"} {
		if c := change(again, "Norah Keller", field); c != nil {
			t.Errorf("the second sync would change %v", c)
		}
	}
	s.apply(ctx, again.GetId())
	has(roles, "Eva Beistand, Mirjam Beistand")
	has(people, "Elternteil - {} {} -, Verena Muster Grosseltern {+41330004383} {PRIVATE} -")
	has(`SELECT mobile FROM students WHERE external_id = 'S-1042'`, "+41790004399")
}

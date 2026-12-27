package people_test

import (
	"context"
	"slices"
	"strings"
	"testing"

	"google.golang.org/grpc/codes"
	"google.golang.org/protobuf/proto"

	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/people"
	"github.com/helios57/schulkern/backend/internal/core/session"
	corev1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/core/v1"
	"github.com/helios57/schulkern/backend/internal/testfx"
)

// UJ-17.S122 (Go; REQ-CUST-GOV-049): the office keeps a child's own mobile number whatever her grade, in any spelling, with one audit row per change; a
// call that does not name it leaves it alone, and a teacher reads it.
func TestUpdateStudent_mobile(t *testing.T) {
	s := newSite(t)
	office := s.as("UP-12")
	mael := s.student("Mael", "Wyss")
	was, err := s.svc.GetPerson(office, &corev1.GetPersonRequest{Id: mael})
	if err != nil {
		t.Fatal(err)
	}
	p := was.Person
	n := 0
	save := func(mobile *string) error {
		n++
		_, err := s.svc.UpdateStudent(office, &corev1.UpdateStudentRequest{IdempotencyKey: key(n), Id: mael, FirstName: p.FirstName, LastName: p.LastName, BirthDate: p.BirthDate, Email: p.Email,
			Locale: p.Locale, Mobile: mobile})
		return err
	}
	for _, c := range []struct {
		typed *string
		want  string
	}{{proto.String("0041 (0)79 000 43 70"), "+41790004370"}, {nil, "+41790004370"}, {proto.String("079 000 43 70"), "+41790004370"}, {proto.String("+49 170 0004370"), "+491700004370"}, {proto.String(" "), ""}} {
		if err := save(c.typed); err != nil {
			t.Fatal(err)
		}
		for _, who := range []string{"UP-12", "UP-04"} {
			got, err := s.svc.GetPerson(s.as(who), &corev1.GetPersonRequest{Id: mael})
			if err != nil || got.Person.Mobile != c.want {
				t.Errorf("%v: %s reads %q, %v; want %q", c.typed, who, got.GetPerson().GetMobile(), err, c.want)
			}
		}
	}
	if err := save(proto.String("abends")); code(err) != codes.InvalidArgument {
		t.Errorf("no number: %v", err)
	}
	if rows := s.count(`SELECT count(*) FROM admin_audit_log WHERE action = 'PERSON_UPDATED' AND field = 'mobile' AND subject_id = $1::uuid`, mael); rows != 3 {
		t.Errorf("%d audit rows, want 3", rows)
	}
	ctx := context.Background()
	for _, id := range []string{"x", key(99)} {
		if _, err := people.SetMobile(ctx, s.pool, testfx.FixtureStart(), people.Actor{}, id, "079 000 43 70"); err != people.ErrNotFound {
			t.Errorf("a student %s: %v", id, err)
		}
	}
}

// The reads of the lists say so when a table is missing instead of leaving somebody out.
func TestListed_withoutATable(t *testing.T) {
	s := newSite(t)
	ctx := context.Background()
	today := testfx.FixtureStart()
	mael := []string{s.student("Mael", "Wyss")}
	reads := func() map[string]error {
		out := map[string]error{}
		_, out["children"] = people.EnrolledStudents(ctx, s.pool, today)
		_, out["guardians"] = people.ListGuardians(ctx, s.pool, today, mael)
		_, out["not to"] = people.NotToEach(ctx, s.pool, people.On(today), mael)
		_, out["own"] = people.OwnChildren(ctx, s.pool, today, s.user("Reto", "Wyss"))
		_, out["kept"] = people.KeptFrom(ctx, s.pool, today, mael)
		_, out["fill"] = people.FillMobile(ctx, s.pool, mael[0], "+41790004370", true)
		return out
	}
	for what, err := range reads() {
		if err != nil {
			t.Errorf("%s: %v", what, err)
		}
	}
	own, _ := people.OwnChildren(ctx, s.pool, today, s.user("Reto", "Wyss"))
	if len(own) != 1 || !own[mael[0]] {
		t.Errorf("Reto's children: %v", own)
	}
	// The same question from the side of the children, also for whoever a pickup restriction names without being a guardian.
	if _, err := s.pool.Exec(ctx, `INSERT INTO pickup_restrictions (student_id, person_name, user_id, reference, valid_period, recorded_at) VALUES ($1::uuid, 'L. M.', $2::uuid, 'KESB 1', '[2027-01-01,)', '2027-01-01')`,
		mael[0], s.user("Lukas", "Meier")); err != nil {
		t.Fatal(err)
	}
	kept, err := people.KeptFrom(ctx, s.pool, today, []string{mael[0], s.student("Julia", "Widmer")})
	if err != nil || !kept[mael[0]][s.user("Reto", "Wyss")] || !kept[mael[0]][s.user("Lukas", "Meier")] || kept[mael[0]][s.user("Petra", "Lang")] || kept[s.student("Julia", "Widmer")][s.user("Reto", "Wyss")] {
		t.Errorf("who reads about them as a guardian: %v %v", kept, err)
	}
	for child, users := range kept {
		for user := range users {
			if own, err := people.OwnChildren(ctx, s.pool, today, user); err != nil || !own[child] {
				t.Errorf("%s is kept from %s, but no own child: %v", child, user, err)
			}
		}
	}
	for table, broken := range map[string][]string{"guardian_phones": {"guardians"}, "student_guardians": {"guardians", "own", "kept"}, "pickup_restrictions": {"not to", "own", "kept"}, "students": {"children", "fill"}} {
		if _, err := s.pool.Exec(ctx, `ALTER TABLE `+table+` RENAME TO gone`); err != nil {
			t.Fatal(err)
		}
		for what, err := range reads() {
			if (err != nil) != slices.Contains(broken, what) {
				t.Errorf("without %s, %s: %v", table, what, err)
			}
		}
		if _, err := s.pool.Exec(ctx, `ALTER TABLE gone RENAME TO `+table); err != nil {
			t.Fatal(err)
		}
	}
}

// UJ-17.E121 (Go): a teacher who is a guardian of the child finds on the child's page only herself and nothing of the child's own contact data, also when a
// restriction keeps the child from her and the link is gone; a colleague reads the page as before.
func TestGetPerson_ownChildOfATeacher(t *testing.T) {
	s := newSite(t)
	ctx := context.Background()
	mael, lukas := s.student("Mael", "Wyss"), s.user("Lukas", "Meier")
	for _, sql := range []string{
		`UPDATE students SET mobile = '+41790004370', email = 'mael@example.ch' WHERE student_id = $1::uuid`,
		`WITH g AS (INSERT INTO guardians (user_id, created_at, updated_at) VALUES ('` + lukas + `', '2027-01-01', '2027-01-01') RETURNING guardian_id)
		 INSERT INTO student_guardians SELECT $1::uuid, guardian_id, true, true, false, false, false, false, '[2027-01-01,)' FROM g`,
	} {
		if _, err := s.pool.Exec(ctx, sql, mael); err != nil {
			t.Fatal(err)
		}
	}
	read := func(user string) string {
		t.Helper()
		got, err := s.svc.GetPerson(session.WithPrincipal(ctx, session.Principal{UserID: user, SessionID: "s", Roles: authz.RoleTeacher}), &corev1.GetPersonRequest{Id: mael})
		if err != nil {
			t.Fatal(err)
		}
		out := []string{got.Person.Email, got.Person.Mobile}
		for _, g := range got.Person.Guardians {
			out = append(out, g.Name)
		}
		return strings.Join(out, "|")
	}
	all := "mael@example.ch|+41790004370|Lukas Meier|Reto Wyss|Sandra Wyss"
	if got := read(lukas); got != "||Lukas Meier" {
		t.Errorf("his own child: %s", got)
	}
	if got := read(s.user("Petra", "Lang")); got != all {
		t.Errorf("a colleague: %s", got)
	}
	if _, err := s.pool.Exec(ctx, `INSERT INTO pickup_restrictions (student_id, guardian_id, reference, valid_period, recorded_at) SELECT student_id, guardian_id, 'x', '[2027-01-01,)', '2027-01-01'
		FROM student_guardians WHERE guardian_id = (SELECT guardian_id FROM guardians WHERE user_id = $1::uuid)`, lukas); err != nil {
		t.Fatal(err)
	}
	if _, err := s.pool.Exec(ctx, `DELETE FROM student_guardians WHERE guardian_id = (SELECT guardian_id FROM guardians WHERE user_id = $1::uuid)`, lukas); err != nil {
		t.Fatal(err)
	}
	if got := read(lukas); got != "|" {
		t.Errorf("restricted and not linked: %s", got)
	}
	// He reads who it is and the class, nothing else; no reader learns from his page that a restriction names him, whatever her roles.
	for _, roles := range []authz.Role{authz.RoleTeacher, authz.RoleSecretary, authz.RoleSchoolAdmin, authz.RoleTeacher | authz.RoleSecretary} {
		got, err := s.svc.GetPerson(session.WithPrincipal(ctx, session.Principal{UserID: lukas, SessionID: "s", Roles: roles}), &corev1.GetPersonRequest{Id: mael})
		if err != nil || got.Person.NotTo != nil {
			t.Errorf("%v reads that a restriction names him: %v, %v", roles, got.GetPerson().GetNotTo(), err)
		}
		if roles == authz.RoleTeacher && !proto.Equal(got.Person, &corev1.Person{Id: mael, Kind: corev1.PersonKind_PERSON_KIND_STUDENT, FirstName: "Mael", LastName: "Wyss", ClassName: "3./4. Klasse"}) {
			t.Errorf("he reads %v", got.Person)
		}
	}
	for _, who := range []string{"UP-12", "UP-09"} {
		if got, err := s.svc.GetPerson(s.as(who), &corev1.GetPersonRequest{Id: mael}); err != nil || !slices.Equal(got.Person.NotTo, []string{"Lukas Meier"}) {
			t.Errorf("%s reads %v, %v", who, got.GetPerson().GetNotTo(), err)
		}
	}
}

// REQ-CUST-COMM-032: the site of a child is that of her class; a class without one belongs to the first site, and a child without a class has one only in a school with a
// single site.
func TestSiteOf(t *testing.T) {
	s := newSite(t)
	ctx, today, mael := context.Background(), testfx.FixtureStart(), s.student("Mael", "Wyss")
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := s.pool.Exec(ctx, sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	want := func(what, student, name string) {
		t.Helper()
		if got, err := people.SiteOf(ctx, s.pool, today, student); err != nil || got.Name != name {
			t.Errorf("%s: %+v, %v; want %q", what, got, err, name)
		}
	}
	nobody := key(99)
	exec(`UPDATE classes SET site_id = NULL`)
	exec(`DELETE FROM sites`)
	want("a school without sites", mael, "")
	exec(`INSERT INTO sites (name) VALUES ('Lernwil')`)
	want("one site", mael, "Lernwil")
	want("one site, no class", nobody, "Lernwil")
	exec(`INSERT INTO sites (name) VALUES ('Spielhausen')`)
	want("a class without a site", mael, "Lernwil")
	want("two sites, no class", nobody, "")
	exec(`UPDATE classes SET site_id = (SELECT site_id FROM sites WHERE name = 'Spielhausen') WHERE class_id = (SELECT class_id FROM student_enrollments WHERE student_id = $1::uuid)`, mael)
	want("the site of the class", mael, "Spielhausen")
}

// REQ-CUST-GOV-089, REQ-CUST-COMM-013: who of the team is there, which parents hear of a child, and how a list without last names shows children who read the same.
func TestTeamAt_custodians_shortNames(t *testing.T) {
	s := newSite(t)
	ctx, today, mael := context.Background(), testfx.FixtureStart(), s.student("Mael", "Wyss")
	karin, reto := s.user("Karin", "Tobler"), s.user("Reto", "Wyss")
	team, err := people.TeamAt(ctx, s.pool, today)
	if err != nil || !team[karin].Here || !team[karin].Roles.Has(authz.RoleSchoolAdmin) || team[reto].Here {
		t.Errorf("the team: %v, %+v, %+v", err, team[karin], team[reto])
	}
	if one, err := people.TeamAt(ctx, s.pool, today, karin, reto); err != nil || len(one) != 1 || !one[karin].Here {
		t.Errorf("of these two: %v, %v", one, err)
	}
	told, err := people.InformedCustodians(ctx, s.pool, today, []string{mael})
	if err != nil || !slices.ContainsFunc(told[mael], func(c people.InformedCustodian) bool { return c.UserID == reto && c.Name == "Reto Wyss" }) {
		t.Errorf("who hears of Mael: %v, %v", told, err)
	}
	got := people.ShortNames([]people.ListedStudent{{ID: "1", ClassID: "a", FirstName: "Lea", LastName: "Frei"}, {ID: "2", ClassID: "a", FirstName: "Lea", LastName: "Fuchs"},
		{ID: "3", ClassID: "b", FirstName: "Lea", LastName: "Frei"}, {ID: "4", ClassID: "b", FirstName: "Leo"}})
	if got["1"] != "Lea Frei" || got["2"] != "Lea Fuchs" || got["3"] != "Lea F." || got["4"] != "Leo" {
		t.Errorf("the short names: %v", got)
	}
}

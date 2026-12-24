package people_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/helios57/schulkern/backend/internal/core/people"
	"github.com/helios57/schulkern/backend/internal/testfx"
)

// REQ-CUST-SAFE-012: a guardian whom a pickup restriction names is told nothing on its days, from the first to the last; the others are.
func TestRestrictions_whoIsInformed(t *testing.T) {
	pool, ctx := testfx.NewPool(t), context.Background()
	var mael, reto string
	if err := pool.QueryRow(ctx, `SELECT student_id::text, (SELECT user_id::text FROM users WHERE email = 'reto@example.ch') FROM students WHERE first_name = 'Mael' AND last_name = 'Wyss'`).Scan(&mael, &reto); err != nil {
		t.Fatal(err)
	}
	day := func(d int) time.Time { return time.Date(2027, 1, d, 0, 0, 0, 0, time.UTC) }
	names := func(d int) string {
		t.Helper()
		list, err := people.InformedGuardians(ctx, pool, day(d), people.On(day(d)), mael)
		if err != nil {
			t.Fatal(err)
		}
		var out []string
		for _, g := range people.WithCustody(list) {
			out = append(out, g.Name)
		}
		if len(people.UserIDs(list)) != len(out) {
			t.Errorf("day %d: %v", d, list)
		}
		return strings.Join(out, ", ")
	}
	if _, err := pool.Exec(ctx, `
		INSERT INTO pickup_restrictions (student_id, guardian_id, reference, valid_period, recorded_at)
		SELECT $1::uuid, guardian_id, 'KESB 2027-1', '[2027-01-12,2027-01-14)', '2027-01-11' FROM guardians WHERE user_id = $2::uuid`, mael, reto); err != nil {
		t.Fatal(err)
	}
	for d, want := range map[int]string{11: "Sandra Wyss", 12: "Sandra Wyss", 13: "Sandra Wyss", 14: "Reto Wyss, Sandra Wyss"} {
		if got := names(d); got != want {
			t.Errorf("on the %d: %q, want %q", d, got, want)
		}
		held, err := people.RestrictedFor(ctx, pool, people.On(day(d)), reto)
		if err != nil || held[mael] != (d == 12 || d == 13) {
			t.Errorf("on the %d: %v, %v", d, held, err)
		}
	}
	// What concerns several days counts them all, also a restriction that begins later.
	for _, c := range []struct {
		days people.Days
		want int
	}{{people.Days{From: day(11)}, 1}, {people.Days{From: day(11), To: day(12)}, 1}, {people.Days{From: day(9), To: day(10)}, 2}, {people.Days{From: day(11), To: day(13)}, 1}, {people.Days{From: day(14)}, 2}} {
		if list, err := people.InformedGuardians(ctx, pool, day(11), c.days, mael); err != nil || len(list) != c.want {
			t.Errorf("%v: %v, %v", c.days, list, err)
		}
	}
	gone, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := people.InformedGuardians(gone, pool, day(12), people.On(day(12)), mael); err == nil {
		t.Error("the guardians without a database")
	}
	if _, err := people.RestrictedFor(gone, pool, people.On(day(12)), reto); err == nil {
		t.Error("the restrictions without a database")
	}
	if _, err := people.NotToEach(gone, pool, people.On(day(12)), []string{mael}); err == nil {
		t.Error("the names without a database")
	}
}

// REQ-CUST-SAFE-012: a restriction is about a person. The account the school admin chose is kept from the child in every role, also without being
// anybody's guardian; an ended one keeps nobody.
func TestRestrictions_anAccountThatIsNoGuardian(t *testing.T) {
	pool, ctx := testfx.NewPool(t), context.Background()
	id := func(sql string) (out string) {
		t.Helper()
		if err := pool.QueryRow(ctx, sql).Scan(&out); err != nil {
			t.Fatal(err)
		}
		return out
	}
	mael := id(`SELECT student_id::text FROM students WHERE first_name = 'Mael' AND last_name = 'Wyss'`)
	leo := id(`SELECT student_id::text FROM students WHERE first_name = 'Leo' AND last_name = 'Keller'`)
	claudia := id(`SELECT user_id::text FROM users WHERE first_name = 'Claudia' AND last_name = 'Schmid'`)
	today := people.On(time.Date(2027, 1, 11, 0, 0, 0, 0, time.UTC))
	if _, err := pool.Exec(ctx, `
		INSERT INTO pickup_restrictions (student_id, person_name, user_id, reference, valid_period, recorded_at)
		VALUES ($1::uuid, 'Schmid Claudia', $2::uuid, 'KESB 2027-2', '[2027-01-11,)', '2027-01-11')`, mael, claudia); err != nil {
		t.Fatal(err)
	}
	if held, err := people.RestrictedFor(ctx, pool, today, claudia); err != nil || !held[mael] || held[leo] || len(held) != 1 {
		t.Errorf("chosen: %v, %v", held, err)
	}
	if _, err := pool.Exec(ctx, `UPDATE pickup_restrictions SET ended_at = '2027-01-11'`); err != nil {
		t.Fatal(err)
	}
	held, err := people.RestrictedFor(ctx, pool, today, claudia)
	names, namesErr := people.NotToEach(ctx, pool, today, []string{mael})
	if err != nil || namesErr != nil || len(held)+len(names) != 0 {
		t.Errorf("ended: %v, %v, %v, %v", held, names, err, namesErr)
	}
}

// Whom the restrictions of several children name, and whether a guardian or a name in a list is one of them.
func TestRestrictions_notToEach(t *testing.T) {
	pool, ctx := testfx.NewPool(t), context.Background()
	id := func(sql string) (out string) {
		t.Helper()
		if err := pool.QueryRow(ctx, sql).Scan(&out); err != nil {
			t.Fatal(err)
		}
		return out
	}
	mael := id(`SELECT student_id::text FROM students WHERE first_name = 'Mael' AND last_name = 'Wyss'`)
	leo := id(`SELECT student_id::text FROM students WHERE first_name = 'Leo' AND last_name = 'Keller'`)
	reto := id(`SELECT guardian_id::text FROM guardians JOIN users USING (user_id) WHERE email = 'reto@example.ch'`)
	for _, sql := range []string{
		`INSERT INTO pickup_restrictions (student_id, guardian_id, reference, valid_period, recorded_at) SELECT '` + mael + `', '` + reto + `', 'KESB 1', '[2027-02-01,)', '2027-01-11'`,
		`INSERT INTO pickup_restrictions (student_id, person_name, user_id, reference, valid_period, recorded_at)
			SELECT '` + mael + `', 'Hr. Jérôme Müller-Favre', user_id, 'KESB 2', '[2027-02-01,)', '2027-01-11' FROM users WHERE first_name = 'Claudia' AND last_name = 'Schmid'`,
		`INSERT INTO pickup_restrictions (student_id, person_name, user_id, reference, valid_period, recorded_at)
			SELECT '` + leo + `', 'Reto Wyss', user_id, 'KESB 3', '[2027-02-01,)', '2027-01-11' FROM users WHERE email = 'reto@example.ch'`,
		`INSERT INTO pickup_restrictions (student_id, person_name, reference, valid_period, recorded_at, ended_at) VALUES ('` + leo + `', 'Peter Muster', 'KESB 4', '[2027-01-01,)', '2027-01-11', '2027-01-11')`,
	} {
		if _, err := pool.Exec(ctx, sql); err != nil {
			t.Fatal(err)
		}
	}
	today := time.Date(2027, 1, 11, 0, 0, 0, 0, time.UTC)
	got, err := people.NotToEach(ctx, pool, people.Days{From: today}, []string{mael, leo})
	if err != nil || len(got[mael]) != 2 || len(got[leo]) != 1 {
		t.Fatalf("%v, %v", got, err)
	}
	if n := got[mael][0]; n.Name != "Hr. Jérôme Müller-Favre" || n.UserID == "" || n.GuardianID != "" || !n.Is("", "Claudia Schmid") || !n.Is("", "Jerome Mueller Favre Hr.") || n.Is(reto, "Reto Wyss") || n.Is("", "") {
		t.Errorf("a member of the staff: %+v", n)
	}
	for child, n := range map[string]people.NotTo{"Mael": got[mael][1], "Leo": got[leo][0]} {
		if n.Name != "Reto Wyss" || n.GuardianID != reto || !n.Is(reto, "") || !n.Is("", "WYSS Reto") || n.Is("", "Sandra Wyss") {
			t.Errorf("%s: %+v", child, n)
		}
	}
	if got, err := people.NotToEach(ctx, pool, people.On(today), []string{mael, leo}); err != nil || len(got) != 0 {
		t.Errorf("before it holds: %v, %v", got, err)
	}
}

func TestSameName(t *testing.T) {
	const banned = "Jérôme Müller-Favre"
	for name, want := range map[string]bool{
		banned: true, "jerome mueller favre": true, "Müller Jérôme": true, "Favre, Jerome André Müller": true, "JÉRÔME  MÜLLER": true,
		"": false, "  ": false, "Müller": false, "Jérôme": false, "Jérôme Meier": false, "Anna Müller": false, "Favre-Müller Anna": false,
	} {
		if people.SameName(name, banned) != want || people.SameName(banned, name) != want {
			t.Errorf("%q: want %v", name, want)
		}
	}
	for _, c := range [][2]string{{"Madonna", "madonna"}, {"Đorđe Šarić", "Dorde Saric"}, {"O'Brien Sean", "Seán O’Brien"}, {"Łukasz Groß", "lukasz gross"}} {
		if !people.SameName(c[0], c[1]) {
			t.Errorf("%q is not %q", c[0], c[1])
		}
	}
}

// A list sorts Élodie among the names with E, and Özlem among those with O.
func TestSorted(t *testing.T) {
	if a, b := people.Sorted("Élodie Roth"), people.Sorted("Emma Vogel"); a != "elodie roth" || a > b || people.Sorted("Özlem") > people.Sorted("Olga") {
		t.Errorf("%q, %q", a, b)
	}
}

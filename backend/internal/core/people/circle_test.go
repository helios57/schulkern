package people_test

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/helios57/schulkern/backend/internal/core/people"
)

// Slice 6A.1: whom the school calls about a student, who is responsible for her and whose open pages follow her. A guardian without custody, one with an
// information-only link and one whose link has ended are not among them; a coach of her own goes before the class teacher; a deputy is nobody here.
func TestCircle(t *testing.T) {
	s := newSite(t)
	ctx, now := context.Background(), s.clock.Now()
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := s.pool.Exec(ctx, sql, args...); err != nil {
			t.Fatalf("%s: %v", sql, err)
		}
	}
	leo, mael := s.id(`SELECT student_id::text FROM students WHERE first_name = 'Leo'`), s.id(`SELECT student_id::text FROM students WHERE first_name = 'Mael'`)
	custodians := func(student string) string {
		t.Helper()
		list, err := people.CustodiansOf(ctx, s.pool, now, student)
		if err != nil {
			t.Fatal(err)
		}
		var out []string
		for _, c := range list {
			out = append(out, strings.Join(append([]string{c.Name}, c.Phones...), " "))
		}
		return strings.Join(out, ", ")
	}
	exec(`INSERT INTO guardian_phones (guardian_id, kind, number) SELECT g.guardian_id, k, n FROM guardians g JOIN users u USING (user_id),
		(VALUES ('WORK', '+41440004344'), ('MOBILE', '+41790004344')) AS p (k, n) WHERE u.first_name = 'Sandra'`)
	if got := custodians(mael); got != "Reto Wyss, Sandra Wyss +41790004344 +41440004344" {
		t.Errorf("Mael's guardians: %s", got)
	}
	reto := s.id(`SELECT guardian_id::text FROM guardians g JOIN users u USING (user_id) WHERE u.first_name = 'Reto'`)
	for name, change := range map[string]string{
		"without custody": `UPDATE student_guardians SET custody = false WHERE guardian_id = $1::uuid`,
		"only informed":   `UPDATE student_guardians SET custody = true, info_only = true, academic_view = false, billing = false, pickup = false, consent_authority = false WHERE guardian_id = $1::uuid`,
	} {
		tx, err := s.pool.Begin(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := tx.Exec(ctx, change, reto); err != nil {
			t.Logf("%s: the table refuses this combination: %v", name, err)
		} else if list, err := people.CustodiansOf(ctx, tx, now, mael); err != nil || len(list) != 1 || list[0].Name != "Sandra Wyss" {
			t.Errorf("%s: %+v, %v", name, list, err)
		}
		_ = tx.Rollback(ctx)
	}

	lukas, petra := s.id(`SELECT user_id::text FROM users WHERE first_name = 'Lukas' AND last_name = 'Meier'`), s.id(`SELECT user_id::text FROM users WHERE first_name = 'Petra' AND last_name = 'Lang'`)
	r, err := people.ResponsibleFor(ctx, s.pool, now, now, leo)
	if err != nil || r.ClassTeacher != lukas || !r.Is(lukas) || r.Is(petra) || r.Is("") {
		t.Errorf("Leo: %+v, %v", r, err)
	}
	exec(`UPDATE student_enrollments SET coach_user_id = $2::uuid WHERE student_id = $1::uuid`, leo, petra)
	if r, err = people.ResponsibleFor(ctx, s.pool, now, now, leo); err != nil || r.ClassTeacher != lukas || r.Coach != petra || !r.Is(petra) {
		t.Errorf("Leo with a coach of his own: %+v, %v", r, err)
	}
	if r, err = people.ResponsibleFor(ctx, s.pool, now.AddDate(-20, 0, 0), now, leo); err != nil || r != (people.Responsible{}) {
		t.Errorf("on a day he is not enrolled: %+v, %v", r, err)
	}
	circle, err := people.CircleOf(ctx, s.pool, now, leo)
	want := []string{lukas, petra, s.id(`SELECT user_id::text FROM users WHERE email = 'mirjam@example.ch'`)}
	slices.Sort(want)
	if err != nil || !slices.Equal(circle, want) {
		t.Errorf("Leo's circle: %v, %v, want %v", circle, err, want)
	}

	gone, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := people.CustodiansOf(gone, s.pool, now, leo); err == nil {
		t.Error("guardians without a database")
	}
	if _, err := people.ResponsibleFor(gone, s.pool, now, now, leo); err == nil {
		t.Error("the responsible without a database")
	}
	if _, err := people.CircleOf(gone, s.pool, now, leo); err == nil {
		t.Error("a circle without a database")
	}
}
